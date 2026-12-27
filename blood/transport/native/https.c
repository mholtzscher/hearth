#include <curl/curl.h>
#include <limits.h>
#include <time.h>

#include <pthread.h>
#include <stdint.h>
#include <stdlib.h>
#include <string.h>
#include <strings.h>

static uint64_t now_ns(void) {
    struct timespec t;
    if (clock_gettime(CLOCK_MONOTONIC, &t)) return UINT64_MAX;
    return (uint64_t)t.tv_sec * 1000000000 + t.tv_nsec;
}

static pthread_once_t once = PTHREAD_ONCE_INIT;
static int ready;

static void initialize(void) {
    if (curl_global_init(CURL_GLOBAL_DEFAULT) == CURLE_OK)
        ready = !!(curl_version_info(CURLVERSION_NOW)->features & CURL_VERSION_ASYNCHDNS);
}

typedef struct {
    CURLM *multi;
    CURL *easy;
    struct curl_slist *headers;
    int attached, overflow, result, reusable, submitted;
    uint64_t body_status, final_status;
    unsigned char *upload, *body;
    size_t sent, length, used, limit;
    int forecast, august, token_seen, token_complete;
    unsigned char access[8192];
    size_t access_len;
    unsigned char remaining[32], reset[32];
    size_t remaining_len, reset_len;
    unsigned char retry[256];
    size_t retry_len, delivered, retry_ms_len;
    unsigned char retry_ms[256];
    enum { HINT_NONE, HINT_OPEN, HINT_TRUE, HINT_FALSE } hint;
    uint64_t deadline;
} Request;

static void clear_request(Request *r) {
    if (r->attached) curl_multi_remove_handle(r->multi, r->easy);
    if (r->easy) curl_easy_cleanup(r->easy);
    curl_slist_free_all(r->headers);
    free(r->upload);
    free(r->body);
    *r = (Request){ .multi = r->multi };
}

void hearth_https_close(uint64_t id) {
    Request *r = (Request *)(uintptr_t)id;
    if (!r) return;
    clear_request(r);
    curl_multi_cleanup(r->multi);
    free(r);
}

// libcurl supplies size == 1. The upload cursor only advances.
static size_t send_bytes(char *p, size_t size, size_t n, void *ctx) {
    Request *r = ctx;
    if (size != 1) return CURL_READFUNC_ABORT;
    if (n > r->length - r->sent) n = r->length - r->sent;
    if (n) memcpy(p, r->upload + r->sent, n);
    r->sent += n;
    return n;
}

static int refuse_seek(void *ctx, curl_off_t offset, int origin) {
    (void)ctx; (void)offset; (void)origin;
    return CURL_SEEKFUNC_FAIL;
}

#if LIBCURL_VERSION_NUM >= 0x075000
// Reject transparent retries before a second submission.
static int submit_once(void *ctx, char *remote, char *local, int port, int local_port) {
    (void)remote; (void)local; (void)port; (void)local_port;
    Request *r = ctx;
    if (r->submitted) return CURL_PREREQFUNC_ABORT;
    r->submitted = 1;
    return CURL_PREREQFUNC_OK;
}
#endif

static size_t receive(char *p, size_t size, size_t n, void *ctx) {
    Request *r = ctx;
    if (size != 1) return 0;
    size_t count = r->limit - r->used;
    if (count > n) count = n;
    if (count) memcpy(r->body + r->used, p, count);
    r->used += count;
    if (count < n) r->overflow = 1;
    return count;
}

static size_t forecast_value(const char *p, size_t n, unsigned char *out, size_t cap, int numeric) {
    while (n && (*p == ' ' || *p == '\t')) { ++p; --n; }
    if (n && p[n-1] == '\n') --n;
    if (n && p[n-1] == '\r') --n;
    while (n && (p[n-1] == ' ' || p[n-1] == '\t')) --n;
    if (n > cap) return 0;
    for (size_t i = 0; i < n; ++i) {
        if (p[i] < 32 || (unsigned char)p[i] > 126) return 0;
        if (numeric && (p[i] < '0' || p[i] > '9')) return 0;
    }
    memcpy(out, p, n);
    return n;
}

static size_t header(char *p, size_t size, size_t n, void *ctx) {
    Request *r = ctx;
    if (size != 1) return 0;
    if (r->august && !r->token_complete) {
        static const char name[] = "X-August-Access-Token:";
        size_t prefix = sizeof name - 1;
        if (n >= 5 && !memcmp(p, "HTTP/", 5)) {
            r->token_seen = 0;
            r->access_len = 0;
        } else if (n && (p[0] == '\r' || p[0] == '\n')) {
            long status = 0;
            if (curl_easy_getinfo(r->easy, CURLINFO_RESPONSE_CODE, &status) == CURLE_OK)
                r->token_complete = status >= 200;
        } else if (!r->token_seen && n >= prefix && !strncasecmp(p, name, prefix)) {
            r->token_seen = 1;
            r->access_len = forecast_value(p + prefix, n - prefix, r->access, sizeof r->access, 0);
        }
    }
    // Only model streams have a deadline. Close the first-value window
    // even on malformed values or an empty header block (ignore trailers).
    if (r->deadline) {
        if (n >= 5 && !memcmp(p, "HTTP/", 5)) {
            r->hint = HINT_OPEN;
        } else if (r->hint == HINT_OPEN && n && (p[0] == '\r' || p[0] == '\n')) {
            r->hint = HINT_NONE;
        } else if (r->hint == HINT_OPEN && n >= 15 && !strncasecmp(p, "x-should-retry:", 15)) {
            size_t i = 15, end = n;
            if (end > i && p[end-1] == '\n') --end;
            if (end > i && p[end-1] == '\r') --end;
            while (i < end && (p[i] == ' ' || p[i] == '\t')) ++i;
            while (end > i && (p[end-1] == ' ' || p[end-1] == '\t')) --end;
            r->hint = HINT_NONE;
            if (end - i == 4 && !memcmp(p + i, "true", 4)) r->hint = HINT_TRUE;
            if (end - i == 5 && !memcmp(p + i, "false", 5)) r->hint = HINT_FALSE;
        }
    }
    // libcurl exposes the status line even if the rest of the headers never arrive.
    if (r->body_status && ((n == 2 && !memcmp(p, "\r\n", 2)) || (n == 1 && p[0] == '\n'))) {
        long code = 0;
        if (curl_easy_getinfo(r->easy, CURLINFO_RESPONSE_CODE, &code) == CURLE_OK && code >= 200) {
            r->final_status = (uint64_t)code;
            if (r->final_status != r->body_status) return 0; // Deliberate short write.
        }
    }
    if (n >= 5 && !memcmp(p, "HTTP/", 5)) {
        r->retry_len = r->retry_ms_len = r->remaining_len = r->reset_len = 0;
    }
    if (r->forecast) {
        if (!r->retry_len && n >= 12 && !strncasecmp(p, "Retry-After:", 12))
            r->retry_len = forecast_value(p + 12, n - 12, r->retry, sizeof r->retry, 0);
        if (!r->remaining_len && n >= 20 && !strncasecmp(p, "Ratelimit-Remaining:", 20))
            r->remaining_len = forecast_value(p + 20, n - 20, r->remaining, sizeof r->remaining, 1);
        if (!r->reset_len && n >= 16 && !strncasecmp(p, "Ratelimit-Reset:", 16))
            r->reset_len = forecast_value(p + 16, n - 16, r->reset, sizeof r->reset, 1);
        return n;
    }
    int ms = r->deadline && n >= 15 && !strncasecmp(p, "Retry-After-Ms:", 15);
    if (ms ? !r->retry_ms_len : (!r->retry_len && n >= 12 && !strncasecmp(p, "Retry-After:", 12))) {
        size_t i = ms ? 15 : 12, end = n;
        while (i < end && (p[i] == ' ' || p[i] == '\t')) ++i;
        while (end > i && p[end-1] && strchr(" \r\n\t", p[end-1])) --end;
        if (end - i <= sizeof r->retry) {
            if (ms) r->retry_ms_len = end - i;
            else r->retry_len = end - i;
            memcpy(ms ? r->retry_ms : r->retry, p + i, end - i);
        }
    }
    return n;
}

static int append(Request *r, const char *value) {
    struct curl_slist *list = curl_slist_append(r->headers, value);
    if (!list) return 0;
    r->headers = list;
    return 1;
}

#define SET(opt, value) do { if (curl_easy_setopt(r->easy, CURLOPT_##opt, value) != CURLE_OK) goto fail; } while (0)

enum { GET, POST, POST_NO_AUTH, MODEL, ARTWORK, FORECAST, MUSIC, VESYNC, AUGUST_POST, AUGUST_GET, PUBNUB };
#include "provider_headers.h"

static uint64_t start_request(uint64_t id, uint64_t method, const char *url, size_t u,
                            const char *token, size_t t, const unsigned char *data,
                            size_t length, uint64_t limit, uint64_t timeout, uint64_t body_status,
                            uint64_t stream, const char *session, size_t s, const ProviderHeaders *fields) {
    uint64_t started = stream ? now_ns() : 0;
    if (stream && (started == UINT64_MAX || method != MODEL || stream > 3)) return 0;
    if (stream >= 2) {
        if (!s || s > 4096) return 0;
        for (size_t i = 0; i < s; i++)
            if ((unsigned char)session[i] < 32 || session[i] == 127) return 0;
    } else if (s) return 0;
    if (method > PUBNUB || (method > FORECAST) != (fields != NULL)) return 0;
    int post = method == POST || method == POST_NO_AUTH || method == MODEL ||
               method == MUSIC || method == VESYNC || method == AUGUST_POST;
    int authenticated = method == GET || method == POST || method == MODEL || method == MUSIC;
    if (method == FORECAST) {
        static const char prefix[] = "https://api.pirateweather.net/forecast/KeyInHeader/";
        if (u < sizeof prefix || memcmp(url, prefix, sizeof prefix - 1) ||
            !t || t > 4096 || limit > 1048576) return 0;
        for (size_t i = 0; i < t; ++i)
            if ((unsigned char)token[i] < 33 || (unsigned char)token[i] > 126) return 0;
    } else if (!authenticated) {
        if (t) return 0;
    } else if (!t || t > 4096 || memchr(token, 0, t) || memchr(token, '\r', t) ||
               memchr(token, '\n', t)) return 0;
    int http = (method == MODEL || method == MUSIC || method == ARTWORK) && u > 7 && !memcmp(url, "http://", 7);
    if ((!http && (u <= 8 || memcmp(url, "https://", 8))) || u > 8192 || memchr(url, 0, u) ||
        length > 16777216 || (!post && length) ||
        limit > 16777216 || !timeout || timeout > INT_MAX) return 0;
    if (pthread_once(&once, initialize) || !ready) return 0;

    Request *r = (Request *)(uintptr_t)id;
    if (r) {
        if (method != GET || !r->reusable || r->result != 1) return 0;
        clear_request(r);
    } else {
        r = calloc(1, sizeof *r);
        if (!r) return 0;
        r->multi = curl_multi_init();
        if (!r->multi) { free(r); return 0; }
    }
    r->reusable = method == GET;
    r->easy = curl_easy_init();
    r->limit = limit;
    r->body = malloc(limit + 1);
    if (!r->easy || !r->body) goto fail;

    char endpoint[8193];
    memcpy(endpoint, url, u);
    endpoint[u] = 0;
    const char *authority = endpoint + (http ? 7 : 8);
    size_t host_len = strcspn(authority, "/?#");
    if (!host_len || memchr(authority, '@', host_len)) goto fail;
    if (method == FORECAST) {
        r->forecast = 1;
        r->body_status = body_status;
        char key[sizeof "Apikey: " + 4096] = "Apikey: ";
        memcpy(key + strlen(key), token, t);
        if (!append(r, key)) goto fail;
    } else if (authenticated) {
        char auth[sizeof "Authorization: Bearer " + 4096] = "Authorization: Bearer ";
        memcpy(auth + strlen(auth), token, t);
        if (!append(r, auth)) goto fail;
    }
    if (method == MUSIC) SET(NOPROXY, "127.0.0.1,localhost,::1");
    if (fields && !provider_headers(r, method, fields)) goto fail;
    if (stream) {
        r->deadline = started + timeout * 1000000;
        if (!append(r, "Accept: text/event-stream")) goto fail;
        SET(NOPROXY, "127.0.0.1,localhost,::1");
        if (stream >= 2) {
            char line[sizeof "X-Opencode-Session: " + 4096];
            const char *prefix = stream == 2 ? "X-Opencode-Session: " : "X-Session-Affinity: ";
            size_t len = strlen(prefix);
            memcpy(line, prefix, len);
            memcpy(line + len, session, s);
            line[len + s] = 0;
            if (!append(r, line) || !append(r, "User-Agent: hearth/1.0")) goto fail;
        }
    } else if (!append(r, method == ARTWORK ? "Accept: image/jpeg, image/png, image/webp" : "Accept: application/json")) goto fail;
    SET(URL, endpoint);
    SET(DISALLOW_USERNAME_IN_URL, 1L);
#if LIBCURL_VERSION_NUM >= 0x075500
    SET(PROTOCOLS_STR, http ? "http" : "https");
#else
    SET(PROTOCOLS, (long)(http ? CURLPROTO_HTTP : CURLPROTO_HTTPS));
#endif
    SET(FOLLOWLOCATION, 0L);
#if LIBCURL_VERSION_NUM >= 0x075000
    SET(PREREQFUNCTION, submit_once);
    SET(PREREQDATA, r);
#endif
    SET(FRESH_CONNECT, 1L);
    SET(FORBID_REUSE, 1L);
    SET(HTTP_VERSION, (long)CURL_HTTP_VERSION_1_1);
    SET(SSLVERSION, (long)CURL_SSLVERSION_TLSv1_2);
    SET(SSL_VERIFYPEER, 1L);
    SET(SSL_VERIFYHOST, 2L);
    const char *ca = getenv("SSL_CERT_FILE");
    if (ca && *ca) SET(CAINFO, ca);
    SET(NOSIGNAL, 1L);
    SET(TIMEOUT_MS, (long)timeout);
    SET(SUPPRESS_CONNECT_HEADERS, 1L);
    SET(HEADERFUNCTION, header);
    SET(HEADERDATA, r);
    SET(WRITEFUNCTION, receive);
    SET(WRITEDATA, r);
    if (post) {
        r->body_status = body_status;
        if ((!fields && !append(r, "Content-Type: application/json")) || !append(r, "Expect:")) goto fail;
        r->length = length;
        if (length) {
            r->upload = malloc(length);
            if (!r->upload) goto fail;
            memcpy(r->upload, data, length);
        }
        SET(POST, 1L);
        SET(POSTFIELDSIZE, (long)length);
        SET(READFUNCTION, send_bytes);
        SET(READDATA, r);
        SET(SEEKFUNCTION, refuse_seek);
    }
    SET(HTTPHEADER, r->headers);
    if (curl_multi_add_handle(r->multi, r->easy) != CURLM_OK) goto fail;
    r->attached = 1;
    return (uintptr_t)r;
fail:
    if (id) clear_request(r);
    else hearth_https_close((uintptr_t)r);
    return 0;
}

uint64_t hearth_https_poll(uint64_t id, uint64_t max_wait_ms) {
    Request *r = (Request *)(uintptr_t)id;
    if (!r || !r->attached) return 2;
    if (!r->result) {
        if (r->deadline && now_ns() >= r->deadline) return r->result = 4;
        int running, queued;
        CURLMcode rc = curl_multi_perform(r->multi, &running);
        if (r->deadline && now_ns() >= r->deadline) return r->result = 4;
        if (rc == CURLM_OK && running) {
            if (!max_wait_ms) return 0;
            int wait = max_wait_ms > INT_MAX ? INT_MAX : (int)max_wait_ms;
            // Return control to the owner before advancing a ready transfer.
            if (curl_multi_poll(r->multi, NULL, 0, wait, NULL) == CURLM_OK) return 0;
            r->result = 2;
            return r->result;
        }
        CURLMsg *msg = curl_multi_info_read(r->multi, &queued);
        if (rc == CURLM_OK && msg && msg->msg == CURLMSG_DONE && msg->data.result == CURLE_OPERATION_TIMEDOUT) {
            r->result = 4;
            return r->result;
        }
        if (r->body_status && !r->final_status) {
            r->result = 2;
            return r->result;
        }
        int headers_only = r->final_status != r->body_status;
        int failed = rc != CURLM_OK || !msg || msg->msg != CURLMSG_DONE ||
                     (msg->data.result != CURLE_OK &&
                      !(headers_only && msg->data.result == CURLE_WRITE_ERROR));
        r->result = r->overflow ? 3 : failed ? 2 : 1;
    }
    return r->result;
}

uint64_t hearth_https_status(uint64_t id) {
    Request *r = (Request *)(uintptr_t)id;
    if (!r || !r->easy) return 0;
    if (r->body_status) return r->final_status;
    long code = 0;
    curl_easy_getinfo(r->easy, CURLINFO_RESPONSE_CODE, &code);
    return code > 0 ? (uint64_t)code : 0;
}

uint64_t hearth_https_bytes(uint64_t id, uint64_t retry, unsigned char *out, size_t cap) {
    Request *r = (Request *)(uintptr_t)id;
    if (!r) return 0;
    if (retry == 7) {
        if (!r->token_complete) return 0;
        if (r->access_len && cap >= r->access_len) memcpy(out, r->access, r->access_len);
        return r->access_len;
    }
    if (retry == 6) {
        if (r->hint != HINT_TRUE && r->hint != HINT_FALSE) return 0;
        if (cap) out[0] = r->hint == HINT_TRUE;
        return 1;
    }
    if (retry == 2) {
        size_t unread = r->used - r->delivered;
        if (unread && cap >= unread) {
            memcpy(out, r->body + r->delivered, unread);
            r->delivered = r->used;
        }
        return unread;
    }
    if (retry == 4 || retry == 5) {
        size_t n = retry == 4 ? r->remaining_len : r->reset_len;
        if (n && cap >= n) memcpy(out, retry == 4 ? r->remaining : r->reset, n);
        return n;
    }
    if (retry == 3) {
        if (cap >= r->retry_ms_len && r->retry_ms_len) memcpy(out, r->retry_ms, r->retry_ms_len);
        return r->retry_ms_len;
    }
    size_t n = retry ? r->retry_len : r->used;
    if (n && cap >= n) memcpy(out, retry ? r->retry : r->body, n);
    return n;
}

uint64_t hearth_https_start(uint64_t id, uint64_t method, const char *url, size_t u,
                            const char *token, size_t t, const unsigned char *data,
                            size_t length, uint64_t limit, uint64_t timeout, uint64_t body_status,
                            uint64_t stream, const char *session, size_t s) {
    return start_request(id, method, url, u, token, t, data, length, limit, timeout, body_status,
                         stream, session, s, NULL);
}

uint64_t hearth_https_provider(uint64_t method, const char *url, size_t u,
    const unsigned char *data, size_t length, uint64_t limit, uint64_t timeout, uint64_t status,
    const char *token, size_t t, const char *agent, size_t a, const char *key, size_t k,
    const char *brand, size_t b, const char *country, size_t c, const char *version, size_t v) {
    ProviderHeaders fields = {{agent,a}, {key,k}, {brand,b}, {country,c}, {version,v}, {token,t}};
    return start_request(0, method, url, u, method == MUSIC ? token : NULL, method == MUSIC ? t : 0,
                         data, length, limit, timeout, status, 0, NULL, 0, &fields);
}
