/* Karsis minimal constant-time assembly core for aarch64 (AAPCS64).
 * KARSIS_SPEC_BARRIER uses "dsb sy; isb" and KARSIS_WIPE_BYTES uses C in
 * karsis_runtime.h/.c; only stack/register/trap and branchless CT primitives
 * live here.
 */
.text
#if defined(__APPLE__)
#define K_SYM(sym) _##sym
#else
#define K_SYM(sym) sym
#endif
#if defined(__ELF__)
#define K_TYPE(sym) .type sym, %function
#define K_SIZE(sym) .size sym, .-sym
#else
#define K_TYPE(sym)
#define K_SIZE(sym)
#endif

/* uintptr_t KARSIS_GET_SP(void) - returns caller's SP */
.globl K_SYM(KARSIS_GET_SP)
K_TYPE(KARSIS_GET_SP)
K_SYM(KARSIS_GET_SP):
    mov x0, sp
    ret
K_SIZE(KARSIS_GET_SP)

/* void KARSIS_SCRUB_REGS(void) - clears caller-saved GPRs, V0..V7, V16..V31, and NZCV.
 * V8..V15 (lower 64 bits d8..d15) are callee-saved in AAPCS64 and must not be clobbered. */
.globl K_SYM(KARSIS_SCRUB_REGS)
K_TYPE(KARSIS_SCRUB_REGS)
K_SYM(KARSIS_SCRUB_REGS):
    msr nzcv, xzr
    mov x0, xzr
    mov x1, xzr
    mov x2, xzr
    mov x3, xzr
    mov x4, xzr
    mov x5, xzr
    mov x6, xzr
    mov x7, xzr
    mov x8, xzr
    mov x9, xzr
    mov x10, xzr
    mov x11, xzr
    mov x12, xzr
    mov x13, xzr
    mov x14, xzr
    mov x15, xzr
    mov x16, xzr
    mov x17, xzr
#if !defined(__APPLE__)
    mov x18, xzr
#endif
    movi v0.16b, #0
    movi v1.16b, #0
    movi v2.16b, #0
    movi v3.16b, #0
    movi v4.16b, #0
    movi v5.16b, #0
    movi v6.16b, #0
    movi v7.16b, #0
    movi v16.16b, #0
    movi v17.16b, #0
    movi v18.16b, #0
    movi v19.16b, #0
    movi v20.16b, #0
    movi v21.16b, #0
    movi v22.16b, #0
    movi v23.16b, #0
    movi v24.16b, #0
    movi v25.16b, #0
    movi v26.16b, #0
    movi v27.16b, #0
    movi v28.16b, #0
    movi v29.16b, #0
    movi v30.16b, #0
    movi v31.16b, #0
    ret
K_SIZE(KARSIS_SCRUB_REGS)

/* void KARSIS_SCRUB_STACK(uintptr_t sp_low) - wipes [x0, sp) */
.globl K_SYM(KARSIS_SCRUB_STACK)
K_TYPE(KARSIS_SCRUB_STACK)
K_SYM(KARSIS_SCRUB_STACK):
    cmn x0, #1
    b.eq 2f
    mov x1, sp
    cmp x0, x1
    b.hs 2f
1:
    strb wzr, [x0], #1
    cmp x0, x1
    b.lo 1b
2:
    ret
K_SIZE(KARSIS_SCRUB_STACK)

/* _Noreturn void KARSIS_SCRUB_AND_TRAP(void) */
.globl K_SYM(KARSIS_SCRUB_AND_TRAP)
K_TYPE(KARSIS_SCRUB_AND_TRAP)
K_SYM(KARSIS_SCRUB_AND_TRAP):
#if !defined(KARSIS_METAL)
#if defined(__APPLE__)
    adrp x0, K_SYM(KARSIS_SP_LOW)@TLVPPAGE
    ldr x0, [x0, K_SYM(KARSIS_SP_LOW)@TLVPPAGEOFF]
    ldr x8, [x0]
    blr x8
    ldr x0, [x0]
#else
    mrs x1, tpidr_el0
    adrp x2, :gottprel:KARSIS_SP_LOW
    ldr x2, [x2, #:gottprel_lo12:KARSIS_SP_LOW]
    ldr x0, [x1, x2]
#endif
#else
#if defined(__APPLE__)
    adrp x1, K_SYM(KARSIS_SP_LOW)@PAGE
    ldr x0, [x1, K_SYM(KARSIS_SP_LOW)@PAGEOFF]
#else
    adrp x1, KARSIS_SP_LOW
    ldr x0, [x1, :lo12:KARSIS_SP_LOW]
#endif
#endif
    cmn x0, #1
    b.eq 2f
    mov x1, sp
    cmp x0, x1
    b.hs 2f
1:
    strb wzr, [x0], #1
    cmp x0, x1
    b.lo 1b
2:
    bl K_SYM(KARSIS_SCRUB_REGS)
#if !defined(KARSIS_METAL)
    brk #0
#else
3:
    msr daifset, #0xf
    wfi
    b 3b
#endif
K_SIZE(KARSIS_SCRUB_AND_TRAP)

/* uint64_t KARSIS_CT_SELECT_U64(uint8_t cond, uint64_t a, uint64_t b) */
.globl K_SYM(KARSIS_CT_SELECT_U64)
K_TYPE(KARSIS_CT_SELECT_U64)
K_SYM(KARSIS_CT_SELECT_U64):
    and x0, x0, #1
    neg x0, x0
    eor x3, x1, x2
    and x3, x3, x0
    eor x0, x2, x3
    ret
K_SIZE(KARSIS_CT_SELECT_U64)

/* void KARSIS_CT_CSWAP_U64(uint8_t cond, uint64_t *a, uint64_t *b) */
.globl K_SYM(KARSIS_CT_CSWAP_U64)
K_TYPE(KARSIS_CT_CSWAP_U64)
K_SYM(KARSIS_CT_CSWAP_U64):
    and x0, x0, #1
    neg x0, x0
    ldr x3, [x1]
    ldr x4, [x2]
    eor x5, x3, x4
    and x5, x5, x0
    eor x3, x3, x5
    eor x4, x4, x5
    str x3, [x1]
    str x4, [x2]
    ret
K_SIZE(KARSIS_CT_CSWAP_U64)

/* uint8_t KARSIS_CT_EQ_ZERO_U64(uint64_t x) */
.globl K_SYM(KARSIS_CT_EQ_ZERO_U64)
K_TYPE(KARSIS_CT_EQ_ZERO_U64)
K_SYM(KARSIS_CT_EQ_ZERO_U64):
    neg x1, x0
    orr x0, x0, x1
    lsr x0, x0, #63
    eor x0, x0, #1
    ret
K_SIZE(KARSIS_CT_EQ_ZERO_U64)

/* uint8_t KARSIS_CT_LT_U64(uint64_t a, uint64_t b) */
.globl K_SYM(KARSIS_CT_LT_U64)
K_TYPE(KARSIS_CT_LT_U64)
K_SYM(KARSIS_CT_LT_U64):
    eor x2, x0, x1
    sub x3, x0, x1
    eor x3, x3, x1
    orr x2, x2, x3
    eor x0, x0, x2
    lsr x0, x0, #63
    ret
K_SIZE(KARSIS_CT_LT_U64)

/* uint64_t KARSIS_CT_SHL_U64(uint64_t x, uint8_t k) */
.globl K_SYM(KARSIS_CT_SHL_U64)
K_TYPE(KARSIS_CT_SHL_U64)
K_SYM(KARSIS_CT_SHL_U64):
    and x1, x1, #63
    lsl x0, x0, x1
    ret
K_SIZE(KARSIS_CT_SHL_U64)

/* uint64_t KARSIS_CT_SHR_U64(uint64_t x, uint8_t k) */
.globl K_SYM(KARSIS_CT_SHR_U64)
K_TYPE(KARSIS_CT_SHR_U64)
K_SYM(KARSIS_CT_SHR_U64):
    and x1, x1, #63
    lsr x0, x0, x1
    ret
K_SIZE(KARSIS_CT_SHR_U64)

#if defined(__ELF__)
.section .note.GNU-stack,"",@progbits
#endif
