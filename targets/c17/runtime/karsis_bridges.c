
#if !defined(KARSIS_METAL)
#include <fcntl.h>
#include <sys/stat.h>
#include <sys/socket.h>
#include <netinet/in.h>
#include <arpa/inet.h>
#include <dirent.h>
#if defined(__linux__)
#include <sys/random.h>
#endif

#ifndef KARSIS_MAX_FDS
#define KARSIS_MAX_FDS 256
#endif

typedef struct KARSIS_FD_SLOT {
    int fd;
    DIR *dir;
    struct dirent *pending_ent;
    uint32_t gen;
    uint32_t in_flight;
    uint32_t nb_waiters;
    int orig_fl;
    uint8_t alive;
    uint8_t is_dir;
    uint8_t read_only;
    uint8_t busy;
    uint8_t read_busy;
} KARSIS_FD_SLOT;

static pthread_mutex_t KARSIS_FD_MTX = PTHREAD_MUTEX_INITIALIZER;
static pthread_cond_t KARSIS_FD_COND = PTHREAD_COND_INITIALIZER;
static KARSIS_FD_SLOT KARSIS_FD_TABLE[KARSIS_MAX_FDS];

static uint64_t karsis_pack_handle(uint32_t idx, uint32_t gen) {
    return ((uint64_t)gen << 32) | (uint64_t)idx;
}
static uint32_t karsis_handle_idx(uint64_t h) { return (uint32_t)(h & 0xFFFFFFFFULL); }
static uint32_t karsis_handle_gen(uint64_t h) { return (uint32_t)(h >> 32); }

int32_t karsis_errno_to_io(int e) {
    switch (e) {
    case ENOENT: return 3;   /* NOT_FOUND */
    case EACCES:
    case EPERM:  return 4;   /* PERMISSION_DENIED */
    case EEXIST: return 5;   /* ALREADY_EXISTS */
    case EISDIR: return 6;   /* IS_DIR */
    case ENOTDIR: return 7;  /* NOT_DIR */
    case ENOTEMPTY: return 8;/* NOT_EMPTY */
#ifdef EDQUOT
    case EDQUOT:
#endif
    case ENOSPC: return 9;   /* NO_SPACE */
    case EADDRINUSE: return 10; /* ADDR_IN_USE */
    case ECONNREFUSED: return 11; /* CONN_REFUSED */
    case ECONNRESET: return 12; /* CONN_RESET */
    case EPIPE: return 13;   /* BROKEN_PIPE */
    case ETIMEDOUT:
    case EAGAIN:
#if defined(EWOULDBLOCK) && EWOULDBLOCK != EAGAIN
    case EWOULDBLOCK:
#endif
        return 14;  /* TIMED_OUT */
    case EINVAL: return 20;  /* INVALID_ARG */
    default: return 21;      /* IO_FAIL */
    }
}

int karsis_validate_path(KARSIS_IMVIEW_char path, char out[KARSIS_FS_MAX_PATH]) {
    if (path.len == 0 || path.len >= KARSIS_FS_MAX_PATH) return 0;
    for (size_t i = 0; i < path.len; i++) {
        if (path.data[i] == 0) return 0;
    }
    memcpy(out, path.data, path.len);
    out[path.len] = '\0';
    return 1;
}

static int karsis_fd_alloc(int fd, DIR *dir, uint8_t is_dir, uint8_t ro, uint64_t *out_h) {
    pthread_mutex_lock(&KARSIS_FD_MTX);
    for (uint32_t i = 0; i < KARSIS_MAX_FDS; i++) {
        KARSIS_FD_SLOT *s = &KARSIS_FD_TABLE[i];
        if (!s->alive && s->gen < UINT32_MAX) {
            if (s->gen == 0) s->gen = 1;
            s->fd = fd;
            s->dir = dir;
            s->pending_ent = NULL;
            s->in_flight = 0;
            s->nb_waiters = 0;
            s->orig_fl = -1;
            s->alive = 1;
            s->is_dir = is_dir;
            s->read_only = ro;
            s->busy = 0;
            s->read_busy = 0;
            *out_h = karsis_pack_handle(i, s->gen);
            pthread_mutex_unlock(&KARSIS_FD_MTX);
            return 1;
        }
    }
    pthread_mutex_unlock(&KARSIS_FD_MTX);
    return 0;
}

static KARSIS_FD_SLOT *karsis_fd_get_allow_read_busy(uint64_t h, int32_t *err) {
    uint32_t idx = karsis_handle_idx(h);
    uint32_t gen = karsis_handle_gen(h);
    if (idx >= KARSIS_MAX_FDS || gen == 0) { *err = 15; return NULL; } /* CLOSED */
    KARSIS_FD_SLOT *s = &KARSIS_FD_TABLE[idx];
    if (!s->alive || s->gen != gen) { *err = 15; return NULL; }
    if (s->busy) { *err = 16; return NULL; } /* BUSY */
    return s;
}

static KARSIS_FD_SLOT *karsis_fd_get(uint64_t h, int32_t *err) {
    KARSIS_FD_SLOT *s = karsis_fd_get_allow_read_busy(h, err);
    if (s && s->read_busy) { *err = 16; return NULL; } /* BUSY */
    return s;
}

static int karsis_fd_lookup(uint64_t h, int allow_read_busy, int check_writable, int32_t *out_err) {
    pthread_mutex_lock(&KARSIS_FD_MTX);
    KARSIS_FD_SLOT *s = allow_read_busy ? karsis_fd_get_allow_read_busy(h, out_err) : karsis_fd_get(h, out_err);
    int fd = -1;
    if (s) {
        if (s->is_dir) {
            pthread_mutex_unlock(&KARSIS_FD_MTX);
            *out_err = KARSIS_IO_ERR_IS_DIR;
            return -1;
        }
        if (check_writable && s->read_only) {
            pthread_mutex_unlock(&KARSIS_FD_MTX);
            *out_err = 4;
            return -1;
        }
        s->in_flight++;
        fd = s->fd;
    }
    pthread_mutex_unlock(&KARSIS_FD_MTX);
    return fd;
}

static void karsis_fd_release(uint64_t h) {
    uint32_t idx = karsis_handle_idx(h);
    uint32_t gen = karsis_handle_gen(h);
    if (idx >= KARSIS_MAX_FDS || gen == 0) return;
    pthread_mutex_lock(&KARSIS_FD_MTX);
    KARSIS_FD_SLOT *s = &KARSIS_FD_TABLE[idx];
    if (s->gen == gen && s->in_flight > 0) {
        s->in_flight--;
        if (s->in_flight == 0) {
            pthread_cond_broadcast(&KARSIS_FD_COND);
        }
    }
    pthread_mutex_unlock(&KARSIS_FD_MTX);
}

static int karsis_fd_nb_acquire(uint64_t h) {
    uint32_t idx = karsis_handle_idx(h);
    uint32_t gen = karsis_handle_gen(h);
    if (idx >= KARSIS_MAX_FDS || gen == 0) { errno = EBADF; return -1; }
    pthread_mutex_lock(&KARSIS_FD_MTX);
    KARSIS_FD_SLOT *s = &KARSIS_FD_TABLE[idx];
    if (!s->alive || s->gen != gen || s->fd < 0) {
        pthread_mutex_unlock(&KARSIS_FD_MTX);
        errno = EBADF;
        return -1;
    }
    if (s->nb_waiters == 0) {
        int fl = fcntl(s->fd, F_GETFL, 0);
        if (fl < 0) {
            int e = errno;
            pthread_mutex_unlock(&KARSIS_FD_MTX);
            errno = e;
            return -1;
        }
        if (!(fl & O_NONBLOCK)) {
            if (fcntl(s->fd, F_SETFL, fl | O_NONBLOCK) < 0) {
                int e = errno;
                pthread_mutex_unlock(&KARSIS_FD_MTX);
                errno = e;
                return -1;
            }
        }
        s->orig_fl = fl;
    }
    s->nb_waiters++;
    pthread_mutex_unlock(&KARSIS_FD_MTX);
    return 0;
}

static void karsis_fd_nb_release(uint64_t h) {
    uint32_t idx = karsis_handle_idx(h);
    uint32_t gen = karsis_handle_gen(h);
    if (idx >= KARSIS_MAX_FDS || gen == 0) return;
    pthread_mutex_lock(&KARSIS_FD_MTX);
    KARSIS_FD_SLOT *s = &KARSIS_FD_TABLE[idx];
    if (s->alive && s->gen == gen && s->nb_waiters > 0) {
        s->nb_waiters--;
        if (s->nb_waiters == 0) {
            if (s->fd >= 0 && s->orig_fl >= 0 && !(s->orig_fl & O_NONBLOCK)) {
                fcntl(s->fd, F_SETFL, s->orig_fl);
            }
            s->orig_fl = -1;
        }
    }
    pthread_mutex_unlock(&KARSIS_FD_MTX);
}

int karsis_fd_acquire_stream(uint64_t handle, uint64_t *orig_epoch, int32_t *out_err, int *out_fd) {
    pthread_mutex_lock(&KARSIS_FD_MTX);
    KARSIS_FD_SLOT *s = karsis_fd_get(handle, out_err);
    if (!s) {
        pthread_mutex_unlock(&KARSIS_FD_MTX);
        return 0;
    }
    if (s->is_dir) {
        pthread_mutex_unlock(&KARSIS_FD_MTX);
        *out_err = KARSIS_IO_ERR_INVALID_ARG;
        return 0;
    }
    if (orig_epoch) *orig_epoch = 0;
    *out_fd = s->fd;
    s->read_busy = 1;
    pthread_mutex_unlock(&KARSIS_FD_MTX);
    *out_err = KARSIS_IO_ERR_OK;
    return 1;
}

void karsis_fd_release_stream(uint64_t handle, uint64_t orig_epoch, int close_fd) {
    (void)orig_epoch;
    int fd_to_close = -1;
    pthread_mutex_lock(&KARSIS_FD_MTX);
    uint32_t idx = karsis_handle_idx(handle);
    uint32_t gen = karsis_handle_gen(handle);
    if (idx < KARSIS_MAX_FDS && gen != 0) {
        KARSIS_FD_SLOT *s = &KARSIS_FD_TABLE[idx];
        if (s->alive && s->gen == gen) {
            if (close_fd) {
                s->busy = 1;
                while (s->in_flight > 0) {
                    pthread_cond_wait(&KARSIS_FD_COND, &KARSIS_FD_MTX);
                    if (!s->alive || s->gen != gen) {
                        pthread_mutex_unlock(&KARSIS_FD_MTX);
                        return;
                    }
                }
                s->busy = 0;
                s->read_busy = 0;
                fd_to_close = s->fd;
                s->alive = 0;
                s->fd = -1;
                if (s->gen < UINT32_MAX) s->gen++;
                pthread_cond_broadcast(&KARSIS_FD_COND);
            } else {
                s->read_busy = 0;
            }
        }
    }
    pthread_mutex_unlock(&KARSIS_FD_MTX);
    if (fd_to_close >= 0) close(fd_to_close);
}

void KARSIS_STD_fs_open(KARSIS_OPT_FS_FILE *out_f, int32_t *out_err, KARSIS_IMVIEW_char path, int32_t mode) {
    KARSIS_ZERO_OBJ(*out_f);
    char cpath[KARSIS_FS_MAX_PATH];
    if (!karsis_validate_path(path, cpath)) { *out_err = KARSIS_IO_ERR_INVALID_ARG; return; }
    int flags = O_RDONLY;
    uint8_t ro = 0;
    switch (mode) {
    case KARSIS_FS_MODE_READ: flags = O_RDONLY; ro = 1; break;
    case KARSIS_FS_MODE_WRITE_TRUNC: flags = O_WRONLY | O_CREAT | O_TRUNC; break;
    case KARSIS_FS_MODE_WRITE_NEW: flags = O_WRONLY | O_CREAT | O_EXCL; break;
    case KARSIS_FS_MODE_WRITE_APPEND: flags = O_WRONLY | O_CREAT | O_APPEND; break;
    case KARSIS_FS_MODE_READ_WRITE: flags = O_RDWR | O_CREAT; break;
    default: *out_err = KARSIS_IO_ERR_INVALID_ARG; return;
    }
    int fd = open(cpath, flags | O_CLOEXEC, 0644);
    if (fd < 0) { *out_err = karsis_errno_to_io(errno); return; }
    uint64_t h = 0;
    if (!karsis_fd_alloc(fd, NULL, 0, ro, &h)) { close(fd); *out_err = 17; return; } /* TABLE_FULL */
    out_f->value.handle = h;
    out_f->valid = 1;
    *out_err = KARSIS_IO_ERR_OK;
}

void KARSIS_STD_fs_file_read(size_t *out_n, int32_t *out_err, KARSIS_FS_FILE *f, KARSIS_VIEW_ui8 buf) {
    *out_n = 0;
    uint64_t h = f->handle;
    int fd = karsis_fd_lookup(h, 0, 0, out_err);
    if (fd < 0) return;
    if (buf.len == 0) { karsis_fd_release(h); *out_err = KARSIS_IO_ERR_OK; return; }
    ssize_t r;
    do {
        r = read(fd, buf.data, buf.len);
    } while (r < 0 && errno == EINTR);
    int e = errno;
    karsis_fd_release(h);
    if (r < 0) { *out_err = karsis_errno_to_io(e); return; }
    if (r == 0) { *out_err = KARSIS_IO_ERR_END_OF_FILE; return; }
    *out_n = (size_t)r;
    *out_err = KARSIS_IO_ERR_OK;
}

void KARSIS_STD_net_conn_readSecret(size_t *out_n, int32_t *out_err, KARSIS_NET_TCP_CONN *c, void *data, size_t len) {
    KARSIS_STD_net_conn_read(out_n, out_err, c, (KARSIS_VIEW_ui8){ .data = (uint8_t *)data, .len = len });
    if (*out_err != KARSIS_IO_ERR_OK && data && len > 0) {
        KARSIS_WIPE_BYTES(data, len);
    }
}

void KARSIS_STD_fs_file_readSecret(size_t *out_n, int32_t *out_err, KARSIS_FS_FILE *f, void *data, size_t len) {
    *out_n = 0;
    uint64_t h = f->handle;
    int fd = karsis_fd_lookup(h, 0, 0, out_err);
    if (fd < 0) { if (data && len > 0) KARSIS_WIPE_BYTES(data, len); return; }
    if (len == 0) { karsis_fd_release(h); *out_err = KARSIS_IO_ERR_OK; return; }
    ssize_t r;
    do {
        r = read(fd, data, len);
    } while (r < 0 && errno == EINTR);
    int e = errno;
    karsis_fd_release(h);
    if (r < 0) {
        KARSIS_WIPE_BYTES(data, len);
        *out_err = karsis_errno_to_io(e);
        return;
    }
    if (r == 0) {
        KARSIS_WIPE_BYTES(data, len);
        *out_err = KARSIS_IO_ERR_END_OF_FILE;
        return;
    }
    *out_n = (size_t)r;
    *out_err = KARSIS_IO_ERR_OK;
}

void KARSIS_STD_fs_file_stat(KARSIS_OPT_FS_INFO *out_info, int32_t *out_err, KARSIS_FS_FILE *f) {
    KARSIS_ZERO_OBJ(*out_info);
    uint64_t h = f->handle;
    int fd = karsis_fd_lookup(h, 0, 0, out_err);
    if (fd < 0) return;
    struct stat st;
    int rc = fstat(fd, &st);
    int e = errno;
    karsis_fd_release(h);
    if (rc != 0) { *out_err = karsis_errno_to_io(e); return; }
    out_info->value.size = (uint64_t)st.st_size;
    out_info->value.isDir = S_ISDIR(st.st_mode) ? 1u : 0u;
    out_info->value.readOnly = ((st.st_mode & 0222) == 0) ? 1u : 0u;
    out_info->valid = 1;
    *out_err = KARSIS_IO_ERR_OK;
}

int32_t KARSIS_STD_os_randomBytes(void *data, size_t len) {
    if (len == 0) return KARSIS_IO_ERR_OK;
    if (!data) return KARSIS_IO_ERR_INVALID_ARG;
    size_t off = 0;
#if defined(__linux__)
    while (off < len) {
        ssize_t r = getrandom((uint8_t *)data + off, len - off, 0);
        if (r < 0) {
            if (errno == EINTR) continue;
            if (errno == ENOSYS) break;
            KARSIS_WIPE_BYTES(data, len);
            return karsis_errno_to_io(errno);
        }
        off += (size_t)r;
    }
    if (off == len) return KARSIS_IO_ERR_OK;
#endif
    int fd = open("/dev/urandom", O_RDONLY | O_CLOEXEC);
    if (fd < 0) {
        KARSIS_WIPE_BYTES(data, len);
        return karsis_errno_to_io(errno);
    }
    while (off < len) {
        ssize_t r;
        do { r = read(fd, (uint8_t *)data + off, len - off); } while (r < 0 && errno == EINTR);
        if (r <= 0) {
            int e = (r < 0) ? errno : EIO;
            close(fd);
            KARSIS_WIPE_BYTES(data, len);
            return karsis_errno_to_io(e);
        }
        off += (size_t)r;
    }
    close(fd);
    return KARSIS_IO_ERR_OK;
}

void KARSIS_STD_fs_file_write(size_t *out_n, int32_t *out_err, KARSIS_FS_FILE *f, KARSIS_IMVIEW_ui8 data) {
    *out_n = 0;
    uint64_t h = f->handle;
    int fd = karsis_fd_lookup(h, 0, 1, out_err);
    if (fd < 0) return;
    if (data.len == 0) { karsis_fd_release(h); *out_err = KARSIS_IO_ERR_OK; return; }
    ssize_t w;
    do {
        w = write(fd, data.data, data.len);
    } while (w < 0 && errno == EINTR);
    int e = errno;
    karsis_fd_release(h);
    if (w < 0) { *out_err = karsis_errno_to_io(e); return; }
    *out_n = (size_t)w;
    *out_err = KARSIS_IO_ERR_OK;
}

void KARSIS_STD_fs_file_seek(uint64_t *out_pos, int32_t *out_err, KARSIS_FS_FILE *f, int64_t off, int32_t origin) {
    *out_pos = 0;
    uint64_t h = f->handle;
    int fd = karsis_fd_lookup(h, 0, 0, out_err);
    if (fd < 0) return;
    int whence;
    switch (origin) {
    case 0: whence = SEEK_SET; break;
    case 1: whence = SEEK_CUR; break;
    case 2: whence = SEEK_END; break;
    default: karsis_fd_release(h); *out_err = KARSIS_IO_ERR_INVALID_ARG; return;
    }
    off_t p = lseek(fd, (off_t)off, whence);
    int e = errno;
    karsis_fd_release(h);
    if (p < 0) { *out_err = karsis_errno_to_io(e); return; }
    *out_pos = (uint64_t)p;
    *out_err = KARSIS_IO_ERR_OK;
}

int32_t KARSIS_STD_fs_file_flush(KARSIS_FS_FILE *f) {
    int32_t err = 0;
    uint64_t h = f->handle;
    int fd = karsis_fd_lookup(h, 0, 0, &err);
    if (fd < 0) return err;
    int rc = fsync(fd);
    int e = errno;
    karsis_fd_release(h);
    return rc == 0 ? KARSIS_IO_ERR_OK : karsis_errno_to_io(e);
}

int32_t KARSIS_STD_fs_file_close(KARSIS_FS_FILE *f) {
    int32_t err = 0;
    uint64_t h = f->handle;
    uint32_t idx = karsis_handle_idx(h);
    uint32_t gen = karsis_handle_gen(h);
    pthread_mutex_lock(&KARSIS_FD_MTX);
    KARSIS_FD_SLOT *s = karsis_fd_get(h, &err);
    if (!s) { pthread_mutex_unlock(&KARSIS_FD_MTX); return err; }
    if (s->is_dir) { pthread_mutex_unlock(&KARSIS_FD_MTX); return KARSIS_IO_ERR_IS_DIR; }
    s->busy = 1;
    while (s->in_flight > 0) {
        pthread_cond_wait(&KARSIS_FD_COND, &KARSIS_FD_MTX);
        s = &KARSIS_FD_TABLE[idx];
        if (!s->alive || s->gen != gen) { pthread_mutex_unlock(&KARSIS_FD_MTX); return 15; } /* CLOSED */
    }
    int fd = s->fd;
    s->busy = 0;
    s->alive = 0; s->fd = -1; if (s->gen < UINT32_MAX) s->gen++;
    pthread_cond_broadcast(&KARSIS_FD_COND);
    pthread_mutex_unlock(&KARSIS_FD_MTX);
    if (fd >= 0) close(fd);
    return KARSIS_IO_ERR_OK;
}

void KARSIS_STD_fs_readFile(size_t *out_n, int32_t *out_err, KARSIS_IMVIEW_char path, KARSIS_VIEW_ui8 buf) {
    *out_n = 0;
    char cpath[KARSIS_FS_MAX_PATH];
    if (!karsis_validate_path(path, cpath)) { *out_err = KARSIS_IO_ERR_INVALID_ARG; return; }
    int fd = open(cpath, O_RDONLY | O_CLOEXEC);
    if (fd < 0) { *out_err = karsis_errno_to_io(errno); return; }
    size_t total = 0;
    while (total < buf.len) {
        ssize_t r;
        do {
            r = read(fd, buf.data + total, buf.len - total);
        } while (r < 0 && errno == EINTR);
        if (r < 0) { int e = errno; close(fd); *out_err = karsis_errno_to_io(e); return; }
        if (r == 0) { close(fd); *out_n = total; *out_err = KARSIS_IO_ERR_OK; return; }
        total += (size_t)r;
    }
    uint8_t probe = 0;
    ssize_t pr;
    do {
        pr = read(fd, &probe, 1);
    } while (pr < 0 && errno == EINTR);
    int pe = errno;
    close(fd);
    if (pr < 0) { *out_err = karsis_errno_to_io(pe); return; }
    if (pr > 0) { *out_err = KARSIS_IO_ERR_BUFFER_TOO_SMALL; return; }
    *out_n = total;
    *out_err = KARSIS_IO_ERR_OK;
}

int32_t KARSIS_STD_fs_writeFile(KARSIS_IMVIEW_char path, KARSIS_IMVIEW_ui8 data) {
    char cpath[KARSIS_FS_MAX_PATH];
    if (!karsis_validate_path(path, cpath)) return KARSIS_IO_ERR_INVALID_ARG;
    int fd = open(cpath, O_WRONLY | O_CREAT | O_TRUNC | O_CLOEXEC, 0644);
    if (fd < 0) return karsis_errno_to_io(errno);
    size_t off = 0;
    while (off < data.len) {
        ssize_t w;
        do {
            w = write(fd, data.data + off, data.len - off);
        } while (w < 0 && errno == EINTR);
        if (w < 0) { int e = errno; close(fd); return karsis_errno_to_io(e); }
        if (w == 0) { close(fd); return KARSIS_IO_ERR_IO_FAIL; }
        off += (size_t)w;
    }
    close(fd);
    return KARSIS_IO_ERR_OK;
}

void KARSIS_STD_fs_stat(KARSIS_OPT_FS_INFO *out_info, int32_t *out_err, KARSIS_IMVIEW_char path) {
    KARSIS_ZERO_OBJ(*out_info);
    char cpath[KARSIS_FS_MAX_PATH];
    if (!karsis_validate_path(path, cpath)) { *out_err = KARSIS_IO_ERR_INVALID_ARG; return; }
    struct stat st;
    if (stat(cpath, &st) != 0) { *out_err = karsis_errno_to_io(errno); return; }
    out_info->value.size = (uint64_t)st.st_size;
    out_info->value.isDir = S_ISDIR(st.st_mode) ? 1u : 0u;
    out_info->value.readOnly = ((st.st_mode & 0222) == 0) ? 1u : 0u;
    out_info->valid = 1;
    *out_err = KARSIS_IO_ERR_OK;
}

int32_t KARSIS_STD_fs_remove(KARSIS_IMVIEW_char path) {
    char cpath[KARSIS_FS_MAX_PATH];
    if (!karsis_validate_path(path, cpath)) return KARSIS_IO_ERR_INVALID_ARG;
    if (unlink(cpath) == 0) return KARSIS_IO_ERR_OK;
    int ue = errno;
    if (rmdir(cpath) == 0) return KARSIS_IO_ERR_OK;
    if (errno == ENOTDIR) return karsis_errno_to_io(ue);
    return karsis_errno_to_io(errno);
}

int32_t KARSIS_STD_fs_mkdir(KARSIS_IMVIEW_char path) {
    char cpath[KARSIS_FS_MAX_PATH];
    if (!karsis_validate_path(path, cpath)) return KARSIS_IO_ERR_INVALID_ARG;
    return mkdir(cpath, 0755) == 0 ? KARSIS_IO_ERR_OK : karsis_errno_to_io(errno);
}

int32_t KARSIS_STD_fs_rename(KARSIS_IMVIEW_char old_p, KARSIS_IMVIEW_char new_p) {
    char o[KARSIS_FS_MAX_PATH], n[KARSIS_FS_MAX_PATH];
    if (!karsis_validate_path(old_p, o) || !karsis_validate_path(new_p, n)) return KARSIS_IO_ERR_INVALID_ARG;
    return rename(o, n) == 0 ? KARSIS_IO_ERR_OK : karsis_errno_to_io(errno);
}

void KARSIS_STD_fs_openDir(KARSIS_OPT_FS_DIR *out_d, int32_t *out_err, KARSIS_IMVIEW_char path) {
    KARSIS_ZERO_OBJ(*out_d);
    char cpath[KARSIS_FS_MAX_PATH];
    if (!karsis_validate_path(path, cpath)) { *out_err = KARSIS_IO_ERR_INVALID_ARG; return; }
    DIR *dir = opendir(cpath);
    if (!dir) { *out_err = karsis_errno_to_io(errno); return; }
    uint64_t h = 0;
    if (!karsis_fd_alloc(-1, dir, 1, 1, &h)) { closedir(dir); *out_err = 17; return; }
    out_d->value.handle = h;
    out_d->valid = 1;
    *out_err = KARSIS_IO_ERR_OK;
}

void KARSIS_STD_fs_dir_next(size_t *out_n, uint8_t *out_is_dir, int32_t *out_err, KARSIS_FS_DIR *d, KARSIS_VIEW_char nameBuf) {
    *out_n = 0; *out_is_dir = 0;
    pthread_mutex_lock(&KARSIS_FD_MTX);
    KARSIS_FD_SLOT *s = karsis_fd_get(d->handle, out_err);
    if (!s) { pthread_mutex_unlock(&KARSIS_FD_MTX); return; }
    if (!s->is_dir) { pthread_mutex_unlock(&KARSIS_FD_MTX); *out_err = KARSIS_IO_ERR_NOT_DIR; return; }
    struct dirent *ent = s->pending_ent;
    s->pending_ent = NULL;
    while (!ent) {
        errno = 0;
        ent = readdir(s->dir);
        if (!ent) {
            int e = errno;
            pthread_mutex_unlock(&KARSIS_FD_MTX);
            *out_err = (e != 0) ? karsis_errno_to_io(e) : KARSIS_IO_ERR_END_OF_DIR;
            return;
        }
        if (strcmp(ent->d_name, ".") == 0 || strcmp(ent->d_name, "..") == 0) ent = NULL;
    }
    size_t len = strlen(ent->d_name);
    if (len > KARSIS_FS_MAX_NAME) { pthread_mutex_unlock(&KARSIS_FD_MTX); *out_err = 18; return; } /* LIMIT_EXCEEDED */
    if (len > nameBuf.len) {
        s->pending_ent = ent;
        pthread_mutex_unlock(&KARSIS_FD_MTX);
        *out_err = KARSIS_IO_ERR_BUFFER_TOO_SMALL;
        return;
    }
    memcpy(nameBuf.data, ent->d_name, len);
    *out_n = len;
    if (ent->d_type == DT_UNKNOWN) {
        struct stat st;
        if (fstatat(dirfd(s->dir), ent->d_name, &st, AT_SYMLINK_NOFOLLOW) == 0) {
            *out_is_dir = S_ISDIR(st.st_mode) ? 1u : 0u;
        } else {
            *out_is_dir = 0u;
        }
    } else {
        *out_is_dir = (ent->d_type == DT_DIR) ? 1u : 0u;
    }
    pthread_mutex_unlock(&KARSIS_FD_MTX);
    *out_err = KARSIS_IO_ERR_OK;
}

int32_t KARSIS_STD_fs_dir_close(KARSIS_FS_DIR *d) {
    int32_t err = 0;
    pthread_mutex_lock(&KARSIS_FD_MTX);
    KARSIS_FD_SLOT *s = karsis_fd_get(d->handle, &err);
    if (!s) { pthread_mutex_unlock(&KARSIS_FD_MTX); return err; }
    if (!s->is_dir) { pthread_mutex_unlock(&KARSIS_FD_MTX); return KARSIS_IO_ERR_NOT_DIR; }
    DIR *dir = s->dir;
    s->alive = 0; s->dir = NULL; if (s->gen < UINT32_MAX) s->gen++;
    pthread_mutex_unlock(&KARSIS_FD_MTX);
    if (dir) closedir(dir);
    return KARSIS_IO_ERR_OK;
}

/* ===== <net> bridge ===== */
KARSIS_NET_IP KARSIS_STD_net_ipv4(uint8_t a, uint8_t b, uint8_t c, uint8_t d) {
    KARSIS_NET_IP ip = KARSIS_ZERO_DECL;
    ip.octets.data[0] = a; ip.octets.data[1] = b; ip.octets.data[2] = c; ip.octets.data[3] = d;
    ip.v6 = 0;
    return ip;
}

KARSIS_NET_IP KARSIS_STD_net_ipv6(KARSIS_ARR_16_ui8 octets) {
    KARSIS_NET_IP ip = KARSIS_ZERO_DECL;
    ip.octets = octets;
    ip.v6 = 1;
    return ip;
}

static socklen_t karsis_fill_sockaddr(KARSIS_NET_SOCKADDR a, struct sockaddr_storage *ss) {
    memset(ss, 0, sizeof(*ss));
    if (!a.ip.v6) {
        struct sockaddr_in *s4 = (struct sockaddr_in *)ss;
        s4->sin_family = AF_INET;
        s4->sin_port = htons(a.port);
        memcpy(&s4->sin_addr, a.ip.octets.data, 4);
        return sizeof(*s4);
    }
    struct sockaddr_in6 *s6 = (struct sockaddr_in6 *)ss;
    s6->sin6_family = AF_INET6;
    s6->sin6_port = htons(a.port);
    memcpy(&s6->sin6_addr, a.ip.octets.data, 16);
    return sizeof(*s6);
}

static KARSIS_NET_SOCKADDR karsis_read_sockaddr(const struct sockaddr_storage *ss) {
    KARSIS_NET_SOCKADDR out = KARSIS_ZERO_DECL;
    if (ss->ss_family == AF_INET) {
        const struct sockaddr_in *s4 = (const struct sockaddr_in *)ss;
        out.ip.v6 = 0;
        memcpy(out.ip.octets.data, &s4->sin_addr, 4);
        out.port = ntohs(s4->sin_port);
    } else if (ss->ss_family == AF_INET6) {
        const struct sockaddr_in6 *s6 = (const struct sockaddr_in6 *)ss;
        out.ip.v6 = 1;
        memcpy(out.ip.octets.data, &s6->sin6_addr, 16);
        out.port = ntohs(s6->sin6_port);
    }
    return out;
}

void KARSIS_STD_net_tcpListen(KARSIS_OPT_TCP_LISTENER *out_ln, int32_t *out_err, KARSIS_NET_SOCKADDR addr) {
    KARSIS_ZERO_OBJ(*out_ln);
    struct sockaddr_storage ss;
    socklen_t sl = karsis_fill_sockaddr(addr, &ss);
#ifndef SOCK_CLOEXEC
#define SOCK_CLOEXEC 0
#endif
    int fd = socket(ss.ss_family, SOCK_STREAM | SOCK_CLOEXEC, 0);
#if SOCK_CLOEXEC == 0
    if (fd >= 0) fcntl(fd, F_SETFD, FD_CLOEXEC);
#endif
    if (fd < 0) { *out_err = karsis_errno_to_io(errno); return; }
    int opt = 1;
    setsockopt(fd, SOL_SOCKET, SO_REUSEADDR, &opt, sizeof(opt));
#if defined(SO_NOSIGPIPE)
    setsockopt(fd, SOL_SOCKET, SO_NOSIGPIPE, &opt, sizeof(opt));
#endif
    if (bind(fd, (struct sockaddr *)&ss, sl) != 0 || listen(fd, 64) != 0) {
        int e = errno; close(fd); *out_err = karsis_errno_to_io(e); return;
    }
    uint64_t h = 0;
    if (!karsis_fd_alloc(fd, NULL, 0, 0, &h)) { close(fd); *out_err = 17; return; }
    out_ln->value.handle = h;
    out_ln->valid = 1;
    *out_err = KARSIS_IO_ERR_OK;
}

void KARSIS_STD_net_tcpConnect(KARSIS_OPT_TCP_CONN *out_c, int32_t *out_err, KARSIS_NET_SOCKADDR addr, uint64_t timeout_ns) {
    KARSIS_ZERO_OBJ(*out_c);
    struct sockaddr_storage ss;
    socklen_t sl = karsis_fill_sockaddr(addr, &ss);
#ifndef SOCK_CLOEXEC
#define SOCK_CLOEXEC 0
#endif
    int fd = socket(ss.ss_family, SOCK_STREAM | SOCK_CLOEXEC, 0);
#if SOCK_CLOEXEC == 0
    if (fd >= 0) fcntl(fd, F_SETFD, FD_CLOEXEC);
#endif
    if (fd < 0) { *out_err = karsis_errno_to_io(errno); return; }
#if defined(SO_NOSIGPIPE)
    { int karsis_nosig = 1; setsockopt(fd, SOL_SOCKET, SO_NOSIGPIPE, &karsis_nosig, sizeof(karsis_nosig)); }
#endif
    int has_timeout = (timeout_ns > 0);
    int in_prod = (KARSIS_ACTIVE_ENV != NULL && KARSIS_ACTIVE_ENV->is_producer && KARSIS_ACTIVE_ENV->cancel_fd >= 0);
    if (has_timeout || in_prod) {
        int fl = fcntl(fd, F_GETFL, 0);
        if (fl >= 0) fcntl(fd, F_SETFL, fl | O_NONBLOCK);
        int rc = connect(fd, (struct sockaddr *)&ss, sl);
        if (rc != 0) {
            if (errno != EINPROGRESS && errno != EINTR) {
                int e = errno; close(fd); *out_err = karsis_errno_to_io(e); return;
            }
            int to_ms = INT_MAX;
            if (has_timeout) {
                uint64_t ms = timeout_ns / 1000000ULL;
                if (timeout_ns % 1000000ULL != 0) ms++;
                to_ms = (ms > (uint64_t)INT_MAX) ? INT_MAX : (int)ms;
            }
            if (in_prod) {
                struct pollfd pfds[2];
                pfds[0].fd = fd; pfds[0].events = POLLOUT; pfds[0].revents = 0;
                pfds[1].fd = KARSIS_ACTIVE_ENV->cancel_fd; pfds[1].events = POLLIN; pfds[1].revents = 0;
                int remaining = to_ms;
                struct timespec deadline;
                int use_deadline = (has_timeout && to_ms >= 0 && clock_gettime(CLOCK_MONOTONIC, &deadline) == 0);
                if (use_deadline) {
                    deadline.tv_sec += (time_t)(to_ms / 1000);
                    deadline.tv_nsec += (long)(to_ms % 1000) * 1000000L;
                    if (deadline.tv_nsec >= 1000000000L) {
                        deadline.tv_sec++;
                        deadline.tv_nsec -= 1000000000L;
                    }
                }
                for (;;) {
                    int slice = (has_timeout && remaining < 50) ? remaining : 50;
                    int pr = poll(pfds, 2, slice);
                    if (pr < 0) {
                        if (errno == EINTR) {
                            if (use_deadline) {
                                struct timespec now;
                                if (clock_gettime(CLOCK_MONOTONIC, &now) == 0) {
                                    int64_t sec = (int64_t)deadline.tv_sec - (int64_t)now.tv_sec;
                                    int64_t nsec = (int64_t)deadline.tv_nsec - (int64_t)now.tv_nsec;
                                    if (nsec < 0) {
                                        sec--;
                                        nsec += 1000000000LL;
                                    }
                                    if (sec < 0 || (sec == 0 && nsec <= 0)) {
                                        close(fd); *out_err = 14; return; /* TIMED_OUT */
                                    }
                                    if (sec >= (int64_t)INT_MAX / 1000 + 1) {
                                        remaining = INT_MAX;
                                    } else {
                                        int64_t diff_ms = sec * 1000LL + (nsec + 999999LL) / 1000000LL;
                                        remaining = (diff_ms > (int64_t)INT_MAX) ? INT_MAX : (int)diff_ms;
                                    }
                                }
                            }
                            continue;
                        }
                        int e = errno; close(fd); *out_err = karsis_errno_to_io(e); return;
                    }
                    if (pr == 0) {
                        if (has_timeout) {
                            if (use_deadline) {
                                struct timespec now;
                                if (clock_gettime(CLOCK_MONOTONIC, &now) == 0) {
                                    int64_t sec = (int64_t)deadline.tv_sec - (int64_t)now.tv_sec;
                                    int64_t nsec = (int64_t)deadline.tv_nsec - (int64_t)now.tv_nsec;
                                    if (nsec < 0) {
                                        sec--;
                                        nsec += 1000000000LL;
                                    }
                                    if (sec < 0 || (sec == 0 && nsec <= 0)) {
                                        close(fd); *out_err = 14; return; /* TIMED_OUT */
                                    }
                                    if (sec >= (int64_t)INT_MAX / 1000 + 1) {
                                        remaining = INT_MAX;
                                    } else {
                                        int64_t diff_ms = sec * 1000LL + (nsec + 999999LL) / 1000000LL;
                                        remaining = (diff_ms > (int64_t)INT_MAX) ? INT_MAX : (int)diff_ms;
                                    }
                                } else {
                                    remaining -= slice;
                                }
                            } else {
                                remaining -= slice;
                            }
                            if (remaining <= 0) { close(fd); *out_err = 14; return; } /* TIMED_OUT */
                        }
                        continue;
                    }
                    if (pfds[1].revents & (POLLIN | POLLERR | POLLHUP)) { close(fd); *out_err = KARSIS_IO_ERR_IO_FAIL; return; }
                    if (pfds[0].revents) break;
                }
            } else {
                struct pollfd pfd;
                pfd.fd = fd;
                pfd.events = POLLOUT;
                pfd.revents = 0;
                int rem_ms = to_ms;
                struct timespec deadline;
                int use_deadline = (to_ms >= 0 && clock_gettime(CLOCK_MONOTONIC, &deadline) == 0);
                if (use_deadline) {
                    deadline.tv_sec += (time_t)(to_ms / 1000);
                    deadline.tv_nsec += (long)(to_ms % 1000) * 1000000L;
                    if (deadline.tv_nsec >= 1000000000L) {
                        deadline.tv_sec++;
                        deadline.tv_nsec -= 1000000000L;
                    }
                }
                int pr;
                for (;;) {
                    pr = poll(&pfd, 1, rem_ms);
                    if (pr >= 0 || errno != EINTR) break;
                    if (use_deadline) {
                        struct timespec now;
                        if (clock_gettime(CLOCK_MONOTONIC, &now) == 0) {
                            int64_t sec = (int64_t)deadline.tv_sec - (int64_t)now.tv_sec;
                            int64_t nsec = (int64_t)deadline.tv_nsec - (int64_t)now.tv_nsec;
                            if (nsec < 0) {
                                sec--;
                                nsec += 1000000000LL;
                            }
                            if (sec < 0 || (sec == 0 && nsec <= 0)) {
                                pr = 0;
                                break;
                            }
                            if (sec >= (int64_t)INT_MAX / 1000 + 1) {
                                rem_ms = INT_MAX;
                            } else {
                                int64_t diff_ms = sec * 1000LL + (nsec + 999999LL) / 1000000LL;
                                rem_ms = (diff_ms > (int64_t)INT_MAX) ? INT_MAX : (int)diff_ms;
                            }
                        }
                    }
                }
                if (pr == 0) { close(fd); *out_err = 14; return; } /* TIMED_OUT */
                if (pr < 0) { int e = errno; close(fd); *out_err = karsis_errno_to_io(e); return; }
            }
            int so_err = 0;
            socklen_t so_len = sizeof(so_err);
            if (getsockopt(fd, SOL_SOCKET, SO_ERROR, &so_err, &so_len) != 0) {
                int e = errno; close(fd); *out_err = karsis_errno_to_io(e); return;
            }
            if (so_err != 0) { close(fd); *out_err = karsis_errno_to_io(so_err); return; }
        }
        if (fl >= 0) fcntl(fd, F_SETFL, fl);
    } else {
        int rc = connect(fd, (struct sockaddr *)&ss, sl);
        if (rc != 0) {
            if (errno != EINTR) {
                int e = errno; close(fd); *out_err = karsis_errno_to_io(e); return;
            }
            struct pollfd pfd;
            pfd.fd = fd;
            pfd.events = POLLOUT;
            pfd.revents = 0;
            int pr;
            do {
                pr = poll(&pfd, 1, -1);
            } while (pr < 0 && errno == EINTR);
            if (pr < 0) {
                int e = errno; close(fd); *out_err = karsis_errno_to_io(e); return;
            }
            int so_err = 0;
            socklen_t so_len = sizeof(so_err);
            if (getsockopt(fd, SOL_SOCKET, SO_ERROR, &so_err, &so_len) != 0) {
                int e = errno; close(fd); *out_err = karsis_errno_to_io(e); return;
            }
            if (so_err != 0) {
                close(fd); *out_err = karsis_errno_to_io(so_err); return;
            }
        }
    }
    uint64_t h = 0;
    if (!karsis_fd_alloc(fd, NULL, 0, 0, &h)) { close(fd); *out_err = 17; return; }
    out_c->value.handle = h;
    out_c->valid = 1;
    *out_err = KARSIS_IO_ERR_OK;
}

void KARSIS_STD_net_ln_accept(KARSIS_OPT_TCP_CONN *out_c, KARSIS_NET_SOCKADDR *out_peer, int32_t *out_err, KARSIS_NET_TCP_LISTENER *ln) {
    KARSIS_ZERO_OBJ(*out_c);
    KARSIS_ZERO_OBJ(*out_peer);
    uint64_t lh = ln->handle;
    int fd = karsis_fd_lookup(lh, 0, 0, out_err);
    if (fd < 0) return;
    struct sockaddr_storage ss;
    socklen_t sl = sizeof(ss);
    int cfd;
    int e = 0;
    if (KARSIS_ACTIVE_ENV != NULL && KARSIS_ACTIVE_ENV->is_producer && KARSIS_ACTIVE_ENV->cancel_fd >= 0) {
        if (karsis_fd_nb_acquire(lh) != 0) {
            e = errno;
            karsis_fd_release(lh);
            *out_err = karsis_errno_to_io(e);
            return;
        }
        for (;;) {
            sl = sizeof(ss);
#if defined(__linux__) && defined(SOCK_CLOEXEC) && defined(_GNU_SOURCE)
            cfd = accept4(fd, (struct sockaddr *)&ss, &sl, SOCK_CLOEXEC);
#else
            cfd = accept(fd, (struct sockaddr *)&ss, &sl);
#endif
            if (cfd >= 0) break;
            if (errno == EINTR) continue;
            if (errno != EAGAIN && errno != EWOULDBLOCK) break;
            struct pollfd pfds[2];
            pfds[0].fd = fd; pfds[0].events = POLLIN; pfds[0].revents = 0;
            pfds[1].fd = KARSIS_ACTIVE_ENV->cancel_fd; pfds[1].events = POLLIN; pfds[1].revents = 0;
            int pr = poll(pfds, 2, 50);
            if (pr < 0 && errno != EINTR) { cfd = -1; break; }
            if (pr > 0 && (pfds[1].revents & (POLLIN | POLLERR | POLLHUP))) { karsis_fd_nb_release(lh); karsis_fd_release(lh); *out_err = KARSIS_IO_ERR_IO_FAIL; return; }
        }
        e = errno;
        karsis_fd_nb_release(lh);
    } else {
        for (;;) {
            sl = sizeof(ss);
#if defined(__linux__) && defined(SOCK_CLOEXEC) && defined(_GNU_SOURCE)
            cfd = accept4(fd, (struct sockaddr *)&ss, &sl, SOCK_CLOEXEC);
#else
            cfd = accept(fd, (struct sockaddr *)&ss, &sl);
#endif
            if (cfd >= 0) break;
            if (errno == EINTR) continue;
            if (errno != EAGAIN && errno != EWOULDBLOCK) break;
            struct pollfd pfd;
            pfd.fd = fd;
            pfd.events = POLLIN;
            pfd.revents = 0;
            int pr;
            do {
                pr = poll(&pfd, 1, -1);
            } while (pr < 0 && errno == EINTR);
            if (pr < 0) { cfd = -1; break; }
        }
        e = errno;
    }
    karsis_fd_release(lh);
    if (cfd < 0) { *out_err = karsis_errno_to_io(e); return; }
#if !(defined(__linux__) && defined(SOCK_CLOEXEC))
    fcntl(cfd, F_SETFD, FD_CLOEXEC);
#endif
#if defined(SO_NOSIGPIPE)
    { int karsis_nosig = 1; setsockopt(cfd, SOL_SOCKET, SO_NOSIGPIPE, &karsis_nosig, sizeof(karsis_nosig)); }
#endif
    uint64_t h = 0;
    if (!karsis_fd_alloc(cfd, NULL, 0, 0, &h)) { close(cfd); *out_err = 17; return; }
    out_c->value.handle = h;
    out_c->valid = 1;
    *out_peer = karsis_read_sockaddr(&ss);
    *out_err = KARSIS_IO_ERR_OK;
}

void KARSIS_STD_net_ln_localAddr(KARSIS_NET_SOCKADDR *out_addr, int32_t *out_err, KARSIS_NET_TCP_LISTENER *ln) {
    KARSIS_ZERO_OBJ(*out_addr);
    uint64_t h = ln->handle;
    int fd = karsis_fd_lookup(h, 0, 0, out_err);
    if (fd < 0) return;
    struct sockaddr_storage ss;
    socklen_t sl = sizeof(ss);
    int rc = getsockname(fd, (struct sockaddr *)&ss, &sl);
    int e = errno;
    karsis_fd_release(h);
    if (rc != 0) { *out_err = karsis_errno_to_io(e); return; }
    *out_addr = karsis_read_sockaddr(&ss);
    *out_err = KARSIS_IO_ERR_OK;
}

int32_t KARSIS_STD_net_ln_close(KARSIS_NET_TCP_LISTENER *ln) {
    KARSIS_FS_FILE tmp = { ln->handle };
    return KARSIS_STD_fs_file_close(&tmp);
}

void KARSIS_STD_net_conn_read(size_t *out_n, int32_t *out_err, KARSIS_NET_TCP_CONN *c, KARSIS_VIEW_ui8 buf) {
    KARSIS_FS_FILE tmp = { c->handle };
    KARSIS_STD_fs_file_read(out_n, out_err, &tmp, buf);
}

void KARSIS_STD_net_conn_write(size_t *out_n, int32_t *out_err, KARSIS_NET_TCP_CONN *c, KARSIS_IMVIEW_ui8 data) {
    *out_n = 0;
    uint64_t h = c->handle;
    int fd = karsis_fd_lookup(h, 1, 1, out_err);
    if (fd < 0) return;
    if (data.len == 0) { karsis_fd_release(h); *out_err = KARSIS_IO_ERR_OK; return; }
    ssize_t w;
    do {
#ifdef MSG_NOSIGNAL
        w = send(fd, data.data, data.len, MSG_NOSIGNAL);
#else
        w = send(fd, data.data, data.len, 0);
#endif
    } while (w < 0 && errno == EINTR);
    int e = errno;
    karsis_fd_release(h);
    if (w < 0) { *out_err = karsis_errno_to_io(e); return; }
    *out_n = (size_t)w;
    *out_err = KARSIS_IO_ERR_OK;
}

void KARSIS_STD_net_conn_peerAddr(KARSIS_NET_SOCKADDR *out_addr, int32_t *out_err, KARSIS_NET_TCP_CONN *c) {
    KARSIS_ZERO_OBJ(*out_addr);
    uint64_t h = c->handle;
    int fd = karsis_fd_lookup(h, 1, 0, out_err);
    if (fd < 0) return;
    struct sockaddr_storage ss;
    socklen_t sl = sizeof(ss);
    int rc = getpeername(fd, (struct sockaddr *)&ss, &sl);
    int e = errno;
    karsis_fd_release(h);
    if (rc != 0) { *out_err = karsis_errno_to_io(e); return; }
    *out_addr = karsis_read_sockaddr(&ss);
    *out_err = KARSIS_IO_ERR_OK;
}

int32_t KARSIS_STD_net_conn_setTimeout(KARSIS_NET_TCP_CONN *c, uint64_t timeout_ns) {
    int32_t err = 0;
    uint64_t h = c->handle;
    int fd = karsis_fd_lookup(h, 0, 0, &err);
    if (fd < 0) return err;
    struct timeval tv;
    tv.tv_sec = (time_t)(timeout_ns / 1000000000ULL);
    tv.tv_usec = (suseconds_t)((timeout_ns % 1000000000ULL) / 1000ULL);
    if (timeout_ns > 0 && tv.tv_sec == 0 && tv.tv_usec == 0) tv.tv_usec = 1;
    int rc = setsockopt(fd, SOL_SOCKET, SO_RCVTIMEO, &tv, sizeof(tv));
    if (rc == 0) rc = setsockopt(fd, SOL_SOCKET, SO_SNDTIMEO, &tv, sizeof(tv));
    int e = errno;
    karsis_fd_release(h);
    if (rc != 0) return karsis_errno_to_io(e);
    return KARSIS_IO_ERR_OK;
}

int32_t KARSIS_STD_net_conn_shutdownWrite(KARSIS_NET_TCP_CONN *c) {
    int32_t err = 0;
    uint64_t h = c->handle;
    int fd = karsis_fd_lookup(h, 1, 0, &err);
    if (fd < 0) return err;
    int rc = shutdown(fd, SHUT_WR);
    int e = errno;
    karsis_fd_release(h);
    return rc == 0 ? KARSIS_IO_ERR_OK : karsis_errno_to_io(e);
}

int32_t KARSIS_STD_net_conn_close(KARSIS_NET_TCP_CONN *c) {
    KARSIS_FS_FILE tmp = { c->handle };
    return KARSIS_STD_fs_file_close(&tmp);
}

void KARSIS_STD_net_udpBind(KARSIS_OPT_UDP_SOCK *out_s, int32_t *out_err, KARSIS_NET_SOCKADDR addr) {
    KARSIS_ZERO_OBJ(*out_s);
    struct sockaddr_storage ss;
    socklen_t sl = karsis_fill_sockaddr(addr, &ss);
    int fd = socket(ss.ss_family, SOCK_DGRAM | SOCK_CLOEXEC, 0);
#if SOCK_CLOEXEC == 0
    if (fd >= 0) fcntl(fd, F_SETFD, FD_CLOEXEC);
#endif
    if (fd < 0) { *out_err = karsis_errno_to_io(errno); return; }
    if (bind(fd, (struct sockaddr *)&ss, sl) != 0) {
        int e = errno; close(fd); *out_err = karsis_errno_to_io(e); return;
    }
    uint64_t h = 0;
    if (!karsis_fd_alloc(fd, NULL, 0, 0, &h)) { close(fd); *out_err = 17; return; }
    out_s->value.handle = h;
    out_s->valid = 1;
    *out_err = KARSIS_IO_ERR_OK;
}

void KARSIS_STD_net_udp_recvFrom(size_t *out_n, KARSIS_NET_SOCKADDR *out_peer, int32_t *out_err, KARSIS_NET_UDP_SOCK *s, KARSIS_VIEW_ui8 buf) {
    *out_n = 0; KARSIS_ZERO_OBJ(*out_peer);
    uint64_t h = s->handle;
    int fd = karsis_fd_lookup(h, 0, 0, out_err);
    if (fd < 0) return;
    struct sockaddr_storage ss;
    socklen_t slen = sizeof(ss);
    if (buf.len > 0 && buf.data == NULL) {
        karsis_fd_release(h);
        *out_err = KARSIS_IO_ERR_INVALID_ARG;
        return;
    }
    uint8_t karsis_empty = 0;
    void *karsis_buf = (buf.len > 0) ? (void *)buf.data : (void *)&karsis_empty;
#if defined(__linux__) && defined(MSG_TRUNC)
    ssize_t r;
    do {
        r = recvfrom(fd, karsis_buf, buf.len, MSG_TRUNC, (struct sockaddr *)&ss, &slen);
    } while (r < 0 && errno == EINTR);
    int e = errno;
    karsis_fd_release(h);
    if (r < 0) { *out_err = karsis_errno_to_io(e); return; }
    if ((size_t)r > buf.len) {
        *out_n = buf.len;
        *out_peer = karsis_read_sockaddr(&ss);
        *out_err = KARSIS_IO_ERR_BUFFER_TOO_SMALL;
        return;
    }
#elif defined(MSG_TRUNC)
    struct iovec iov;
    iov.iov_base = karsis_buf;
    iov.iov_len = buf.len;
    struct msghdr msg;
    memset(&msg, 0, sizeof(msg));
    msg.msg_name = &ss;
    msg.msg_namelen = slen;
    msg.msg_iov = &iov;
    msg.msg_iovlen = 1;
    ssize_t r;
    do {
        msg.msg_namelen = sizeof(ss);
        msg.msg_flags = 0;
        r = recvmsg(fd, &msg, 0);
    } while (r < 0 && errno == EINTR);
    int e = errno;
    karsis_fd_release(h);
    if (r < 0) { *out_err = karsis_errno_to_io(e); return; }
    if (msg.msg_flags & MSG_TRUNC) {
        *out_n = buf.len;
        *out_peer = karsis_read_sockaddr(&ss);
        *out_err = KARSIS_IO_ERR_BUFFER_TOO_SMALL;
        return;
    }
#else
    ssize_t r;
    do {
        r = recvfrom(fd, karsis_buf, buf.len, 0, (struct sockaddr *)&ss, &slen);
    } while (r < 0 && errno == EINTR);
    int e = errno;
    karsis_fd_release(h);
    if (r < 0) { *out_err = karsis_errno_to_io(e); return; }
#endif
    *out_n = (size_t)r;
    *out_peer = karsis_read_sockaddr(&ss);
    *out_err = KARSIS_IO_ERR_OK;
}

void KARSIS_STD_net_udp_sendTo(size_t *out_n, int32_t *out_err, KARSIS_NET_UDP_SOCK *s, KARSIS_IMVIEW_ui8 data, KARSIS_NET_SOCKADDR dst) {
    *out_n = 0;
    uint64_t h = s->handle;
    int fd = karsis_fd_lookup(h, 0, 0, out_err);
    if (fd < 0) return;
    struct sockaddr_storage ss;
    socklen_t slen = karsis_fill_sockaddr(dst, &ss);
    int dom = 0;
    socklen_t dlen = sizeof(dom);
#ifdef SO_DOMAIN
    if (getsockopt(fd, SOL_SOCKET, SO_DOMAIN, &dom, &dlen) == 0 && dom != ss.ss_family) {
        karsis_fd_release(h);
        *out_err = KARSIS_IO_ERR_INVALID_ARG;
        return;
    }
#else
    (void)dom; (void)dlen;
#endif
    if (data.len > 0 && data.data == NULL) {
        karsis_fd_release(h);
        *out_err = KARSIS_IO_ERR_INVALID_ARG;
        return;
    }
    uint8_t karsis_empty = 0;
    const void *karsis_ptr = (data.len > 0) ? (const void *)data.data : (const void *)&karsis_empty;
    ssize_t w;
    do {
        w = sendto(fd, karsis_ptr, data.len, 0, (struct sockaddr *)&ss, slen);
    } while (w < 0 && errno == EINTR);
    int e = errno;
    karsis_fd_release(h);
    if (w < 0) { *out_err = karsis_errno_to_io(e); return; }
    *out_n = (size_t)w;
    *out_err = KARSIS_IO_ERR_OK;
}

int32_t KARSIS_STD_net_udp_close(KARSIS_NET_UDP_SOCK *s) {
    KARSIS_FS_FILE tmp = { s->handle };
    return KARSIS_STD_fs_file_close(&tmp);
}
#endif /* !KARSIS_METAL */
