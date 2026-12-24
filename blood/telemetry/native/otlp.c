// One process-lifetime worker. No Blood references survive an FFI call.
// Only the worker touches curl handles. Never hold the queue lock across I/O.
#define _DARWIN_C_SOURCE
#define _POSIX_C_SOURCE 200809L
#include <curl/curl.h>
#include <pthread.h>
#include <stdint.h>
#include <stdio.h>
#include <string.h>
#include <time.h>
#include <unistd.h>

enum { CAPACITY = 64, LIMIT = 32768, METRIC = 2 };
typedef struct {
    char url[4096], headers[16384];
    long timeout;
} Route;
typedef struct {
    unsigned signal;
    char body[LIMIT];
} Request;

static Route routes[3];
static Request queue[CAPACITY];
static pthread_mutex_t lock = PTHREAD_MUTEX_INITIALIZER;
static pthread_cond_t changed = PTHREAD_COND_INITIALIZER;
static size_t head, count;
static uint64_t dropped, interval_ms, warning_mode;
static int started, stopping, done;
static char app[129], prefix[LIMIT], suffix[256];

static int copy(char *out, size_t cap, const char *in, size_t len) {
    if (len >= cap || (len && memchr(in, 0, len))) return 0;
    if (len) memcpy(out, in, len);
    out[len] = 0;
    return 1;
}

uint64_t hearth_otlp_route(uint64_t index, const char *url, size_t n,
                           const char *headers, size_t m, uint64_t timeout) {
    if (index > METRIC || timeout < 1 || timeout > 5000) return 0;
    Route r = {.timeout = (long)timeout};
    if (!copy(r.url, sizeof r.url, url, n) ||
        !copy(r.headers, sizeof r.headers, headers, m)) return 0;
    pthread_mutex_lock(&lock);
    int ok = !started;
    if (ok) routes[index] = r;
    pthread_mutex_unlock(&lock);
    return ok;
}

void hearth_otlp_send(uint64_t index, const char *body, size_t len) {
    pthread_mutex_lock(&lock);
    if (started && !stopping && index < METRIC && routes[index].url[0]) {
        Request *slot = &queue[(head + count) % CAPACITY];
        if (count == CAPACITY || !copy(slot->body, LIMIT, body, len)) {
            dropped++;
        } else {
            slot->signal = (unsigned)index;
            count++;
        }
        pthread_cond_signal(&changed);
    }
    pthread_mutex_unlock(&lock);
}

static uint64_t nanos(clockid_t clock) {
    struct timespec t;
    clock_gettime(clock, &t);
    return (uint64_t)t.tv_sec * 1000000000 + t.tv_nsec;
}

static uint64_t millis(void) { return nanos(CLOCK_MONOTONIC) / 1000000; }

static void wait_ms(uint64_t delay) {
#ifdef __APPLE__
    struct timespec t = {delay / 1000, (delay % 1000) * 1000000};
    pthread_cond_timedwait_relative_np(&changed, &lock, &t);
#else
    uint64_t deadline = nanos(CLOCK_REALTIME) + delay * 1000000;
    struct timespec t = {deadline / 1000000000, deadline % 1000000000};
    pthread_cond_timedwait(&changed, &lock, &t);
#endif
}

static size_t discard(char *data, size_t size, size_t n, void *ctx) {
    (void)data;
    (void)ctx;
    return size * n;
}

static int post(CURL *curl, const Request *req) {
    if (!curl) return 0;
    const Route *r = &routes[req->signal];
    char fields[sizeof r->headers];
    strcpy(fields, r->headers);
    struct curl_slist *list = curl_slist_append(NULL, "Content-Type: application/json");
    if (!list) return 0;
    int ok = 0;
    char *state;
    for (char *h = strtok_r(fields, "\n", &state); h; h = strtok_r(NULL, "\n", &state)) {
        struct curl_slist *next = curl_slist_append(list, h);
        if (!next) goto cleanup;
        list = next;
    }
    long status = 0;
    if (curl_easy_setopt(curl, CURLOPT_URL, r->url) ||
        curl_easy_setopt(curl, CURLOPT_HTTPHEADER, list) ||
        curl_easy_setopt(curl, CURLOPT_POSTFIELDS, req->body) ||
        curl_easy_setopt(curl, CURLOPT_WRITEFUNCTION, discard) ||
        curl_easy_setopt(curl, CURLOPT_NOSIGNAL, 1L) ||
        curl_easy_setopt(curl, CURLOPT_TIMEOUT_MS, r->timeout)) goto cleanup;
    ok = curl_easy_perform(curl) == CURLE_OK &&
         curl_easy_getinfo(curl, CURLINFO_RESPONSE_CODE, &status) == CURLE_OK &&
         status >= 200 && status < 300;
cleanup:
    curl_easy_reset(curl);
    curl_slist_free_all(list);
    return ok;
}

// The Blood template places a newline at each numeric sample. JSON-encoded
// resource values cannot introduce a literal newline.
uint64_t hearth_otlp_samples(char *out, size_t cap, const char *tail, size_t len,
                             uint64_t started_ns, uint64_t now_ns,
                             uint64_t elapsed_ms, uint64_t total) {
    if (!len || len >= sizeof suffix) return 0;
    const char *split = memchr(tail, '\n', len);
    if (!split) return 0;
    int middle = (int)(split - tail);
    int n = snprintf(out, cap,
        "\"timeUnixNano\":\"%llu\",\"asDouble\":%llu.%03llu%.*s"
        "\"startTimeUnixNano\":\"%llu\",\"timeUnixNano\":\"%llu\",\"asInt\":\"%llu\"%.*s",
        (unsigned long long)now_ns, (unsigned long long)(elapsed_ms / 1000),
        (unsigned long long)(elapsed_ms % 1000), middle, tail,
        (unsigned long long)started_ns, (unsigned long long)now_ns,
        (unsigned long long)total, (int)len - middle - 1, split + 1);
    return n > 0 && (size_t)n < cap ? (uint64_t)n : 0;
}

// Diagnostics bypass the queue to avoid recursively exporting failures.
uint64_t hearth_otlp_warning(char *out, size_t cap, const char *name, size_t len,
                             uint64_t mode, uint64_t seconds, uint64_t summary,
                             uint64_t failures) {
    if (!mode || !len || len >= sizeof app) return 0;
    time_t when = (time_t)seconds;
    struct tm utc;
    char stamp[32];
    if (!gmtime_r(&when, &utc) ||
        !strftime(stamp, sizeof stamp, "%Y-%m-%dT%H:%M:%SZ", &utc)) return 0;
    const char *event = summary ? "telemetry.export_failures" : "telemetry.export_failed";
    const char *format = mode == 2
        ? "{\"time\":\"%s\",\"level\":\"WARN\",\"msg\":\"%s\",\"app\":\"%.*s\",\"pid\":%ld,"
          "\"component\":\"telemetry\",\"event\":\"%s\",\"error_code\":\"otlp_export_failed\",\"failures\":%llu}\n"
        : "time=%s level=WARN msg=%s app=%.*s pid=%ld component=telemetry event=%s error_code=otlp_export_failed failures=%llu\n";
    int n = snprintf(out, cap, format, stamp, event, (int)len, name, (long)getpid(),
                     event, (unsigned long long)failures);
    return n > 0 && (size_t)n < cap ? (uint64_t)n : 0;
}

static void *worker(void *unused) {
    (void)unused;
    CURL *curl = curl_easy_init();
    uint64_t start = millis(), next = start + interval_ms, report = 0, failures = 0;
    uint64_t started_ns = nanos(CLOCK_REALTIME), total = 0;
    int metrics = routes[METRIC].url[0] != 0;
    for (;;) {
        Request req;
        pthread_mutex_lock(&lock);
        uint64_t now = millis();
        while (!count && !stopping && (!metrics || now < next) && (!failures || now < report)) {
            uint64_t delay = metrics ? next - now : 60000;
            if (failures && report - now < delay) delay = report - now;
            wait_ms(delay);
            now = millis();
        }
        total += dropped;
        failures += dropped;
        dropped = 0;
        int stop = stopping && !count;
        int gauge = metrics && !stopping && now >= next;
        int queued = !gauge && count;
        if (queued) {
            req = queue[head];
            head = (head + 1) % CAPACITY;
            count--;
        }
        pthread_mutex_unlock(&lock);
        if (gauge) {
            req.signal = METRIC;
            size_t len = strlen(prefix);
            memcpy(req.body, prefix, len);
            if (!hearth_otlp_samples(req.body + len, LIMIT - len, suffix, strlen(suffix),
                                     started_ns, nanos(CLOCK_REALTIME), now - start, total)) {
                req.body[0] = 0;
            }
        }
        if ((queued || gauge) && (!req.body[0] || !post(curl, &req))) {
            failures++;
            total++;
        }
        now = millis();
        if (gauge) next = now + interval_ms;
        if (failures && now >= report) {
            char line[512];
            size_t len = hearth_otlp_warning(line, sizeof line, app, strlen(app), warning_mode,
                                            time(NULL), report != 0, failures);
            if (len) fwrite(line, 1, len, stderr);
            failures = 0;
            report = now + 60000;
        }
        if (stop) break;
    }
    if (curl) curl_easy_cleanup(curl);
    pthread_mutex_lock(&lock);
    done = 1;
    pthread_cond_broadcast(&changed);
    pthread_mutex_unlock(&lock);
    return NULL;
}

uint64_t hearth_otlp_launch(const char *name, size_t n, uint64_t warnings,
                            uint64_t interval, const char *pre, size_t a,
                            const char *postfix, size_t b) {
    pthread_mutex_lock(&lock);
    int ok = 0;
    if (!started && interval && interval <= 86400000 &&
        copy(app, sizeof app, name, n) && copy(prefix, LIMIT, pre, a) &&
        copy(suffix, sizeof suffix, postfix, b) && a + b + 256 < LIMIT &&
        curl_global_init(CURL_GLOBAL_DEFAULT) == CURLE_OK) {
        interval_ms = interval;
        warning_mode = warnings;
        pthread_t thread;
        if (!pthread_create(&thread, NULL, worker, NULL)) {
            pthread_detach(thread);
            started = ok = 1;
        }
    }
    pthread_mutex_unlock(&lock);
    return ok;
}

// A stuck resolver must not hold up exit. The detached worker owns only static
// storage and its own curl handle, even if the process exhausts its flush budget.
void hearth_otlp_stop(void) {
    uint64_t deadline = millis() + 5000;
    pthread_mutex_lock(&lock);
    if (started) {
        stopping = 1;
        pthread_cond_broadcast(&changed);
        while (!done) {
            uint64_t now = millis();
            if (now >= deadline) {
                count = 0;
                break;
            }
            wait_ms(deadline - now);
        }
    }
    pthread_mutex_unlock(&lock);
}
