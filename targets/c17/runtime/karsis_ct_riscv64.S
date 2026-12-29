/* Karsis minimal constant-time assembly core for riscv64 (LP64D).
 * KARSIS_SPEC_BARRIER uses "fence rw, rw" and KARSIS_WIPE_BYTES uses C in
 * karsis_runtime.h/.c; only stack/register/trap and branchless CT primitives
 * live here.
 */
.text

/* uintptr_t KARSIS_GET_SP(void) - returns caller's SP */
.globl KARSIS_GET_SP
.type KARSIS_GET_SP, @function
KARSIS_GET_SP:
    mv a0, sp
    ret
.size KARSIS_GET_SP, .-KARSIS_GET_SP

/* void KARSIS_SCRUB_REGS(void) - clears caller-saved GPRs and FP regs */
.globl KARSIS_SCRUB_REGS
.type KARSIS_SCRUB_REGS, @function
KARSIS_SCRUB_REGS:
    li a0, 0
    li a1, 0
    li a2, 0
    li a3, 0
    li a4, 0
    li a5, 0
    li a6, 0
    li a7, 0
    li t0, 0
    li t1, 0
    li t2, 0
    li t3, 0
    li t4, 0
    li t5, 0
    li t6, 0
#if defined(__riscv_flen) && __riscv_flen >= 64
    fmv.d.x ft0, zero
    fmv.d.x ft1, zero
    fmv.d.x ft2, zero
    fmv.d.x ft3, zero
    fmv.d.x ft4, zero
    fmv.d.x ft5, zero
    fmv.d.x ft6, zero
    fmv.d.x ft7, zero
    fmv.d.x fa0, zero
    fmv.d.x fa1, zero
    fmv.d.x fa2, zero
    fmv.d.x fa3, zero
    fmv.d.x fa4, zero
    fmv.d.x fa5, zero
    fmv.d.x fa6, zero
    fmv.d.x fa7, zero
    fmv.d.x ft8, zero
    fmv.d.x ft9, zero
    fmv.d.x ft10, zero
    fmv.d.x ft11, zero
#elif defined(__riscv_flen) && __riscv_flen >= 32
    fmv.w.x ft0, zero
    fmv.w.x ft1, zero
    fmv.w.x ft2, zero
    fmv.w.x ft3, zero
    fmv.w.x ft4, zero
    fmv.w.x ft5, zero
    fmv.w.x ft6, zero
    fmv.w.x ft7, zero
    fmv.w.x fa0, zero
    fmv.w.x fa1, zero
    fmv.w.x fa2, zero
    fmv.w.x fa3, zero
    fmv.w.x fa4, zero
    fmv.w.x fa5, zero
    fmv.w.x fa6, zero
    fmv.w.x fa7, zero
    fmv.w.x ft8, zero
    fmv.w.x ft9, zero
    fmv.w.x ft10, zero
    fmv.w.x ft11, zero
#endif
    ret
.size KARSIS_SCRUB_REGS, .-KARSIS_SCRUB_REGS

/* void KARSIS_SCRUB_STACK(uintptr_t sp_low) - wipes [a0, sp) */
.globl KARSIS_SCRUB_STACK
.type KARSIS_SCRUB_STACK, @function
KARSIS_SCRUB_STACK:
    li t0, -1
    beq a0, t0, 2f
    mv t1, sp
    bgeu a0, t1, 2f
1:
    sb zero, 0(a0)
    addi a0, a0, 1
    bltu a0, t1, 1b
2:
    ret
.size KARSIS_SCRUB_STACK, .-KARSIS_SCRUB_STACK

/* _Noreturn void KARSIS_SCRUB_AND_TRAP(void) */
.globl KARSIS_SCRUB_AND_TRAP
.type KARSIS_SCRUB_AND_TRAP, @function
KARSIS_SCRUB_AND_TRAP:
#if !defined(KARSIS_METAL)
    lui t0, %tprel_hi(KARSIS_SP_LOW)
    add t0, t0, tp, %tprel_add(KARSIS_SP_LOW)
    ld a0, %tprel_lo(KARSIS_SP_LOW)(t0)
#else
    la t0, KARSIS_SP_LOW
    ld a0, 0(t0)
#endif
    li t0, -1
    beq a0, t0, 2f
    mv t1, sp
    bgeu a0, t1, 2f
1:
    sb zero, 0(a0)
    addi a0, a0, 1
    bltu a0, t1, 1b
2:
    call KARSIS_SCRUB_REGS
#if !defined(KARSIS_METAL)
    ebreak
#else
3:
    csrci mstatus, 8
    wfi
    j 3b
#endif
.size KARSIS_SCRUB_AND_TRAP, .-KARSIS_SCRUB_AND_TRAP

/* uint64_t KARSIS_CT_SELECT_U64(uint8_t cond, uint64_t a, uint64_t b) */
.globl KARSIS_CT_SELECT_U64
.type KARSIS_CT_SELECT_U64, @function
KARSIS_CT_SELECT_U64:
    andi a0, a0, 1
    neg a0, a0
    xor t0, a1, a2
    and t0, t0, a0
    xor a0, a2, t0
    ret
.size KARSIS_CT_SELECT_U64, .-KARSIS_CT_SELECT_U64

/* void KARSIS_CT_CSWAP_U64(uint8_t cond, uint64_t *a, uint64_t *b) */
.globl KARSIS_CT_CSWAP_U64
.type KARSIS_CT_CSWAP_U64, @function
KARSIS_CT_CSWAP_U64:
    andi a0, a0, 1
    neg a0, a0
    ld t0, 0(a1)
    ld t1, 0(a2)
    xor t2, t0, t1
    and t2, t2, a0
    xor t0, t0, t2
    xor t1, t1, t2
    sd t0, 0(a1)
    sd t1, 0(a2)
    ret
.size KARSIS_CT_CSWAP_U64, .-KARSIS_CT_CSWAP_U64

/* uint8_t KARSIS_CT_EQ_ZERO_U64(uint64_t x) */
.globl KARSIS_CT_EQ_ZERO_U64
.type KARSIS_CT_EQ_ZERO_U64, @function
KARSIS_CT_EQ_ZERO_U64:
    neg t0, a0
    or a0, a0, t0
    srli a0, a0, 63
    xori a0, a0, 1
    ret
.size KARSIS_CT_EQ_ZERO_U64, .-KARSIS_CT_EQ_ZERO_U64

/* uint8_t KARSIS_CT_LT_U64(uint64_t a, uint64_t b) */
.globl KARSIS_CT_LT_U64
.type KARSIS_CT_LT_U64, @function
KARSIS_CT_LT_U64:
    xor t0, a0, a1
    sub t1, a0, a1
    xor t1, t1, a1
    or t0, t0, t1
    xor a0, a0, t0
    srli a0, a0, 63
    ret
.size KARSIS_CT_LT_U64, .-KARSIS_CT_LT_U64

/* uint64_t KARSIS_CT_SHL_U64(uint64_t x, uint8_t k) */
.globl KARSIS_CT_SHL_U64
.type KARSIS_CT_SHL_U64, @function
KARSIS_CT_SHL_U64:
    andi a1, a1, 63
    sll a0, a0, a1
    ret
.size KARSIS_CT_SHL_U64, .-KARSIS_CT_SHL_U64

/* uint64_t KARSIS_CT_SHR_U64(uint64_t x, uint8_t k) */
.globl KARSIS_CT_SHR_U64
.type KARSIS_CT_SHR_U64, @function
KARSIS_CT_SHR_U64:
    andi a1, a1, 63
    srl a0, a0, a1
    ret
.size KARSIS_CT_SHR_U64, .-KARSIS_CT_SHR_U64

#if defined(__ELF__)
.section .note.GNU-stack,"",@progbits
#endif
