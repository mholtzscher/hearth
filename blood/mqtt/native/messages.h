enum { EXACT_LIMIT = 65536, BRIDGE_LIMIT = 16 << 20, BYTE_LIMIT = 32 << 20 };

static void advance(Subscriber *s) {
    Message *m = &s->queue[s->head];
    free(m->bytes);
    s->bytes -= m->size;
    *m = (Message){0};
    s->head = (s->head + 1) % s->capacity;
    s->count--;
}

static Message *reserve(Subscriber *s, size_t size) {
    if (s->count == s->capacity || size > BYTE_LIMIT - s->bytes) {
        s->terminal = OVERFLOW;
        return NULL;
    }
    Message *m = &s->queue[(s->head + s->count) % s->capacity];
    if (size && !(m->bytes = malloc(size))) {
        s->terminal = OVERFLOW;
        return NULL;
    }
    s->count++;
    s->bytes += size;
    m->size = size;
    return m;
}

static void received(struct mosquitto *client, void *data, const struct mosquitto_message *m) {
    Subscriber *s = data;
    bool matches = false;
    if (s->bridge) {
        if (mosquitto_topic_matches_sub(s->topic, m->topic, &matches) || !matches) return;
    } else if (strcmp(m->topic, s->topic)) return;
    pthread_mutex_lock(&s->lock);
    if (!s->terminal) {
        size_t topic = s->bridge ? strlen(m->topic) : 0;
        size_t len = m->payloadlen;
        size_t size = !s->bridge && len > EXACT_LIMIT ? 0 : topic + len;
        if (s->bridge && len > BRIDGE_LIMIT) s->terminal = OVERFLOW;
        Message *slot = s->terminal ? NULL : reserve(s, size);
        if (slot) {
#ifdef __APPLE__
            slot->monotonic = clock_gettime_nsec_np(CLOCK_UPTIME_RAW);
#else
            slot->monotonic = nanos(CLOCK_MONOTONIC);
#endif
            slot->wall = nanos(CLOCK_REALTIME);
            slot->retained = m->retain;
            slot->len = len;
            slot->topic = topic;
            if (topic) memcpy(slot->bytes, m->topic, topic);
            if (size && len) memcpy(slot->bytes + topic, m->payload, len);
        }
        pthread_cond_signal(&s->wake);
    }
    pthread_mutex_unlock(&s->lock);
}
