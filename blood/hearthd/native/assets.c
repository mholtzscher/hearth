#include <stdint.h>
#include <string.h>

struct asset {
    const char *path;
    const char *mime;
    const unsigned char *data;
    size_t size;
};

// BEGIN TEST DATA
static const struct asset assets[] = {
    {"agent/system_prompt.md", "text/plain", (const unsigned char *)"prompt", 6},
    {"agent/hearth-automations.md", "text/plain", (const unsigned char *)"skill", 5},
    {"agent/compose_view.schema.json", "text/plain", (const unsigned char *)"{}", 2},
    {"agent/propose_automation_changes.schema.json", "text/plain", (const unsigned char *)"{}", 2},
    {"mcp", "application/json", (const unsigned char *)"[]", 2},
    {"/docs", "text/html", (const unsigned char *)"<!doctype html><title>docs</title>", 34},
    {"/openapi.json", "application/openapi+json", (const unsigned char *)"{}", 2},
    {"/openapi-3.0.json", "application/openapi+json", (const unsigned char *)"{\"oas\":\"3.0\"}", 13},
    {"/openapi.yaml", "application/openapi+yaml", (const unsigned char *)"openapi: 3.1.0", 14},
    {"/openapi-3.0.yaml", "application/openapi+yaml", (const unsigned char *)"openapi: 3.0.0", 14},
    {"/schemas/AutomationDefinition.json", "application/json", (const unsigned char *)"{\"title\":\"AutomationDefinition\"}", 32},
    {"/schemas/ErrorModel.json", "application/json", (const unsigned char *)"{\"title\":\"ErrorModel\"}", 22},
};
// END TEST DATA

// A zero-capacity probe returns the exact size. The table never changes.
int64_t hearth_asset_read(const uint8_t *path, size_t n, int32_t mime,
                          uint8_t *out, size_t capacity) {
    for (size_t i = 0; i < sizeof assets / sizeof assets[0]; i++) {
        const struct asset *a = &assets[i];
        if (strlen(a->path) != n || memcmp(a->path, path, n)) continue;
        const void *src = mime ? (const void *)a->mime : (const void *)a->data;
        size_t size = mime ? strlen(a->mime) : a->size;
        if (size && capacity >= size) memcpy(out, src, size);
        return (int64_t)size;
    }
    return -1;
}
