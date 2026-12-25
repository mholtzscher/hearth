#include <stdint.h>
#include <stdlib.h>
#ifdef __APPLE__
#include <CommonCrypto/CommonDigest.h>
#include <string.h>
#else
#include <openssl/crypto.h>
#include <openssl/sha.h>
#endif

void hearth_ecowitt_sha256(const uint8_t *data, size_t len, uint8_t *out, size_t capacity) {
    if (capacity != 32) abort();
#ifdef __APPLE__
    if (len > UINT32_MAX || !CC_SHA256(data, (CC_LONG)len, out)) abort();
#else
    if (!SHA256(data, len, out)) abort();
#endif
}

int32_t hearth_ecowitt_equal(const uint8_t *a, size_t n, const uint8_t *b, size_t m) {
    if (n != m) return 0;
#ifdef __APPLE__
    return timingsafe_bcmp(a, b, n) == 0;
#else
    return CRYPTO_memcmp(a, b, n) == 0;
#endif
}
