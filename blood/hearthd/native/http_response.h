static const char *reason(int status) {
    switch (status) {
        case 200: return "OK";
        case 201: return "Created";
        case 202: return "Accepted";
        case 204: return "No Content";
        case 206: return "Partial Content";
        case 301: return "Moved Permanently";
        case 302: return "Found";
        case 304: return "Not Modified";
        case 307: return "Temporary Redirect";
        case 308: return "Permanent Redirect";
        case 400: return "Bad Request";
        case 401: return "Unauthorized";
        case 403: return "Forbidden";
        case 404: return "Not Found";
        case 405: return "Method Not Allowed";
        case 406: return "Not Acceptable";
        case 408: return "Request Timeout";
        case 409: return "Conflict";
        case 410: return "Gone";
        case 413: return "Request Entity Too Large";
        case 415: return "Unsupported Media Type";
        case 417: return "Expectation Failed";
        case 422: return "Unprocessable Entity";
        case 429: return "Too Many Requests";
        case 431: return "Request Header Fields Too Large";
        case 500: return "Internal Server Error";
        case 501: return "Not Implemented";
        case 502: return "Bad Gateway";
        case 503: return "Service Unavailable";
        case 504: return "Gateway Timeout";
        default: return "";
    }
}

static void finish(struct slot *p) {
    if (p->id) p->server->active--;
    p->id = 0;
    p->deadline = 0;
    p->phase = FLUSH;
    p->server->ending++;
    bufferevent_disable(p->bev, EV_READ);
    evbuffer_drain(p->body, evbuffer_get_length(p->body));
}

static int reply(struct slot *p, int status, int stream, const void *body, size_t n) {
    int sized = status != 204 && status != 304;
    p->suppress = !sized || p->method == 4;
    struct evbuffer *out = bufferevent_get_output(p->bev);
    if (evbuffer_add_printf(out, "HTTP/1.1 %d %s\r\nConnection: %s\r\n",
            status, reason(status), p->keep ? "keep-alive" : "close") < 0 ||
        evbuffer_add_buffer(out, p->response)) goto fail;
    if (stream && !p->suppress) {
        if (evbuffer_add_printf(out, "Transfer-Encoding: chunked\r\n") < 0) goto fail;
    } else if (sized && !stream && evbuffer_add_printf(out, "Content-Length: %zu\r\n", n) < 0) goto fail;
    if (evbuffer_add(out, "\r\n", 2)) goto fail;
    if (stream) {
        p->phase = STREAM;
        p->deadline = 0;
    } else {
        if (!p->suppress && n && evbuffer_add(out, body, n)) goto fail;
        finish(p);
    }
    return 0;
fail:
    drop(p);
    return -2;
}

static int agent_json(struct slot *p) {
    const char prefix[] = "/v1/agent/conversations/";
    const char suffix[] = "/messages/stream";
    const char *type = p->field[2];
    if (p->method != 2 || !type || strncasecmp(type, "application/json", 16) ||
        strncmp(p->text, prefix, sizeof(prefix) - 1)) return 0;
    type += 16;
    type += strspn(type, " \t");
    const char *id = p->text + sizeof(prefix) - 1;
    size_t len = strcspn(id, "/?");
    return (!*type || *type == ';') && len && strcspn(id + len, "?") == sizeof(suffix) - 1 &&
        !strncmp(id + len, suffix, sizeof(suffix) - 1);
}

static void refuse(struct slot *p, int status) {
    const char *body = "";
    const char *type = "text/plain; charset=utf-8";
    if (status == 413) {
        if (p->limit == MCP_INPUT) body = "request body exceeds 4194304 bytes\n";
        else if (agent_json(p)) {
            type = "application/json";
            body = "{\"error\":\"request body is too large\"}\n";
        } else body = "request body is too large\n";
    }
    if (evbuffer_add_printf(p->response, "Content-Type: %s\r\nX-Content-Type-Options: nosniff\r\n", type) < 0)
        drop(p);
    else reply(p, status, 0, body, strlen(body));
}

int hearth_http_header(uint64_t raw, uint64_t id, const char *key, const char *value) {
    struct slot *p = lookup((void *)raw, id);
    if (!p || p->phase != HELD) return -1;
    if (!*key || strspn(key, "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-") != strlen(key)
        || strpbrk(value, "\r\n") || !strcasecmp(key, "Transfer-Encoding")
        || (!strcasecmp(key, "Connection") && strcmp(value, "keep-alive")) || !strcasecmp(key, "Content-Length")) return -2;
    if (!strcasecmp(key, "Connection")) {
        p->keep = llhttp_should_keep_alive(&p->parser);
        return 0;
    }
    return evbuffer_add_printf(p->response, "%s: %s\r\n", key, value) < 0 ? -2 : 0;
}

int hearth_http_reply(uint64_t raw, uint64_t id, int status, int stream, const void *body, size_t n) {
    struct slot *p = lookup((void *)raw, id);
    if (!p || p->phase != HELD) return -1;
    if (status < 200 || status > 599) return -2;
    return reply(p, status, stream, body, n);
}

int hearth_http_managed(uint64_t raw, uint64_t id) {
    struct slot *p = lookup((void *)raw, id);
    if (!p || p->phase != HELD) return -1;
    int changed = p->deadline != 0;
    p->deadline = 0;
    return changed;
}

int hearth_http_drained(uint64_t raw, uint64_t id) {
    struct slot *p = lookup((void *)raw, id);
    return p ? !pending(p) : -1;
}

int hearth_http_chunk(uint64_t raw, uint64_t id, const void *body, size_t n) {
    struct slot *p = lookup((void *)raw, id);
    if (!p || p->phase != STREAM) return -1;
    if (pending(p)) return -3;
    if (!n || n > INPUT) return -2;
    if (p->suppress) return 0;
    struct evbuffer *out = bufferevent_get_output(p->bev);
    if (evbuffer_add_printf(out, "%zx\r\n", n) < 0 || evbuffer_add(out, body, n) ||
        evbuffer_add(out, "\r\n", 2)) {
        drop(p);
        return -2;
    }
    return 0;
}

int hearth_http_end(uint64_t raw, uint64_t id) {
    struct slot *p = lookup((void *)raw, id);
    if (!p || p->phase != STREAM) return -1;
    if (!p->suppress && bufferevent_write(p->bev, "0\r\n\r\n", 5)) {
        drop(p);
        return -2;
    }
    finish(p);
    if (!pending(p)) drop(p);
    return 0;
}
