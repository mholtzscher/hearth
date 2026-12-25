#include <nats/nats.h>
#include <signal.h>
#include <stdint.h>
#include <stdlib.h>
#include <string.h>

// One event loop owns the connection, subscriptions and last received message.
enum { SLOT_COUNT = 2, FIRST_REPLY = SLOT_COUNT, TOTAL_SLOTS = FIRST_REPLY + 2 };
typedef struct {
    natsConnection *nc;
    natsSubscription *subs[TOTAL_SLOTS];
    natsMsg *msg;
} transport;

static volatile sig_atomic_t stopping;
static void stop(int sig) { (void)sig; stopping = 1; }

int32_t hearth_signals(void) {
    struct sigaction action = {0};
    action.sa_handler = stop;
    sigemptyset(&action.sa_mask);
    return sigaction(SIGINT, &action, NULL) || sigaction(SIGTERM, &action, NULL);
}

int32_t hearth_stopping(void) { return stopping; }

static int32_t status(natsStatus s) {
    switch (s) {
    case NATS_OK: return 0;
    case NATS_TIMEOUT:
    case NATS_NO_RESPONDERS:
    case NATS_NO_SERVER:
    case NATS_INSUFFICIENT_BUFFER: // reconnect buffer is intentionally disabled
    case NATS_STALE_CONNECTION:
    case NATS_IO_ERROR:
    case NATS_CONNECTION_DISCONNECTED: return -1;
    default: return -2;
    }
}

static int text(char *out, size_t cap, const char *p, size_t n) {
    if (!n || n >= cap || memchr(p, 0, n) || memchr(p, '\r', n) || memchr(p, '\n', n))
        return 0;
    memcpy(out, p, n);
    out[n] = 0;
    return 1;
}

int64_t hearth_connect(const char *url, size_t len) {
    char name[4097];
    if (!text(name, sizeof name, url, len)) return -2;
    transport *t = calloc(1, sizeof *t);
    if (!t) return -2;
    natsOptions *opts = NULL;
    natsStatus s = natsOptions_Create(&opts);
    if (!s) s = natsOptions_SetURL(opts, name);
    if (!s) s = natsOptions_SetTimeout(opts, 1000);
    if (!s) s = natsOptions_SetMaxReconnect(opts, -1);
    if (!s) s = natsOptions_SetReconnectWait(opts, 250);
    if (!s) s = natsOptions_SetReconnectBufSize(opts, 1);
    if (!s) s = natsConnection_Connect(&t->nc, opts);
    natsOptions_Destroy(opts);
    if (!s) return (intptr_t)t;
    free(t);
    return status(s);
}

int32_t hearth_state(transport *t) {
    if (natsConnection_IsClosed(t->nc)) return -2;
    return natsConnection_Status(t->nc) == NATS_CONN_STATUS_CONNECTED ? 0 : -1;
}

int32_t hearth_subscribe(transport *t, int32_t slot, const char *subject, size_t n) {
    char name[512];
    if (!t || slot < 0 || slot >= SLOT_COUNT || t->subs[slot]) return -2;
    if (!text(name, sizeof name, subject, n)) return -2;
    natsSubscription *sub = NULL;
    natsStatus s = natsConnection_SubscribeSync(&sub, t->nc, name);
    if (!s) s = natsSubscription_SetPendingLimits(sub, 128, 2097152);
    if (!s) s = natsConnection_FlushTimeout(t->nc, 1000);
    if (s) natsSubscription_Destroy(sub);
    else t->subs[slot] = sub;
    return status(s);
}

int32_t hearth_pending(transport *t, int32_t slot) {
    if (!t || slot < 0 || slot >= SLOT_COUNT || !t->subs[slot]) return -2;
    int count = 0;
    natsStatus s = natsSubscription_GetPending(t->subs[slot], &count, NULL);
    return s ? status(s) : count;
}

int32_t hearth_next(transport *t, int32_t slot, int64_t ms) {
    if (!t || slot < 0 || slot >= SLOT_COUNT || !t->subs[slot]) return -2;
    natsMsg_Destroy(t->msg);
    t->msg = NULL;
    return status(natsSubscription_NextMsg(&t->msg, t->subs[slot], ms));
}

static natsStatus header(natsMsg *m, const char *key, const char *p, size_t len) {
    char value[513];
    if (!len) return NATS_OK;
    if (!text(value, sizeof value, p, len)) return NATS_INVALID_ARG;
    return natsMsgHeader_Set(m, key, value);
}

static int32_t send_message(transport *t, const char *subject, size_t n,
                            const char *body, size_t size, const char *trace, size_t nt,
                            const char *id, size_t ni, int64_t ms, const char *reply) {
    char name[1025];
    if (!text(name, sizeof name, subject, n) || size > INT32_MAX) return -2;
    int32_t state = hearth_state(t);
    if (state) return state;
    natsMsg *out = NULL;
    natsStatus s = natsMsg_Create(&out, name, reply, body, (int)size);
    if (!s) s = header(out, "traceparent", trace, nt);
    if (!s) s = header(out, "Nats-Msg-Id", id, ni);
    if (!s && ms) {
        natsMsg_Destroy(t->msg);
        t->msg = NULL;
        s = natsConnection_RequestMsg(&t->msg, t->nc, out, ms);
    } else if (!s) {
        s = natsConnection_PublishMsg(t->nc, out);
    }
    natsMsg_Destroy(out);
    return status(s);
}

// Zero timeout publishes without waiting for a reply.
int32_t hearth_send(transport *t, const char *subject, size_t n,
                    const char *body, size_t size, const char *trace, size_t nt,
                    const char *id, size_t ni, int64_t ms) {
    return send_message(t, subject, n, body, size, trace, nt, id, ni, ms, NULL);
}

void hearth_end_reply(transport *t, int32_t slot) {
    if (!t || slot < FIRST_REPLY || slot >= TOTAL_SLOTS || !t->subs[slot]) return;
    natsSubscription_Destroy(t->subs[slot]);
    t->subs[slot] = NULL;
}

int32_t hearth_begin_reply(transport *t, int32_t slot, const char *subject, size_t n,
                           const char *body, size_t size, const char *trace, size_t nt) {
    if (!t || slot < FIRST_REPLY || slot >= TOTAL_SLOTS || t->subs[slot]) return -2;
    natsInbox *inbox = NULL;
    natsStatus s = natsInbox_Create(&inbox);
    if (s) return status(s);
    // SUB and PUB share a connection, so no flush is needed between them.
    s = natsConnection_SubscribeSync(&t->subs[slot], t->nc, inbox);
    if (!s) s = natsSubscription_SetPendingLimits(t->subs[slot], 1, 2097152);
    if (!s) s = natsSubscription_AutoUnsubscribe(t->subs[slot], 1);
    int32_t result = s ? status(s) :
        send_message(t, subject, n, body, size, trace, nt, NULL, 0, 0, inbox);
    natsInbox_Destroy(inbox);
    if (result) hearth_end_reply(t, slot);
    return result;
}

int32_t hearth_poll_reply(transport *t, int32_t slot) {
    if (!t || slot < FIRST_REPLY || slot >= TOTAL_SLOTS || !t->subs[slot]) return -2;
    natsMsg *msg = NULL;
    natsStatus s = natsSubscription_NextMsg(&msg, t->subs[slot], 0);
    if (s) return s == NATS_TIMEOUT ? 1 : status(s);
    natsMsg_Destroy(t->msg);
    t->msg = msg;
    return 0;
}

int32_t hearth_read(transport *t, int32_t field, char *buf, size_t cap) {
    const char *p = NULL;
    if (!t->msg) return -2;
    if (field == 0) p = natsMsg_GetData(t->msg);
    else if (field == 1) p = natsMsg_GetReply(t->msg);
    else if (natsMsgHeader_Get(t->msg, "traceparent", &p) != NATS_OK)
        natsMsgHeader_Get(t->msg, "Traceparent", &p);
    if (!p) return 0;
    size_t n = field ? strlen(p) : (size_t)natsMsg_GetDataLength(t->msg);
    if (n > cap) return -3;
    memcpy(buf, p, n);
    return (int32_t)n;
}

int32_t hearth_unsubscribe(transport *t) {
    int32_t result = 0;
    for (int i = FIRST_REPLY; i < TOTAL_SLOTS; i++) hearth_end_reply(t, i);
    for (int i = 0; i < SLOT_COUNT; i++) {
        if (!t->subs[i]) continue;
        natsStatus s = natsSubscription_Unsubscribe(t->subs[i]);
        natsSubscription_Destroy(t->subs[i]);
        t->subs[i] = NULL;
        if (!result) result = status(s);
    }
    return result;
}

int32_t hearth_destroy(transport *t) {
    natsMsg_Destroy(t->msg);
    int32_t unsub = hearth_unsubscribe(t);
    natsStatus s = natsConnection_FlushTimeout(t->nc, 1000);
    // Drain is asynchronous. Wait for closure with a bounded number of
    // sleeps so a failed drain cannot hold shutdown indefinitely.
    if (!s) s = natsConnection_DrainTimeout(t->nc, 1000);
    if (!s) {
        for (int i = 0; i < 100 && !natsConnection_IsClosed(t->nc); i++)
            nats_Sleep(10);
        if (!natsConnection_IsClosed(t->nc)) s = NATS_TIMEOUT;
    }
    natsConnection_Destroy(t->nc);
    free(t);
    return unsub ? unsub : status(s);
}
