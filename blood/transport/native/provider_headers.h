typedef struct { const char *data; size_t len; } Field;
typedef struct { Field agent, key, brand, country, version, token; } ProviderHeaders;

// Only fixed header names reach curl. Values cannot introduce control bytes.
static int field(Request *r, const char *name, Field value) {
    char line[8192 + 64];
    size_t prefix = strlen(name);
    if (!value.len || value.len > 8192 || prefix >= 64) return 0;
    for (size_t i = 0; i < value.len; ++i) {
        unsigned char ch = value.data[i];
        if (ch < 32 || ch > 126) return 0;
    }
    memcpy(line, name, prefix);
    memcpy(line + prefix, value.data, value.len);
    line[prefix + value.len] = 0;
    return append(r, line);
}

static int provider_headers(Request *r, uint64_t method, const ProviderHeaders *h) {
    if (method == PUBNUB) return 1;
    if (method == VESYNC)
        return append(r, "Content-Type: application/json; charset=UTF-8") &&
               (!h->agent.len || field(r, "User-Agent: ", h->agent));
    if (!append(r, "Content-Type: application/json")) return 0;
    if (method == MUSIC) return 1;
    r->august = 1;
    return field(r, "X-August-Api-Key: ", h->key) &&
           field(r, "X-Kease-Api-Key: ", h->key) &&
           field(r, "X-August-Branding: ", h->brand) &&
           field(r, "X-August-Country: ", h->country) &&
           field(r, "Accept-Version: ", h->version) &&
           field(r, "User-Agent: ", h->agent) &&
           (method != AUGUST_GET || append(r, "Content-Length: 0")) &&
           (h->token.len ? field(r, "X-August-Access-Token: ", h->token) :
            method == AUGUST_POST && append(r, "X-August-Access-Token;"));
}
