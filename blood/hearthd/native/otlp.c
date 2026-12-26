#include <curl/curl.h>
#include <pthread.h>
#include <stdint.h>
#include <stdlib.h>
#include <string.h>

enum {
    MAX_ENDPOINT = 8192,
    MAX_BODY = 1048576,
    MAX_HEADERS = 32,
    MAX_HEADER_NAME = 128,
    MAX_HEADER_VALUE = 4096,
    MAX_HEADER_BYTES = 16384,
    MAX_RESPONSE = 65536,
    MAX_TIMEOUT_MS = 1000,
};

struct Header {
    const uint8_t *name;
    size_t name_len;
    const uint8_t *value;
    size_t value_len;
};

static uint8_t lower_ascii(uint8_t c) {
    return c >= 'A' && c <= 'Z' ? (uint8_t)(c + 32) : c;
}

static int prefix_ci(const uint8_t *text, size_t n, const char *prefix) {
    size_t len = strlen(prefix);
    if (n < len) return 0;
    for (size_t i = 0; i < len; ++i)
        if (lower_ascii(text[i]) != (uint8_t)prefix[i]) return 0;
    return 1;
}

static int name_eq(const uint8_t *name, size_t n, const char *lower) {
    size_t len = strlen(lower);
    if (n != len) return 0;
    for (size_t i = 0; i < len; ++i)
        if (lower_ascii(name[i]) != (uint8_t)lower[i]) return 0;
    return 1;
}

static int alnum(uint8_t c) {
    return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9');
}

static int valid_host(const uint8_t *host, size_t n) {
    if (!n || n > 253) return 0;
    size_t start = 0;
    for (size_t i = 0; i <= n; ++i) {
        if (i < n && host[i] != '.') continue;
        size_t len = i - start;
        if (!len || len > 63 || host[start] == '-' || host[i - 1] == '-') return 0;
        for (size_t j = start; j < i; ++j)
            if (!alnum(host[j]) && host[j] != '-') return 0;
        start = i + 1;
    }
    return 1;
}

static int valid_ipv6(const uint8_t *inner, size_t n) {
    if (!n || n > 64) return 0;
    int colon = 0;
    for (size_t i = 0; i < n; ++i) {
        uint8_t c = inner[i];
        if (c == ':') colon = 1;
        else if (!((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') ||
                   (c >= 'A' && c <= 'F') || c == '.')) return 0;
    }
    return colon;
}

static int valid_port(const uint8_t *port, size_t n) {
    if (!n || n > 5) return 0;
    unsigned value = 0;
    for (size_t i = 0; i < n; ++i) {
        if (port[i] < '0' || port[i] > '9') return 0;
        value = value * 10 + (unsigned)(port[i] - '0');
    }
    return value != 0 && value <= 65535;
}

static int valid_endpoint(const uint8_t *url, size_t n) {
    if (!url || !n || n > MAX_ENDPOINT) return 0;
    size_t start;
    if (prefix_ci(url, n, "https://")) start = 8;
    else if (prefix_ci(url, n, "http://")) start = 7;
    else return 0;
    for (size_t i = 0; i < n; ++i) {
        uint8_t c = url[i];
        if (c <= 32 || c == 127 || c == '#' || c == '\\') return 0;
    }
    size_t end = start;
    while (end < n && url[end] != '/' && url[end] != '?') {
        if (url[end] == '@') return 0;
        ++end;
    }
    if (end == start) return 0;
    const uint8_t *authority = url + start;
    size_t alen = end - start;
    if (authority[0] == '[') {
        size_t close = 0;
        while (close < alen && authority[close] != ']') ++close;
        if (close == alen || !valid_ipv6(authority + 1, close - 1)) return 0;
        if (close + 1 < alen) {
            if (authority[close + 1] != ':' ||
                !valid_port(authority + close + 2, alen - close - 2)) return 0;
        }
        return 1;
    }
    size_t colon = alen;
    for (size_t i = 0; i < alen; ++i) {
        if (authority[i] == '[' || authority[i] == ']') return 0;
        if (authority[i] == ':') {
            if (colon != alen) return 0;
            colon = i;
        }
    }
    if (!valid_host(authority, colon)) return 0;
    if (colon < alen && !valid_port(authority + colon + 1, alen - colon - 1)) return 0;
    return 1;
}

static int token(uint8_t c) {
    if (alnum(c)) return 1;
    static const char symbols[] = "!#$%&'*+-.^_`|~";
    return c && strchr(symbols, (int)c) != NULL;
}

static int valid_header_name(const uint8_t *name, size_t n) {
    if (!n || n > MAX_HEADER_NAME) return 0;
    for (size_t i = 0; i < n; ++i)
        if (!token(name[i])) return 0;
    return 1;
}

static int valid_header_value(const uint8_t *value, size_t n) {
    if (n > MAX_HEADER_VALUE) return 0;
    for (size_t i = 0; i < n; ++i)
        if (value[i] < 32 || value[i] > 126) return 0;
    return 1;
}

static int forbidden_header(const uint8_t *name, size_t n) {
    return name_eq(name, n, "host") || name_eq(name, n, "connection") ||
           name_eq(name, n, "keep-alive") || name_eq(name, n, "transfer-encoding") ||
           name_eq(name, n, "te") || name_eq(name, n, "trailer") ||
           name_eq(name, n, "upgrade") || name_eq(name, n, "expect") ||
           name_eq(name, n, "proxy-authorization") || name_eq(name, n, "proxy-connection") ||
           prefix_ci(name, n, "content-");
}

static int parse_headers(const uint8_t *headers, size_t n, struct Header *out, size_t *count) {
    if (!headers && n) return 0;
    if (n > MAX_HEADER_BYTES) return 0;
    size_t pos = 0, used = 0;
    int authorization = 0;
    while (pos < n) {
        const uint8_t *line = headers + pos;
        size_t line_len = 0;
        while (pos + line_len < n && line[pos + line_len] != '\n') ++line_len;
        if (pos + line_len == n) return 0;
        const uint8_t *colon = memchr(line, ':', line_len);
        if (!colon) return 0;
        size_t name_len = (size_t)(colon - line);
        size_t value_len = line_len - name_len - 1;
        const uint8_t *value = colon + 1;
        if (!valid_header_name(line, name_len) || !valid_header_value(value, value_len) ||
            forbidden_header(line, name_len)) return 0;
        if (name_eq(line, name_len, "authorization")) {
            if (authorization || !value_len) return 0;
            authorization = 1;
        }
        if (used >= MAX_HEADERS) return 0;
        out[used++] = (struct Header){
            .name = line, .name_len = name_len, .value = value, .value_len = value_len,
        };
        pos += line_len + 1;
    }
    *count = used;
    return 1;
}

static pthread_once_t once = PTHREAD_ONCE_INIT;
static int ready;

static void initialize(void) {
    if (curl_global_init(CURL_GLOBAL_DEFAULT) != CURLE_OK) return;
    const curl_version_info_data *version = curl_version_info(CURLVERSION_NOW);
    if (!version || !(version->features & CURL_VERSION_ASYNCHDNS)) return;
    ready = 1;
}

struct Post {
    const uint8_t *body;
    size_t length, sent, received;
    int submitted;
};

static size_t upload(char *p, size_t size, size_t n, void *ctx) {
    struct Post *post = ctx;
    if (size != 1) return CURL_READFUNC_ABORT;
    size_t left = post->length - post->sent;
    if (n > left) n = left;
    if (n) memcpy(p, post->body + post->sent, n);
    post->sent += n;
    return n;
}

static int refuse_seek(void *ctx, curl_off_t offset, int origin) {
    (void)ctx;
    (void)offset;
    (void)origin;
    return CURL_SEEKFUNC_FAIL;
}

#if LIBCURL_VERSION_NUM >= 0x075000
static int submit_once(void *ctx, char *remote, char *local, int port, int local_port) {
    (void)remote;
    (void)local;
    (void)port;
    (void)local_port;
    struct Post *post = ctx;
    if (post->submitted) return CURL_PREREQFUNC_ABORT;
    post->submitted = 1;
    return CURL_PREREQFUNC_OK;
}
#endif

static size_t receive(char *p, size_t size, size_t n, void *ctx) {
    (void)p;
    struct Post *post = ctx;
    if (size != 1) return 0;
    if (n > (size_t)MAX_RESPONSE - post->received) return 0;
    post->received += n;
    return n;
}

static int append(struct curl_slist **headers, const char *value) {
    struct curl_slist *next = curl_slist_append(*headers, value);
    if (!next) return 0;
    *headers = next;
    return 1;
}

int32_t hearth_otlp_post(const uint8_t *endpoint, size_t endpoint_len,
                         const uint8_t *headers, size_t headers_len,
                         const uint8_t *body, size_t body_len, uint64_t timeout_ms) {
    if (timeout_ms == 0 || timeout_ms > MAX_TIMEOUT_MS) return 0;
    if (body_len > MAX_BODY || (!body && body_len)) return 0;
    if (!valid_endpoint(endpoint, endpoint_len)) return 0;
    struct Header parsed[MAX_HEADERS];
    size_t count = 0;
    if (!parse_headers(headers, headers_len, parsed, &count)) return 0;
    if (pthread_once(&once, initialize) || !ready) return 0;

    int ok = 0;
    CURL *easy = NULL;
    struct curl_slist *list = NULL;
    char url[MAX_ENDPOINT + 1];
    memcpy(url, endpoint, endpoint_len);
    url[endpoint_len] = 0;

    easy = curl_easy_init();
    if (!easy) goto done;
    if (!append(&list, "Content-Type: application/json") || !append(&list, "Expect:")) goto done;
    for (size_t i = 0; i < count; ++i) {
        char line[MAX_HEADER_NAME + MAX_HEADER_VALUE + 3];
        size_t at = 0;
        memcpy(line + at, parsed[i].name, parsed[i].name_len);
        at += parsed[i].name_len;
        line[at++] = ':';
        line[at++] = ' ';
        memcpy(line + at, parsed[i].value, parsed[i].value_len);
        at += parsed[i].value_len;
        line[at] = 0;
        if (!append(&list, line)) goto done;
    }

    struct Post post = { .body = body, .length = body_len };
#define SET(option, value) do { if (curl_easy_setopt(easy, CURLOPT_##option, value) != CURLE_OK) goto done; } while (0)
    SET(URL, url);
    SET(POST, 1L);
    SET(POSTFIELDSIZE_LARGE, (curl_off_t)body_len);
    SET(READFUNCTION, upload);
    SET(READDATA, &post);
    SET(SEEKFUNCTION, refuse_seek);
    SET(WRITEFUNCTION, receive);
    SET(WRITEDATA, &post);
    SET(HTTPHEADER, list);
    SET(NOSIGNAL, 1L);
    SET(FRESH_CONNECT, 1L);
    SET(FORBID_REUSE, 1L);
    SET(FOLLOWLOCATION, 0L);
    SET(MAXREDIRS, 0L);
    SET(HTTP_VERSION, (long)CURL_HTTP_VERSION_1_1);
    SET(PROXY, "");
    SET(NETRC, (long)CURL_NETRC_IGNORED);
    SET(HTTPAUTH, (long)CURLAUTH_NONE);
#if LIBCURL_VERSION_NUM >= 0x075500
    SET(PROTOCOLS_STR, "http,https");
#else
    SET(PROTOCOLS, (long)(CURLPROTO_HTTP | CURLPROTO_HTTPS));
#endif
    SET(SSL_VERIFYPEER, 1L);
    SET(SSL_VERIFYHOST, 2L);
    SET(SSLVERSION, (long)CURL_SSLVERSION_TLSv1_2);
    SET(DISALLOW_USERNAME_IN_URL, 1L);
    SET(CONNECTTIMEOUT_MS, (long)timeout_ms);
    SET(TIMEOUT_MS, (long)timeout_ms);
#if LIBCURL_VERSION_NUM >= 0x075000
    SET(PREREQFUNCTION, submit_once);
    SET(PREREQDATA, &post);
#endif
    const char *ca = getenv("SSL_CERT_FILE");
    if (ca && *ca) SET(CAINFO, ca);
#undef SET

    CURLcode result = curl_easy_perform(easy);
    long status = 0;
    if (result == CURLE_OK &&
        curl_easy_getinfo(easy, CURLINFO_RESPONSE_CODE, &status) == CURLE_OK &&
        status == 200) ok = 1;
done:
    if (easy) curl_easy_cleanup(easy);
    curl_slist_free_all(list);
    return ok;
}
