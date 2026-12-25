#include <errno.h>
#include <fcntl.h>
#include <stdint.h>
#include <sys/stat.h>
#include <unistd.h>

// -2 distinguishes a missing default config from other read failures.
// The caller reserves one extra byte to detect oversized inputs.
int64_t hearth_settings_read(const char *path, uint8_t *out, size_t capacity) {
    int fd = open(path, O_RDONLY | O_NONBLOCK | O_CLOEXEC | O_NOCTTY);
    if (fd < 0) return errno == ENOENT ? -2 : -1;
    struct stat info;
    int64_t result = -1;
    if (fstat(fd, &info) == 0 && S_ISREG(info.st_mode)) {
        size_t used = 0;
        while (used < capacity) {
            ssize_t n = read(fd, out + used, capacity - used);
            if (n < 0 && errno == EINTR) continue;
            if (n <= 0) {
                if (n == 0) result = (int64_t)used;
                break;
            }
            used += (size_t)n;
        }
    }
    close(fd);
    return result;
}
