#include <curl/curl.h>
#include <poll.h>
#include <pthread.h>
#include <stdint.h>
#include <stdlib.h>
#include <string.h>

enum { IDLE, OPEN, SENT, PART, TEXT, CLOSED, BINARY, INVALID, IO, TIMEOUT };
enum { BAD_URL = 1, UNSUPPORTED, FAILED };

static pthread_once_t once = PTHREAD_ONCE_INIT;
static int supported;

static void initialize(void) {
    if (curl_global_init(CURL_GLOBAL_DEFAULT) != CURLE_OK) return;
    const curl_version_info_data *v = curl_version_info(CURLVERSION_NOW);
    if (!v || v->version_num < 0x080e01 || !(v->features & CURL_VERSION_ASYNCHDNS)) return;
    for (const char *const *p = v->protocols; *p; ++p)
        if (!strcmp(*p, "ws")) supported = 1;
}

typedef struct {
    CURLM *multi;
    CURL *easy;
    curl_socket_t fd;
    int attached, submitted, open, attempted, closing;
    unsigned char *data;
    size_t length, sent;
    unsigned char close_payload[125];
    size_t close_used;
} Socket;

static int submit(void *ctx, char *remote, char *local, int port, int local_port) {
    (void)remote; (void)local; (void)port; (void)local_port;
    Socket *s = ctx;
    if (s->submitted) return CURL_PREREQFUNC_ABORT;
    s->submitted = 1;
    return CURL_PREREQFUNC_OK;
}

// Reject forbidden components before URL normalization.
static int endpoint(const char *url, size_t n) {
    if (n < 8 || memcmp(url, "ws://", 5)) return 0;
    if (url[n-1] == '/') --n;
    size_t colon = 0;
    for (size_t i = 5; i < n; ++i) {
        unsigned char c = url[i];
        if (c <= 32 || c == 127 || strchr("/\\@?#%", c)) return 0;
        if (c == ':') colon = i;
    }
    if (colon <= 5) return 0;
    unsigned port = 0;
    for (size_t i = colon + 1; i < n; ++i) {
        if (url[i] < '0' || url[i] > '9') return 0;
        port = port * 10 + url[i] - '0';
        if (port > 65535) return 0;
    }
    return port != 0;
}

static size_t reject_body(char *p, size_t size, size_t n, void *ctx) {
    (void)p; (void)size; (void)n; (void)ctx;
    return 0;
}

void hearth_ws_close(uint64_t id) {
    Socket *s = (Socket *)(uintptr_t)id;
    if (!s) return;
    if (s->open && !s->closing && !(s->data && s->attempted)) {
        size_t sent;
        curl_ws_send(s->easy, "", 0, &sent, 0, CURLWS_CLOSE);
    }
    if (s->attached) curl_multi_remove_handle(s->multi, s->easy);
    if (s->easy) curl_easy_cleanup(s->easy);
    if (s->multi) curl_multi_cleanup(s->multi);
    free(s->data);
    free(s);
}

uint64_t hearth_ws_start(const char *url, size_t n, uint64_t timeout) {
    if (n > 8192 || !endpoint(url, n)) return BAD_URL;
    if (pthread_once(&once, initialize) || !supported) return UNSUPPORTED;
    char address[8193];
    memcpy(address, url, n);
    address[n] = 0;
    CURLU *parsed = curl_url();
    if (!parsed) return FAILED;
    CURLUcode error = curl_url_set(parsed, CURLUPART_URL, address, CURLU_DISALLOW_USER);
    curl_url_cleanup(parsed);
    if (error) return BAD_URL;

    Socket *s = calloc(1, sizeof(*s));
    if (!s) return FAILED;
    uint64_t id = (uintptr_t)s;
    s->multi = curl_multi_init();
    s->easy = curl_easy_init();
    if (!s->multi || !s->easy) goto fail;
#define SET(option, value) if (curl_easy_setopt(s->easy, CURLOPT_##option, value) != CURLE_OK) goto fail
    SET(URL, address);
    SET(PROTOCOLS_STR, "ws");
    SET(DISALLOW_USERNAME_IN_URL, 1L);
    SET(FOLLOWLOCATION, 0L);
    SET(PROXY, "");
    SET(HTTPAUTH, (long)CURLAUTH_NONE);
    SET(NOSIGNAL, 1L);
    SET(TIMEOUT_MS, (long)timeout);
    SET(CONNECT_ONLY, 2L);
    SET(PREREQFUNCTION, submit);
    SET(PREREQDATA, s);
    SET(WRITEFUNCTION, reject_body);
#undef SET
    if (curl_multi_add_handle(s->multi, s->easy) != CURLM_OK) goto fail;
    s->attached = 1;
    return id;
fail:
    hearth_ws_close(id);
    return FAILED;
}

static int connect_step(Socket *s, int wait) {
    int running, left;
    if (curl_multi_perform(s->multi, &running) != CURLM_OK) return IO;
    CURLMsg *msg = curl_multi_info_read(s->multi, &left);
    if (!msg) {
        if (!running) return IO;
        if (wait && curl_multi_poll(s->multi, NULL, 0, wait, NULL) != CURLM_OK) return IO;
        return IDLE;
    }
    if (msg->msg != CURLMSG_DONE) return IO;
    if (msg->data.result == CURLE_OPERATION_TIMEDOUT) return TIMEOUT;
    long status;
    if (msg->data.result != CURLE_OK ||
        curl_easy_getinfo(s->easy, CURLINFO_RESPONSE_CODE, &status) || status != 101 ||
        curl_easy_getinfo(s->easy, CURLINFO_ACTIVESOCKET, &s->fd) || s->fd == CURL_SOCKET_BAD)
        return IO;
    // CONNECT_ONLY requires the easy handle to stay attached after DONE.
    s->open = 1;
    return OPEN;
}

uint64_t hearth_ws_queue(uint64_t id, const unsigned char *text, size_t n) {
    Socket *s = (Socket *)(uintptr_t)id;
    if (!s || !s->open || s->data || s->closing) return 0;
    s->data = malloc(n ? n : 1);
    if (!s->data) return 0;
    if (n) memcpy(s->data, text, n);
    s->length = n;
    s->sent = s->attempted = 0;
    return 1;
}

static int pending(Socket *s, short events, int wait) {
    struct pollfd fd = { .fd = s->fd, .events = events };
    if (wait && poll(&fd, 1, wait) < 0) return IO;
    return IDLE;
}

static int write_step(Socket *s, int wait) {
    size_t n = 0, left = s->length - s->sent;
    s->attempted = 1;
    CURLcode rc = curl_ws_send(s->easy, s->data + s->sent, left, &n, 0, CURLWS_TEXT);
    if (n > left || (rc != CURLE_OK && rc != CURLE_AGAIN)) return IO;
    s->sent += n;
    if (rc == CURLE_AGAIN) return pending(s, POLLOUT, wait);
    if (s->sent < s->length) return n ? IDLE : IO;
    free(s->data);
    s->data = NULL;
    return SENT;
}

uint64_t hearth_ws_poll(uint64_t id, uint64_t wait, unsigned char *out, size_t cap,
                       uint64_t *info, size_t count) {
    Socket *s = (Socket *)(uintptr_t)id;
    if (!s || count != 2) return IO;
    if (!s->open) return connect_step(s, wait);
    if (s->data) return write_step(s, wait);
    const struct curl_ws_frame *frame = NULL;
    size_t n = 0;
    CURLcode rc = curl_ws_recv(s->easy, out, cap, &n, &frame);
    if (rc == CURLE_AGAIN) return pending(s, POLLIN, wait);
    if (rc != CURLE_OK) return IO;
    if (!frame || n > cap || frame->bytesleft < 0 || frame->offset < 0) return INVALID;
    info[0] = n;
    int flags = frame->flags;
    if (flags & CURLWS_BINARY) return BINARY;
    if (flags & (CURLWS_CLOSE | CURLWS_PING | CURLWS_PONG)) {
        if ((flags & CURLWS_CONT) || frame->offset > 125 || n > 125 - frame->offset ||
            frame->bytesleft > 125 - frame->offset - n) return INVALID;
        // curl auto-replies to PING. Neither control kind ends a text message.
        if (!(flags & CURLWS_CLOSE)) return IDLE;
        if ((size_t)frame->offset != s->close_used) return INVALID;
        memcpy(s->close_payload + s->close_used, out, n);
        s->close_used += n;
        if (frame->bytesleft) return IDLE;
        if (s->close_used > cap) return INVALID;
        memcpy(out, s->close_payload, s->close_used);
        info[0] = s->close_used;
        return CLOSED;
    }
    if (!(flags & CURLWS_TEXT)) return INVALID;
    info[1] = frame->bytesleft;
    return frame->bytesleft || (flags & CURLWS_CONT) ? PART : TEXT;
}

void hearth_ws_reply_close(uint64_t id) {
    Socket *s = (Socket *)(uintptr_t)id;
    size_t sent;
    s->closing = 1;
    curl_ws_send(s->easy, s->close_payload, s->close_used, &sent, 0, CURLWS_CLOSE);
}
