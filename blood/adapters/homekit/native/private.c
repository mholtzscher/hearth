#include <dirent.h>
#include <errno.h>
#include <fcntl.h>
#include <limits.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/stat.h>
#include <unistd.h>

static const char file[] = "bridge.json";

static int directory(const uint8_t *raw, size_t len, int create) {
    char path[PATH_MAX];
    if (!len || len >= sizeof path || raw[0] != '/' || memchr(raw, 0, len)) return -1;
    memcpy(path, raw, len);
    while (len && path[len-1] == '/') len--;
    if (!len) return -1;
    path[len] = 0;
    for (char *p = path+1; ; p++) {
        if (*p && *p != '/') continue;
        char end = *p;
        *p = 0;
        if (!create) {
            struct stat st;
            if (lstat(path, &st) || !S_ISDIR(st.st_mode)) return -1;
        } else if (mkdir(path, 0700) && errno != EEXIST) return -1;
        if (!end) break;
        *p = '/';
    }
    int fd = open(path, O_RDONLY|O_DIRECTORY|O_NOFOLLOW|O_CLOEXEC);
    if (fd < 0) return -1;
    struct stat st;
    if (!fstat(fd, &st) && st.st_uid == geteuid() && (st.st_mode & 07777) == 0700) return fd;
    close(fd);
    return -1;
}

static int staging(const char *name) {
    if (strncmp(name, ".bridge-", 8)) return 0;
    const char *p = name + 8;
    if (*p < '0' || *p > '9') return 0;
    while (*p >= '0' && *p <= '9') p++;
    if (*p++ != '-') return 0;
    if (*p < '0' || *p > '9') return 0;
    while (*p >= '0' && *p <= '9') p++;
    return !strcmp(p, ".tmp");
}

static int empty(int dir) {
    int fd = dup(dir);
    if (fd < 0) return 0;
    DIR *entries = fdopendir(fd);
    if (!entries) { close(fd); return 0; }
    errno = 0;
    struct dirent *entry;
    int ok = 1;
    for (;;) {
        entry = readdir(entries);
        if (!entry) {
            if (errno) ok = 0;
            break;
        }
        if (!strcmp(entry->d_name, ".") || !strcmp(entry->d_name, "..")) continue;
        if (staging(entry->d_name)) continue;
        ok = 0;
        break;
    }
    closedir(entries);
    return ok;
}

// Zero is reserved for an entirely new store. Never regenerate over orphaned HAP data.
static int64_t load(int dir, uint8_t *out, size_t cap) {
    struct stat st;
    if (fstatat(dir, file, &st, AT_SYMLINK_NOFOLLOW))
        return errno == ENOENT && empty(dir) ? 0 : -1;
    if (!S_ISREG(st.st_mode)) return -1;
    int fd = openat(dir, file, O_RDONLY|O_NONBLOCK|O_NOFOLLOW|O_CLOEXEC);
    if (fd < 0) return -1;
    int64_t result = -1;
    if (fstat(fd, &st) || !S_ISREG(st.st_mode) || st.st_nlink != 1 ||
        st.st_uid != geteuid() || (st.st_mode & 07777) != 0600 ||
        st.st_size <= 0 || st.st_size > 16777216) goto done;
    if (cap) {
        if (cap != (size_t)st.st_size) goto done;
        while (cap) {
            ssize_t n = read(fd, out, cap);
            if (n <= 0) goto done;
            out += n;
            cap -= n;
        }
        uint8_t extra;
        if (read(fd, &extra, 1)) goto done;
    }
    result = st.st_size;
done:
    close(fd);
    return result;
}

int64_t hearth_bridge_read(const uint8_t *path, size_t len, uint8_t *out, size_t cap) {
    int dir = directory(path, len, 1);
    if (dir < 0) return -1;
    int64_t result = load(dir, out, cap);
    close(dir);
    return result;
}

static int matches(int dir, const uint8_t *old, size_t before) {
    uint8_t *current = malloc(before ? before : 1);
    int ok = current && load(dir, current, before) == (int64_t)before &&
             (!before || !memcmp(current, old, before));
    free(current);
    return ok;
}

// Single writer. Refuse stale snapshots, including a missing or replaced file.
int32_t hearth_bridge_write(const uint8_t *path, size_t len, const uint8_t *old, size_t before,
                            const uint8_t *data, size_t size, uint64_t fresh_epoch) {
    if (!size || size > 16777216) return -1;
    int dir = directory(path, len, 1);
    if (dir < 0) return -1;
    int result = -1;
    if (!matches(dir, old, before)) goto done;
    if (fresh_epoch) {
        char name[32];
        struct stat st;
        snprintf(name, sizeof name, "hap-%llu", (unsigned long long)fresh_epoch);
        if (!fstatat(dir, name, &st, AT_SYMLINK_NOFOLLOW) || errno != ENOENT) goto done;
    }
    // Ignore abandoned staging files from interrupted replacements.
    char tmp[48];
    int fd = -1;
    for (int i = 0; i < 100; i++) {
        snprintf(tmp, sizeof tmp, ".bridge-%ld-%d.tmp", (long)getpid(), i);
        fd = openat(dir, tmp, O_WRONLY|O_CREAT|O_EXCL|O_CLOEXEC, 0600);
        if (fd >= 0 || errno != EEXIST) break;
    }
    if (fd < 0) goto done;
    while (size) {
        ssize_t n = write(fd, data, size);
        if (n <= 0) break;
        data += n;
        size -= n;
    }
    int ok = !size && !fchmod(fd, 0600) && !fsync(fd);
    if (close(fd) || !ok || renameat(dir, tmp, dir, file)) unlinkat(dir, tmp, 0);
    else result = fsync(dir) ? 1 : 0;
done:
    close(dir);
    return result;
}

static int retired(const char *name, uint64_t active) {
    if (!strcmp(name, "hap")) return active != 0;
    if (strncmp(name, "hap-", 4) || name[4] < '1' || name[4] > '9') return 0;
    uint64_t epoch = 0;
    for (const char *p = name + 4; *p; p++) {
        if (*p < '0' || *p > '9') return 0;
        unsigned digit = *p - '0';
        if (epoch > (UINT64_MAX - digit) / 10) return 0;
        epoch = epoch * 10 + digit;
    }
    return epoch < active;
}

// Each generation owns a flat directory. unlinkat never descends into a child.
static int remove_generation(int root, const char *name) {
    struct stat st;
    if (fstatat(root, name, &st, AT_SYMLINK_NOFOLLOW)) return -1;
    if (S_ISLNK(st.st_mode)) return unlinkat(root, name, 0);
    int fd = openat(root, name, O_RDONLY|O_DIRECTORY|O_NOFOLLOW|O_CLOEXEC);
    if (fd < 0) return -1;
    DIR *files = fdopendir(fd);
    if (!files) { close(fd); return -1; }
    int result = -1;
    if (fstat(fd, &st) || st.st_uid != geteuid() || (st.st_mode & 07777) != 0700) goto done;
    for (;;) {
        errno = 0;
        struct dirent *entry = readdir(files);
        if (!entry) {
            if (!errno) result = unlinkat(root, name, AT_REMOVEDIR);
            break;
        }
        const char *key = entry->d_name;
        if (!strcmp(key, ".") || !strcmp(key, "..")) continue;
        if (unlinkat(fd, key, 0)) break;
    }
done:
    closedir(files);
    return result;
}

int32_t hearth_bridge_clean(const uint8_t *path, size_t len, const uint8_t *old, size_t before,
                            uint64_t active) {
    int dir = directory(path, len, 0);
    if (dir < 0) return -1;
    DIR *entries = fdopendir(dir);
    if (!entries) { close(dir); return -1; }
    int result = -1;
    if (before && matches(dir, old, before)) {
        for (;;) {
            errno = 0;
            struct dirent *entry = readdir(entries);
            if (!entry) {
                if (!errno) result = 0;
                break;
            }
            if (retired(entry->d_name, active) && remove_generation(dir, entry->d_name)) break;
        }
    }
    closedir(entries);
    return result;
}
