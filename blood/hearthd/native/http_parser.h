// Each terminator replaces at least one delimiter in the wire head.
static int span(llhttp_t *r, const char *at, size_t n) {
    struct slot *p = r->data;
    if (n > HEAD - p->used || memchr(at, 0, n)) return -1;
    memcpy(p->text + p->used, at, n);
    p->used += n;
    return 0;
}

static int terminate(llhttp_t *r) {
    struct slot *p = r->data;
    if (p->used == HEAD) return -1;
    p->text[p->used++] = 0;
    return 0;
}

static int url_done(llhttp_t *r) {
    struct slot *p = r->data;
    if (terminate(r) || *p->text != '/' || strchr(p->text, '#')) return -1;
    p->field[0] = p->text;
    p->name = p->text + p->used;
    return 0;
}

static int value_done(llhttp_t *r) {
    static const char *const names[] = {
        NULL, NULL, "Content-Type", "Accept", "MCP-Protocol-Version",
        "Mcp-Session-Id", "Host", "Origin", "If-None-Match", "Last-Event-ID",
        "Accept-Encoding", "Mcp-Method", "Mcp-Name", "Expect", "Transfer-Encoding",
        "Traceparent"
    };
    struct slot *p = r->data;
    if (terminate(r)) return -1;
    char *value = p->name + strlen(p->name) + 1;
    char *end = p->text + p->used - 1;
    while (end > value && (end[-1] == ' ' || end[-1] == '\t')) *--end = 0;
    for (int i = 2; i < 16; i++) {
        if (strcasecmp(names[i], p->name)) continue;
        if (i == 15) {
            if (!p->headers && !p->field[i] && strlen(value) == 55 && !strncmp(value, "00-", 3))
                p->field[i] = value;
        } else if (!p->headers && !p->field[i]) p->field[i] = value;
        else if (i == 6 || i >= 13) return -1;
        break;
    }
    p->name = p->text + p->used;
    return 0;
}

static int boundary(llhttp_t *r) {
    (void)r;
    return HPE_PAUSED;
}

static int check_chunk(llhttp_t *r) {
    struct slot *p = r->data;
    if (r->content_length <= p->limit - evbuffer_get_length(p->body)) return 0;
    p->too_large = 1;
    return -1;
}

static int payload(llhttp_t *r, const char *at, size_t n) {
    struct slot *p = r->data;
    if (n > p->limit - evbuffer_get_length(p->body)) {
        p->too_large = 1;
        return -1;
    }
    return evbuffer_add(p->body, at, n);
}

static const llhttp_settings_t callbacks = {
    .on_url = span, .on_url_complete = url_done,
    .on_header_field = span, .on_header_field_complete = terminate,
    .on_header_value = span, .on_header_value_complete = value_done,
    .on_headers_complete = boundary, .on_message_complete = boundary,
    .on_chunk_header = check_chunk, .on_body = payload
};

static int check_headers(struct slot *p) {
    llhttp_t *r = &p->parser;
    if (llhttp_get_http_major(r) != 1 || llhttp_get_http_minor(r) != 1 || !p->field[6] || !*p->field[6] ||
        strpbrk(p->field[6], " \t,") || llhttp_get_upgrade(r)) return 400;
    switch (llhttp_get_method(r)) {
        case HTTP_GET: p->method = 1; break;
        case HTTP_POST: p->method = 2; break;
        case HTTP_HEAD: p->method = 4; break;
        case HTTP_PUT: p->method = 8; break;
        case HTTP_DELETE: p->method = 16; break;
        case HTTP_OPTIONS: p->method = 32; break;
        case HTTP_PATCH: p->method = 256; break;
        default: return 405;
    }
    p->chunked = !!(r->flags & F_CHUNKED);
    if (p->field[14] && (!p->chunked || strcasecmp(p->field[14], "chunked") ||
                         (r->flags & F_CONTENT_LENGTH))) return 400;
    p->limit = llhttp_get_method(r) == HTTP_POST && strcspn(p->text, "?") == 4 &&
        !strncmp(p->text, "/mcp", 4) ? MCP_INPUT : INPUT;
    if (r->content_length > p->limit) return 413;
    if (p->field[13] && strcasecmp(p->field[13], "100-continue")) return 417;
    if (!p->server->bound || p->server->active >= CAP) return 503;
    if (p->field[13] && (p->chunked || r->content_length) &&
        bufferevent_write(p->bev, "HTTP/1.1 100 Continue\r\n\r\n", 25)) return 503;
    return 0;
}

// Resume the header pause even with zero bytes remaining so llhttp
// can finish a request without a payload. Leave pipelined bytes queued.
static int parse(struct slot *p, struct evbuffer *in) {
    size_t n = evbuffer_get_length(in);
    if (!n) return 0;
    const char *at = (void *)evbuffer_pullup(in, -1);
    if (!at) return 503;
    for (;;) {
        llhttp_errno_t rc = llhttp_execute(&p->parser, at, n);
        if (rc != HPE_OK && rc != HPE_PAUSED) return p->too_large ? 413 : 400;
        size_t consumed = rc == HPE_OK ? n : (size_t)(llhttp_get_error_pos(&p->parser) - at);
        if (!p->headers) {
            p->head_size += consumed;
            if (p->head_size > HEAD) return 431;
        }
        if (rc == HPE_OK) {
            evbuffer_drain(in, evbuffer_get_length(in));
            return 0;
        }
        n -= consumed;
        if (p->headers) {
            if (!p->server->bound || p->server->active >= CAP) return 503;
            evbuffer_drain(in, evbuffer_get_length(in) - n);
            bufferevent_disable(p->bev, EV_READ);
            p->server->active++;
            p->id = ++serial;
            p->phase = READY;
            p->deadline = now() + 65;
            return 0;
        }
        int error = check_headers(p);
        if (error) return error;
        p->headers = 1;
        llhttp_resume(&p->parser);
        at += consumed;
    }
}
