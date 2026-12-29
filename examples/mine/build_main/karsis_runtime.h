#ifndef KARSIS_RUNTIME_H
#define KARSIS_RUNTIME_H

#if defined(__FAST_MATH__) || (defined(__FINITE_MATH_ONLY__) && __FINITE_MATH_ONLY__)
#error "Karsis requires strict IEEE 754 semantics (-ffast-math / -ffinite-math-only prohibited)"
#endif

#include <stdint.h>
#include <stddef.h>
#include <string.h>
#include <limits.h>
#include <float.h>
#if !defined(KARSIS_METAL)
#include <setjmp.h>
#include <math.h>
#include <stdlib.h>
#include <stdio.h>
#endif
typedef struct KARSIS_METAL_ADDR { uint64_t raw; } KARSIS_METAL_ADDR;
typedef struct KARSIS_METAL_PAGE_FLAGS { uint8_t read, write, exec, user, cacheable, device; } KARSIS_METAL_PAGE_FLAGS;
typedef struct KARSIS_METAL_TRAP_INFO { int32_t kind; KARSIS_METAL_ADDR faultAddr; uint32_t vector; } KARSIS_METAL_TRAP_INFO;
#if !defined(KARSIS_METAL)
#include <pthread.h>
#include <stdatomic.h>
#include <unistd.h>
#include <fcntl.h>
#include <poll.h>
#include <errno.h>
#include <time.h>
#include <signal.h>
#include <termios.h>
#include <sys/ioctl.h>
#endif

#ifdef __cplusplus
extern "C" {
#endif

#if defined(__cplusplus)
#define KARSIS_NORETURN [[noreturn]]
#define KARSIS_THREAD_LOCAL thread_local
#define KARSIS_STATIC_ASSERT static_assert
#define KARSIS_ALIGNOF alignof
#elif defined(__STDC_VERSION__) && __STDC_VERSION__ >= 202311L
#define KARSIS_NORETURN [[noreturn]]
#define KARSIS_THREAD_LOCAL thread_local
#define KARSIS_STATIC_ASSERT static_assert
#define KARSIS_ALIGNOF alignof
#else
#define KARSIS_NORETURN _Noreturn
#define KARSIS_THREAD_LOCAL _Thread_local
#define KARSIS_STATIC_ASSERT _Static_assert
#define KARSIS_ALIGNOF _Alignof
#endif

#if defined(__GNUC__) && !defined(__clang__)
#define KARSIS_NOIPA __attribute__((noipa))
#define KARSIS_STUB_ATTR __attribute__((noipa))
#elif defined(__clang__)
#define KARSIS_NOIPA __attribute__((noinline))
#define KARSIS_STUB_ATTR __attribute__((noinline, optnone))
#else
#error "Karsis C23 lowering requires GCC or Clang for KARSIS_NOIPA"
#endif

#define KARSIS_UNLIKELY(x) __builtin_expect(!!(x), 0)
#define KARSIS_TRAP() __builtin_trap()

static inline uint8_t KARSIS_OBS(uint8_t v) {
    __asm__ __volatile__("" : "+r"(v));
    return v;
}

#if defined(__STDC_VERSION__) && __STDC_VERSION__ >= 202311L
#define KARSIS_ZERO_DECL {}
#else
#define KARSIS_ZERO_DECL {0}
#endif
#define KARSIS_ZERO_OBJ(obj) memset(&(obj), 0, sizeof(obj))

/* Constant-time assembly core (karsis_ct_x86_64.S) */
void KARSIS_SPEC_BARRIER(void);
void KARSIS_WIPE_BYTES(void *ptr, size_t len);
void KARSIS_SCRUB_REGS(void);
void KARSIS_SCRUB_STACK(uintptr_t sp_low);
KARSIS_NORETURN void KARSIS_SCRUB_AND_TRAP(void);
uintptr_t KARSIS_GET_SP(void);
uint64_t KARSIS_CT_SELECT_U64(uint8_t cond, uint64_t a, uint64_t b);
void KARSIS_CT_CSWAP_U64(uint8_t cond, uint64_t *a, uint64_t *b);
uint8_t KARSIS_CT_EQ_ZERO_U64(uint64_t x);
uint8_t KARSIS_CT_LT_U64(uint64_t a, uint64_t b);
uint64_t KARSIS_CT_SHL_U64(uint64_t x, uint8_t k);
uint64_t KARSIS_CT_SHR_U64(uint64_t x, uint8_t k);

static inline uint32_t KARSIS_SECRET_BARRIER_U32(uint32_t v) {
    __asm__ __volatile__("" : "+r"(v));
    return v;
}
static inline uint64_t KARSIS_SECRET_BARRIER_U64(uint64_t v) {
    __asm__ __volatile__("" : "+r"(v));
    return v;
}

static inline uint64_t KARSIS_CT_ADD_CARRY_U64(uint64_t a, uint64_t b, uint8_t carry_in, unsigned int bw, uint8_t *carry_out) {
    uint64_t ca = KARSIS_SECRET_BARRIER_U64(a), cb = KARSIS_SECRET_BARRIER_U64(b);
    uint64_t cc = KARSIS_SECRET_BARRIER_U64((uint64_t)(carry_in & 1u));
#ifdef __SIZEOF_INT128__
    __extension__ typedef unsigned __int128 karsis_u128_t;
    karsis_u128_t w = (karsis_u128_t)ca + (karsis_u128_t)cb + (karsis_u128_t)cc;
    *carry_out = (uint8_t)KARSIS_SECRET_BARRIER_U64((uint64_t)(w >> bw) & 1u);
    return KARSIS_SECRET_BARRIER_U64((uint64_t)w);
#else
    uint64_t s1 = ca + cb;
    uint64_t c1 = (uint64_t)KARSIS_CT_LT_U64(s1, ca);
    uint64_t s2 = s1 + cc;
    uint64_t c2 = (uint64_t)KARSIS_CT_LT_U64(s2, s1);
    *carry_out = (uint8_t)KARSIS_SECRET_BARRIER_U64((bw == 64u) ? (c1 | c2) : ((s2 >> bw) & 1u));
    return KARSIS_SECRET_BARRIER_U64(s2);
#endif
}

static inline uint64_t KARSIS_CT_SUB_BORROW_U64(uint64_t a, uint64_t b, uint8_t borrow_in, unsigned int bw, uint8_t *borrow_out) {
    uint64_t ca = KARSIS_SECRET_BARRIER_U64(a), cb = KARSIS_SECRET_BARRIER_U64(b);
    uint64_t cc = KARSIS_SECRET_BARRIER_U64((uint64_t)(borrow_in & 1u));
#ifdef __SIZEOF_INT128__
    __extension__ typedef unsigned __int128 karsis_u128_t;
    karsis_u128_t w = (karsis_u128_t)ca - (karsis_u128_t)cb - (karsis_u128_t)cc;
    *borrow_out = (uint8_t)KARSIS_SECRET_BARRIER_U64((uint64_t)(w >> bw) & 1u);
    return KARSIS_SECRET_BARRIER_U64((uint64_t)w);
#else
    uint64_t d1 = ca - cb;
    uint64_t b1 = (uint64_t)KARSIS_CT_LT_U64(ca, cb);
    uint64_t d2 = d1 - cc;
    uint64_t b2 = (uint64_t)KARSIS_CT_LT_U64(d1, cc);
    *borrow_out = (uint8_t)KARSIS_SECRET_BARRIER_U64((bw == 64u) ? (b1 | b2) : ((d2 >> bw) & 1u));
    return KARSIS_SECRET_BARRIER_U64(d2);
#endif
}

static inline uint64_t KARSIS_CT_WIDENING_MUL_U64(uint64_t a, uint64_t b, unsigned int bw, uint64_t *hi_out) {
    uint64_t ca = KARSIS_SECRET_BARRIER_U64(a), cb = KARSIS_SECRET_BARRIER_U64(b);
#ifdef __SIZEOF_INT128__
    __extension__ typedef unsigned __int128 karsis_u128_t;
    karsis_u128_t w = (karsis_u128_t)ca * (karsis_u128_t)cb;
    *hi_out = KARSIS_SECRET_BARRIER_U64((uint64_t)(w >> bw));
    return KARSIS_SECRET_BARRIER_U64((uint64_t)w);
#else
    uint64_t a0 = (uint32_t)ca, a1 = ca >> 32u;
    uint64_t b0 = (uint32_t)cb, b1 = cb >> 32u;
    uint64_t p00 = a0 * b0, p01 = a0 * b1, p10 = a1 * b0, p11 = a1 * b1;
    uint64_t mid = (p00 >> 32u) + (uint32_t)p01 + (uint32_t)p10;
    uint64_t lo = (p00 & 0xFFFFFFFFULL) | (mid << 32u);
    uint64_t hi = p11 + (p01 >> 32u) + (p10 >> 32u) + (mid >> 32u);
    *hi_out = KARSIS_SECRET_BARRIER_U64((bw == 64u) ? hi : ((lo >> bw) | (hi << (64u - bw))));
    return KARSIS_SECRET_BARRIER_U64(lo);
#endif
}

typedef enum KARSIS_CLEANUP_KIND {
    KARSIS_CLEANUP_WIPE = 1,
    KARSIS_CLEANUP_FREE_FN = 2
} KARSIS_CLEANUP_KIND;

typedef struct KARSIS_CLEANUP_NODE_T {
    struct KARSIS_CLEANUP_NODE_T *next;
    KARSIS_CLEANUP_KIND kind;
    void *ptr;
    size_t len;
    void (*fn)(void *);
} KARSIS_CLEANUP_NODE_T;

extern KARSIS_THREAD_LOCAL KARSIS_CLEANUP_NODE_T *KARSIS_CLEANUP_LIST;
#if defined(KARSIS_METAL)
extern uintptr_t KARSIS_SP_LOW;
#else
extern KARSIS_THREAD_LOCAL uintptr_t KARSIS_SP_LOW;
#endif

static inline void KARSIS_SP_LOW_UPDATE(uintptr_t sp) {
    if (sp < KARSIS_SP_LOW) KARSIS_SP_LOW = sp;
}
static inline void KARSIS_SP_LOW_SET(uintptr_t sp) {
    KARSIS_SP_LOW = sp;
}
static inline void KARSIS_SCRUB_STACK_AND_RESET(void) {
    KARSIS_SCRUB_STACK(KARSIS_SP_LOW);
    KARSIS_SP_LOW = KARSIS_GET_SP();
}
static inline KARSIS_CLEANUP_NODE_T *KARSIS_CLEANUP_MARK(void) {
    return KARSIS_CLEANUP_LIST;
}
static inline void KARSIS_CLEANUP_PUSH(KARSIS_CLEANUP_NODE_T *node) {
    node->next = KARSIS_CLEANUP_LIST;
    KARSIS_CLEANUP_LIST = node;
}
static inline void KARSIS_CLEANUP_NODE_INIT_WIPE(KARSIS_CLEANUP_NODE_T *node, void *ptr, size_t len) {
    node->next = NULL;
    node->kind = KARSIS_CLEANUP_WIPE;
    node->ptr = ptr;
    node->len = len;
    node->fn = NULL;
}
static inline void KARSIS_CLEANUP_NODE_INIT_FN(KARSIS_CLEANUP_NODE_T *node, void *ptr, void (*fn)(void *)) {
    node->next = NULL;
    node->kind = KARSIS_CLEANUP_FREE_FN;
    node->ptr = ptr;
    node->len = 0;
    node->fn = fn;
}
static inline void KARSIS_CLEANUP_POP(KARSIS_CLEANUP_NODE_T *node) {
    if (KARSIS_CLEANUP_LIST == node) {
        KARSIS_CLEANUP_LIST = node->next;
    } else {
        KARSIS_CLEANUP_NODE_T *cur = KARSIS_CLEANUP_LIST;
        while (cur != NULL && cur->next != node) cur = cur->next;
        if (cur != NULL) cur->next = node->next;
    }
    node->next = NULL;
}
void KARSIS_CLEANUP_TO(KARSIS_CLEANUP_NODE_T *mark);
void KARSIS_CLEANUP_ALL(void);

#if !defined(KARSIS_METAL)
typedef struct KARSIS_ENV_T {
    jmp_buf buf;
    KARSIS_CLEANUP_NODE_T *cleanup_mark;
    struct KARSIS_ENV_T *prev_env;
    uint64_t prev_epoch;
    uint8_t is_producer;
    int cancel_fd;
    volatile uint64_t *iter_ptr;
} KARSIS_ENV_T;

typedef struct KARSIS_FAULT_RING_T {
    volatile uint64_t *iters;
    unsigned int capacity;
    unsigned int head;
    unsigned int count;
} KARSIS_FAULT_RING_T;

extern KARSIS_THREAD_LOCAL KARSIS_ENV_T *KARSIS_ACTIVE_ENV;
extern KARSIS_THREAD_LOCAL uint64_t KARSIS_ACTIVE_SERVICE_EPOCH;
extern KARSIS_THREAD_LOCAL uint64_t KARSIS_NEXT_SERVICE_EPOCH;

static inline uint8_t KARSIS_FAULT_WINDOW_EXCEEDED(volatile KARSIS_FAULT_RING_T *ring, uint64_t iter,
                                                   unsigned int max_faults, uint64_t window_size) {
    unsigned int h = ring->head;
    ring->iters[h] = iter;
    ring->head = (h + 1u) % ring->capacity;
    if (ring->count < ring->capacity) ring->count++;
    unsigned int hits = 0u;
    for (unsigned int i = 0u; i < ring->count; i++) {
        uint64_t prev = ring->iters[i];
        if (iter >= prev && (iter - prev) < window_size) hits++;
    }
    return hits >= max_faults ? 1u : 0u;
}

KARSIS_NORETURN void KARSIS_FAULT_UNWIND(void);
#else /* KARSIS_METAL */
#define KARSIS_FAULT_UNWIND() KARSIS_TRAP()
#endif

/* Canonical Karex slot.Handle (Clause 14.2) */
#ifndef KARSIS_DEF_SLOT_HANDLE
#define KARSIS_DEF_SLOT_HANDLE
typedef struct KARSIS_SLOT_HANDLE {
    uint32_t idx;
    uint32_t gen;
    uint64_t instance_id;
} KARSIS_SLOT_HANDLE;
static inline uint64_t KARSIS_NEXT_SLOT_INSTANCE_ID(void) {
    static _Atomic uint64_t counter = 1;
    uint64_t id = atomic_fetch_add(&counter, 1);
    if (id == UINT64_MAX) { KARSIS_TRAP(); }
    return id;
}
#endif

/* Common view typedefs for stdlib */
#ifndef KARSIS_DEF_VIEW_char
#define KARSIS_DEF_VIEW_char
typedef struct KARSIS_VIEW_char { uint8_t *data; size_t len; } KARSIS_VIEW_char;
#endif
#ifndef KARSIS_DEF_IMVIEW_char
#define KARSIS_DEF_IMVIEW_char
typedef struct KARSIS_IMVIEW_char { const uint8_t *data; size_t len; } KARSIS_IMVIEW_char;
#endif
#ifndef KARSIS_DEF_VIEW_ui8
#define KARSIS_DEF_VIEW_ui8
typedef struct KARSIS_VIEW_ui8 { uint8_t *data; size_t len; } KARSIS_VIEW_ui8;
#endif
#ifndef KARSIS_DEF_IMVIEW_ui8
#define KARSIS_DEF_IMVIEW_ui8
typedef struct KARSIS_IMVIEW_ui8 { const uint8_t *data; size_t len; } KARSIS_IMVIEW_ui8;
#endif

/* Stdlib error enums */
#define KARSIS_IO_ERR_OK 0
#define KARSIS_IO_ERR_END_OF_FILE 1
#define KARSIS_IO_ERR_END_OF_DIR 2
#define KARSIS_IO_ERR_NOT_FOUND 3
#define KARSIS_IO_ERR_PERMISSION_DENIED 4
#define KARSIS_IO_ERR_ALREADY_EXISTS 5
#define KARSIS_IO_ERR_IS_DIR 6
#define KARSIS_IO_ERR_NOT_DIR 7
#define KARSIS_IO_ERR_NOT_EMPTY 8
#define KARSIS_IO_ERR_NO_SPACE 9
#define KARSIS_IO_ERR_ADDR_IN_USE 10
#define KARSIS_IO_ERR_CONN_REFUSED 11
#define KARSIS_IO_ERR_CONN_RESET 12
#define KARSIS_IO_ERR_BROKEN_PIPE 13
#define KARSIS_IO_ERR_TIMED_OUT 14
#define KARSIS_IO_ERR_CLOSED 15
#define KARSIS_IO_ERR_BUSY 16
#define KARSIS_IO_ERR_TABLE_FULL 17
#define KARSIS_IO_ERR_LIMIT_EXCEEDED 18
#define KARSIS_IO_ERR_BUFFER_TOO_SMALL 19
#define KARSIS_IO_ERR_INVALID_ARG 20
#define KARSIS_IO_ERR_IO_FAIL 21

#define KARSIS_CONV_ERR_OK 0
#define KARSIS_CONV_ERR_EMPTY 1
#define KARSIS_CONV_ERR_INVALID_SYNTAX 2
#define KARSIS_CONV_ERR_OVERFLOW 3
#define KARSIS_CONV_ERR_BUFFER_TOO_SMALL 4

/* Stdlib OS bridge */
#if !defined(KARSIS_METAL)
extern int KARSIS_ARGC;
extern char **KARSIS_ARGV;
#endif

#if !defined(KARSIS_METAL)
int32_t KARSIS_STD_io_print(KARSIS_IMVIEW_char s);
int32_t KARSIS_STD_io_println(KARSIS_IMVIEW_char s);
int32_t KARSIS_STD_io_eprint(KARSIS_IMVIEW_char s);
int32_t KARSIS_STD_io_eprintln(KARSIS_IMVIEW_char s);
int32_t KARSIS_STD_io_flush(void);
void KARSIS_STD_io_write(size_t *out_n, int32_t *out_err, KARSIS_IMVIEW_ui8 data);
void KARSIS_STD_io_ewrite(size_t *out_n, int32_t *out_err, KARSIS_IMVIEW_ui8 data);
void KARSIS_STD_io_read(size_t *out_n, int32_t *out_err, void *data, size_t max_bytes);
void KARSIS_STD_io_read_secret(size_t *out_n, int32_t *out_err, void *data, size_t max_bytes);
size_t karsis_stdin_drain_pb(uint8_t *dst, size_t max_bytes, int wipe);
void KARSIS_STD_io_readLine(size_t *out_n, int32_t *out_err, KARSIS_VIEW_char buf);
#ifndef KARSIS_DEF_IO_TERMINFO
#define KARSIS_DEF_IO_TERMINFO
typedef struct KARSIS_IO_TERMINFO { size_t cols; size_t rows; uint8_t isTty; uint8_t supportsUtf8; } KARSIS_IO_TERMINFO;
#endif
void KARSIS_STD_io_termInfo(KARSIS_IO_TERMINFO *out_info, int32_t *out_err);
KARSIS_NORETURN void KARSIS_STD_os_exit(int32_t code);
size_t KARSIS_STD_os_argc(void);
#ifndef KARSIS_DEF_TIME_SYSTEMTIME
#define KARSIS_DEF_TIME_SYSTEMTIME
typedef struct KARSIS_TIME_SYSTEMTIME { int64_t secs; uint32_t nanos; } KARSIS_TIME_SYSTEMTIME;
#endif
#ifndef KARSIS_DEF_TIME_DEADLINE
#define KARSIS_DEF_TIME_DEADLINE
typedef struct KARSIS_TIME_DEADLINE { uint64_t deadline_ns; } KARSIS_TIME_DEADLINE;
#endif
#ifndef KARSIS_DEF_ATOMIC_BOOL
#define KARSIS_DEF_ATOMIC_BOOL
typedef struct KARSIS_ATOMIC_BOOL { uint8_t v; } KARSIS_ATOMIC_BOOL;
#endif
uint64_t KARSIS_STD_time_now(void);
KARSIS_TIME_SYSTEMTIME KARSIS_STD_time_unixNow(void);
void KARSIS_STD_time_sleep(uint64_t ns);
#endif

void KARSIS_STD_conv_fmt_i64(size_t *out_n, int32_t *out_err, int64_t v, KARSIS_VIEW_char buf);
void KARSIS_STD_conv_fmt_u64(size_t *out_n, int32_t *out_err, uint64_t v, KARSIS_VIEW_char buf);
void KARSIS_STD_conv_fmt_bool(size_t *out_n, int32_t *out_err, uint8_t v, KARSIS_VIEW_char buf);
void KARSIS_STD_conv_fmtRadix(size_t *out_n, int32_t *out_err, uint64_t v, uint8_t base, KARSIS_VIEW_char buf);
void KARSIS_STD_conv_fmtFloat(size_t *out_n, int32_t *out_err, double v, uint8_t prec, KARSIS_VIEW_char buf);
void KARSIS_STD_conv_parse_bool(uint8_t *out_val, int32_t *out_err, KARSIS_IMVIEW_char s);
void KARSIS_STD_conv_parse_float(float *out_val, int32_t *out_err, KARSIS_IMVIEW_char s);
void KARSIS_STD_conv_parse_double(double *out_val, int32_t *out_err, KARSIS_IMVIEW_char s);
size_t KARSIS_STD_slice_cstrLen(KARSIS_IMVIEW_char buf);


/* ===== <fs> bridge declarations (Clause 16.2) ===== */
#define KARSIS_FS_MAX_PATH 4096u
#define KARSIS_FS_MAX_NAME 255u
#define KARSIS_FS_MODE_READ 0
#define KARSIS_FS_MODE_WRITE_TRUNC 1
#define KARSIS_FS_MODE_WRITE_NEW 2
#define KARSIS_FS_MODE_WRITE_APPEND 3
#define KARSIS_FS_MODE_READ_WRITE 4
#define KARSIS_FS_SEEK_START 0
#define KARSIS_FS_SEEK_CURRENT 1
#define KARSIS_FS_SEEK_END 2

typedef struct KARSIS_FS_FILE { uint64_t handle; } KARSIS_FS_FILE;
typedef struct KARSIS_FS_DIR { uint64_t handle; } KARSIS_FS_DIR;
typedef struct KARSIS_FS_INFO { uint64_t size; uint8_t isDir; uint8_t readOnly; } KARSIS_FS_INFO;

#ifndef KARSIS_DEF_OPT_FS_FILE
#define KARSIS_DEF_OPT_FS_FILE
typedef struct KARSIS_OPT_FS_FILE { KARSIS_FS_FILE value; uint8_t valid; } KARSIS_OPT_FS_FILE;
#endif
#ifndef KARSIS_DEF_OPT_FS_DIR
#define KARSIS_DEF_OPT_FS_DIR
typedef struct KARSIS_OPT_FS_DIR { KARSIS_FS_DIR value; uint8_t valid; } KARSIS_OPT_FS_DIR;
#endif
#ifndef KARSIS_DEF_OPT_FS_INFO
#define KARSIS_DEF_OPT_FS_INFO
typedef struct KARSIS_OPT_FS_INFO { KARSIS_FS_INFO value; uint8_t valid; } KARSIS_OPT_FS_INFO;
#endif

#if !defined(KARSIS_METAL)
void KARSIS_FD_SWEEP_EPOCH(uint64_t epoch);
int karsis_fd_acquire_stream(uint64_t handle, uint64_t *orig_epoch, int32_t *out_err, int *out_fd);
void karsis_fd_release_stream(uint64_t handle, uint64_t orig_epoch, int close_fd);
void KARSIS_STD_fs_open(KARSIS_OPT_FS_FILE *out_f, int32_t *out_err, KARSIS_IMVIEW_char path, int32_t mode);
void KARSIS_STD_fs_readFile(size_t *out_n, int32_t *out_err, KARSIS_IMVIEW_char path, KARSIS_VIEW_ui8 buf);
int32_t KARSIS_STD_fs_writeFile(KARSIS_IMVIEW_char path, KARSIS_IMVIEW_ui8 data);
void KARSIS_STD_fs_stat(KARSIS_OPT_FS_INFO *out_info, int32_t *out_err, KARSIS_IMVIEW_char path);
int32_t KARSIS_STD_fs_remove(KARSIS_IMVIEW_char path);
int32_t KARSIS_STD_fs_mkdir(KARSIS_IMVIEW_char path);
int32_t KARSIS_STD_fs_rename(KARSIS_IMVIEW_char old_p, KARSIS_IMVIEW_char new_p);
void KARSIS_STD_fs_openDir(KARSIS_OPT_FS_DIR *out_d, int32_t *out_err, KARSIS_IMVIEW_char path);
void KARSIS_STD_fs_file_read(size_t *out_n, int32_t *out_err, KARSIS_FS_FILE *f, KARSIS_VIEW_ui8 buf);
void KARSIS_STD_fs_file_readSecret(size_t *out_n, int32_t *out_err, KARSIS_FS_FILE *f, void *data, size_t len);
void KARSIS_STD_fs_file_write(size_t *out_n, int32_t *out_err, KARSIS_FS_FILE *f, KARSIS_IMVIEW_ui8 data);
void KARSIS_STD_fs_file_seek(uint64_t *out_pos, int32_t *out_err, KARSIS_FS_FILE *f, int64_t off, int32_t origin);
void KARSIS_STD_fs_file_stat(KARSIS_OPT_FS_INFO *out_info, int32_t *out_err, KARSIS_FS_FILE *f);
int32_t KARSIS_STD_fs_file_flush(KARSIS_FS_FILE *f);
int32_t KARSIS_STD_fs_file_close(KARSIS_FS_FILE *f);
int32_t KARSIS_STD_os_randomBytes(void *data, size_t len);
int32_t karsis_errno_to_io(int e);
int karsis_validate_path(KARSIS_IMVIEW_char path, char out[KARSIS_FS_MAX_PATH]);
void KARSIS_STD_fs_dir_next(size_t *out_n, uint8_t *out_is_dir, int32_t *out_err, KARSIS_FS_DIR *d, KARSIS_VIEW_char nameBuf);
int32_t KARSIS_STD_fs_dir_close(KARSIS_FS_DIR *d);
#endif

/* ===== <net> bridge declarations (Clause 16.10) ===== */
#ifndef KARSIS_DEF_ARR_16_ui8
#define KARSIS_DEF_ARR_16_ui8
typedef struct KARSIS_ARR_16_ui8 { uint8_t data[16]; } KARSIS_ARR_16_ui8;
#endif
typedef struct KARSIS_NET_IP { KARSIS_ARR_16_ui8 octets; uint8_t v6; } KARSIS_NET_IP;
typedef struct KARSIS_NET_SOCKADDR { KARSIS_NET_IP ip; uint16_t port; } KARSIS_NET_SOCKADDR;
typedef struct KARSIS_NET_TCP_LISTENER { uint64_t handle; } KARSIS_NET_TCP_LISTENER;
typedef struct KARSIS_NET_TCP_CONN { uint64_t handle; } KARSIS_NET_TCP_CONN;
typedef struct KARSIS_NET_UDP_SOCK { uint64_t handle; } KARSIS_NET_UDP_SOCK;
#ifndef KARSIS_DEF_OPT_TCP_LISTENER
#define KARSIS_DEF_OPT_TCP_LISTENER
typedef struct KARSIS_OPT_TCP_LISTENER { KARSIS_NET_TCP_LISTENER value; uint8_t valid; } KARSIS_OPT_TCP_LISTENER;
#endif
#ifndef KARSIS_DEF_OPT_TCP_CONN
#define KARSIS_DEF_OPT_TCP_CONN
typedef struct KARSIS_OPT_TCP_CONN { KARSIS_NET_TCP_CONN value; uint8_t valid; } KARSIS_OPT_TCP_CONN;
#endif
#ifndef KARSIS_DEF_OPT_UDP_SOCK
#define KARSIS_DEF_OPT_UDP_SOCK
typedef struct KARSIS_OPT_UDP_SOCK { KARSIS_NET_UDP_SOCK value; uint8_t valid; } KARSIS_OPT_UDP_SOCK;
#endif

#if !defined(KARSIS_METAL)
KARSIS_NET_IP KARSIS_STD_net_ipv4(uint8_t a, uint8_t b, uint8_t c, uint8_t d);
KARSIS_NET_IP KARSIS_STD_net_ipv6(KARSIS_ARR_16_ui8 octets);
void KARSIS_STD_net_tcpListen(KARSIS_OPT_TCP_LISTENER *out_ln, int32_t *out_err, KARSIS_NET_SOCKADDR addr);
void KARSIS_STD_net_tcpConnect(KARSIS_OPT_TCP_CONN *out_c, int32_t *out_err, KARSIS_NET_SOCKADDR addr, uint64_t timeout_ns);
void KARSIS_STD_net_udpBind(KARSIS_OPT_UDP_SOCK *out_s, int32_t *out_err, KARSIS_NET_SOCKADDR addr);
void KARSIS_STD_net_ln_accept(KARSIS_OPT_TCP_CONN *out_c, KARSIS_NET_SOCKADDR *out_peer, int32_t *out_err, KARSIS_NET_TCP_LISTENER *ln);
void KARSIS_STD_net_ln_localAddr(KARSIS_NET_SOCKADDR *out_addr, int32_t *out_err, KARSIS_NET_TCP_LISTENER *ln);
int32_t KARSIS_STD_net_ln_close(KARSIS_NET_TCP_LISTENER *ln);
void KARSIS_STD_net_conn_read(size_t *out_n, int32_t *out_err, KARSIS_NET_TCP_CONN *c, KARSIS_VIEW_ui8 buf);
void KARSIS_STD_net_conn_write(size_t *out_n, int32_t *out_err, KARSIS_NET_TCP_CONN *c, KARSIS_IMVIEW_ui8 data);
void KARSIS_STD_net_conn_peerAddr(KARSIS_NET_SOCKADDR *out_addr, int32_t *out_err, KARSIS_NET_TCP_CONN *c);
int32_t KARSIS_STD_net_conn_setTimeout(KARSIS_NET_TCP_CONN *c, uint64_t timeout_ns);
int32_t KARSIS_STD_net_conn_shutdownWrite(KARSIS_NET_TCP_CONN *c);
int32_t KARSIS_STD_net_conn_close(KARSIS_NET_TCP_CONN *c);
void KARSIS_STD_net_udp_recvFrom(size_t *out_n, KARSIS_NET_SOCKADDR *out_peer, int32_t *out_err, KARSIS_NET_UDP_SOCK *s, KARSIS_VIEW_ui8 buf);
void KARSIS_STD_net_udp_sendTo(size_t *out_n, int32_t *out_err, KARSIS_NET_UDP_SOCK *s, KARSIS_IMVIEW_ui8 data, KARSIS_NET_SOCKADDR dst);
int32_t KARSIS_STD_net_udp_close(KARSIS_NET_UDP_SOCK *s);
#endif

/* ===== <metal> freestanding primitives (Clause 16.8) ===== */
#ifndef KARSIS_MAX_CPUS
#define KARSIS_MAX_CPUS 1u
#endif
#define KARSIS_METAL_PAGE_SIZE 4096ULL
#define KARSIS_METAL_MIN_STACK_SIZE 4096ULL
#define KARSIS_METAL_MAX_VIRT_ADDR 0xFFFFFFFFFFFFFFFFULL

typedef struct KARSIS_METAL_CONTEXT {
    uint64_t rbx, rbp, r12, r13, r14, r15, rsp, rip;
} KARSIS_METAL_CONTEXT;

static inline void KARSIS_STD_metal_fence(int32_t kind) {
#if defined(__x86_64__) || defined(_M_X64)
    switch (kind) {
    case 0: /* ACQUIRE */
    case 4: /* INSTRUCTION */
        __asm__ __volatile__("lfence" ::: "memory");
        break;
    case 1: /* RELEASE */
        __asm__ __volatile__("sfence" ::: "memory");
        break;
    case 2: /* FULL */
    case 3: /* DEVICE_IO */
    default:
        __asm__ __volatile__("mfence" ::: "memory");
        break;
    }
#else
    (void)kind;
    __atomic_thread_fence(__ATOMIC_SEQ_CST);
#endif
}
static inline void KARSIS_STD_metal_pause(void) { __asm__ __volatile__("pause" ::: "memory"); }
KARSIS_NORETURN static inline void KARSIS_STD_metal_halt(void) {
#if defined(KARSIS_METAL) && (defined(__x86_64__) || defined(_M_X64))
    __asm__ __volatile__("cli" ::: "memory");
#endif
    KARSIS_CLEANUP_ALL();
    KARSIS_SCRUB_STACK_AND_RESET();
    KARSIS_SCRUB_REGS();
    for (;;) { __asm__ __volatile__("hlt"); }
}

#if defined(KARSIS_METAL) && (defined(__x86_64__) || defined(_M_X64))
extern uint32_t KARSIS_SPIN_DEPTH[KARSIS_MAX_CPUS];
extern uint8_t KARSIS_SPIN_SAVED_IRQ[KARSIS_MAX_CPUS];
extern uint8_t KARSIS_IN_TRAP[KARSIS_MAX_CPUS];
extern uint8_t KARSIS_TRAP_CAN_PREEMPT[KARSIS_MAX_CPUS];
static inline uint64_t KARSIS_STD_metal_hwCpuId(void) {
    uint32_t eax = 1u, ebx = 0u, ecx = 0u, edx = 0u;
    __asm__ __volatile__("cpuid" : "+a"(eax), "=b"(ebx), "=c"(ecx), "=d"(edx));
    return (uint64_t)(ebx >> 24);
}
static inline uint32_t KARSIS_STD_metal_cpuId(void) {
#if KARSIS_MAX_CPUS <= 1u
    return 0u;
#else
    return (uint32_t)(KARSIS_STD_metal_hwCpuId() % KARSIS_MAX_CPUS);
#endif
}
static inline void KARSIS_STD_metal_irqDisable(void) { __asm__ __volatile__("cli" ::: "memory"); }
static inline void KARSIS_STD_metal_irqEnable(void) {
    uint32_t me = KARSIS_STD_metal_cpuId();
    if (KARSIS_SPIN_DEPTH[me] > 0u || (KARSIS_IN_TRAP[me] && !KARSIS_TRAP_CAN_PREEMPT[me])) KARSIS_TRAP();
    __asm__ __volatile__("sti" ::: "memory");
}
static inline uint8_t KARSIS_STD_metal_irqEnabled(void) {
    uint64_t flags = 0;
    __asm__ __volatile__("pushfq; popq %0" : "=r"(flags) :: "memory");
    return (uint8_t)((flags >> 9) & 1u);
}
static inline uint8_t KARSIS_STD_metal_irqSave(void) {
    uint8_t prev = KARSIS_STD_metal_irqEnabled();
    KARSIS_STD_metal_irqDisable();
    return prev;
}
static inline void KARSIS_STD_metal_irqRestore(uint8_t prev) {
    if (prev) KARSIS_STD_metal_irqEnable();
    else KARSIS_STD_metal_irqDisable();
}
static inline void KARSIS_STD_metal_waitForInterrupt(void) {
    uint32_t me = KARSIS_STD_metal_cpuId();
    if (KARSIS_SPIN_DEPTH[me] > 0u || (KARSIS_IN_TRAP[me] && !KARSIS_TRAP_CAN_PREEMPT[me])) KARSIS_TRAP();
    __asm__ __volatile__("sti; hlt" ::: "memory");
}
static inline void KARSIS_STD_metal_tlbFlushPage(KARSIS_METAL_ADDR va) {
    __asm__ __volatile__("invlpg (%0)" :: "r"(va.raw) : "memory");
}
static inline void KARSIS_STD_metal_tlbFlushAll(void) {
    uint64_t cr3 = 0;
    __asm__ __volatile__("movq %%cr3, %0; movq %0, %%cr3" : "=r"(cr3) :: "memory");
}
static inline void KARSIS_STD_metal_tlbFlushAsid(uint16_t asid) {
    (void)asid;
    KARSIS_STD_metal_tlbFlushAll();
}
static inline uint8_t KARSIS_METAL_SPIN_ACQUIRE(uint32_t *owner) {
    uint8_t prev_irq = KARSIS_STD_metal_irqSave();
    uint32_t me = KARSIS_STD_metal_cpuId();
    uint32_t cur = __atomic_load_n(owner, __ATOMIC_RELAXED);
    if (cur == me) { KARSIS_TRAP(); }
    for (;;) {
        uint32_t expected = UINT32_MAX;
        if (__atomic_compare_exchange_n(owner, &expected, me, 0, __ATOMIC_ACQUIRE, __ATOMIC_RELAXED)) {
            if (KARSIS_SPIN_DEPTH[me] == 0u) {
                KARSIS_SPIN_SAVED_IRQ[me] = prev_irq;
            }
            KARSIS_SPIN_DEPTH[me]++;
            return prev_irq;
        }
        if (expected == me) { KARSIS_TRAP(); }
        KARSIS_STD_metal_pause();
    }
}
static inline void KARSIS_METAL_SPIN_RELEASE(uint32_t *owner, uint8_t prev_irq) {
    (void)prev_irq;
    uint32_t me = KARSIS_STD_metal_cpuId();
    __atomic_store_n(owner, UINT32_MAX, __ATOMIC_RELEASE);
    if (KARSIS_SPIN_DEPTH[me] > 0u) KARSIS_SPIN_DEPTH[me]--;
    if (KARSIS_SPIN_DEPTH[me] == 0u) {
        KARSIS_STD_metal_irqRestore(KARSIS_SPIN_SAVED_IRQ[me]);
    }
}
#else
static inline void KARSIS_STD_metal_irqDisable(void) { __asm__ __volatile__("" ::: "memory"); }
static inline void KARSIS_STD_metal_irqEnable(void) { __asm__ __volatile__("" ::: "memory"); }
static inline uint8_t KARSIS_STD_metal_irqEnabled(void) { return 1u; }
static inline uint8_t KARSIS_STD_metal_irqSave(void) { return 0u; }
static inline void KARSIS_STD_metal_irqRestore(uint8_t prev) { (void)prev; }
static inline void KARSIS_STD_metal_waitForInterrupt(void) { __asm__ __volatile__("" ::: "memory"); }
static inline void KARSIS_STD_metal_tlbFlushPage(KARSIS_METAL_ADDR va) { (void)va; __asm__ __volatile__("" ::: "memory"); }
static inline void KARSIS_STD_metal_tlbFlushAll(void) { __asm__ __volatile__("" ::: "memory"); }
static inline void KARSIS_STD_metal_tlbFlushAsid(uint16_t asid) { (void)asid; __asm__ __volatile__("" ::: "memory"); }
static inline uint64_t KARSIS_STD_metal_hwCpuId(void) { return 0ULL; }
static inline uint32_t KARSIS_STD_metal_cpuId(void) { return 0u; }
#endif


#ifdef __cplusplus
}
#endif
#endif /* KARSIS_RUNTIME_H */
