#include <stddef.h>
#include <stdint.h>

#if defined(__APPLE__)
#include <CommonCrypto/CommonDigest.h>
#elif defined(__linux__)
#include <openssl/evp.h>
#else
#error Unsupported digest platform
#endif

int hearth_sha256_hex(const uint8_t *bytes, size_t n, uint8_t *out, size_t capacity) {
    uint8_t digest[32];
    if (capacity != 64) return 0;
    if (!n) bytes = (const uint8_t *)"";
#if defined(__APPLE__)
    // CommonCrypto accepts only 32-bit lengths per call.
    CC_SHA256_CTX ctx;
    if (!CC_SHA256_Init(&ctx)) return 0;
    while (n) {
        CC_LONG chunk = n > UINT32_MAX ? UINT32_MAX : (CC_LONG)n;
        if (!CC_SHA256_Update(&ctx, bytes, chunk)) return 0;
        bytes += chunk;
        n -= chunk;
    }
    if (!CC_SHA256_Final(digest, &ctx)) return 0;
#elif defined(__linux__)
    size_t len;
    if (!EVP_Q_digest(NULL, "SHA256", NULL, bytes, n, digest, &len) || len != sizeof digest) return 0;
#endif
    static const char hex[] = "0123456789abcdef";
    for (size_t i = 0; i < sizeof digest; i++) {
        out[2 * i] = hex[digest[i] >> 4];
        out[2 * i + 1] = hex[digest[i] & 15];
    }
    return 1;
}
