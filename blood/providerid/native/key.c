#include <stddef.h>
#include <stdint.h>
#ifdef __APPLE__
#include <CommonCrypto/CommonDigest.h>
#elif defined(__linux__)
#include <openssl/evp.h>
#endif

int32_t hearth_providerid_key(const uint8_t *text, size_t len, uint8_t *out, size_t cap) {
    if (cap != 32) return 0;
#ifdef __APPLE__
    return len <= UINT32_MAX && CC_SHA256(text, (CC_LONG)len, out) != NULL;
#elif defined(__linux__)
    return EVP_Q_digest(NULL, "SHA256", NULL, text, len, out, NULL);
#else
#error Unsupported provider identity platform
#endif
}
