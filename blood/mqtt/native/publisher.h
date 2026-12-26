// Only the worker calls libmosquitto. Admission returns a generation-local
// ticket immediately. Pending includes queued requests and unacknowledged MIDs.
uint64_t hearth_mqtt_publish(uint64_t id, const char *topic, size_t n,
                             const unsigned char *payload, size_t len) {
    Subscriber *s = (Subscriber *)(uintptr_t)id;
    if (!s || !s->bridge) return 0;
    pthread_mutex_lock(&s->lock);
    uint64_t ticket = 0;
    if (!s->terminal && s->subscribed && !s->ready) {
        Request *r = &s->out[(s->first + s->queued) % PUBLISH_LIMIT];
        if (s->pending == PUBLISH_LIMIT || n + len > BYTE_LIMIT - s->out_bytes ||
            !(r->data = malloc(n + 1 + len))) {
            s->terminal = OVERFLOW;
        } else {
            memcpy(r->data, topic, n);
            r->data[n] = 0;
            if (len) memcpy(r->data + n + 1, payload, len);
            ticket = r->ticket = ++s->serial;
            r->len = len;
            r->topic = n;
            s->queued++;
            s->pending++;
            s->out_bytes += n + len;
        }
    }
    pthread_mutex_unlock(&s->lock);
    return ticket;
}

static void dispatch(Subscriber *s) {
    pthread_mutex_lock(&s->lock);
    if (s->queued && !s->terminal) {
        Request *r = &s->out[s->first];
        size_t i = 0;
        while (s->acks[i].ticket) i++;
        Pending *a = &s->acks[i];
        if (mosquitto_publish(s->client, &a->mid, r->data, (int)r->len,
                              r->data + r->topic + 1, 1, false)) {
            s->terminal = DISCONNECTED;
        } else {
            a->ticket = r->ticket;
            a->size = r->topic + r->len;
        }
        free(r->data);
        r->data = NULL;
        s->first = (s->first + 1) % PUBLISH_LIMIT;
        s->queued--;
    }
    pthread_mutex_unlock(&s->lock);
}

static void published(struct mosquitto *client, void *data, int mid) {
    Subscriber *s = data;
    pthread_mutex_lock(&s->lock);
    for (size_t i = 0; !s->terminal && i < PUBLISH_LIMIT; i++) {
        Pending *a = &s->acks[i];
        if (!a->ticket || a->mid != mid) continue;
        Message *slot = reserve(s, 0);
        if (slot) slot->ticket = a->ticket;
        s->out_bytes -= a->size;
        s->pending--;
        *a = (Pending){0};
        pthread_cond_signal(&s->wake);
        break;
    }
    pthread_mutex_unlock(&s->lock);
}
