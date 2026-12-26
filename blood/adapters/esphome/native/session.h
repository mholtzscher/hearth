#pragma once
#include <arpa/inet.h>
#include <ctype.h>
#include <curl/curl.h>
#include <limits.h>
#include <net/if.h>
#include <noise/protocol.h>
#include <pthread.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <time.h>

enum result { WAIT, READY, FRAME, IO, TIMEOUT, INVALID, MISMATCH, REJECTED,
              PLAINTEXT, TOO_LARGE, BUSY, INCOMPATIBLE };
enum phase { CONNECT, HELLO, RESPONSE, ACTIVE };

typedef struct {
    CURLM *multi;
    CURL *easy;
    int attached, encrypted;
    enum phase phase;
    enum result failure;
    NoiseHandshakeState *hs;
    NoiseCipherState *tx, *rx;
    char mac[12];
    uint64_t deadline, write_until, last_read, next_ping;
    uint8_t in[65535 + 11], out[65535 + 7];
    size_t used, consumed, offset, length, pending, sent;
    uint16_t id;
} Session;

static uint64_t millis(void) {
    struct timespec t;
    clock_gettime(CLOCK_MONOTONIC, &t);
    return (uint64_t)t.tv_sec * 1000 + t.tv_nsec / 1000000;
}

static void put16(uint8_t *p, unsigned n) {
    p[0] = n >> 8;
    p[1] = n;
}

static unsigned get16(const uint8_t *p) {
    return p[0] * 256u + p[1];
}

static int start_noise(Session *s, const uint8_t *key) {
    static const char prologue[] = "NoiseAPIInit\0";
    NoiseBuffer b;
    // Empty hello, then indicator, length, zero status and initiator message.
    s->out[0] = s->out[3] = 1;
    noise_buffer_set_output(b, s->out + 7, 65534);
    if (noise_handshakestate_new_by_name(&s->hs, "Noise_NNpsk0_25519_ChaChaPoly_SHA256",
                                        NOISE_ROLE_INITIATOR) ||
        noise_handshakestate_set_pre_shared_key(s->hs, key, 32) ||
        noise_handshakestate_set_prologue(s->hs, prologue, sizeof prologue) ||
        noise_handshakestate_start(s->hs) ||
        noise_handshakestate_write_message(s->hs, &b, NULL)) return 0;
    put16(s->out + 4, b.size + 1);
    s->pending = b.size + 7;
    return 1;
}

static enum result activate(Session *s, uint64_t now) {
    s->phase = ACTIVE;
    s->last_read = now;
    s->next_ping = now + 20000;
    return READY;
}

static enum result handshake(Session *s, uint8_t *data, size_t n, uint64_t now) {
    if (!n) return INVALID;
    if (s->phase == HELLO) {
        if (*data != 1) return INCOMPATIBLE;
        // Old firmware omits the MAC. DeviceInfo remains authoritative.
        const uint8_t *end = data + n;
        const uint8_t *name = memchr(data + 1, 0, n - 1);
        if (name && name + 1 < end) {
            const uint8_t *mac = name + 1;
            const uint8_t *stop = memchr(mac, 0, end - mac);
            if (!stop) return INVALID;
            if (stop != mac) {
                if (stop - mac != 12) return MISMATCH;
                for (int i = 0; i < 12; ++i)
                    if (tolower(mac[i]) != s->mac[i]) return MISMATCH;
            }
        }
        s->phase = RESPONSE;
        return WAIT;
    }
    if (*data) {
        static const char reject[] = "Handshake MAC failure";
        return n == sizeof reject && !memcmp(data + 1, reject, n - 1) ? REJECTED : INVALID;
    }
    NoiseBuffer b;
    noise_buffer_set_input(b, data + 1, n - 1);
    int rc = noise_handshakestate_read_message(s->hs, &b, NULL);
    if (rc == NOISE_ERROR_MAC_FAILURE) return REJECTED;
    if (rc || noise_handshakestate_split(s->hs, &s->tx, &s->rx)) return INVALID;
    noise_handshakestate_free(s->hs);
    s->hs = NULL;
    return activate(s, now);
}

static size_t append_varint(uint8_t *p, unsigned value) {
    size_t n = 0;
    while (value >= 128) {
        p[n++] = value | 128;
        value >>= 7;
    }
    p[n++] = value;
    return n;
}

static enum result queue(Session *s, unsigned id, const uint8_t *data, size_t n) {
    if (s->pending || s->phase != ACTIVE) return BUSY;
    if (n > (s->encrypted ? 65515 : 65535)) return TOO_LARGE;
    uint8_t *p = s->out;
    *p = s->encrypted;
    if (s->encrypted) {
        put16(p + 3, id);
        put16(p + 5, n);
        if (n) memcpy(p + 7, data, n);
        NoiseBuffer b;
        noise_buffer_set_inout(b, p + 3, n + 4, 65535);
        if (noise_cipherstate_encrypt(s->tx, &b)) return s->failure = INVALID;
        put16(p + 1, b.size);
        s->pending = b.size + 3;
    } else {
        size_t pos = 1;
        pos += append_varint(p + pos, n);
        pos += append_varint(p + pos, id);
        if (n) memcpy(p + pos, data, n);
        s->pending = pos + n;
    }
    s->write_until = millis() + 2000;
    return WAIT;
}

static enum result varint(Session *s, size_t *pos, unsigned *value) {
    *value = 0;
    for (unsigned shift = 0; shift <= 28; shift += 7) {
        if (*pos >= s->used) return WAIT;
        unsigned byte = s->in[(*pos)++];
        if (shift == 28 && byte > 15) return INVALID;
        *value |= (byte & 127) << shift;
        if (byte < 128) return FRAME;
    }
    return INVALID;
}

static enum result parse(Session *s, uint64_t now) {
    if (!s->used) return WAIT;
    if (s->in[0] != s->encrypted)
        return s->encrypted && !s->in[0] ? PLAINTEXT : INCOMPATIBLE;
    if (s->encrypted) {
        if (s->used < 3) return WAIT;
        size_t n = get16(s->in + 1);
        if (s->used < n + 3) return WAIT;
        s->consumed = n + 3;
        if (s->phase != ACTIVE) return handshake(s, s->in + 3, n, now);
        NoiseBuffer b;
        noise_buffer_set_input(b, s->in + 3, n);
        if (noise_cipherstate_decrypt(s->rx, &b) || b.size < 4 ||
            get16(b.data + 2) != b.size - 4) return INVALID;
        s->id = get16(b.data);
        s->offset = 7;
        s->length = b.size - 4;
    } else {
        unsigned n, id;
        size_t pos = 1;
        enum result rc = varint(s, &pos, &n);
        if (rc != FRAME) return rc;
        if (n > 65535) return TOO_LARGE;
        rc = varint(s, &pos, &id);
        if (rc != FRAME) return rc;
        if (id > 65535) return INVALID;
        if (s->used < pos + n) return WAIT;
        s->consumed = pos + n;
        s->offset = pos;
        s->id = id;
        s->length = n;
    }
    s->last_read = now;
    s->next_ping = now + 20000;
    if (s->id == 7) return queue(s, 8, NULL, 0);
    return s->id == 8 ? WAIT : FRAME;
}
