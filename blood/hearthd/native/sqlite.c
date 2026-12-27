#include <dirent.h>
#include <errno.h>
#include <fcntl.h>
#include <sqlite3.h>
#include <stdint.h>
#include <stdlib.h>
#include <string.h>
#include <sys/stat.h>
#include <unistd.h>
#include <time.h>

struct read_probe {
    int (*check)(void *);
    void *context;
};

int hearth_sqlite_watch(uint64_t db, uint64_t raw) {
    const struct read_probe *probe = (void *)raw;
    if (!probe || !probe->check) {
        sqlite3_progress_handler((sqlite3 *)db, 0, NULL, NULL);
        return 0;
    }
    sqlite3_progress_handler((sqlite3 *)db, 256, probe->check, probe->context);
    return 1;
}

struct write_budget {
    uint64_t start, remaining;
};

static uint64_t monotonic_ns(void) {
    struct timespec now;
    if (clock_gettime(CLOCK_MONOTONIC, &now)) return UINT64_MAX;
    return (uint64_t)now.tv_sec * 1000000000ULL + now.tv_nsec;
}

static int expired(void *context) {
    const struct write_budget *budget = context;
    uint64_t now = monotonic_ns();
    return now == UINT64_MAX || now - budget->start >= budget->remaining;
}

// SQLite borrows this allocation until the owning Database removes the handler.
int hearth_sqlite_arm(uint64_t db, uint64_t remaining, uint64_t *out) {
    uint64_t start = monotonic_ns();
    if (start == UINT64_MAX) return SQLITE_ERROR;
    struct write_budget *budget = sqlite3_malloc(sizeof(*budget));
    if (!budget) return SQLITE_NOMEM;
    *budget = (struct write_budget){start, remaining};
    sqlite3_progress_handler((sqlite3 *)db, 256, expired, budget);
    *out = (uintptr_t)budget;
    return SQLITE_OK;
}

int hearth_sqlite_expired(uint64_t budget) {
    return expired((void *)budget);
}

void hearth_sqlite_disarm(uint64_t db, uint64_t budget) {
    sqlite3_progress_handler((sqlite3 *)db, 0, NULL, NULL);
    sqlite3_free((void *)budget);
}

int hearth_sqlite_create(const char *path) {
    int fd = open(path, O_WRONLY | O_CREAT | O_EXCL, 0600);
    if (fd < 0) return errno;
    return close(fd) == 0 ? 0 : errno;
}

int hearth_sqlite_open(const char *path, int writable, uint64_t *out) {
    sqlite3 *db = NULL;
    int flags = writable ? SQLITE_OPEN_READWRITE : SQLITE_OPEN_READONLY;
    int rc = sqlite3_open_v2(path, &db, flags, NULL);
    if (!rc && writable && sqlite3_db_readonly(db, "main")) rc = SQLITE_READONLY;
    if (rc) {
        sqlite3_close(db);
        *out = 0;
        return rc;
    }
    *out = (uintptr_t)db;
    return SQLITE_OK;
}

// Only startup recognition may assume a stopped database. Get SQLite's
// canonical paths before reading the schema or opening the WAL.
int hearth_sqlite_open_recognition(const char *path, uint64_t *out) {
    int rc = hearth_sqlite_open(path, 0, out);
    if (rc) return rc;
    sqlite3 *db = (sqlite3 *)*out;
    const char *name = sqlite3_db_filename(db, "main");
    const char *sidecars[] = {sqlite3_filename_wal(name), sqlite3_filename_journal(name)};
    struct stat info;
    for (size_t i = 0; i < 2; i++) {
        // Keep the ordinary reader for recovery and committed WAL frames.
        if (stat(sidecars[i], &info) == 0) return SQLITE_OK;
        if (errno != ENOENT) {
            sqlite3_close(db);
            *out = 0;
            return SQLITE_IOERR;
        }
    }

    // Immutable reads avoid creating sidecars for a clean WAL-mode checkpoint.
    // Encode path bytes so only our own query can set SQLite URI parameters.
    static const char hex[] = "0123456789ABCDEF";
    char *uri = sqlite3_malloc64(3 * strlen(name) + sizeof("file:?immutable=1"));
    *out = 0;
    if (!uri) {
        sqlite3_close(db);
        return SQLITE_NOMEM;
    }
    strcpy(uri, "file:");
    char *p = uri + 5;
    for (const unsigned char *s = (const unsigned char *)name; *s; s++) {
        if (*s == '/' || (*s >= 'a' && *s <= 'z') || (*s >= 'A' && *s <= 'Z') ||
            (*s >= '0' && *s <= '9') || strchr("-._~", *s)) {
            *p++ = *s;
        } else {
            *p++ = '%';
            *p++ = hex[*s >> 4];
            *p++ = hex[*s & 15];
        }
    }
    strcpy(p, "?immutable=1");
    sqlite3_close(db);
    rc = sqlite3_open_v2(uri, &db, SQLITE_OPEN_READONLY | SQLITE_OPEN_URI, NULL);
    sqlite3_free(uri);
    if (rc) {
        sqlite3_close(db);
        return rc;
    }
    *out = (uintptr_t)db;
    return SQLITE_OK;
}

int hearth_sqlite_close(uint64_t db) {
    return sqlite3_close((sqlite3 *)db);
}

int hearth_sqlite_autocommit(uint64_t db) {
    return sqlite3_get_autocommit((sqlite3 *)db);
}

int hearth_sqlite_batch(uint64_t db, const char *sql) {
    return sqlite3_exec((sqlite3 *)db, sql, NULL, NULL, NULL);
}

int hearth_sqlite_prepare(uint64_t db, const char *sql, uint64_t *out) {
    sqlite3_stmt *stmt = NULL;
    const char *tail;
    int rc = sqlite3_prepare_v2((sqlite3 *)db, sql, -1, &stmt, &tail);
    if (!rc && (!stmt || tail[strspn(tail, " \r\n\t")])) rc = SQLITE_MISUSE;
    if (rc) {
        sqlite3_finalize(stmt);
        *out = 0;
        return rc;
    }
    *out = (uintptr_t)stmt;
    return SQLITE_OK;
}

int hearth_sqlite_parameters(uint64_t s) { return sqlite3_bind_parameter_count((sqlite3_stmt *)s); }
int hearth_sqlite_null(uint64_t s, int i) { return sqlite3_bind_null((sqlite3_stmt *)s, i); }
int hearth_sqlite_integer(uint64_t s, int i, int64_t v) { return sqlite3_bind_int64((sqlite3_stmt *)s, i, v); }
int hearth_sqlite_real(uint64_t s, int i, double v) { return sqlite3_bind_double((sqlite3_stmt *)s, i, v); }
int hearth_sqlite_blob(uint64_t s, int i, const void *v, size_t n) {
    return sqlite3_bind_blob64((sqlite3_stmt *)s, i, n ? v : "", n, SQLITE_TRANSIENT);
}
int hearth_sqlite_text(uint64_t s, int i, const char *v, size_t n) {
    return sqlite3_bind_text64((sqlite3_stmt *)s, i, n ? v : "", n, SQLITE_TRANSIENT, SQLITE_UTF8);
}

int hearth_sqlite_step(uint64_t s) { return sqlite3_step((sqlite3_stmt *)s); }
int hearth_sqlite_columns(uint64_t s) { return sqlite3_column_count((sqlite3_stmt *)s); }
int hearth_sqlite_type(uint64_t s, int i) { return sqlite3_column_type((sqlite3_stmt *)s, i); }
int64_t hearth_sqlite_read_integer(uint64_t s, int i) { return sqlite3_column_int64((sqlite3_stmt *)s, i); }
double hearth_sqlite_read_real(uint64_t s, int i) { return sqlite3_column_double((sqlite3_stmt *)s, i); }
int hearth_sqlite_bytes(uint64_t s, int i) { return sqlite3_column_bytes((sqlite3_stmt *)s, i); }
int hearth_sqlite_read_text(uint64_t s, int i, unsigned char *out, size_t n) {
    sqlite3_stmt *stmt = (sqlite3_stmt *)s;
    const unsigned char *text = sqlite3_column_text(stmt, i);
    if (!text) return SQLITE_NOMEM;
    if (n != (size_t)sqlite3_column_bytes(stmt, i)) return SQLITE_RANGE;
    if (n) memcpy(out, text, n);
    return SQLITE_OK;
}

int hearth_sqlite_read_blob(uint64_t s, int i, unsigned char *out, size_t n) {
    sqlite3_stmt *stmt = (sqlite3_stmt *)s;
    const void *blob = sqlite3_column_blob(stmt, i);
    if (n && !blob) return SQLITE_NOMEM;
    if (n != (size_t)sqlite3_column_bytes(stmt, i)) return SQLITE_RANGE;
    if (n) memcpy(out, blob, n);
    return SQLITE_OK;
}

int hearth_sqlite_finalize(uint64_t s) { return sqlite3_finalize((sqlite3_stmt *)s); }

// Offline conversion owns one private scratch directory beside the target.
// Status is zero/positive length on success. Failures encode refused input as
// -1, filesystem errno as -1000-errno, and SQLite results as -2000-result.
enum { OFFLINE_INVALID = -1, OFFLINE_ERRNO_BASE = 1000, OFFLINE_SQLITE_BASE = 2000 };

static int32_t offline_errno(int code) {
    return -OFFLINE_ERRNO_BASE - (code ? code : EIO);
}

static int32_t offline_errno_current(void) {
    return offline_errno(errno);
}

static int32_t offline_sqlite_code(int rc) {
    return rc == SQLITE_LOCKED ? SQLITE_BUSY : rc;
}

static int32_t offline_encode(int32_t status) {
    if (status <= 0) return status;
    return -OFFLINE_SQLITE_BASE - status;
}

static int32_t offline_valid_path(const char *path) {
    if (!path || !*path || !strcmp(path, ":memory:") || !strncmp(path, "file:", 5))
        return OFFLINE_INVALID;
    size_t len = strlen(path);
    if (path[len - 1] == '/') return OFFLINE_INVALID;
    const char *base = strrchr(path, '/');
    base = base ? base + 1 : path;
    if (!*base || !strcmp(base, ".") || !strcmp(base, "..")) return OFFLINE_INVALID;
    return 0;
}

static char *offline_join(const char *directory, const char *name) {
    size_t d = strlen(directory), n = strlen(name);
    int sep = d && directory[d - 1] != '/';
    if (d > SIZE_MAX - n - (size_t)sep - 1) return NULL;
    char *out = malloc(d + (size_t)sep + n + 1);
    if (!out) return NULL;
    memcpy(out, directory, d);
    if (sep) out[d++] = '/';
    memcpy(out + d, name, n + 1);
    return out;
}

static char *offline_suffix(const char *base, const char *suffix) {
    size_t b = strlen(base), s = strlen(suffix);
    if (b > SIZE_MAX - s - 1) return NULL;
    char *out = malloc(b + s + 1);
    if (!out) return NULL;
    memcpy(out, base, b);
    memcpy(out + b, suffix, s + 1);
    return out;
}

static int32_t offline_parent(const char *path, char **out) {
    const char *slash = strrchr(path, '/');
    if (!slash) {
        char *parent = malloc(2);
        if (!parent) return offline_errno(ENOMEM);
        memcpy(parent, ".", 2);
        *out = parent;
        return 0;
    }
    size_t len = slash == path ? 1 : (size_t)(slash - path);
    char *parent = malloc(len + 1);
    if (!parent) return offline_errno(ENOMEM);
    memcpy(parent, path, len);
    parent[len] = 0;
    *out = parent;
    return 0;
}

static int offline_scratch_name(const char *path) {
    if (!path) return 0;
    static const char prefix[] = ".hearth-offline-copy-";
    const char *base = strrchr(path, '/');
    base = base ? base + 1 : path;
    return strlen(base) == sizeof(prefix) - 1 + 6 &&
           !memcmp(base, prefix, sizeof(prefix) - 1);
}

static int offline_open_private_dir(const char *path, int *out) {
    int fd = open(path, O_RDONLY | O_DIRECTORY | O_NOFOLLOW | O_CLOEXEC);
    if (fd < 0) return -1;
    struct stat st;
    if (fstat(fd, &st) || !S_ISDIR(st.st_mode) || st.st_uid != geteuid() ||
        (st.st_mode & 07777) != 0700) {
        close(fd);
        errno = EACCES;
        return -1;
    }
    *out = fd;
    return 0;
}

static int32_t offline_optional_stat(const char *path, struct stat *st, int *exists) {
    if (!lstat(path, st)) {
        *exists = 1;
        return 0;
    }
    if (errno == ENOENT) {
        *exists = 0;
        return 0;
    }
    return offline_errno_current();
}

static int32_t offline_sidecar_stat(const char *base, const char *suffix,
                                    struct stat *st, int *exists) {
    char *path = offline_suffix(base, suffix);
    if (!path) return offline_errno(ENOMEM);
    int32_t status = offline_optional_stat(path, st, exists);
    free(path);
    return status;
}

static int32_t offline_absent(const char *path) {
    struct stat st;
    if (!lstat(path, &st)) return offline_errno(EEXIST);
    if (errno == ENOENT) return 0;
    return offline_errno_current();
}

static int32_t offline_target_check(const char *target) {
    int32_t status = offline_absent(target);
    if (status) return status;
    static const char *const suffixes[] = {"-wal", "-shm", "-journal"};
    for (size_t i = 0; i < sizeof suffixes / sizeof suffixes[0]; i++) {
        char *path = offline_suffix(target, suffixes[i]);
        if (!path) return offline_errno(ENOMEM);
        status = offline_absent(path);
        free(path);
        if (status) return status;
    }
    return 0;
}

static int32_t offline_check_source(const char *source) {
    struct stat st;
    if (lstat(source, &st)) return offline_errno_current();
    if (!S_ISREG(st.st_mode)) return OFFLINE_INVALID;
    int exists = 0;
    int32_t status = offline_sidecar_stat(source, "-journal", &st, &exists);
    if (status) return status;
    if (exists && (!S_ISREG(st.st_mode) || st.st_size > 0)) return OFFLINE_INVALID;
    status = offline_sidecar_stat(source, "-wal", &st, &exists);
    if (status) return status;
    if (exists && !S_ISREG(st.st_mode)) return OFFLINE_INVALID;
    return 0;
}

// Returns 0 when copied, 1 when an optional source is absent, or a failure.
static int32_t offline_copy_file(const char *source, int dirfd, const char *name, int required) {
    int sfd = open(source, O_RDONLY | O_CLOEXEC | O_NOFOLLOW | O_NONBLOCK);
    if (sfd < 0) {
        if (!required && errno == ENOENT) return 1;
        return offline_errno_current();
    }
    struct stat st;
    if (fstat(sfd, &st)) {
        int err = errno;
        close(sfd);
        return offline_errno(err);
    }
    if (!S_ISREG(st.st_mode)) {
        close(sfd);
        return OFFLINE_INVALID;
    }
    int dfd = openat(dirfd, name, O_WRONLY | O_CREAT | O_EXCL | O_CLOEXEC, 0600);
    if (dfd < 0) {
        int err = errno;
        close(sfd);
        return offline_errno(err);
    }
    int err = 0;
    if (fchmod(dfd, 0600)) err = errno;
    char buffer[65536];
    while (!err) {
        ssize_t n = read(sfd, buffer, sizeof buffer);
        if (n == 0) break;
        if (n < 0) {
            if (errno == EINTR) continue;
            err = errno;
            break;
        }
        const char *p = buffer;
        size_t left = (size_t)n;
        while (left) {
            ssize_t written = write(dfd, p, left);
            if (written < 0) {
                if (errno == EINTR) continue;
                err = errno;
                break;
            }
            if (!written) {
                err = EIO;
                break;
            }
            p += written;
            left -= (size_t)written;
        }
    }
    if (close(dfd) && !err) err = errno;
    if (close(sfd) && !err) err = errno;
    return err ? offline_errno(err) : 0;
}

static int32_t offline_open_db(const char *path, sqlite3 **out) {
    sqlite3 *db = NULL;
    int rc = sqlite3_open_v2(path, &db, SQLITE_OPEN_READWRITE, NULL);
    if (rc != SQLITE_OK) {
        if (db) {
            int closed = sqlite3_close(db);
            if (closed != SQLITE_OK) sqlite3_close_v2(db);
        }
        *out = NULL;
        return rc;
    }
    sqlite3_busy_timeout(db, 0);
    *out = db;
    return SQLITE_OK;
}

static int32_t offline_close_db(sqlite3 *db, int32_t primary) {
    if (!db) return primary;
    int rc = sqlite3_close(db);
    if (rc != SQLITE_OK) {
        sqlite3_close_v2(db);
        if (!primary) primary = rc;
    }
    return primary;
}

static int32_t offline_claim(sqlite3 *db) {
    int rc = sqlite3_exec(db, "PRAGMA locking_mode=EXCLUSIVE; BEGIN IMMEDIATE; ROLLBACK",
                          NULL, NULL, NULL);
    return rc == SQLITE_OK ? SQLITE_OK : offline_sqlite_code(rc);
}

static int32_t offline_checkpoint(sqlite3 *db) {
    sqlite3_stmt *stmt = NULL;
    int rc = sqlite3_prepare_v2(db, "PRAGMA wal_checkpoint(TRUNCATE)", -1, &stmt, NULL);
    if (rc != SQLITE_OK) return rc;
    int32_t status = 0;
    rc = sqlite3_step(stmt);
    if (rc != SQLITE_ROW) {
        status = rc == SQLITE_DONE ? SQLITE_ERROR : rc;
    } else {
        if (sqlite3_column_int(stmt, 0)) status = SQLITE_BUSY;
        rc = sqlite3_step(stmt);
        if (!status && rc != SQLITE_DONE) status = rc == SQLITE_ROW ? SQLITE_ERROR : rc;
    }
    int finalized = sqlite3_finalize(stmt);
    if (!status && finalized != SQLITE_OK) status = finalized;
    return status;
}

static int32_t offline_integrity(sqlite3 *db) {
    sqlite3_stmt *stmt = NULL;
    int rc = sqlite3_prepare_v2(db, "PRAGMA integrity_check", -1, &stmt, NULL);
    if (rc != SQLITE_OK) return rc;
    int32_t status = 0;
    rc = sqlite3_step(stmt);
    if (rc != SQLITE_ROW) {
        status = rc == SQLITE_DONE ? SQLITE_CORRUPT : rc;
    } else {
        const unsigned char *text = sqlite3_column_text(stmt, 0);
        int bytes = sqlite3_column_bytes(stmt, 0);
        if (!text || bytes != 2 || memcmp(text, "ok", 2)) {
            status = SQLITE_CORRUPT;
        } else {
            rc = sqlite3_step(stmt);
            if (rc != SQLITE_DONE) status = rc == SQLITE_ROW ? SQLITE_CORRUPT : rc;
        }
    }
    int finalized = sqlite3_finalize(stmt);
    if (!status && finalized != SQLITE_OK) status = finalized;
    return status;
}

static int32_t offline_foreign_keys(sqlite3 *db) {
    sqlite3_stmt *stmt = NULL;
    int rc = sqlite3_prepare_v2(db, "PRAGMA foreign_key_check", -1, &stmt, NULL);
    if (rc != SQLITE_OK) return rc;
    int32_t status = 0;
    rc = sqlite3_step(stmt);
    if (rc == SQLITE_ROW) status = SQLITE_CORRUPT;
    else if (rc != SQLITE_DONE) status = rc;
    int finalized = sqlite3_finalize(stmt);
    if (!status && finalized != SQLITE_OK) status = finalized;
    return status;
}

static int32_t offline_schema_read(sqlite3 *db) {
    sqlite3_stmt *stmt = NULL;
    int rc = sqlite3_prepare_v2(db, "SELECT count(*) FROM sqlite_schema", -1, &stmt, NULL);
    if (rc != SQLITE_OK) return rc;
    int32_t status = 0;
    rc = sqlite3_step(stmt);
    if (rc != SQLITE_ROW) status = rc == SQLITE_DONE ? SQLITE_CORRUPT : rc;
    int finalized = sqlite3_finalize(stmt);
    if (!status && finalized != SQLITE_OK) status = finalized;
    return status;
}

static int32_t offline_schema_present(sqlite3 *db) {
    sqlite3_stmt *stmt = NULL;
    int rc = sqlite3_prepare_v2(db, "SELECT count(*) FROM sqlite_schema", -1, &stmt, NULL);
    if (rc != SQLITE_OK) return rc;
    int32_t status = 0;
    rc = sqlite3_step(stmt);
    if (rc != SQLITE_ROW) status = rc == SQLITE_DONE ? SQLITE_CORRUPT : rc;
    else if (sqlite3_column_int64(stmt, 0) <= 0) status = SQLITE_CORRUPT;
    if (!status) {
        rc = sqlite3_step(stmt);
        if (rc != SQLITE_DONE) status = rc == SQLITE_ROW ? SQLITE_CORRUPT : rc;
    }
    int finalized = sqlite3_finalize(stmt);
    if (!status && finalized != SQLITE_OK) status = finalized;
    return status;
}

static int32_t offline_delete_mode(sqlite3 *db) {
    sqlite3_stmt *stmt = NULL;
    int rc = sqlite3_prepare_v2(db, "PRAGMA journal_mode=DELETE", -1, &stmt, NULL);
    if (rc != SQLITE_OK) return rc;
    int32_t status = 0;
    rc = sqlite3_step(stmt);
    if (rc != SQLITE_ROW) {
        status = rc == SQLITE_DONE ? SQLITE_ERROR : rc;
    } else {
        const unsigned char *text = sqlite3_column_text(stmt, 0);
        int bytes = sqlite3_column_bytes(stmt, 0);
        if (!text || bytes != 6 || memcmp(text, "delete", 6)) {
            status = SQLITE_ERROR;
        } else {
            rc = sqlite3_step(stmt);
            if (rc != SQLITE_DONE) status = rc == SQLITE_ROW ? SQLITE_ERROR : rc;
        }
    }
    int finalized = sqlite3_finalize(stmt);
    if (!status && finalized != SQLITE_OK) status = finalized;
    return status;
}

static int32_t offline_create_file(int dirfd, const char *name) {
    int fd = openat(dirfd, name, O_WRONLY | O_CREAT | O_EXCL | O_CLOEXEC, 0600);
    if (fd < 0) return offline_errno_current();
    int err = 0;
    if (fchmod(fd, 0600)) err = errno;
    if (close(fd) && !err) err = errno;
    return err ? offline_errno(err) : 0;
}

static int32_t offline_backup(const char *scratch, int dirfd) {
    char *source_path = offline_join(scratch, "source.db");
    char *backup_path = offline_join(scratch, "legacy.db");
    if (!source_path || !backup_path) {
        free(source_path);
        free(backup_path);
        return offline_errno(ENOMEM);
    }
    sqlite3 *source = NULL, *backup_db = NULL;
    sqlite3_backup *backup = NULL;
    int32_t status = offline_create_file(dirfd, "legacy.db");
    if (!status) status = offline_open_db(source_path, &source);
    if (!status) status = offline_checkpoint(source);
    if (!status) status = offline_schema_read(source);
    if (!status) status = offline_open_db(backup_path, &backup_db);
    if (!status) {
        backup = sqlite3_backup_init(backup_db, "main", source, "main");
        if (!backup) {
            int rc = sqlite3_errcode(backup_db);
            status = rc ? rc : SQLITE_ERROR;
        }
    }
    if (!status && backup) {
        int rc = sqlite3_backup_step(backup, -1);
        if (rc != SQLITE_DONE) status = offline_sqlite_code(rc ? rc : SQLITE_ERROR);
    }
    if (backup) {
        int rc = sqlite3_backup_finish(backup);
        if (!status && rc != SQLITE_OK) status = offline_sqlite_code(rc);
    }
    if (!status) status = offline_delete_mode(backup_db);
    status = offline_close_db(backup_db, status);
    status = offline_close_db(source, status);
    free(backup_path);
    free(source_path);
    return status;
}

static int32_t offline_clean_entries(int dirfd) {
    int scan = dup(dirfd);
    if (scan < 0) return offline_errno_current();
    DIR *entries = fdopendir(scan);
    if (!entries) {
        int err = errno;
        close(scan);
        return offline_errno(err);
    }
    int err = 0;
    for (;;) {
        errno = 0;
        struct dirent *entry = readdir(entries);
        if (!entry) {
            if (errno) err = errno;
            break;
        }
        if (!strcmp(entry->d_name, ".") || !strcmp(entry->d_name, "..")) continue;
        if (unlinkat(dirfd, entry->d_name, 0)) {
            err = errno;
            break;
        }
    }
    if (closedir(entries) && !err) err = errno;
    return err ? offline_errno(err) : 0;
}

static int32_t offline_remove_scratch(const char *scratch) {
    if (!offline_scratch_name(scratch)) return OFFLINE_INVALID;
    struct stat st;
    if (lstat(scratch, &st)) {
        if (errno == ENOENT) return 0;
        return offline_errno_current();
    }
    if (!S_ISDIR(st.st_mode)) return OFFLINE_INVALID;
    int dirfd;
    if (offline_open_private_dir(scratch, &dirfd)) return offline_errno_current();
    int32_t status = offline_clean_entries(dirfd);
    if (close(dirfd) && !status) status = offline_errno_current();
    if (!status && rmdir(scratch) && errno != ENOENT) status = offline_errno_current();
    return status;
}

int32_t hearth_sqlite_offline_prepare(const char *source, const char *target,
                                      uint8_t *out, size_t capacity) {
    if (!out || !capacity) return OFFLINE_INVALID;
    int32_t status = offline_valid_path(source);
    if (status) return status;
    status = offline_valid_path(target);
    if (status) return status;
    status = offline_check_source(source);
    if (status) return status;
    status = offline_target_check(target);
    if (status) return status;

    char *parent = NULL;
    status = offline_parent(target, &parent);
    if (status) return status;
    char *scratch = offline_join(parent, ".hearth-offline-copy-XXXXXX");
    free(parent);
    if (!scratch) return offline_errno(ENOMEM);
    if (strlen(scratch) + 1 > capacity) {
        free(scratch);
        return offline_errno(ENAMETOOLONG);
    }
    if (!mkdtemp(scratch)) {
        int err = errno;
        free(scratch);
        return offline_errno(err);
    }
    int dirfd = -1;
    char *wal = NULL;
    if (chmod(scratch, 0700)) {
        status = offline_errno_current();
        goto fail;
    }
    if (offline_open_private_dir(scratch, &dirfd)) {
        status = offline_errno_current();
        goto fail;
    }
    status = offline_copy_file(source, dirfd, "source.db", 1);
    if (status) {
        if (status > 0) status = offline_errno(ENOENT);
        goto fail;
    }
    wal = offline_suffix(source, "-wal");
    if (!wal) {
        status = offline_errno(ENOMEM);
        goto fail;
    }
    status = offline_copy_file(wal, dirfd, "source.db-wal", 0);
    free(wal);
    wal = NULL;
    if (status > 0) status = 0;
    if (status) goto fail;
    status = offline_backup(scratch, dirfd);
    if (status) goto fail;
    status = offline_create_file(dirfd, "staging.db");
    if (status) goto fail;
    if (close(dirfd)) {
        dirfd = -1;
        status = offline_errno_current();
        goto fail;
    }
    dirfd = -1;
    size_t len = strlen(scratch);
    memcpy(out, scratch, len + 1);
    free(scratch);
    return (int32_t)len;
fail:
    free(wal);
    if (dirfd >= 0) close(dirfd);
    offline_remove_scratch(scratch);
    free(scratch);
    return offline_encode(status);
}

static int32_t offline_publish(const char *staging, const char *target) {
    int32_t status = offline_valid_path(staging);
    if (status) return status;
    status = offline_valid_path(target);
    if (status) return status;
    status = offline_target_check(target);
    if (status) return status;

    struct stat original;
    if (lstat(staging, &original)) return offline_errno_current();
    if (!S_ISREG(original.st_mode)) return OFFLINE_INVALID;
    struct stat st;
    int exists = 0;
    status = offline_sidecar_stat(staging, "-journal", &st, &exists);
    if (status) return status;
    if (exists) return OFFLINE_INVALID;

    sqlite3 *db = NULL;
    status = offline_open_db(staging, &db);
    if (!status && sqlite3_db_readonly(db, "main")) status = SQLITE_READONLY;
    if (!status) status = offline_claim(db);
    if (!status) status = offline_checkpoint(db);
    if (!status) status = offline_integrity(db);
    if (!status) status = offline_foreign_keys(db);
    if (!status) status = offline_schema_present(db);
    status = offline_close_db(db, status);
    if (status) return status;

    // SQLite builds may retain an empty WAL and SHM after a clean close.
    static const char *const suffixes[] = {"-wal", "-shm", "-journal"};
    for (size_t i = 0; i < sizeof suffixes / sizeof suffixes[0]; i++) {
        status = offline_sidecar_stat(staging, suffixes[i], &st, &exists);
        if (status) return status;
        if (!exists) continue;
        if (!S_ISREG(st.st_mode)) return OFFLINE_INVALID;
        if (!strcmp(suffixes[i], "-wal") && st.st_size != 0) return SQLITE_BUSY;
        if (!strcmp(suffixes[i], "-journal")) return SQLITE_BUSY;
    }
    struct stat current;
    if (lstat(staging, &current)) return offline_errno_current();
    if (!S_ISREG(current.st_mode) || current.st_dev != original.st_dev ||
        current.st_ino != original.st_ino)
        return OFFLINE_INVALID;
    int fd = open(staging, O_RDONLY | O_CLOEXEC | O_NOFOLLOW);
    if (fd < 0) return offline_errno_current();
    int err = 0;
    if (fstat(fd, &current) || !S_ISREG(current.st_mode)) err = EINVAL;
    else if (fsync(fd)) err = errno;
    if (close(fd) && !err) err = errno;
    if (err) return offline_errno(err);
    status = offline_target_check(target);
    if (status) return status;
    if (link(staging, target)) return offline_errno_current();

    // The link is authoritative. Directory sync is best-effort cleanup aid.
    char *parent = NULL;
    if (!offline_parent(target, &parent)) {
        int dirfd = open(parent, O_RDONLY | O_DIRECTORY | O_CLOEXEC);
        if (dirfd >= 0) {
            (void)fsync(dirfd);
            (void)close(dirfd);
        }
        free(parent);
    }
    return 0;
}

int32_t hearth_sqlite_offline_publish(const char *staging, const char *target) {
    return offline_encode(offline_publish(staging, target));
}

int32_t hearth_sqlite_offline_close(const char *scratch) {
    return offline_encode(offline_remove_scratch(scratch));
}
