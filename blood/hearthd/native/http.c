#include <event2/buffer.h>
#include <event2/bufferevent.h>
#include <event2/event.h>
#include <llhttp.h>
#include <netdb.h>
#include <stdio.h>
#include <strings.h>
#include <event2/listener.h>
#include <errno.h>
#include <netinet/in.h>
#include <sys/socket.h>
#include <stdatomic.h>
#include <stdint.h>
#include <stdlib.h>
#include <string.h>
#include <time.h>

enum { CAP = 32, SOCKETS = 65, INPUT = 1048576, MCP_INPUT = 4194304, HEAD = 16384 };
enum phase { READING, READY, HELD, STREAM, FLUSH };
struct read_probe {
    int (*check)(void *);
    void *context;
};
struct slot {
    struct read_probe probe;
    struct server *server;
    struct bufferevent *bev;
    struct evbuffer *body, *response;
    uint64_t id;
    enum phase phase;
    time_t deadline;
    llhttp_t parser;
    size_t used, head_size, limit;
    char text[HEAD], *name, *field[16];
    int method, headers, chunked, too_large, keep, suppress;
};
struct server {
    int active, ending;
    struct event_base *base;
    struct evconnlistener *bound;
    struct slot slots[SOCKETS];
};
static _Atomic uint64_t serial;
static time_t now(void) {
    struct timespec t;
    clock_gettime(CLOCK_MONOTONIC, &t);
    return t.tv_sec;
}

static struct slot *lookup(struct server *s, uint64_t id) {
    for (int i = 0; i < SOCKETS; i++)
        if (id && s->slots[i].id == id) return &s->slots[i];
    return NULL;
}

static size_t pending(struct slot *p) {
    return evbuffer_get_length(bufferevent_get_output(p->bev));
}

static void drop(struct slot *p) {
    if (p->id) p->server->active--;
    if (p->phase == FLUSH) p->server->ending--;
    if (p->bev) bufferevent_free(p->bev);
    if (p->body) evbuffer_free(p->body);
    if (p->response) evbuffer_free(p->response);
    *p = (struct slot){0};
}

#include "http_parser.h"
#include "http_response.h"

static void receive(struct bufferevent *bev, void *arg) {
    struct slot *p = arg;
    if (p->phase != READING) return;
    int status = parse(p, bufferevent_get_input(bev));
    if (status) refuse(p, status);
}

static void start(struct slot *p) {
    llhttp_init(&p->parser, HTTP_REQUEST, &callbacks);
    p->parser.data = p;
    p->deadline = now() + 10;
    if (bufferevent_enable(p->bev, EV_READ | EV_WRITE)) drop(p);
    else receive(p->bev, p);
}

static void written(struct bufferevent *bev, void *arg) {
    struct slot *p = arg;
    if (p->phase != FLUSH || pending(p)) return;
    if (!p->keep || !p->server->bound) {
        drop(p);
        return;
    }
    p->server->ending--;
    *p = (struct slot){ .server = p->server, .bev = bev, .body = p->body, .response = p->response };
    start(p);
}

static void closed(struct bufferevent *bev, short events, void *arg) {
    (void)bev;
    (void)events;
    drop(arg);
}

static struct slot *available(struct server *s) {
    for (int i = 0; i < SOCKETS; i++)
        if (!s->slots[i].bev) return &s->slots[i];
    return NULL;
}

static void accepted(struct evconnlistener *listener, evutil_socket_t fd,
                     struct sockaddr *addr, int len, void *arg) {
    (void)addr;
    (void)len;
    struct server *s = arg;
    evconnlistener_disable(listener);
    struct slot *p = available(s);
    if (!p || !(p->bev = bufferevent_socket_new(s->base, fd, BEV_OPT_CLOSE_ON_FREE))) {
        evutil_closesocket(fd);
        return;
    }
    p->server = s;
    struct timeval timeout = {10, 0};
    if (!(p->body = evbuffer_new()) || !(p->response = evbuffer_new()) ||
        bufferevent_set_timeouts(p->bev, &timeout, &timeout)) {
        drop(p);
        return;
    }
    bufferevent_setwatermark(p->bev, EV_READ, 0, HEAD + 1);
    bufferevent_setcb(p->bev, receive, written, closed, p);
    // Reserve the last socket for overload replies even when other
    // clients are stalled before the end of their request headers.
    if (!available(s)) refuse(p, 503);
    else start(p);
}

void hearth_http_stop(uint64_t raw) {
    struct server *s = (void *)raw;
    if (s->bound) evconnlistener_free(s->bound);
    s->bound = NULL;
}

static void drain_expired(evutil_socket_t fd, short events, void *arg) {
    (void)fd;
    (void)events;
    *(int *)arg = 1;
}

// Give all queued replies and terminal chunks one shared
// shutdown budget, returning as soon as their connections have closed.
static void drain_endings(struct server *s) {
    if (!s->ending) return;
    int expired = 0;
    struct timeval limit = {0, 100000};
    struct event *timer = evtimer_new(s->base, drain_expired, &expired);
    if (!timer) return;
    if (!evtimer_add(timer, &limit)) {
        while (s->ending && !expired)
            if (event_base_loop(s->base, EVLOOP_ONCE) != 0) break;
    }
    event_free(timer);
}

void hearth_http_close(uint64_t raw) {
    struct server *s = (void *)raw;
    hearth_http_stop(raw);
    drain_endings(s);
    for (int i = 0; i < SOCKETS; i++) drop(&s->slots[i]);
    if (s->base) event_base_free(s->base);
    free(s);
}

int hearth_http_open(const char *host, uint16_t port, uint64_t *out) {
    struct server *s = calloc(1, sizeof(*s));
    if (!s) return -1;
    if (!(s->base = event_base_new())) goto fail;
    struct addrinfo hints = { .ai_socktype = SOCK_STREAM }, *addresses;
    char service[6];
    snprintf(service, sizeof(service), "%u", (unsigned)port);
    if (getaddrinfo(host, service, &hints, &addresses)) goto fail;
    for (struct addrinfo *a = addresses; a && !s->bound; a = a->ai_next)
        s->bound = evconnlistener_new_bind(s->base, accepted, s,
            LEV_OPT_CLOSE_ON_FREE | LEV_OPT_REUSEABLE | LEV_OPT_CLOSE_ON_EXEC,
            SOCKETS, a->ai_addr, a->ai_addrlen);
    freeaddrinfo(addresses);
    if (!s->bound) goto fail;
    struct sockaddr_storage a;
    socklen_t n = sizeof(a);
    if (getsockname(evconnlistener_get_fd(s->bound), (void *)&a, &n)) goto fail;
    *out = (uintptr_t)s;
    if (a.ss_family == AF_INET6) return ntohs(((struct sockaddr_in6 *)&a)->sin6_port);
    return ntohs(((struct sockaddr_in *)&a)->sin_port);
fail:
    hearth_http_close((uintptr_t)s);
    return -1;
}

// Reads pause during handoff. Peek without consuming a pipelined request.
static int disconnected(struct slot *p) {
    evutil_socket_t fd = bufferevent_getfd(p->bev);
    char byte;
    ssize_t n = recv(fd, &byte, 1, MSG_PEEK | MSG_DONTWAIT);
    return n == 0 || (n < 0 && errno != EAGAIN && errno != EWOULDBLOCK && errno != EINTR);
}

static int peer_gone(void *context) {
    return disconnected(context);
}

// The synchronous reader holds the server exclusively until SQLite disarms.
uint64_t hearth_http_read_probe(uint64_t raw, uint64_t id) {
    struct slot *p = lookup((void *)raw, id);
    // Transparent Blood handles must be nonzero, including for stale tokens.
    static const struct read_probe gone = {0};
    if (!p || p->phase != HELD) return (uintptr_t)&gone;
    p->probe = (struct read_probe){peer_gone, p};
    return (uintptr_t)&p->probe;
}

static void prepare(struct server *s) {
    time_t t = now();
    for (int i = 0; i < SOCKETS; i++) {
        struct slot *p = &s->slots[i];
        if ((p->deadline && p->deadline <= t) || (p->id && disconnected(p))) drop(p);
    }
    if (s->bound && available(s)) evconnlistener_enable(s->bound);
}

int hearth_http_step(uint64_t raw) {
    struct server *s = (void *)raw;
    prepare(s);
    return event_base_loop(s->base, EVLOOP_NONBLOCK | EVLOOP_ONCE);
}

static void wake(evutil_socket_t fd, short events, void *arg) {
    (void)fd;
    (void)events;
    (void)arg;
}

int hearth_http_idle(uint64_t raw) {
    struct server *s = (void *)raw;
    prepare(s);
    for (int i = 0; i < SOCKETS; i++)
        if (s->slots[i].bev && s->slots[i].phase == READY) return 0;

    // Cancel the timeout if I/O wins so it cannot wake a later turn.
    struct timeval limit = {0, 2000};
    struct event *timer = evtimer_new(s->base, wake, NULL);
    if (!timer) return -1;
    int result = -1;
    if (!evtimer_add(timer, &limit)) result = event_base_loop(s->base, EVLOOP_ONCE);
    event_free(timer);
    return result;
}

uint64_t hearth_http_next(uint64_t raw) {
    struct server *s = (void *)raw;
    struct slot *first = NULL;
    for (int i = 0; i < SOCKETS; i++) {
        struct slot *p = &s->slots[i];
        if (p->bev && p->phase == READY && (!first || first->id > p->id)) first = p;
    }
    if (!first) return 0;
    first->phase = HELD;
    return first->id;
}

int hearth_http_method(uint64_t raw, uint64_t id) {
    struct slot *p = lookup((void *)raw, id);
    return p ? p->method : 0;
}

int hearth_http_read(uint64_t raw, uint64_t id, int field, unsigned char *out, size_t n) {
    struct slot *p = lookup((void *)raw, id);
    if (!p) return -1;
    if (field == 1) {
        struct evbuffer *b = p->body;
        return n ? (int)evbuffer_copyout(b, out, n) : (int)evbuffer_get_length(b);
    }
    if (field == 13) {
        evutil_socket_t fd = bufferevent_getfd(p->bev);
        struct sockaddr_storage addr;
        socklen_t len = sizeof(addr);
        if (getsockname(fd, (void *)&addr, &len)) return -1;
        if (addr.ss_family == AF_INET)
            return (ntohl(((struct sockaddr_in *)&addr)->sin_addr.s_addr) >> 24) == 127;
        if (addr.ss_family != AF_INET6) return -2;
        const struct in6_addr *ip = &((struct sockaddr_in6 *)&addr)->sin6_addr;
        return IN6_IS_ADDR_LOOPBACK(ip) || (IN6_IS_ADDR_V4MAPPED(ip) && ip->s6_addr[12] == 127);
    }
    if (field == 14) return p->chunked;
    if ((unsigned)field > 12 && field != 15) return -2;
    const char *text = p->field[field];
    if (!text) return -4;
    if (n && n == strlen(text)) memcpy(out, text, n);
    return (int)strlen(text);
}

