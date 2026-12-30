#if defined(__linux__) && !defined(_GNU_SOURCE) && !defined(KARSIS_METAL)
#define _GNU_SOURCE
#endif
#include "karsis_runtime.h"

#if defined(KARSIS_METAL)
KARSIS_CLEANUP_NODE_T *KARSIS_CLEANUP_LIST = NULL;
uintptr_t KARSIS_SP_LOW = UINTPTR_MAX;
#if defined(__x86_64__) || defined(_M_X64) || defined(__aarch64__) || defined(__riscv)
uint32_t KARSIS_SPIN_DEPTH[KARSIS_MAX_CPUS];
uint8_t KARSIS_SPIN_SAVED_IRQ[KARSIS_MAX_CPUS];
uint8_t KARSIS_IN_TRAP[KARSIS_MAX_CPUS];
uint8_t KARSIS_TRAP_CAN_PREEMPT[KARSIS_MAX_CPUS];
#endif
#else
KARSIS_THREAD_LOCAL KARSIS_CLEANUP_NODE_T *KARSIS_CLEANUP_LIST = NULL;
KARSIS_THREAD_LOCAL uintptr_t KARSIS_SP_LOW = UINTPTR_MAX;
#endif

#if defined(KARSIS_METAL)
void *memset(void *dst, int c, size_t n) {
    unsigned char *p = (unsigned char *)dst;
    unsigned char v = (unsigned char)c;
    for (size_t i = 0; i < n; i++) p[i] = v;
    return dst;
}
void *memcpy(void *dst, const void *src, size_t n) {
    unsigned char *d = (unsigned char *)dst;
    const unsigned char *s = (const unsigned char *)src;
    for (size_t i = 0; i < n; i++) d[i] = s[i];
    return dst;
}
void *memmove(void *dst, const void *src, size_t n) {
    unsigned char *d = (unsigned char *)dst;
    const unsigned char *s = (const unsigned char *)src;
    uintptr_t du = (uintptr_t)d;
    uintptr_t su = (uintptr_t)s;
    if (du < su) {
        for (size_t i = 0; i < n; i++) d[i] = s[i];
    } else if (du > su) {
        for (size_t i = n; i > 0; i--) d[i - 1] = s[i - 1];
    }
    return dst;
}
int memcmp(const void *a, const void *b, size_t n) {
    const unsigned char *pa = (const unsigned char *)a;
    const unsigned char *pb = (const unsigned char *)b;
    for (size_t i = 0; i < n; i++) {
        if (pa[i] != pb[i]) return (int)pa[i] - (int)pb[i];
    }
    return 0;
}
#else
int KARSIS_ARGC = 0;
char **KARSIS_ARGV = NULL;
KARSIS_THREAD_LOCAL KARSIS_ENV_T *KARSIS_ACTIVE_ENV = NULL;
static KARSIS_THREAD_LOCAL int karsis_in_fatal_cleanup = 0;
#endif

__attribute__((noinline))
void KARSIS_WIPE_BYTES(void *ptr, size_t len) {
    if (ptr == NULL || len == 0) {
        return;
    }
#if !defined(KARSIS_METAL) && defined(__STDC_VERSION__) && __STDC_VERSION__ >= 202311L
    memset_explicit(ptr, 0, len);
#elif !defined(KARSIS_METAL) && (defined(__GLIBC__) || defined(__FreeBSD__) || defined(__OpenBSD__) || defined(__NetBSD__))
    explicit_bzero(ptr, len);
#else
    volatile unsigned char *p = (volatile unsigned char *)ptr;
    while (len-- > 0) {
        *p++ = 0;
    }
    __asm__ __volatile__("" ::: "memory");
#endif
}

void KARSIS_CLEANUP_TO(KARSIS_CLEANUP_NODE_T *mark) {
    while (KARSIS_CLEANUP_LIST != mark && KARSIS_CLEANUP_LIST != NULL) {
        KARSIS_CLEANUP_NODE_T *node = KARSIS_CLEANUP_LIST;
        KARSIS_CLEANUP_LIST = node->next;
        if (node->kind == KARSIS_CLEANUP_WIPE && node->ptr != NULL) {
            KARSIS_WIPE_BYTES(node->ptr, node->len);
        } else if (node->kind == KARSIS_CLEANUP_FREE_FN && node->fn != NULL) {
            node->fn(node->ptr);
        }
    }
}

void KARSIS_CLEANUP_ALL(void) {
    KARSIS_CLEANUP_TO(NULL);
}

#if !defined(KARSIS_METAL)
KARSIS_NORETURN void KARSIS_FAULT_UNWIND(void) {
    if (karsis_in_fatal_cleanup) {
        KARSIS_SCRUB_AND_TRAP();
    }
    karsis_in_fatal_cleanup = 1;
    if (KARSIS_ACTIVE_ENV != NULL && KARSIS_ACTIVE_ENV->is_producer) {
        KARSIS_ENV_T *env = KARSIS_ACTIVE_ENV;
        KARSIS_ACTIVE_ENV = env->prev_env;
        KARSIS_CLEANUP_TO(env->cleanup_mark);
        karsis_in_fatal_cleanup = 0;
        longjmp(env->buf, 1);
    }
    KARSIS_CLEANUP_ALL();
    KARSIS_SCRUB_AND_TRAP();
}

static int32_t karsis_write_all_fd(int fd, const uint8_t *data, size_t len) {
    size_t off = 0;
    while (off < len) {
        ssize_t n = write(fd, data + off, len - off);
        if (n < 0) {
            if (errno == EINTR) continue;
            if (errno == EPIPE) return KARSIS_IO_ERR_BROKEN_PIPE;
            return KARSIS_IO_ERR_IO_FAIL;
        }
        if (n == 0) return KARSIS_IO_ERR_IO_FAIL;
        off += (size_t)n;
    }
    return KARSIS_IO_ERR_OK;
}

int32_t KARSIS_STD_io_print(KARSIS_IMVIEW_char s) {
    if (s.len == 0) return KARSIS_IO_ERR_OK;
    return karsis_write_all_fd(STDOUT_FILENO, s.data, s.len);
}

int32_t KARSIS_STD_io_println(KARSIS_IMVIEW_char s) {
    int32_t e = KARSIS_STD_io_print(s);
    if (e != KARSIS_IO_ERR_OK) return e;
    uint8_t nl = '\n';
    return karsis_write_all_fd(STDOUT_FILENO, &nl, 1);
}

int32_t KARSIS_STD_io_eprint(KARSIS_IMVIEW_char s) {
    if (s.len == 0) return KARSIS_IO_ERR_OK;
    return karsis_write_all_fd(STDERR_FILENO, s.data, s.len);
}

int32_t KARSIS_STD_io_eprintln(KARSIS_IMVIEW_char s) {
    int32_t e = KARSIS_STD_io_eprint(s);
    if (e != KARSIS_IO_ERR_OK) return e;
    uint8_t nl = '\n';
    return karsis_write_all_fd(STDERR_FILENO, &nl, 1);
}

int32_t KARSIS_STD_io_flush(void) {
    return fflush(stdout) == 0 ? KARSIS_IO_ERR_OK : KARSIS_IO_ERR_IO_FAIL;
}

void KARSIS_STD_io_write(size_t *out_n, int32_t *out_err, KARSIS_IMVIEW_ui8 data) {
    int32_t e = data.len == 0 ? KARSIS_IO_ERR_OK : karsis_write_all_fd(STDOUT_FILENO, data.data, data.len);
    *out_n = (e == KARSIS_IO_ERR_OK) ? data.len : 0;
    *out_err = e;
}

void KARSIS_STD_io_ewrite(size_t *out_n, int32_t *out_err, KARSIS_IMVIEW_ui8 data) {
    int32_t e = data.len == 0 ? KARSIS_IO_ERR_OK : karsis_write_all_fd(STDERR_FILENO, data.data, data.len);
    *out_n = (e == KARSIS_IO_ERR_OK) ? data.len : 0;
    *out_err = e;
}

static pthread_mutex_t KARSIS_STDIN_READ_MTX = PTHREAD_MUTEX_INITIALIZER;
static pthread_mutex_t KARSIS_STDIN_PB_MTX = PTHREAD_MUTEX_INITIALIZER;
static uint8_t KARSIS_STDIN_PB[16];
static size_t KARSIS_STDIN_PB_LEN = 0;

size_t karsis_stdin_drain_pb(uint8_t *dst, size_t max_bytes, int wipe) {
    if (max_bytes == 0) return 0;
    pthread_mutex_lock(&KARSIS_STDIN_PB_MTX);
    size_t take = 0;
    if (KARSIS_STDIN_PB_LEN > 0) {
        take = KARSIS_STDIN_PB_LEN < max_bytes ? KARSIS_STDIN_PB_LEN : max_bytes;
        memcpy(dst, KARSIS_STDIN_PB, take);
        KARSIS_STDIN_PB_LEN -= take;
        if (KARSIS_STDIN_PB_LEN > 0) {
            memmove(KARSIS_STDIN_PB, KARSIS_STDIN_PB + take, KARSIS_STDIN_PB_LEN);
        }
        if (wipe) {
            KARSIS_WIPE_BYTES(KARSIS_STDIN_PB + KARSIS_STDIN_PB_LEN, sizeof(KARSIS_STDIN_PB) - KARSIS_STDIN_PB_LEN);
        }
    }
    pthread_mutex_unlock(&KARSIS_STDIN_PB_MTX);
    return take;
}

static ssize_t karsis_stdin_read_ex(uint8_t *dst, size_t max_bytes, int wipe) {
    if (max_bytes == 0) return 0;
    size_t pb = karsis_stdin_drain_pb(dst, max_bytes, wipe);
    if (pb > 0) return (ssize_t)pb;
    return read(STDIN_FILENO, dst, max_bytes);
}

static ssize_t karsis_stdin_read(uint8_t *dst, size_t max_bytes) {
    return karsis_stdin_read_ex(dst, max_bytes, 0);
}

static void karsis_stdin_unread(uint8_t b) {
    pthread_mutex_lock(&KARSIS_STDIN_PB_MTX);
    if (KARSIS_STDIN_PB_LEN >= sizeof(KARSIS_STDIN_PB)) {
        pthread_mutex_unlock(&KARSIS_STDIN_PB_MTX);
        KARSIS_TRAP();
    }
    memmove(KARSIS_STDIN_PB + 1, KARSIS_STDIN_PB, KARSIS_STDIN_PB_LEN);
    KARSIS_STDIN_PB[0] = b;
    KARSIS_STDIN_PB_LEN++;
    pthread_mutex_unlock(&KARSIS_STDIN_PB_MTX);
}

static void karsis_io_read_locked(size_t *out_n, int32_t *out_err, void *data, size_t max_bytes, int wipe) {
    for (;;) {
        ssize_t r = karsis_stdin_read_ex((uint8_t *)data, max_bytes, wipe);
        if (r < 0) {
            if (errno == EINTR) continue;
            KARSIS_WIPE_BYTES(data, max_bytes);
            *out_n = 0; *out_err = KARSIS_IO_ERR_IO_FAIL; return;
        }
        if (r == 0) {
            if (wipe) KARSIS_WIPE_BYTES(data, max_bytes);
            *out_n = 0; *out_err = KARSIS_IO_ERR_END_OF_FILE; return;
        }
        *out_n = (size_t)r; *out_err = KARSIS_IO_ERR_OK; return;
    }
}

static void karsis_io_read_impl(size_t *out_n, int32_t *out_err, void *data, size_t max_bytes, int wipe) {
    if (max_bytes == 0) { *out_n = 0; *out_err = KARSIS_IO_ERR_OK; return; }
    pthread_mutex_lock(&KARSIS_STDIN_READ_MTX);
    karsis_io_read_locked(out_n, out_err, data, max_bytes, wipe);
    pthread_mutex_unlock(&KARSIS_STDIN_READ_MTX);
}

void KARSIS_STD_io_read(size_t *out_n, int32_t *out_err, void *data, size_t max_bytes) {
    karsis_io_read_impl(out_n, out_err, data, max_bytes, 0);
}

static void karsis_restore_termios(void *p) {
    struct termios *orig = (struct termios *)p;
    if (orig != NULL) {
        tcsetattr(STDIN_FILENO, TCSADRAIN, orig);
    }
}

void KARSIS_STD_io_read_secret(size_t *out_n, int32_t *out_err, void *data, size_t max_bytes) {
    if (max_bytes == 0) { *out_n = 0; *out_err = KARSIS_IO_ERR_OK; return; }
    pthread_mutex_lock(&KARSIS_STDIN_READ_MTX);
    struct termios orig;
    int restored = 0;
    KARSIS_CLEANUP_NODE_T cln;
    if (isatty(STDIN_FILENO) && tcgetattr(STDIN_FILENO, &orig) == 0) {
        struct termios noecho = orig;
        noecho.c_lflag &= ~(tcflag_t)ECHO;
        if (tcsetattr(STDIN_FILENO, TCSADRAIN, &noecho) == 0) {
            KARSIS_CLEANUP_NODE_INIT_FN(&cln, &orig, karsis_restore_termios);
            KARSIS_CLEANUP_PUSH(&cln);
            restored = 1;
        }
    }
    karsis_io_read_locked(out_n, out_err, data, max_bytes, 1);
    if (restored) {
        KARSIS_CLEANUP_POP(&cln);
        tcsetattr(STDIN_FILENO, TCSADRAIN, &orig);
    }
    pthread_mutex_unlock(&KARSIS_STDIN_READ_MTX);
}

void KARSIS_STD_io_readLine(size_t *out_n, int32_t *out_err, KARSIS_VIEW_char buf) {
    size_t n = 0;
    pthread_mutex_lock(&KARSIS_STDIN_READ_MTX);
    if (buf.len == 0) {
        uint8_t ch = 0;
        ssize_t r;
        do { r = karsis_stdin_read(&ch, 1); } while (r < 0 && errno == EINTR);
        if (r == 0) { pthread_mutex_unlock(&KARSIS_STDIN_READ_MTX); *out_n = 0; *out_err = KARSIS_IO_ERR_END_OF_FILE; return; }
        if (r < 0) { pthread_mutex_unlock(&KARSIS_STDIN_READ_MTX); *out_n = 0; *out_err = KARSIS_IO_ERR_IO_FAIL; return; }
        karsis_stdin_unread(ch);
        pthread_mutex_unlock(&KARSIS_STDIN_READ_MTX);
        *out_n = 0; *out_err = KARSIS_IO_ERR_BUFFER_TOO_SMALL; return;
    }
    while (n < buf.len) {
        uint8_t ch = 0;
        ssize_t r = karsis_stdin_read(&ch, 1);
        if (r == 0) {
            pthread_mutex_unlock(&KARSIS_STDIN_READ_MTX);
            if (n == 0) { *out_n = 0; *out_err = KARSIS_IO_ERR_END_OF_FILE; return; }
            *out_n = n; *out_err = KARSIS_IO_ERR_OK; return;
        }
        if (r < 0) {
            if (errno == EINTR) continue;
            pthread_mutex_unlock(&KARSIS_STDIN_READ_MTX);
            *out_n = n; *out_err = KARSIS_IO_ERR_IO_FAIL; return;
        }
        if (ch == '\n') {
            pthread_mutex_unlock(&KARSIS_STDIN_READ_MTX);
            if (n > 0 && buf.data[n - 1] == '\r') n--;
            *out_n = n; *out_err = KARSIS_IO_ERR_OK; return;
        }
        buf.data[n++] = ch;
    }
    {
        uint8_t ch = 0;
        ssize_t r;
        do { r = karsis_stdin_read(&ch, 1); } while (r < 0 && errno == EINTR);
        if (r == 1 && ch == '\n') {
            pthread_mutex_unlock(&KARSIS_STDIN_READ_MTX);
            if (n > 0 && buf.data[n - 1] == '\r') n--;
            *out_n = n; *out_err = KARSIS_IO_ERR_OK; return;
        }
        if (r == 1 && ch == '\r') {
            uint8_t ch2 = 0;
            ssize_t r2;
            do { r2 = karsis_stdin_read(&ch2, 1); } while (r2 < 0 && errno == EINTR);
            if (r2 == 1 && ch2 == '\n') {
                pthread_mutex_unlock(&KARSIS_STDIN_READ_MTX);
                *out_n = n; *out_err = KARSIS_IO_ERR_OK; return;
            }
            if (r2 == 1) {
                karsis_stdin_unread(ch2);
            }
            karsis_stdin_unread(ch);
        } else if (r == 1) {
            karsis_stdin_unread(ch);
        }
    }
    pthread_mutex_unlock(&KARSIS_STDIN_READ_MTX);
    *out_n = n;
    *out_err = KARSIS_IO_ERR_BUFFER_TOO_SMALL;
}

void KARSIS_STD_io_termInfo(KARSIS_IO_TERMINFO *out_info, int32_t *out_err) {
    KARSIS_IO_TERMINFO info = { 80u, 24u, 0u, 0u };
    int fd = STDOUT_FILENO;
    if (isatty(fd)) {
        info.isTty = 1u;
        struct winsize ws;
        if (ioctl(fd, TIOCGWINSZ, &ws) == 0 && ws.ws_col > 0 && ws.ws_row > 0) {
            info.cols = (size_t)ws.ws_col;
            info.rows = (size_t)ws.ws_row;
        }
    }
    const char *lang = getenv("LANG");
    const char *lc = getenv("LC_ALL");
    const char *chk = (lc && lc[0]) ? lc : lang;
    if (chk && (strstr(chk, "UTF-8") || strstr(chk, "utf8") || strstr(chk, "UTF8"))) {
        info.supportsUtf8 = 1u;
    }
    if (out_info) *out_info = info;
    if (out_err) *out_err = KARSIS_IO_ERR_OK;
}

KARSIS_NORETURN void KARSIS_STD_os_exit(int32_t code) {
    KARSIS_CLEANUP_ALL();
    if (KARSIS_ACTIVE_ENV != NULL) {
        KARSIS_WIPE_BYTES(&KARSIS_ACTIVE_ENV->buf, sizeof(KARSIS_ACTIVE_ENV->buf));
    }
    KARSIS_SCRUB_STACK_AND_RESET();
    KARSIS_SCRUB_REGS();
    _exit(code);
}

size_t KARSIS_STD_os_argc(void) {
    return (size_t)KARSIS_ARGC;
}

uint64_t KARSIS_STD_time_now(void) {
    struct timespec ts;
    clock_gettime(CLOCK_MONOTONIC, &ts);
    return (uint64_t)ts.tv_sec * 1000000000ULL + (uint64_t)ts.tv_nsec;
}

KARSIS_TIME_SYSTEMTIME KARSIS_STD_time_unixNow(void) {
    struct timespec ts;
    clock_gettime(CLOCK_REALTIME, &ts);
    KARSIS_TIME_SYSTEMTIME st;
    st.secs = (int64_t)ts.tv_sec;
    st.nanos = (uint32_t)ts.tv_nsec;
    return st;
}

void KARSIS_STD_time_sleep(uint64_t ns) {
    if (ns == 0) return;
    uint64_t remaining = ns;
    const uint64_t chunk = 10000000ULL;
    uint64_t now = KARSIS_STD_time_now();
    uint64_t deadline = (UINT64_MAX - now < ns) ? UINT64_MAX : (now + ns);
    while (remaining > 0) {
        int in_prod = (KARSIS_ACTIVE_ENV != NULL && KARSIS_ACTIVE_ENV->is_producer && KARSIS_ACTIVE_ENV->cancel_fd >= 0);
        if (in_prod) {
            uint64_t cur = KARSIS_STD_time_now();
            if (cur >= deadline) break;
            remaining = deadline - cur;
            uint64_t step = (remaining > chunk) ? chunk : remaining;
            struct pollfd pfd = { KARSIS_ACTIVE_ENV->cancel_fd, POLLIN, 0 };
            int ms = (int)(step / 1000000ULL);
            if (ms == 0 && step > 0) ms = 1;
            int pr = poll(&pfd, 1, ms);
            if (pr > 0 && (pfd.revents & (POLLIN | POLLERR | POLLHUP))) {
                break;
            }
            if (pr < 0 && errno == EINTR) continue;
        } else {
            uint64_t step = remaining;
            struct timespec req, rem;
            req.tv_sec = (time_t)(step / 1000000000ULL);
            req.tv_nsec = (long)(step % 1000000000ULL);
            while (nanosleep(&req, &rem) == -1 && errno == EINTR) {
                req = rem;
            }
            remaining -= step;
        }
    }
}
#endif /* !KARSIS_METAL */

KARSIS_TIME_DATETIME KARSIS_STD_time_toUTC(KARSIS_TIME_SYSTEMTIME st) {
    int64_t days = st.secs / 86400;
    int64_t sod = st.secs % 86400;
    if (sod < 0) {
        sod += 86400;
        days -= 1;
    }
    int64_t z = days + 719468;
    int64_t era = (z >= 0 ? z : z - 146096) / 146097;
    int64_t doe = z - era * 146097;
    int64_t yoe = (doe - doe / 1460 + doe / 36524 - doe / 146096) / 365;
    int64_t y = yoe + era * 400;
    int64_t doy = doe - (365 * yoe + yoe / 4 - yoe / 100);
    int64_t mp = (5 * doy + 2) / 153;
    int64_t d = doy - (153 * mp + 2) / 5 + 1;
    int64_t m = mp + (mp < 10 ? 3 : -9);
    if (m <= 2) y += 1;
    KARSIS_TIME_DATETIME dt;
    dt.year = (int32_t)y;
    dt.month = (uint8_t)m;
    dt.day = (uint8_t)d;
    dt.hour = (uint8_t)(sod / 3600);
    dt.min = (uint8_t)((sod % 3600) / 60);
    dt.sec = (uint8_t)(sod % 60);
    dt.nanos = st.nanos;
    return dt;
}

KARSIS_TIME_SYSTEMTIME KARSIS_STD_time_toSystemTime(KARSIS_TIME_DATETIME dt) {
    int64_t y = (int64_t)dt.year - (dt.month <= 2 ? 1 : 0);
    int64_t era = (y >= 0 ? y : y - 399) / 400;
    int64_t yoe = y - era * 400;
    int64_t m = (int64_t)dt.month;
    int64_t d = (int64_t)dt.day;
    int64_t doy = (153 * (m + (m > 2 ? -3 : 9)) + 2) / 5 + d - 1;
    int64_t doe = yoe * 365 + yoe / 4 - yoe / 100 + doy;
    int64_t days = era * 146097 + doe - 719468;
    KARSIS_TIME_SYSTEMTIME st;
    st.secs = days * 86400 + (int64_t)dt.hour * 3600 + (int64_t)dt.min * 60 + (int64_t)dt.sec;
    st.nanos = dt.nanos;
    return st;
}

void karsis_strbuf_str(uint8_t *data, size_t cap, size_t *count, int32_t *code, KARSIS_IMVIEW_char s) {
    if (*code != KARSIS_CONV_ERR_OK) return;
    if (s.len > cap - *count) { *code = KARSIS_CONV_ERR_BUFFER_TOO_SMALL; return; }
    if (s.len > 0) memcpy(data + *count, s.data, s.len);
    *count += s.len;
}
void karsis_strbuf_ch(uint8_t *data, size_t cap, size_t *count, int32_t *code, uint8_t c) {
    if (*code != KARSIS_CONV_ERR_OK) return;
    if (*count >= cap) { *code = KARSIS_CONV_ERR_BUFFER_TOO_SMALL; return; }
    data[(*count)++] = c;
}
#define KARSIS_STRBUF_FMT_FN(name, params, call) \
    void karsis_strbuf_##name(uint8_t *data, size_t cap, size_t *count, int32_t *code, params) { \
        if (*code != KARSIS_CONV_ERR_OK) return; \
        size_t n = 0; int32_t e = KARSIS_CONV_ERR_OK; \
        KARSIS_VIEW_char dst = { data + *count, cap - *count }; \
        KARSIS_STD_conv_##name(&n, &e, call, dst); \
        if (e != KARSIS_CONV_ERR_OK) { *code = e; return; } \
        *count += n; \
    }
KARSIS_STRBUF_FMT_FN(fmt_i64, int64_t v, v)
KARSIS_STRBUF_FMT_FN(fmt_u64, uint64_t v, v)
KARSIS_STRBUF_FMT_FN(fmt_bool, uint8_t v, v)
void karsis_strbuf_fmtRadix(uint8_t *data, size_t cap, size_t *count, int32_t *code, uint64_t v, uint8_t base) {
    if (*code != KARSIS_CONV_ERR_OK) return;
    size_t n = 0; int32_t e = KARSIS_CONV_ERR_OK;
    KARSIS_VIEW_char dst = { data + *count, cap - *count };
    KARSIS_STD_conv_fmtRadix(&n, &e, v, base, dst);
    if (e != KARSIS_CONV_ERR_OK) { *code = e; return; }
    *count += n;
}
void karsis_strbuf_fmtFloat(uint8_t *data, size_t cap, size_t *count, int32_t *code, double v, uint8_t prec) {
    if (*code != KARSIS_CONV_ERR_OK) return;
    size_t n = 0; int32_t e = KARSIS_CONV_ERR_OK;
    KARSIS_VIEW_char dst = { data + *count, cap - *count };
    KARSIS_STD_conv_fmtFloat(&n, &e, v, prec, dst);
    if (e != KARSIS_CONV_ERR_OK) { *code = e; return; }
    *count += n;
}
#undef KARSIS_STRBUF_FMT_FN

void KARSIS_STD_conv_fmt_u64(size_t *out_n, int32_t *out_err, uint64_t v, KARSIS_VIEW_char buf) {
    KARSIS_STD_conv_fmtRadix(out_n, out_err, v, 10u, buf);
}

void KARSIS_STD_conv_fmt_i64(size_t *out_n, int32_t *out_err, int64_t v, KARSIS_VIEW_char buf) {
    char tmp[32];
    size_t len = 0;
    uint64_t mag;
    int neg = 0;
    if (v < 0) {
        neg = 1;
        mag = (uint64_t)(-(v + 1)) + 1u;
    } else {
        mag = (uint64_t)v;
    }
    if (mag == 0) {
        tmp[len++] = '0';
    } else {
        while (mag > 0) {
            tmp[len++] = (char)('0' + (mag % 10u));
            mag /= 10u;
        }
    }
    if (neg) tmp[len++] = '-';
    if (len > buf.len) {
        *out_n = 0;
        *out_err = KARSIS_CONV_ERR_BUFFER_TOO_SMALL;
        return;
    }
    for (size_t i = 0; i < len; i++) {
        buf.data[i] = (uint8_t)tmp[len - 1 - i];
    }
    *out_n = len;
    *out_err = KARSIS_CONV_ERR_OK;
}

void KARSIS_STD_conv_fmt_bool(size_t *out_n, int32_t *out_err, uint8_t v, KARSIS_VIEW_char buf) {
    const char *s = v ? "true" : "false";
    size_t len = v ? 4u : 5u;
    if (len > buf.len) {
        *out_n = 0;
        *out_err = KARSIS_CONV_ERR_BUFFER_TOO_SMALL;
        return;
    }
    memcpy(buf.data, s, len);
    *out_n = len;
    *out_err = KARSIS_CONV_ERR_OK;
}

void KARSIS_STD_conv_fmtRadix(size_t *out_n, int32_t *out_err, uint64_t v, uint8_t base, KARSIS_VIEW_char buf) {
    static const char digits[] = "0123456789abcdefghijklmnopqrstuvwxyz";
    char tmp[65];
    size_t len = 0;
    if (base < 2 || base > 36) {
        *out_n = 0;
        *out_err = KARSIS_CONV_ERR_INVALID_SYNTAX;
        return;
    }
    if (v == 0) {
        tmp[len++] = '0';
    } else {
        while (v > 0) {
            tmp[len++] = digits[v % base];
            v /= base;
        }
    }
    if (len > buf.len) {
        *out_n = 0;
        *out_err = KARSIS_CONV_ERR_BUFFER_TOO_SMALL;
        return;
    }
    for (size_t i = 0; i < len; i++) {
        buf.data[i] = (uint8_t)tmp[len - 1 - i];
    }
    *out_n = len;
    *out_err = KARSIS_CONV_ERR_OK;
}

void KARSIS_STD_conv_fmtFloat(size_t *out_n, int32_t *out_err, double v, uint8_t prec, KARSIS_VIEW_char buf) {
#if defined(KARSIS_METAL)
    (void)v; (void)prec; (void)buf;
    *out_n = 0;
    *out_err = KARSIS_CONV_ERR_INVALID_SYNTAX;
    return;
#else
    if (isnan(v) || isinf(v)) {
        *out_n = 0;
        *out_err = KARSIS_CONV_ERR_INVALID_SYNTAX;
        return;
    }
    if (buf.len == 0) {
        *out_n = 0;
        *out_err = KARSIS_CONV_ERR_BUFFER_TOO_SMALL;
        return;
    }
    if (buf.len < 640u) {
        char tmp[640];
        size_t cap = buf.len + 1u;
        int written = snprintf(tmp, cap, "%.*f", (int)prec, v);
        if (written < 0 || (size_t)written > buf.len) {
            *out_n = 0;
            *out_err = KARSIS_CONV_ERR_BUFFER_TOO_SMALL;
            return;
        }
        memcpy(buf.data, tmp, (size_t)written);
        *out_n = (size_t)written;
        *out_err = KARSIS_CONV_ERR_OK;
    } else {
        int needed = snprintf(NULL, 0, "%.*f", (int)prec, v);
        if (needed < 0 || (size_t)needed > buf.len) {
            *out_n = 0;
            *out_err = KARSIS_CONV_ERR_BUFFER_TOO_SMALL;
            return;
        }
        if ((size_t)needed < buf.len) {
            int written = snprintf((char *)buf.data, buf.len, "%.*f", (int)prec, v);
            if (written < 0 || (size_t)written > buf.len) {
                *out_n = 0;
                *out_err = KARSIS_CONV_ERR_BUFFER_TOO_SMALL;
                return;
            }
            *out_n = (size_t)written;
            *out_err = KARSIS_CONV_ERR_OK;
        } else {
            size_t tcap = (size_t)needed + 1u;
            char *tmp = (char *)malloc(tcap);
            if (!tmp) {
                *out_n = 0;
                *out_err = KARSIS_CONV_ERR_BUFFER_TOO_SMALL;
                return;
            }
            int written = snprintf(tmp, tcap, "%.*f", (int)prec, v);
            if (written < 0 || (size_t)written != buf.len) {
                free(tmp);
                *out_n = 0;
                *out_err = KARSIS_CONV_ERR_BUFFER_TOO_SMALL;
                return;
            }
            memcpy(buf.data, tmp, (size_t)written);
            free(tmp);
            *out_n = (size_t)written;
            *out_err = KARSIS_CONV_ERR_OK;
        }
    }
#endif
}

void KARSIS_STD_conv_parse_bool(uint8_t *out_val, int32_t *out_err, KARSIS_IMVIEW_char s) {
    *out_val = 0u;
    if (s.len == 0) { *out_err = KARSIS_CONV_ERR_EMPTY; return; }
    if (s.len == 4 && memcmp(s.data, "true", 4) == 0) {
        *out_val = 1u;
        *out_err = KARSIS_CONV_ERR_OK;
        return;
    }
    if (s.len == 5 && memcmp(s.data, "false", 5) == 0) {
        *out_val = 0u;
        *out_err = KARSIS_CONV_ERR_OK;
        return;
    }
    *out_err = KARSIS_CONV_ERR_INVALID_SYNTAX;
}

#if !defined(KARSIS_METAL)
static int karsis_validate_strict_float(KARSIS_IMVIEW_char s) {
    size_t i = 0;
    if (s.len == 0 || s.len >= 512) return 0;
    if (s.data[i] == '-') i++;
    size_t int_digits = 0;
    while (i < s.len && s.data[i] >= '0' && s.data[i] <= '9') { int_digits++; i++; }
    if (int_digits == 0) return 0;
    if (i < s.len && s.data[i] == '.') {
        i++;
        size_t frac_digits = 0;
        while (i < s.len && s.data[i] >= '0' && s.data[i] <= '9') { frac_digits++; i++; }
        if (frac_digits == 0) return 0;
    }
    if (i < s.len && (s.data[i] == 'e' || s.data[i] == 'E')) {
        i++;
        if (i < s.len && (s.data[i] == '+' || s.data[i] == '-')) i++;
        size_t exp_digits = 0;
        while (i < s.len && s.data[i] >= '0' && s.data[i] <= '9') { exp_digits++; i++; }
        if (exp_digits == 0) return 0;
    }
    return i == s.len;
}
static int karsis_prepare_float_parse(KARSIS_IMVIEW_char s, char tmp[512], int32_t *out_err) {
    if (s.len == 0) { *out_err = KARSIS_CONV_ERR_EMPTY; return 0; }
    if (!karsis_validate_strict_float(s)) { *out_err = KARSIS_CONV_ERR_INVALID_SYNTAX; return 0; }
    memcpy(tmp, s.data, s.len);
    tmp[s.len] = '\0';
    errno = 0;
    return 1;
}
#endif

void KARSIS_STD_conv_parse_double(double *out_val, int32_t *out_err, KARSIS_IMVIEW_char s) {
    *out_val = 0.0;
#if defined(KARSIS_METAL)
    (void)s;
    *out_err = KARSIS_CONV_ERR_INVALID_SYNTAX;
#else
    char tmp[512];
    if (!karsis_prepare_float_parse(s, tmp, out_err)) return;
    char *end = NULL;
    double v = strtod(tmp, &end);
    if (end != tmp + s.len || isnan(v)) { *out_err = KARSIS_CONV_ERR_INVALID_SYNTAX; return; }
    if (errno == ERANGE && isinf(v)) { *out_err = KARSIS_CONV_ERR_OVERFLOW; return; }
    if (isinf(v)) { *out_err = KARSIS_CONV_ERR_INVALID_SYNTAX; return; }
    *out_val = v;
    *out_err = KARSIS_CONV_ERR_OK;
#endif
}

void KARSIS_STD_conv_parse_float(float *out_val, int32_t *out_err, KARSIS_IMVIEW_char s) {
    *out_val = 0.0f;
#if defined(KARSIS_METAL)
    (void)s;
    *out_err = KARSIS_CONV_ERR_INVALID_SYNTAX;
#else
    char tmp[512];
    if (!karsis_prepare_float_parse(s, tmp, out_err)) return;
    char *end = NULL;
    float v = strtof(tmp, &end);
    if (end != tmp + s.len || isnan(v)) { *out_err = KARSIS_CONV_ERR_INVALID_SYNTAX; return; }
    if (errno == ERANGE && isinf(v)) { *out_err = KARSIS_CONV_ERR_OVERFLOW; return; }
    if (isinf(v)) { *out_err = KARSIS_CONV_ERR_INVALID_SYNTAX; return; }
    *out_val = v;
    *out_err = KARSIS_CONV_ERR_OK;
#endif
}

size_t KARSIS_STD_slice_cstrLen(KARSIS_IMVIEW_char buf) {
    for (size_t i = 0; i < buf.len; i++) {
        if (buf.data[i] == 0) return i;
    }
    return buf.len;
}

/* @KARSIS_BRIDGES_C@ */
#if !defined(KARSIS_METAL)
void karsis_os_argv(size_t *out, int32_t *err, size_t idx, KARSIS_VIEW_char buf) {
    *out = 0;
    if (!KARSIS_ARGV || idx >= (size_t)KARSIS_ARGC) { *err = KARSIS_IO_ERR_INVALID_ARG; return; }
    const char *s = KARSIS_ARGV[idx];
    size_t l = strlen(s);
    if (l > buf.len) { *err = KARSIS_IO_ERR_BUFFER_TOO_SMALL; return; }
    if (l > 0) memcpy(buf.data, s, l);
    *out = l;
    *err = KARSIS_IO_ERR_OK;
}

void karsis_os_getenv(size_t *out, int32_t *err, KARSIS_IMVIEW_char key, uint8_t *buf, size_t buf_len, int wipe_on_err) {
    *out = 0;
    char ck[KARSIS_FS_MAX_PATH];
    if (!karsis_validate_path(key, ck)) { *err = 20; if (wipe_on_err) KARSIS_WIPE_BYTES(buf, buf_len); return; }
    const char *gv = getenv(ck);
    if (!gv) { *err = 3; if (wipe_on_err) KARSIS_WIPE_BYTES(buf, buf_len); return; }
    size_t gl = strlen(gv);
    if (gl > buf_len) { *err = KARSIS_IO_ERR_BUFFER_TOO_SMALL; if (wipe_on_err) KARSIS_WIPE_BYTES(buf, buf_len); return; }
    if (gl > 0) memcpy(buf, gv, gl);
    *out = gl;
    *err = KARSIS_IO_ERR_OK;
}

void karsis_os_cwd(size_t *out, int32_t *err, KARSIS_VIEW_char buf) {
    *out = 0;
    char cw[4096];
    if (!getcwd(cw, sizeof(cw))) { *err = KARSIS_IO_ERR_IO_FAIL; return; }
    size_t cl = strlen(cw);
    if (cl > buf.len) { *err = KARSIS_IO_ERR_BUFFER_TOO_SMALL; return; }
    if (cl > 0) memcpy(buf.data, cw, cl);
    *out = cl;
    *err = KARSIS_IO_ERR_OK;
}

int32_t karsis_os_chdir(KARSIS_IMVIEW_char path) {
    char cp[KARSIS_FS_MAX_PATH];
    if (!karsis_validate_path(path, cp)) return KARSIS_IO_ERR_INVALID_ARG;
    if (chdir(cp) != 0) return karsis_errno_to_io(errno);
    return KARSIS_IO_ERR_OK;
}

static _Thread_local int g_karsis_ws_in_worker = 0;

static void karsis_ws_pool_run(KARSIS_WS_POOL *pool) {
    g_karsis_ws_in_worker = 1;
    KARSIS_WS_TASK task;
    while (!__atomic_load_n(&pool->done, __ATOMIC_ACQUIRE)) {
        if (karsis_ws_steal(&pool->dq, &task)) {
            task.fn(task.arg);
        } else {
#if defined(_WIN32)
            SwitchToThread();
#else
            sched_yield();
#endif
        }
    }
    while (karsis_ws_steal(&pool->dq, &task)) {
        task.fn(task.arg);
    }
    g_karsis_ws_in_worker = 0;
}

#if defined(_WIN32)
static unsigned long __stdcall karsis_ws_worker_win32(void *arg) {
    karsis_ws_pool_run((KARSIS_WS_POOL *)arg);
    return 0;
}
#else
static void *karsis_ws_worker_posix(void *arg) {
    karsis_ws_pool_run((KARSIS_WS_POOL *)arg);
    return NULL;
}
#endif

int karsis_ws_pool_start(KARSIS_WS_POOL *pool, uint32_t workers) {
    if (!pool || workers == 0u || workers > KARSIS_WS_MAX_WORKERS) return 0;
    karsis_ws_init(&pool->dq);
    __atomic_store_n(&pool->done, 0, __ATOMIC_RELAXED);
    pool->worker_count = 0u;
    for (uint32_t i = 0u; i < workers; i++) {
#if defined(_WIN32)
        HANDLE h = CreateThread(NULL, 0, karsis_ws_worker_win32, pool, 0, NULL);
        if (!h) {
            karsis_ws_pool_drain_and_join(pool);
            return 0;
        }
        pool->threads[i] = (void *)h;
#else
        if (pthread_create(&pool->threads[i], NULL, karsis_ws_worker_posix, pool) != 0) {
            karsis_ws_pool_drain_and_join(pool);
            return 0;
        }
#endif
        pool->worker_count = i + 1u;
    }
    return 1;
}

int karsis_ws_pool_submit(KARSIS_WS_POOL *pool, void (*fn)(void *), void *arg) {
    if (!pool || !fn) return 0;
    return karsis_ws_push(&pool->dq, fn, arg);
}

void karsis_ws_pool_drain_and_join(KARSIS_WS_POOL *pool) {
    if (!pool) return;
    KARSIS_WS_TASK task;
    while (karsis_ws_pop(&pool->dq, &task)) {
        task.fn(task.arg);
    }
    __atomic_store_n(&pool->done, 1, __ATOMIC_RELEASE);
    for (uint32_t i = 0u; i < pool->worker_count; i++) {
#if defined(_WIN32)
        WaitForSingleObject((HANDLE)pool->threads[i], INFINITE);
        CloseHandle((HANDLE)pool->threads[i]);
#else
        pthread_join(pool->threads[i], NULL);
#endif
    }
    pool->worker_count = 0u;
}

static KARSIS_WS_POOL g_karsis_ws_pool;
static int g_karsis_ws_started = 0;
static int g_karsis_ws_shutting_down = 0;
static int g_karsis_ws_atexit_registered = 0;
#if defined(_WIN32)
static DWORD g_karsis_ws_shutdown_tid = 0;
static SRWLOCK g_karsis_ws_lock = SRWLOCK_INIT;
static CONDITION_VARIABLE g_karsis_ws_shutdown_cond = CONDITION_VARIABLE_INIT;
#else
static pthread_t g_karsis_ws_shutdown_tid;
static pthread_mutex_t g_karsis_ws_lock = PTHREAD_MUTEX_INITIALIZER;
static pthread_cond_t g_karsis_ws_shutdown_cond = PTHREAD_COND_INITIALIZER;
#endif

static inline void karsis_ws_global_lock(void) {
#if defined(_WIN32)
    AcquireSRWLockExclusive(&g_karsis_ws_lock);
#else
    pthread_mutex_lock(&g_karsis_ws_lock);
#endif
}

static inline void karsis_ws_global_unlock(void) {
#if defined(_WIN32)
    ReleaseSRWLockExclusive(&g_karsis_ws_lock);
#else
    pthread_mutex_unlock(&g_karsis_ws_lock);
#endif
}

void karsis_ws_global_shutdown(void) {
    karsis_ws_global_lock();
    while (g_karsis_ws_shutting_down) {
#if defined(_WIN32)
        if (g_karsis_ws_shutdown_tid == GetCurrentThreadId() || g_karsis_ws_in_worker) {
            karsis_ws_global_unlock();
            return;
        }
        SleepConditionVariableSRW(&g_karsis_ws_shutdown_cond, &g_karsis_ws_lock, INFINITE, 0);
#else
        if (pthread_equal(g_karsis_ws_shutdown_tid, pthread_self()) || g_karsis_ws_in_worker) {
            karsis_ws_global_unlock();
            return;
        }
        pthread_cond_wait(&g_karsis_ws_shutdown_cond, &g_karsis_ws_lock);
#endif
    }
    if (!g_karsis_ws_started) {
        karsis_ws_global_unlock();
        return;
    }
    g_karsis_ws_shutting_down = 1;
#if defined(_WIN32)
    g_karsis_ws_shutdown_tid = GetCurrentThreadId();
#else
    g_karsis_ws_shutdown_tid = pthread_self();
#endif
    g_karsis_ws_started = 0;
    karsis_ws_global_unlock();
    karsis_ws_pool_drain_and_join(&g_karsis_ws_pool);
    karsis_ws_global_lock();
    g_karsis_ws_shutting_down = 0;
#if defined(_WIN32)
    g_karsis_ws_shutdown_tid = 0;
    WakeAllConditionVariable(&g_karsis_ws_shutdown_cond);
#else
    pthread_cond_broadcast(&g_karsis_ws_shutdown_cond);
#endif
    karsis_ws_global_unlock();
}

int karsis_ws_global_submit(void (*fn)(void *), void *arg) {
    if (!fn) return 0;
    int ok = 0;
    karsis_ws_global_lock();
    if (g_karsis_ws_shutting_down) {
        karsis_ws_global_unlock();
        return 0;
    }
    if (!g_karsis_ws_started) {
        uint32_t w = KARSIS_WS_DEFAULT_WORKERS;
        if (w > KARSIS_WS_MAX_WORKERS) w = KARSIS_WS_MAX_WORKERS;
        if (karsis_ws_pool_start(&g_karsis_ws_pool, w)) {
            g_karsis_ws_started = 1;
            if (!g_karsis_ws_atexit_registered) {
                g_karsis_ws_atexit_registered = 1;
                atexit(karsis_ws_global_shutdown);
            }
        }
    }
    if (g_karsis_ws_started) {
        ok = karsis_ws_pool_submit(&g_karsis_ws_pool, fn, arg);
    }
    karsis_ws_global_unlock();
    return ok;
}
#endif /* !KARSIS_METAL */

