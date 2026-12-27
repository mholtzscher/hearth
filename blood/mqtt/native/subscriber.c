#define _POSIX_C_SOURCE 200809L
#ifdef __APPLE__
#define _DARWIN_C_SOURCE
#endif
#include <mosquitto.h>
#include <pthread.h>
#include <poll.h>
#include <errno.h>
#include <stdint.h>
#include <stdlib.h>
#include <string.h>
#include <time.h>

enum { IDLE, READY, DELIVERY, REJECTED, OVERFLOW, STOPPED, DISCONNECTED, OVERSIZED, ACK };
enum { CAPACITY = 64, BRIDGE_CAPACITY = 2048, PUBLISH_LIMIT = 64 };

typedef struct {
    uint64_t len, retained, monotonic, wall;
    unsigned char *bytes;
    size_t topic, size;
    uint64_t ticket;
} Message;

typedef struct { char *data; size_t topic, len; uint64_t ticket; } Request;
typedef struct { uint64_t ticket; size_t size; int mid; } Pending;

typedef struct {
    pthread_t worker;
    pthread_mutex_t lock;
    pthread_cond_t wake;
    struct mosquitto *client;
    char *host, *topic;
    int port, mid;
    int terminal;
    bool subscribed, ready, done;
    size_t head, count;
    bool bridge;
    size_t capacity, bytes, first, queued, pending, out_bytes;
    uint64_t serial;
    Request out[PUBLISH_LIMIT];
    Pending acks[PUBLISH_LIMIT];
    Message queue[BRIDGE_CAPACITY];
} Subscriber;

static pthread_once_t once = PTHREAD_ONCE_INIT;
static int initialized;

static void initialize(void) { initialized = mosquitto_lib_init() == MOSQ_ERR_SUCCESS; }

static uint64_t nanos(clockid_t clock) {
    struct timespec t;
    clock_gettime(clock, &t);
    return (uint64_t)t.tv_sec * 1000000000 + t.tv_nsec;
}

static void seal(Subscriber *s, int reason) {
    pthread_mutex_lock(&s->lock);
    if (!s->terminal) s->terminal = reason;
    pthread_mutex_unlock(&s->lock);
}

static void connected(struct mosquitto *client, void *data, int rc) {
    Subscriber *s = data;
    if (rc || mosquitto_subscribe(client, &s->mid, s->topic, 1))
        seal(s, REJECTED);
}

static void subscribed(struct mosquitto *client, void *data, int mid, int n, const int *qos) {
    Subscriber *s = data;
    pthread_mutex_lock(&s->lock);
    if (!s->terminal) {
        if (!s->mid || mid != s->mid || s->subscribed || n != 1 || (qos[0] != 1 && (s->bridge || qos[0] != 0)))
            s->terminal = REJECTED;
        else
            s->subscribed = s->ready = true;
    }
    pthread_cond_signal(&s->wake);
    pthread_mutex_unlock(&s->lock);
}

#include "messages.h"
#include "publisher.h"

static bool sealed(Subscriber *s) {
    pthread_mutex_lock(&s->lock);
    bool result = s->terminal != 0;
    pthread_mutex_unlock(&s->lock);
    return result;
}

uint64_t hearth_mqtt_sealed(uint64_t id) {
    return !id || sealed((Subscriber *)(uintptr_t)id);
}

// The internal wake socket can force a write before TCP is writable in
// mosquitto_loop. Wait for connect completion before pumping queued CONNECT.
static bool writable(Subscriber *s) {
    struct pollfd fd = {mosquitto_socket(s->client), POLLOUT, 0};
    while (fd.fd >= 0 && !sealed(s)) {
        int rc = poll(&fd, 1, 25);
        if (rc > 0) return (fd.revents & (POLLOUT | POLLERR | POLLHUP)) == POLLOUT;
        if (rc < 0 && errno != EINTR) break;
    }
    return false;
}

static void *run(void *data) {
    Subscriber *s = data;
    // 2.0.21 resolves synchronously even for connect_async. External threading
    // queues CONNECT until writable; loop_start/loop_forever would reconnect.
    if (!sealed(s) && !mosquitto_connect_async(s->client, s->host, s->port, 30) && writable(s)) {
        while (!sealed(s)) {
            dispatch(s);
            if (sealed(s) || mosquitto_loop(s->client, 25, 1)) break;
        }
    }
    seal(s, DISCONNECTED);
    mosquitto_destroy(s->client);
    pthread_mutex_lock(&s->lock);
    s->done = true;
    pthread_cond_signal(&s->wake);
    pthread_mutex_unlock(&s->lock);
    return NULL;
}

static int init_wake(Subscriber *s) {
#ifdef __APPLE__
    return pthread_cond_init(&s->wake, NULL);
#else
    pthread_condattr_t attr;
    if (pthread_condattr_init(&attr)) return -1;
    int rc = pthread_condattr_setclock(&attr, CLOCK_MONOTONIC);
    if (!rc) rc = pthread_cond_init(&s->wake, &attr);
    pthread_condattr_destroy(&attr);
    return rc;
#endif
}

static void release(Subscriber *s) {
    while (s->count) advance(s);
    for (size_t i = 0; i < PUBLISH_LIMIT; i++) free(s->out[i].data);
    free(s->host);
    free(s->topic);
    free(s);
}

uint64_t hearth_mqtt_open(const char *host, size_t h, uint64_t port,
                          const char *id, size_t i, const char *topic, size_t t, uint64_t bridge) {
    pthread_once(&once, initialize);
    if (!initialized) return 0;
    Subscriber *s = calloc(1, sizeof(*s));
    if (!s) return 0;
    s->bridge = bridge != 0;
    s->capacity = bridge ? BRIDGE_CAPACITY : CAPACITY;
    s->host = strndup(host, h);
    s->topic = strndup(topic, t);
    s->port = port;
    char *name = strndup(id, i);
    if (name) s->client = mosquitto_new(name, true, s);
    free(name);
    if (!s->client) goto fail;
    if (!s->host || !s->topic ||
        mosquitto_int_option(s->client, MOSQ_OPT_PROTOCOL_VERSION, MQTT_PROTOCOL_V311) ||
        mosquitto_threaded_set(s->client, true)) goto destroy;
    mosquitto_connect_callback_set(s->client, connected);
    mosquitto_subscribe_callback_set(s->client, subscribed);
    if (bridge) mosquitto_publish_callback_set(s->client, published);
    mosquitto_message_callback_set(s->client, received);
    if (pthread_mutex_init(&s->lock, NULL)) goto destroy;
    if (init_wake(s)) goto unlock;
    if (!pthread_create(&s->worker, NULL, run, s)) return (uintptr_t)s;
    pthread_cond_destroy(&s->wake);
unlock:
    pthread_mutex_destroy(&s->lock);
destroy:
    mosquitto_destroy(s->client);
fail:
    release(s);
    return 0;
}

// MQTT permits PUBLISH before SUBACK. Keep those deliveries in order behind
// Ready, or drain them before the terminal event if establishment fails.
static int event(Subscriber *s) {
    if (s->ready) return READY;
    if (s->count && (s->subscribed || s->terminal)) return DELIVERY;
    return s->done ? s->terminal : IDLE;
}

uint64_t hearth_mqtt_poll(uint64_t id, uint64_t ms, uint64_t *info, size_t n) {
    Subscriber *s = (Subscriber *)(uintptr_t)id;
    pthread_mutex_lock(&s->lock);
    if (ms && !event(s)) {
        uint64_t ns = ms * 1000000;
#ifdef __APPLE__
        struct timespec delay = {ns / 1000000000, ns % 1000000000};
        pthread_cond_timedwait_relative_np(&s->wake, &s->lock, &delay);
#else
        ns += nanos(CLOCK_MONOTONIC);
        struct timespec until = {ns / 1000000000, ns % 1000000000};
        pthread_cond_timedwait(&s->wake, &s->lock, &until);
#endif
    }
    int result = event(s);
    if (result == READY) s->ready = false;
    if (result == DELIVERY) {
        Message *m = &s->queue[s->head];
        info[1] = m->retained;
        if (m->ticket) {
            info[0] = m->ticket;
            result = ACK;
            advance(s);
        } else if (!s->bridge && m->len > EXACT_LIMIT) {
            // The marker is complete here. Only payloads stay pinned for take.
            result = OVERSIZED;
            advance(s);
        } else {
            info[0] = m->len;
            info[2] = m->monotonic;
            info[3] = m->wall;
            if (n >= 5) info[4] = m->topic;
        }
    }
    pthread_mutex_unlock(&s->lock);
    return result;
}

// The linear Blood handle has one consumer. Poll leaves the head pinned
// until Blood has allocated exactly enough space for this delivery.
void hearth_mqtt_take(uint64_t id, unsigned char *out, size_t len) {
    Subscriber *s = (Subscriber *)(uintptr_t)id;
    pthread_mutex_lock(&s->lock);
    Message *m = &s->queue[s->head];
    if (len) memcpy(out, m->bytes + m->topic, len);
    advance(s);
    pthread_mutex_unlock(&s->lock);
}

void hearth_mqtt_topic(uint64_t id, unsigned char *out, size_t len) {
    Subscriber *s = (Subscriber *)(uintptr_t)id;
    pthread_mutex_lock(&s->lock);
    memcpy(out, s->queue[s->head].bytes, len);
    pthread_mutex_unlock(&s->lock);
}

void hearth_mqtt_stop(uint64_t id) {
    if (id) seal((Subscriber *)(uintptr_t)id, STOPPED);
}

void hearth_mqtt_close(uint64_t id) {
    Subscriber *s = (Subscriber *)(uintptr_t)id;
    if (!s) return;
    seal(s, STOPPED);
    pthread_join(s->worker, NULL);
    pthread_cond_destroy(&s->wake);
    pthread_mutex_destroy(&s->lock);
    release(s);
}

// Exercise callback ordering without DNS, sockets or a live broker.
int32_t hearth_mqtt_fenced(void) {
    Subscriber *s = calloc(1, sizeof(*s));
    if (!s) return 0;
    if (pthread_mutex_init(&s->lock, NULL)) { free(s); return 0; }
    if (init_wake(s)) { pthread_mutex_destroy(&s->lock); free(s); return 0; }
    s->capacity = CAPACITY;
    s->topic = "station/report";
    struct mosquitto_message m = {.topic = s->topic, .payload = "a", .payloadlen = 1};
    uint64_t id = (uintptr_t)s, info[4] = {0};
    received(NULL, s, &m);
    hearth_mqtt_stop(id);
    m.payload = "b";
    received(NULL, s, &m);
    s->mid = 1;
    int qos = 1;
    subscribed(NULL, s, 1, 1, &qos);
    seal(s, DISCONNECTED);
    s->done = true;
    unsigned char out = 0;
    if (hearth_mqtt_sealed(id) && hearth_mqtt_poll(id, 0, info, 4) == DELIVERY && info[0] == 1)
        hearth_mqtt_take(id, &out, 1);
    int ok = out == 'a' && hearth_mqtt_poll(id, 0, info, 4) == STOPPED;
    pthread_cond_destroy(&s->wake);
    pthread_mutex_destroy(&s->lock);
    free(s);
    return ok;
}
