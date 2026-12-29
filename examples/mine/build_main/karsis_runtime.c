#include "karsis_runtime.h"

KARSIS_THREAD_LOCAL KARSIS_CLEANUP_NODE_T *KARSIS_CLEANUP_LIST = NULL;
#if defined(KARSIS_METAL)
uintptr_t KARSIS_SP_LOW = UINTPTR_MAX;
#if defined(__x86_64__) || defined(_M_X64)
uint32_t KARSIS_SPIN_DEPTH[KARSIS_MAX_CPUS];
uint8_t KARSIS_SPIN_SAVED_IRQ[KARSIS_MAX_CPUS];
uint8_t KARSIS_IN_TRAP[KARSIS_MAX_CPUS];
uint8_t KARSIS_TRAP_CAN_PREEMPT[KARSIS_MAX_CPUS];
#endif
#else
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
    if (d < s) {
        for (size_t i = 0; i < n; i++) d[i] = s[i];
    } else if (d > s) {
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
KARSIS_THREAD_LOCAL uint64_t KARSIS_ACTIVE_SERVICE_EPOCH = 0;
KARSIS_THREAD_LOCAL uint64_t KARSIS_NEXT_SERVICE_EPOCH = 1;
static KARSIS_THREAD_LOCAL int karsis_in_fatal_cleanup = 0;
#endif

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
    if (KARSIS_ACTIVE_ENV != NULL) {
        KARSIS_ENV_T *env = KARSIS_ACTIVE_ENV;
        KARSIS_ACTIVE_ENV = NULL;
        if (env->is_producer) {
            KARSIS_CLEANUP_ALL();
        } else {
            KARSIS_CLEANUP_TO(env->cleanup_mark);
#if !defined(KARSIS_METAL)
            KARSIS_FD_SWEEP_EPOCH(KARSIS_ACTIVE_SERVICE_EPOCH);
#endif
        }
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

static pthread_mutex_t KARSIS_STDIN_PB_MTX = PTHREAD_MUTEX_INITIALIZER;
static uint8_t KARSIS_STDIN_PB[2];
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
    if (KARSIS_STDIN_PB_LEN < 2) {
        memmove(KARSIS_STDIN_PB + 1, KARSIS_STDIN_PB, KARSIS_STDIN_PB_LEN);
        KARSIS_STDIN_PB[0] = b;
        KARSIS_STDIN_PB_LEN++;
    }
    pthread_mutex_unlock(&KARSIS_STDIN_PB_MTX);
}

static void karsis_io_read_impl(size_t *out_n, int32_t *out_err, void *data, size_t max_bytes, int wipe) {
    if (max_bytes == 0) { *out_n = 0; *out_err = KARSIS_IO_ERR_OK; return; }
    for (;;) {
        ssize_t r = karsis_stdin_read_ex((uint8_t *)data, max_bytes, wipe);
        if (r < 0) {
            if (errno == EINTR) continue;
            KARSIS_WIPE_BYTES(data, max_bytes);
            *out_n = 0; *out_err = KARSIS_IO_ERR_IO_FAIL; return;
        }
        if (r == 0) { *out_n = 0; *out_err = KARSIS_IO_ERR_END_OF_FILE; return; }
        *out_n = (size_t)r; *out_err = KARSIS_IO_ERR_OK; return;
    }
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
    karsis_io_read_impl(out_n, out_err, data, max_bytes, 1);
    if (restored) {
        KARSIS_CLEANUP_POP(&cln);
        tcsetattr(STDIN_FILENO, TCSADRAIN, &orig);
    }
}

void KARSIS_STD_io_readLine(size_t *out_n, int32_t *out_err, KARSIS_VIEW_char buf) {
    size_t n = 0;
    if (buf.len == 0) {
        uint8_t ch = 0;
        ssize_t r;
        do { r = karsis_stdin_read(&ch, 1); } while (r < 0 && errno == EINTR);
        if (r == 0) { *out_n = 0; *out_err = KARSIS_IO_ERR_END_OF_FILE; return; }
        if (r < 0) { *out_n = 0; *out_err = KARSIS_IO_ERR_IO_FAIL; return; }
        karsis_stdin_unread(ch);
        *out_n = 0; *out_err = KARSIS_IO_ERR_BUFFER_TOO_SMALL; return;
    }
    while (n < buf.len) {
        uint8_t ch = 0;
        ssize_t r = karsis_stdin_read(&ch, 1);
        if (r == 0) {
            if (n == 0) { *out_n = 0; *out_err = KARSIS_IO_ERR_END_OF_FILE; return; }
            *out_n = n; *out_err = KARSIS_IO_ERR_OK; return;
        }
        if (r < 0) {
            if (errno == EINTR) continue;
            *out_n = n; *out_err = KARSIS_IO_ERR_IO_FAIL; return;
        }
        if (ch == '\n') {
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
            if (n > 0 && buf.data[n - 1] == '\r') n--;
            *out_n = n; *out_err = KARSIS_IO_ERR_OK; return;
        }
        if (r == 1 && ch == '\r') {
            uint8_t ch2 = 0;
            ssize_t r2;
            do { r2 = karsis_stdin_read(&ch2, 1); } while (r2 < 0 && errno == EINTR);
            if (r2 == 1 && ch2 == '\n') {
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
    uint64_t remaining = ns;
    const uint64_t chunk = 10000000ULL;
    while (remaining > 0) {
        int in_prod = (KARSIS_ACTIVE_ENV != NULL && KARSIS_ACTIVE_ENV->is_producer && KARSIS_ACTIVE_ENV->cancel_fd >= 0);
        uint64_t step = (in_prod && remaining > chunk) ? chunk : remaining;
        if (in_prod) {
            struct pollfd pfd = { KARSIS_ACTIVE_ENV->cancel_fd, POLLIN, 0 };
            int ms = (int)(step / 1000000ULL);
            if (ms == 0 && step > 0) ms = 1;
            int pr = poll(&pfd, 1, ms);
            if (pr > 0 && (pfd.revents & (POLLIN | POLLERR | POLLHUP))) {
                break;
            }
            if (pr < 0 && errno == EINTR) continue;
        } else {
            struct timespec req, rem;
            req.tv_sec = (time_t)(step / 1000000000ULL);
            req.tv_nsec = (long)(step % 1000000000ULL);
            while (nanosleep(&req, &rem) == -1 && errno == EINTR) {
                req = rem;
            }
        }
        remaining -= step;
    }
}
#endif /* !KARSIS_METAL */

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
    size_t cap = buf.len < 639u ? buf.len + 1u : 640u;
    char tmp[640];
    int written = snprintf(tmp, cap, "%.*f", (int)prec, v);
    if (written < 0 || (size_t)written >= cap || (size_t)written > buf.len) {
        *out_n = 0;
        *out_err = KARSIS_CONV_ERR_BUFFER_TOO_SMALL;
        return;
    }
    memcpy(buf.data, tmp, (size_t)written);
    *out_n = (size_t)written;
    *out_err = KARSIS_CONV_ERR_OK;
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
    uint8_t alive;
    uint8_t is_dir;
    uint8_t read_only;
    uint8_t busy;
    uint8_t read_busy;
    uint64_t service_epoch;
    pthread_t owning_thread;
} KARSIS_FD_SLOT;

static pthread_mutex_t KARSIS_FD_MTX = PTHREAD_MUTEX_INITIALIZER;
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
    case EAGAIN: return 14;  /* TIMED_OUT */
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
            s->alive = 1;
            s->is_dir = is_dir;
            s->read_only = ro;
            s->busy = 0;
            s->read_busy = 0;
            s->service_epoch = KARSIS_ACTIVE_SERVICE_EPOCH;
            s->owning_thread = pthread_self();
            *out_h = karsis_pack_handle(i, s->gen);
            pthread_mutex_unlock(&KARSIS_FD_MTX);
            return 1;
        }
    }
    pthread_mutex_unlock(&KARSIS_FD_MTX);
    return 0;
}

void KARSIS_FD_SWEEP_EPOCH(uint64_t epoch) {
    if (epoch == 0) return;
    pthread_mutex_lock(&KARSIS_FD_MTX);
    for (uint32_t i = 0; i < KARSIS_MAX_FDS; i++) {
        KARSIS_FD_SLOT *s = &KARSIS_FD_TABLE[i];
        if (s->alive && !s->busy && !s->read_busy && s->service_epoch == epoch && pthread_equal(s->owning_thread, pthread_self())) {
            if (s->is_dir && s->dir) closedir(s->dir);
            else if (s->fd >= 0) close(s->fd);
            s->alive = 0;
            s->fd = -1;
            s->dir = NULL;
            if (s->gen < UINT32_MAX) s->gen++;
        }
    }
    pthread_mutex_unlock(&KARSIS_FD_MTX);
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
        if (check_writable && s->read_only) {
            pthread_mutex_unlock(&KARSIS_FD_MTX);
            *out_err = 4;
            return -1;
        }
        fd = s->fd;
    }
    pthread_mutex_unlock(&KARSIS_FD_MTX);
    return fd;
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
    *orig_epoch = s->service_epoch;
    *out_fd = s->fd;
    s->service_epoch = 0;
    s->read_busy = 1;
    pthread_mutex_unlock(&KARSIS_FD_MTX);
    *out_err = KARSIS_IO_ERR_OK;
    return 1;
}

void karsis_fd_release_stream(uint64_t handle, uint64_t orig_epoch, int close_fd) {
    int fd_to_close = -1;
    pthread_mutex_lock(&KARSIS_FD_MTX);
    uint32_t idx = karsis_handle_idx(handle);
    uint32_t gen = karsis_handle_gen(handle);
    if (idx < KARSIS_MAX_FDS && gen != 0) {
        KARSIS_FD_SLOT *s = &KARSIS_FD_TABLE[idx];
        if (s->alive && s->gen == gen) {
            s->read_busy = 0;
            if (close_fd) {
                fd_to_close = s->fd;
                s->alive = 0;
                s->fd = -1;
                if (s->gen < UINT32_MAX) s->gen++;
            } else {
                s->service_epoch = orig_epoch;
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
    int fd = karsis_fd_lookup(f->handle, 0, 0, out_err);
    if (fd < 0) return;
    if (buf.len == 0) { *out_err = KARSIS_IO_ERR_OK; return; }
    ssize_t r;
    do {
        r = read(fd, buf.data, buf.len);
    } while (r < 0 && errno == EINTR);
    if (r < 0) { *out_err = karsis_errno_to_io(errno); return; }
    if (r == 0) { *out_err = KARSIS_IO_ERR_END_OF_FILE; return; }
    *out_n = (size_t)r;
    *out_err = KARSIS_IO_ERR_OK;
}

void KARSIS_STD_fs_file_readSecret(size_t *out_n, int32_t *out_err, KARSIS_FS_FILE *f, void *data, size_t len) {
    *out_n = 0;
    int fd = karsis_fd_lookup(f->handle, 0, 0, out_err);
    if (fd < 0) { if (data && len > 0) KARSIS_WIPE_BYTES(data, len); return; }
    if (len == 0) { *out_err = KARSIS_IO_ERR_OK; return; }
    ssize_t r;
    do {
        r = read(fd, data, len);
    } while (r < 0 && errno == EINTR);
    if (r < 0) {
        int e = errno;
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
    int fd = karsis_fd_lookup(f->handle, 0, 0, out_err);
    if (fd < 0) return;
    struct stat st;
    if (fstat(fd, &st) != 0) { *out_err = karsis_errno_to_io(errno); return; }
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
    int fd = karsis_fd_lookup(f->handle, 0, 1, out_err);
    if (fd < 0) return;
    if (data.len == 0) { *out_err = KARSIS_IO_ERR_OK; return; }
    ssize_t w;
    do {
        w = write(fd, data.data, data.len);
    } while (w < 0 && errno == EINTR);
    if (w < 0) { *out_err = karsis_errno_to_io(errno); return; }
    *out_n = (size_t)w;
    *out_err = KARSIS_IO_ERR_OK;
}

void KARSIS_STD_fs_file_seek(uint64_t *out_pos, int32_t *out_err, KARSIS_FS_FILE *f, int64_t off, int32_t origin) {
    *out_pos = 0;
    int fd = karsis_fd_lookup(f->handle, 0, 0, out_err);
    if (fd < 0) return;
    int whence;
    switch (origin) {
    case 0: whence = SEEK_SET; break;
    case 1: whence = SEEK_CUR; break;
    case 2: whence = SEEK_END; break;
    default: *out_err = KARSIS_IO_ERR_INVALID_ARG; return;
    }
    off_t p = lseek(fd, (off_t)off, whence);
    if (p < 0) { *out_err = karsis_errno_to_io(errno); return; }
    *out_pos = (uint64_t)p;
    *out_err = KARSIS_IO_ERR_OK;
}

int32_t KARSIS_STD_fs_file_flush(KARSIS_FS_FILE *f) {
    int32_t err = 0;
    int fd = karsis_fd_lookup(f->handle, 0, 0, &err);
    if (fd < 0) return err;
    return fsync(fd) == 0 ? KARSIS_IO_ERR_OK : karsis_errno_to_io(errno);
}

int32_t KARSIS_STD_fs_file_close(KARSIS_FS_FILE *f) {
    int32_t err = 0;
    pthread_mutex_lock(&KARSIS_FD_MTX);
    KARSIS_FD_SLOT *s = karsis_fd_get(f->handle, &err);
    if (!s) { pthread_mutex_unlock(&KARSIS_FD_MTX); return err; }
    int fd = s->fd;
    s->alive = 0; s->fd = -1; if (s->gen < UINT32_MAX) s->gen++;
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
        if (r < 0) { close(fd); *out_err = karsis_errno_to_io(errno); return; }
        if (r == 0) { close(fd); *out_n = total; *out_err = KARSIS_IO_ERR_OK; return; }
        total += (size_t)r;
    }
    uint8_t probe = 0;
    ssize_t pr;
    do {
        pr = read(fd, &probe, 1);
    } while (pr < 0 && errno == EINTR);
    close(fd);
    if (pr < 0) { *out_err = karsis_errno_to_io(errno); return; }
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
    if (!s || !s->is_dir) { pthread_mutex_unlock(&KARSIS_FD_MTX); return; }
    struct dirent *ent = s->pending_ent;
    s->pending_ent = NULL;
    while (!ent) {
        ent = readdir(s->dir);
        if (!ent) { pthread_mutex_unlock(&KARSIS_FD_MTX); *out_err = 2; return; } /* END_OF_DIR */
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
    int fd = socket(ss.ss_family, SOCK_STREAM | SOCK_CLOEXEC, 0);
    if (fd < 0) { *out_err = karsis_errno_to_io(errno); return; }
    int opt = 1;
    setsockopt(fd, SOL_SOCKET, SO_REUSEADDR, &opt, sizeof(opt));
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
    int fd = socket(ss.ss_family, SOCK_STREAM | SOCK_CLOEXEC, 0);
    if (fd < 0) { *out_err = karsis_errno_to_io(errno); return; }
    int has_timeout = (timeout_ns > 0);
    int in_prod = (KARSIS_ACTIVE_ENV != NULL && KARSIS_ACTIVE_ENV->is_producer && KARSIS_ACTIVE_ENV->cancel_fd >= 0);
    if (has_timeout || in_prod) {
        int fl = fcntl(fd, F_GETFL, 0);
        if (fl >= 0) fcntl(fd, F_SETFL, fl | O_NONBLOCK);
        int rc;
        do { rc = connect(fd, (struct sockaddr *)&ss, sl); } while (rc != 0 && errno == EINTR);
        if (rc != 0) {
            if (errno != EINPROGRESS) {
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
                for (;;) {
                    int slice = (has_timeout && remaining < 50) ? remaining : 50;
                    int pr = poll(pfds, 2, slice);
                    if (pr < 0) {
                        if (errno == EINTR) continue;
                        int e = errno; close(fd); *out_err = karsis_errno_to_io(e); return;
                    }
                    if (pr == 0) {
                        if (has_timeout) {
                            remaining -= slice;
                            if (remaining <= 0) { close(fd); *out_err = 14; return; } /* TIMED_OUT */
                        }
                        continue;
                    }
                    if (pfds[1].revents & POLLIN) { close(fd); *out_err = KARSIS_IO_ERR_IO_FAIL; return; }
                    if (pfds[0].revents) break;
                }
            } else {
                struct pollfd pfd;
                pfd.fd = fd;
                pfd.events = POLLOUT;
                pfd.revents = 0;
                int pr;
                do {
                    pr = poll(&pfd, 1, to_ms);
                } while (pr < 0 && errno == EINTR);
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
        int rc;
        do { rc = connect(fd, (struct sockaddr *)&ss, sl); } while (rc != 0 && errno == EINTR);
        if (rc != 0) {
            int e = errno; close(fd); *out_err = karsis_errno_to_io(e); return;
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
    int fd = karsis_fd_lookup(ln->handle, 0, 0, out_err);
    if (fd < 0) return;
    struct sockaddr_storage ss;
    socklen_t sl = sizeof(ss);
    int cfd;
    if (KARSIS_ACTIVE_ENV != NULL && KARSIS_ACTIVE_ENV->is_producer && KARSIS_ACTIVE_ENV->cancel_fd >= 0) {
        int fl = fcntl(fd, F_GETFL, 0);
        if (fl >= 0) fcntl(fd, F_SETFL, fl | O_NONBLOCK);
        for (;;) {
            sl = sizeof(ss);
            cfd = accept(fd, (struct sockaddr *)&ss, &sl);
            if (cfd >= 0) break;
            if (errno == EINTR) continue;
            if (errno != EAGAIN && errno != EWOULDBLOCK) break;
            struct pollfd pfds[2];
            pfds[0].fd = fd; pfds[0].events = POLLIN; pfds[0].revents = 0;
            pfds[1].fd = KARSIS_ACTIVE_ENV->cancel_fd; pfds[1].events = POLLIN; pfds[1].revents = 0;
            int pr = poll(pfds, 2, 50);
            if (pr < 0 && errno != EINTR) { cfd = -1; break; }
            if (pr > 0 && (pfds[1].revents & POLLIN)) { if (fl >= 0) fcntl(fd, F_SETFL, fl); *out_err = KARSIS_IO_ERR_IO_FAIL; return; }
        }
        if (fl >= 0) fcntl(fd, F_SETFL, fl);
    } else {
        do {
            cfd = accept(fd, (struct sockaddr *)&ss, &sl);
        } while (cfd < 0 && errno == EINTR);
    }
    if (cfd < 0) { *out_err = karsis_errno_to_io(errno); return; }
    fcntl(cfd, F_SETFD, FD_CLOEXEC);
    uint64_t h = 0;
    if (!karsis_fd_alloc(cfd, NULL, 0, 0, &h)) { close(cfd); *out_err = 17; return; }
    out_c->value.handle = h;
    out_c->valid = 1;
    *out_peer = karsis_read_sockaddr(&ss);
    *out_err = KARSIS_IO_ERR_OK;
}

void KARSIS_STD_net_ln_localAddr(KARSIS_NET_SOCKADDR *out_addr, int32_t *out_err, KARSIS_NET_TCP_LISTENER *ln) {
    KARSIS_ZERO_OBJ(*out_addr);
    int fd = karsis_fd_lookup(ln->handle, 0, 0, out_err);
    if (fd < 0) return;
    struct sockaddr_storage ss;
    socklen_t sl = sizeof(ss);
    if (getsockname(fd, (struct sockaddr *)&ss, &sl) != 0) { *out_err = karsis_errno_to_io(errno); return; }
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
    int fd = karsis_fd_lookup(c->handle, 1, 1, out_err);
    if (fd < 0) return;
    if (data.len == 0) { *out_err = KARSIS_IO_ERR_OK; return; }
    ssize_t w;
    do {
        w = send(fd, data.data, data.len, MSG_NOSIGNAL);
    } while (w < 0 && errno == EINTR);
    if (w < 0) { *out_err = karsis_errno_to_io(errno); return; }
    *out_n = (size_t)w;
    *out_err = KARSIS_IO_ERR_OK;
}

void KARSIS_STD_net_conn_peerAddr(KARSIS_NET_SOCKADDR *out_addr, int32_t *out_err, KARSIS_NET_TCP_CONN *c) {
    KARSIS_ZERO_OBJ(*out_addr);
    int fd = karsis_fd_lookup(c->handle, 1, 0, out_err);
    if (fd < 0) return;
    struct sockaddr_storage ss;
    socklen_t sl = sizeof(ss);
    if (getpeername(fd, (struct sockaddr *)&ss, &sl) != 0) { *out_err = karsis_errno_to_io(errno); return; }
    *out_addr = karsis_read_sockaddr(&ss);
    *out_err = KARSIS_IO_ERR_OK;
}

int32_t KARSIS_STD_net_conn_setTimeout(KARSIS_NET_TCP_CONN *c, uint64_t timeout_ns) {
    int32_t err = 0;
    int fd = karsis_fd_lookup(c->handle, 0, 0, &err);
    if (fd < 0) return err;
    struct timeval tv;
    tv.tv_sec = (time_t)(timeout_ns / 1000000000ULL);
    tv.tv_usec = (suseconds_t)((timeout_ns % 1000000000ULL) / 1000ULL);
    if (timeout_ns > 0 && tv.tv_sec == 0 && tv.tv_usec == 0) tv.tv_usec = 1;
    if (setsockopt(fd, SOL_SOCKET, SO_RCVTIMEO, &tv, sizeof(tv)) != 0) return karsis_errno_to_io(errno);
    if (setsockopt(fd, SOL_SOCKET, SO_SNDTIMEO, &tv, sizeof(tv)) != 0) return karsis_errno_to_io(errno);
    return KARSIS_IO_ERR_OK;
}

int32_t KARSIS_STD_net_conn_shutdownWrite(KARSIS_NET_TCP_CONN *c) {
    int32_t err = 0;
    int fd = karsis_fd_lookup(c->handle, 1, 0, &err);
    if (fd < 0) return err;
    return shutdown(fd, SHUT_WR) == 0 ? KARSIS_IO_ERR_OK : karsis_errno_to_io(errno);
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
    int fd = karsis_fd_lookup(s->handle, 0, 0, out_err);
    if (fd < 0) return;
    struct sockaddr_storage ss;
    socklen_t slen = sizeof(ss);
    uint8_t karsis_empty = 0;
    void *karsis_buf = (buf.len > 0 && buf.data != NULL) ? (void *)buf.data : (void *)&karsis_empty;
    ssize_t r;
    do {
        r = recvfrom(fd, karsis_buf, buf.len, MSG_TRUNC, (struct sockaddr *)&ss, &slen);
    } while (r < 0 && errno == EINTR);
    if (r < 0) { *out_err = karsis_errno_to_io(errno); return; }
    if ((size_t)r > buf.len) {
        *out_n = buf.len;
        *out_peer = karsis_read_sockaddr(&ss);
        *out_err = KARSIS_IO_ERR_BUFFER_TOO_SMALL;
        return;
    }
    *out_n = (size_t)r;
    *out_peer = karsis_read_sockaddr(&ss);
    *out_err = KARSIS_IO_ERR_OK;
}

void KARSIS_STD_net_udp_sendTo(size_t *out_n, int32_t *out_err, KARSIS_NET_UDP_SOCK *s, KARSIS_IMVIEW_ui8 data, KARSIS_NET_SOCKADDR dst) {
    *out_n = 0;
    int fd = karsis_fd_lookup(s->handle, 0, 0, out_err);
    if (fd < 0) return;
    struct sockaddr_storage ss;
    socklen_t slen = karsis_fill_sockaddr(dst, &ss);
    int dom = 0;
    socklen_t dlen = sizeof(dom);
    if (getsockopt(fd, SOL_SOCKET, SO_DOMAIN, &dom, &dlen) == 0 && dom != ss.ss_family) {
        *out_err = KARSIS_IO_ERR_INVALID_ARG;
        return;
    }
    uint8_t karsis_empty = 0;
    const void *karsis_ptr = (data.len > 0 && data.data != NULL) ? (const void *)data.data : (const void *)&karsis_empty;
    ssize_t w;
    do {
        w = sendto(fd, karsis_ptr, data.len, 0, (struct sockaddr *)&ss, slen);
    } while (w < 0 && errno == EINTR);
    if (w < 0) { *out_err = karsis_errno_to_io(errno); return; }
    *out_n = (size_t)w;
    *out_err = KARSIS_IO_ERR_OK;
}

int32_t KARSIS_STD_net_udp_close(KARSIS_NET_UDP_SOCK *s) {
    KARSIS_FS_FILE tmp = { s->handle };
    return KARSIS_STD_fs_file_close(&tmp);
}
#endif /* !KARSIS_METAL */

