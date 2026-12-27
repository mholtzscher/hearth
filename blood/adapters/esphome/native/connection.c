#include "session.h"

static pthread_once_t once = PTHREAD_ONCE_INIT;
static int supported;

static void initialize(void) {
    if (curl_global_init(CURL_GLOBAL_DEFAULT) || noise_init_framework()) return;
    const curl_version_info_data *v = curl_version_info(CURLVERSION_NOW);
    supported = v && (v->features & CURL_VERSION_ASYNCHDNS);
}

void hearth_esp_close(uint64_t handle) {
    Session *s = (Session *)(uintptr_t)handle;
    if (!s) return;
    if (s->attached) curl_multi_remove_handle(s->multi, s->easy);
    if (s->easy) curl_easy_cleanup(s->easy);
    if (s->multi) curl_multi_cleanup(s->multi);
    if (s->hs) noise_handshakestate_free(s->hs);
    if (s->tx) noise_cipherstate_free(s->tx);
    if (s->rx) noise_cipherstate_free(s->rx);
    free(s);
}

static int parse_scope(const char *text, long *scope) {
    size_t n = strlen(text);
    if (!n || n > 15) return 0;
    unsigned char first = (unsigned char)text[0];
    if (first >= '0' && first <= '9') {
        if (first == '0' || n > 10) return 0;
        uint64_t value = 0;
        for (size_t i = 0; i < n; ++i) {
            unsigned char c = (unsigned char)text[i];
            if (c < '0' || c > '9') return 0;
            value = value * 10 + (unsigned)(c - '0');
        }
        if (value > 4294967295ULL || value > (uint64_t)LONG_MAX) return 0;
        *scope = (long)value;
        return 1;
    }
    if (!((first >= 'a' && first <= 'z') || (first >= 'A' && first <= 'Z'))) return 0;
    for (size_t i = 0; i < n; ++i) {
        unsigned char c = (unsigned char)text[i];
        int alnum = (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9');
        if (!alnum && c != '.' && c != '_' && c != '-') return 0;
    }
    unsigned index = if_nametoindex(text);
    if (!index || (uint64_t)index > (uint64_t)LONG_MAX) return 0;
    *scope = (long)index;
    return 1;
}

// CONNECT_ONLY uses curl's asynchronous resolver and TCP without sending HTTP.
static int dial(Session *s, const char *host, size_t n, unsigned port, long timeout) {
    char name[256], url[300];
    struct in6_addr addr;
    long scope = 0;
    int scoped = 0;
    if (!n || n >= sizeof name) return 0;
    memcpy(name, host, n);
    name[n] = 0;
    if (memchr(name, 0, n)) return 0;
    const char *percent = memchr(name, '%', n);
    if (percent) {
        size_t length = (size_t)(percent - name);
        if (!length || length >= INET6_ADDRSTRLEN ||
            memchr(percent + 1, '%', n - length - 1)) return 0;
        char ip[INET6_ADDRSTRLEN];
        memcpy(ip, name, length);
        ip[length] = 0;
        if (inet_pton(AF_INET6, ip, &addr) != 1 || !IN6_IS_ADDR_LINKLOCAL(&addr) ||
            !parse_scope(percent + 1, &scope)) return 0;
        snprintf(url, sizeof url, "http://[%s]:%u/", ip, port);
        scoped = 1;
    } else {
        if (strspn(name, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789.-_:") != n)
            return 0;
        int ipv6 = strchr(name, ':') != NULL;
        if (ipv6 && inet_pton(AF_INET6, name, &addr) != 1) return 0;
        snprintf(url, sizeof url, ipv6 ? "http://[%s]:%u/" : "http://%s:%u/", name, port);
    }
    s->multi = curl_multi_init();
    s->easy = curl_easy_init();
    if (!s->easy || !s->multi ||
        curl_easy_setopt(s->easy, CURLOPT_URL, url) ||
        (scoped && curl_easy_setopt(s->easy, CURLOPT_ADDRESS_SCOPE, scope)) ||
        curl_easy_setopt(s->easy, CURLOPT_PROXY, "") ||
        curl_easy_setopt(s->easy, CURLOPT_CONNECT_ONLY, 1L) ||
        curl_easy_setopt(s->easy, CURLOPT_NOSIGNAL, 1L) ||
        curl_easy_setopt(s->easy, CURLOPT_CONNECTTIMEOUT_MS, timeout) ||
        curl_multi_add_handle(s->multi, s->easy)) return 0;
    s->attached = 1;
    return 1;
}

uint64_t hearth_esp_start(const char *host, size_t n, uint64_t port,
                          const char *mac, size_t m, uint64_t plain,
                          const uint8_t *key, size_t k, uint64_t timeout) {
    pthread_once(&once, initialize);
    if (!supported || !timeout || timeout > INT32_MAX || !port || port > 65535 ||
        m != 12 || plain > 1 || k != (plain ? 0 : 32)) return 0;
    Session *s = calloc(1, sizeof *s);
    if (!s) return 0;
    memcpy(s->mac, mac, 12);
    s->encrypted = !plain;
    s->deadline = millis() + timeout;
    if ((s->encrypted && !start_noise(s, key)) || !dial(s, host, n, port, timeout)) {
        hearth_esp_close((uintptr_t)s);
        return 0;
    }
    return (uintptr_t)s;
}

static enum result connect_step(Session *s, uint64_t now) {
    int running, left;
    if (curl_multi_perform(s->multi, &running)) return IO;
    CURLMsg *msg = curl_multi_info_read(s->multi, &left);
    if (!msg) return WAIT;
    if (msg->msg != CURLMSG_DONE) return IO;
    if (msg->data.result == CURLE_OPERATION_TIMEDOUT) return TIMEOUT;
    if (msg->data.result != CURLE_OK) return IO;
    if (!s->encrypted) return activate(s, now);
    s->phase = HELLO;
    s->write_until = now + 2000;
    return WAIT;
}

uint64_t hearth_esp_send(uint64_t handle, uint64_t id, const uint8_t *data, size_t n) {
    Session *s = (Session *)(uintptr_t)handle;
    if (!s || id > 65535) return INVALID;
    return s->failure ? s->failure : queue(s, id, data, n);
}

// At most one write, read and frame per turn, including when a peer floods pings.
static enum result step(Session *s, uint64_t now) {
    if (s->phase != ACTIVE && now >= s->deadline) return TIMEOUT;
    if (s->phase == CONNECT) return connect_step(s, now);
    if (s->phase == ACTIVE && now - s->last_read >= 60000) return TIMEOUT;
    if (s->consumed) {
        s->used -= s->consumed;
        memmove(s->in, s->in + s->consumed, s->used);
        s->consumed = 0;
    }
    if (s->pending) {
        if (now >= s->write_until) return TIMEOUT;
        size_t n;
        CURLcode rc = curl_easy_send(s->easy, s->out + s->sent, s->pending - s->sent, &n);
        if (rc == CURLE_AGAIN) return WAIT;
        if (rc) return IO;
        s->sent += n;
        if (s->sent < s->pending) return WAIT;
        s->sent = s->pending = 0;
    }
    enum result result = parse(s, now);
    if (result != WAIT || s->consumed) return result;
    size_t n;
    CURLcode rc = curl_easy_recv(s->easy, s->in + s->used, sizeof s->in - s->used, &n);
    if (rc == CURLE_AGAIN) {
        if (s->phase == ACTIVE && now >= s->next_ping) {
            s->next_ping = now + 20000;
            return queue(s, 7, NULL, 0);
        }
        return WAIT;
    }
    if (rc || !n) return IO;
    s->used += n;
    return parse(s, now);
}

uint64_t hearth_esp_poll(uint64_t handle) {
    Session *s = (Session *)(uintptr_t)handle;
    if (!s) return INVALID;
    if (s->failure) return s->failure;
    enum result rc = step(s, millis());
    if (rc > FRAME) s->failure = rc;
    if (rc == FRAME)
        return FRAME | ((uint64_t)s->id << 8) | ((uint64_t)s->length << 24);
    return rc;
}

void hearth_esp_copy(uint64_t handle, uint8_t *out, size_t n) {
    Session *s = (Session *)(uintptr_t)handle;
    if (n && s && n == s->length && s->offset + n <= s->consumed)
        memcpy(out, s->in + s->offset, n);
}
