#include <stddef.h>
#include <stdint.h>
#ifdef __APPLE__
#include <CommonCrypto/CommonDigest.h>
#elif defined(__linux__)
#include <openssl/evp.h>
#else
#error Unsupported VeSync platform
#endif

int32_t hearth_vesync_terminal(const uint8_t *name, size_t len, uint8_t *out, size_t cap) {
    if (cap != 20) return 0;
#ifdef __APPLE__
    return len <= UINT32_MAX && CC_SHA1(name, (CC_LONG)len, out) != NULL;
#else
    return EVP_Q_digest(NULL, "SHA1", NULL, name, len, out, NULL);
#endif
}

// Required only for the legacy VeSync login field over HTTPS.
int32_t hearth_vesync_login(const uint8_t *password, size_t len, uint8_t *out, size_t cap) {
    if (cap != 16) return 0;
#ifdef __APPLE__
    return len <= UINT32_MAX && CC_MD5(password, (CC_LONG)len, out) != NULL;
#else
    return EVP_Q_digest(NULL, "MD5", NULL, password, len, out, NULL);
#endif
}
