
/* ===== <fs> bridge declarations ===== */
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

/* ===== <net> bridge declarations ===== */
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
void KARSIS_STD_net_conn_readSecret(size_t *out_n, int32_t *out_err, KARSIS_NET_TCP_CONN *c, void *data, size_t len);
void KARSIS_STD_net_conn_write(size_t *out_n, int32_t *out_err, KARSIS_NET_TCP_CONN *c, KARSIS_IMVIEW_ui8 data);
void KARSIS_STD_net_conn_peerAddr(KARSIS_NET_SOCKADDR *out_addr, int32_t *out_err, KARSIS_NET_TCP_CONN *c);
int32_t KARSIS_STD_net_conn_setTimeout(KARSIS_NET_TCP_CONN *c, uint64_t timeout_ns);
int32_t KARSIS_STD_net_conn_shutdownWrite(KARSIS_NET_TCP_CONN *c);
int32_t KARSIS_STD_net_conn_close(KARSIS_NET_TCP_CONN *c);
void KARSIS_STD_net_udp_recvFrom(size_t *out_n, KARSIS_NET_SOCKADDR *out_peer, int32_t *out_err, KARSIS_NET_UDP_SOCK *s, KARSIS_VIEW_ui8 buf);
void KARSIS_STD_net_udp_sendTo(size_t *out_n, int32_t *out_err, KARSIS_NET_UDP_SOCK *s, KARSIS_IMVIEW_ui8 data, KARSIS_NET_SOCKADDR dst);
int32_t KARSIS_STD_net_udp_close(KARSIS_NET_UDP_SOCK *s);
#endif

/* ===== <metal> freestanding primitives ===== */
#ifndef KARSIS_MAX_CPUS
#define KARSIS_MAX_CPUS 1u
#endif
#define KARSIS_METAL_PAGE_SIZE 4096ULL
#define KARSIS_METAL_MIN_STACK_SIZE 4096ULL
#define KARSIS_METAL_MAX_VIRT_ADDR 0xFFFFFFFFFFFFFFFFULL

typedef struct KARSIS_METAL_CONTEXT {
#if defined(__aarch64__)
    uint64_t x19, x20, x21, x22, x23, x24, x25, x26, x27, x28, x29, x30, sp;
#elif defined(__riscv)
    uint64_t s0, s1, s2, s3, s4, s5, s6, s7, s8, s9, s10, s11, ra, sp;
#else
    uint64_t rbx, rbp, r12, r13, r14, r15, rsp, rip;
#endif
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
#elif defined(__aarch64__)
    switch (kind) {
    case 0: /* ACQUIRE */ __asm__ __volatile__("dmb ishld" ::: "memory"); break;
    case 1: /* RELEASE */ __asm__ __volatile__("dmb ish" ::: "memory"); break;
    case 3: /* DEVICE_IO */ __asm__ __volatile__("dmb osh" ::: "memory"); break;
    case 4: /* INSTRUCTION */ __asm__ __volatile__("isb" ::: "memory"); break;
    case 2: /* FULL */
    default: __asm__ __volatile__("dmb ish" ::: "memory"); break;
    }
#elif defined(__riscv)
    switch (kind) {
    case 0: /* ACQUIRE */ __asm__ __volatile__("fence r, rw" ::: "memory"); break;
    case 1: /* RELEASE */ __asm__ __volatile__("fence rw, w" ::: "memory"); break;
    case 3: /* DEVICE_IO */ __asm__ __volatile__("fence iorw, iorw" ::: "memory"); break;
    case 4: /* INSTRUCTION */ __asm__ __volatile__("fence.i" ::: "memory"); break;
    case 2: /* FULL */
    default: __asm__ __volatile__("fence rw, rw" ::: "memory"); break;
    }
#else
    (void)kind;
    __atomic_thread_fence(__ATOMIC_SEQ_CST);
#endif
}
static inline void KARSIS_STD_metal_pause(void) {
#if defined(__x86_64__) || defined(_M_X64)
    __asm__ __volatile__("pause" ::: "memory");
#elif defined(__aarch64__)
    __asm__ __volatile__("yield" ::: "memory");
#elif defined(__riscv)
    __asm__ __volatile__(".insn i 0x0f, 0, x0, x0, 0x010" ::: "memory"); /* PAUSE */
#else
    __asm__ __volatile__("" ::: "memory");
#endif
}
KARSIS_NORETURN static inline void KARSIS_STD_metal_halt(void) {
#if defined(KARSIS_METAL) && (defined(__x86_64__) || defined(_M_X64))
    __asm__ __volatile__("cli" ::: "memory");
#elif defined(KARSIS_METAL) && defined(__aarch64__)
    __asm__ __volatile__("msr daifset, #0xf" ::: "memory");
#elif defined(KARSIS_METAL) && defined(__riscv)
    __asm__ __volatile__("csrci mstatus, 8" ::: "memory");
#endif
    KARSIS_CLEANUP_ALL();
    KARSIS_SCRUB_STACK_AND_RESET();
    KARSIS_SCRUB_REGS();
#if defined(__aarch64__) || defined(__riscv)
    for (;;) { __asm__ __volatile__("wfi"); }
#else
    for (;;) { __asm__ __volatile__("hlt"); }
#endif
}

#if defined(KARSIS_METAL) && (defined(__x86_64__) || defined(_M_X64) || defined(__aarch64__) || defined(__riscv))
extern uint32_t KARSIS_SPIN_DEPTH[KARSIS_MAX_CPUS];
extern uint8_t KARSIS_SPIN_SAVED_IRQ[KARSIS_MAX_CPUS];
extern uint8_t KARSIS_IN_TRAP[KARSIS_MAX_CPUS];
extern uint8_t KARSIS_TRAP_CAN_PREEMPT[KARSIS_MAX_CPUS];
static inline uint64_t KARSIS_STD_metal_hwCpuId(void) {
#if defined(__x86_64__) || defined(_M_X64)
    uint32_t eax = 1u, ebx = 0u, ecx = 0u, edx = 0u;
    __asm__ __volatile__("cpuid" : "+a"(eax), "=b"(ebx), "=c"(ecx), "=d"(edx));
    return (uint64_t)(ebx >> 24);
#elif defined(__aarch64__)
    uint64_t mpidr = 0;
    __asm__ __volatile__("mrs %0, mpidr_el1" : "=r"(mpidr));
    return (mpidr & 0xFFFFFFULL) | ((mpidr >> 8) & 0xFF000000ULL);
#elif defined(__riscv)
    uint64_t hart = 0;
    __asm__ __volatile__("csrr %0, mhartid" : "=r"(hart));
    return hart;
#endif
}
static inline uint32_t KARSIS_STD_metal_cpuId(void) {
#if KARSIS_MAX_CPUS <= 1u
    return 0u;
#else
    uint64_t id = KARSIS_STD_metal_hwCpuId();
    if (id >= (uint64_t)KARSIS_MAX_CPUS) KARSIS_TRAP();
    return (uint32_t)id;
#endif
}
static inline void KARSIS_STD_metal_irqDisable(void) {
#if defined(__x86_64__) || defined(_M_X64)
    __asm__ __volatile__("cli" ::: "memory");
#elif defined(__aarch64__)
    __asm__ __volatile__("msr daifset, #2" ::: "memory");
#elif defined(__riscv)
    __asm__ __volatile__("csrci mstatus, 8" ::: "memory");
#endif
}
static inline void KARSIS_STD_metal_irqEnable(void) {
    uint32_t me = KARSIS_STD_metal_cpuId();
    if (KARSIS_SPIN_DEPTH[me] > 0u || (KARSIS_IN_TRAP[me] && !KARSIS_TRAP_CAN_PREEMPT[me])) KARSIS_TRAP();
#if defined(__x86_64__) || defined(_M_X64)
    __asm__ __volatile__("sti" ::: "memory");
#elif defined(__aarch64__)
    __asm__ __volatile__("msr daifclr, #2" ::: "memory");
#elif defined(__riscv)
    __asm__ __volatile__("csrsi mstatus, 8" ::: "memory");
#endif
}
static inline uint8_t KARSIS_STD_metal_irqEnabled(void) {
#if defined(__x86_64__) || defined(_M_X64)
    uint64_t flags = 0;
    __asm__ __volatile__("pushfq; popq %0" : "=r"(flags) :: "memory");
    return (uint8_t)((flags >> 9) & 1u);
#elif defined(__aarch64__)
    uint64_t daif = 0;
    __asm__ __volatile__("mrs %0, daif" : "=r"(daif) :: "memory");
    return (uint8_t)(((daif >> 7) & 1u) == 0u);
#elif defined(__riscv)
    uint64_t mstatus = 0;
    __asm__ __volatile__("csrr %0, mstatus" : "=r"(mstatus) :: "memory");
    return (uint8_t)((mstatus >> 3) & 1u);
#endif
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
#if defined(__x86_64__) || defined(_M_X64)
    __asm__ __volatile__("sti; hlt" ::: "memory");
#elif defined(__aarch64__)
    uint8_t prev = KARSIS_STD_metal_irqSave();
    __asm__ __volatile__("dsb sy; wfi" ::: "memory");
    if (prev) {
        __asm__ __volatile__("msr daifclr, #2; isb" ::: "memory");
    }
#elif defined(__riscv)
    uint8_t prev = KARSIS_STD_metal_irqSave();
    __asm__ __volatile__("fence; wfi" ::: "memory");
    if (prev) {
        __asm__ __volatile__("csrsi mstatus, 8" ::: "memory");
    }
#endif
}
static inline void KARSIS_STD_metal_tlbFlushPage(KARSIS_METAL_ADDR va) {
#if defined(__x86_64__) || defined(_M_X64)
    __asm__ __volatile__("invlpg (%0)" :: "r"(va.raw) : "memory");
#elif defined(__aarch64__)
    __asm__ __volatile__("dsb ishst; tlbi vaae1is, %0; dsb ish; isb" :: "r"((va.raw >> 12) & 0x00000FFFFFFFFFFFULL) : "memory");
#elif defined(__riscv)
    __asm__ __volatile__("sfence.vma %0, zero" :: "r"(va.raw) : "memory");
#endif
}
static inline void KARSIS_STD_metal_tlbFlushAll(void) {
#if defined(__x86_64__) || defined(_M_X64)
    uint64_t cr3 = 0;
    __asm__ __volatile__("movq %%cr3, %0; movq %0, %%cr3" : "=r"(cr3) :: "memory");
#elif defined(__aarch64__)
    __asm__ __volatile__("dsb ishst; tlbi vmalle1is; dsb ish; isb" ::: "memory");
#elif defined(__riscv)
    __asm__ __volatile__("sfence.vma zero, zero" ::: "memory");
#endif
}
static inline void KARSIS_STD_metal_tlbFlushAsid(uint16_t asid) {
#if defined(__x86_64__) || defined(_M_X64)
    (void)asid;
    KARSIS_STD_metal_tlbFlushAll();
#elif defined(__aarch64__)
    __asm__ __volatile__("dsb ishst; tlbi aside1is, %0; dsb ish; isb" :: "r"((uint64_t)asid << 48) : "memory");
#elif defined(__riscv)
    __asm__ __volatile__("sfence.vma zero, %0" :: "r"((uint64_t)asid) : "memory");
#endif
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
