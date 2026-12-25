#include <curl/curl.h>
#include <limits.h>
#include <pthread.h>
#include <stdint.h>
#include <stdlib.h>
#include <string.h>
#include <strings.h>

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
    int attached, overflow, result, post, submitted;
    uint64_t body_status, final_status;
    unsigned char *upload, *body;
    size_t sent, length, used, limit;
    unsigned char retry[256];
    size_t retry_len;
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
// A reused socket can close without a reply. Reject libcurl's transparent
// retry before it sends a second quota-bearing GET.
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

static size_t header(char *p, size_t size, size_t n, void *ctx) {
    Request *r = ctx;
    if (size != 1) return 0;
    // libcurl exposes the status line even if the rest of the headers never arrive.
    if (r->body_status && ((n == 2 && !memcmp(p, "\r\n", 2)) || (n == 1 && p[0] == '\n'))) {
        long code = 0;
        if (curl_easy_getinfo(r->easy, CURLINFO_RESPONSE_CODE, &code) == CURLE_OK && code >= 200) {
            r->final_status = (uint64_t)code;
            if (r->final_status != r->body_status) return 0; // Deliberate short write.
        }
    }
    if (n >= 5 && !memcmp(p, "HTTP/", 5)) r->retry_len = 0;
    if (!r->retry_len && n >= 12 && !strncasecmp(p, "Retry-After:", 12)) {
        size_t i = 12, end = n;
        while (i < end && (p[i] == ' ' || p[i] == '\t')) ++i;
        while (end > i && p[end-1] && strchr(" \r\n\t", p[end-1])) --end;
        if (end - i <= sizeof r->retry) {
            r->retry_len = end - i;
            memcpy(r->retry, p + i, r->retry_len);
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

enum { GET, POST, POST_NO_AUTH };

uint64_t hearth_https_start(uint64_t id, uint64_t method, const char *url, size_t u,
                            const char *token, size_t t, const unsigned char *data,
                            size_t length, uint64_t limit, uint64_t timeout, uint64_t body_status) {
    if (method > POST_NO_AUTH) return 0;
    int post = method != GET;
    if (method == POST_NO_AUTH) {
        if (t) return 0;
    } else if (!t || t > 4096 || memchr(token, 0, t) || memchr(token, '\r', t) ||
               memchr(token, '\n', t)) return 0;
    if (u <= 8 || u > 8192 || memcmp(url, "https://", 8) || memchr(url, 0, u) ||
        length > 16777216 || (!post && length) ||
        limit > 16777216 || !timeout || timeout > INT_MAX) return 0;
    if (pthread_once(&once, initialize) || !ready) return 0;

    Request *r = (Request *)(uintptr_t)id;
    if (r) {
        if (post || r->post || r->result != 1) return 0;
        clear_request(r);
    } else {
        r = calloc(1, sizeof *r);
        if (!r) return 0;
        r->multi = curl_multi_init();
        if (!r->multi) { free(r); return 0; }
    }
    r->post = !!post;
    r->easy = curl_easy_init();
    r->limit = limit;
    r->body = malloc(limit + 1);
    if (!r->easy || !r->body) goto fail;

    char endpoint[8193];
    memcpy(endpoint, url, u);
    endpoint[u] = 0;
    if (method != POST_NO_AUTH) {
        char auth[sizeof "Authorization: Bearer " + 4096] = "Authorization: Bearer ";
        memcpy(auth + strlen(auth), token, t);
        if (!append(r, auth)) goto fail;
    }
    if (!append(r, "Accept: application/json")) goto fail;
    SET(URL, endpoint);
    SET(DISALLOW_USERNAME_IN_URL, 1L);
#if LIBCURL_VERSION_NUM >= 0x075500
    SET(PROTOCOLS_STR, "https");
#else
    SET(PROTOCOLS, (long)CURLPROTO_HTTPS);
#endif
    SET(FOLLOWLOCATION, 0L);
#if LIBCURL_VERSION_NUM >= 0x075000
    if (!post) {
        SET(PREREQFUNCTION, submit_once);
        SET(PREREQDATA, r);
    } else
#endif
    {
        SET(FRESH_CONNECT, 1L);
        SET(FORBID_REUSE, 1L);
    }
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
        if (!append(r, "Content-Type: application/json") || !append(r, "Expect:")) goto fail;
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
        int running, queued;
        CURLMcode rc = curl_multi_perform(r->multi, &running);
        if (rc == CURLM_OK && running) {
            if (!max_wait_ms) return 0;
            int wait = max_wait_ms > INT_MAX ? INT_MAX : (int)max_wait_ms;
            // Return control to the owner before advancing a ready transfer.
            if (curl_multi_poll(r->multi, NULL, 0, wait, NULL) == CURLM_OK) return 0;
            r->result = 2;
            return r->result;
        }
        CURLMsg *msg = curl_multi_info_read(r->multi, &queued);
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
    size_t n = retry ? r->retry_len : r->used;
    if (n && cap >= n) memcpy(out, retry ? r->retry : r->body, n);
    return n;
}
