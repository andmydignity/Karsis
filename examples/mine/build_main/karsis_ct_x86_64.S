/* Karsis constant-time core for linux/amd64 (System V ABI).
 * Separately assembled, non-LTO object (Annex A(2)).
 */
.text

.globl KARSIS_SPEC_BARRIER
.type KARSIS_SPEC_BARRIER, @function
KARSIS_SPEC_BARRIER:
    lfence
    ret
.size KARSIS_SPEC_BARRIER, .-KARSIS_SPEC_BARRIER

/* void KARSIS_WIPE_BYTES(void *ptr, size_t len) */
.globl KARSIS_WIPE_BYTES
.type KARSIS_WIPE_BYTES, @function
KARSIS_WIPE_BYTES:
    testq %rsi, %rsi
    jz 2f
    xorl %eax, %eax
1:
    movb %al, (%rdi)
    incq %rdi
    decq %rsi
    jnz 1b
2:
    ret
.size KARSIS_WIPE_BYTES, .-KARSIS_WIPE_BYTES

/* uintptr_t KARSIS_GET_SP(void) - returns caller's SP */
.globl KARSIS_GET_SP
.type KARSIS_GET_SP, @function
KARSIS_GET_SP:
    leaq 8(%rsp), %rax
    ret
.size KARSIS_GET_SP, .-KARSIS_GET_SP

/* void KARSIS_SCRUB_REGS(void) - clears caller-saved GPRs, XMM0..15, and flags (baseline x86-64 without AVX; vzeroupper omitted) */
.globl KARSIS_SCRUB_REGS
.type KARSIS_SCRUB_REGS, @function
KARSIS_SCRUB_REGS:
    cld
    xorl %eax, %eax /* also clears OF, CF, AF, SF; sets ZF=1, PF=1 */
    xorl %ecx, %ecx
    xorl %edx, %edx
    xorl %esi, %esi
    xorl %edi, %edi
    xorl %r8d, %r8d
    xorl %r9d, %r9d
    xorl %r10d, %r10d
    xorl %r11d, %r11d
    pxor %xmm0, %xmm0
    pxor %xmm1, %xmm1
    pxor %xmm2, %xmm2
    pxor %xmm3, %xmm3
    pxor %xmm4, %xmm4
    pxor %xmm5, %xmm5
    pxor %xmm6, %xmm6
    pxor %xmm7, %xmm7
    pxor %xmm8, %xmm8
    pxor %xmm9, %xmm9
    pxor %xmm10, %xmm10
    pxor %xmm11, %xmm11
    pxor %xmm12, %xmm12
    pxor %xmm13, %xmm13
    pxor %xmm14, %xmm14
    pxor %xmm15, %xmm15
    ret
.size KARSIS_SCRUB_REGS, .-KARSIS_SCRUB_REGS

/* void KARSIS_SCRUB_STACK(uintptr_t sp_low) - wipes [sp_low, SP) */
.globl KARSIS_SCRUB_STACK
.type KARSIS_SCRUB_STACK, @function
KARSIS_SCRUB_STACK:
    cmpq $-1, %rdi
    je 2f
    movq %rsp, %rcx
    cmpq %rcx, %rdi
    jae 2f
    xorl %eax, %eax
1:
    movb %al, (%rdi)
    incq %rdi
    cmpq %rcx, %rdi
    jb 1b
2:
    ret
.size KARSIS_SCRUB_STACK, .-KARSIS_SCRUB_STACK

/* _Noreturn void KARSIS_SCRUB_AND_TRAP(void) */
.globl KARSIS_SCRUB_AND_TRAP
.type KARSIS_SCRUB_AND_TRAP, @function
KARSIS_SCRUB_AND_TRAP:
#if !defined(KARSIS_METAL)
    movq KARSIS_SP_LOW@GOTTPOFF(%rip), %rax
    movq %fs:(%rax), %rdi
#else
    movq KARSIS_SP_LOW(%rip), %rdi
#endif
    cmpq $-1, %rdi
    je 2f
    movq %rsp, %rcx
    cmpq %rcx, %rdi
    jae 2f
    xorl %eax, %eax
1:
    movb %al, (%rdi)
    incq %rdi
    cmpq %rcx, %rdi
    jb 1b
2:
    call KARSIS_SCRUB_REGS
#if !defined(KARSIS_METAL)
    ud2
#else
3:
    cli
    hlt
    jmp 3b
#endif
.size KARSIS_SCRUB_AND_TRAP, .-KARSIS_SCRUB_AND_TRAP

/* uint64_t KARSIS_CT_SELECT_U64(uint8_t cond, uint64_t a, uint64_t b) */
.globl KARSIS_CT_SELECT_U64
.type KARSIS_CT_SELECT_U64, @function
KARSIS_CT_SELECT_U64:
    movzbl %dil, %eax
    andl $1, %eax
    negq %rax
    movq %rsi, %rcx
    xorq %rdx, %rcx
    andq %rax, %rcx
    xorq %rdx, %rcx
    movq %rcx, %rax
    ret
.size KARSIS_CT_SELECT_U64, .-KARSIS_CT_SELECT_U64

/* void KARSIS_CT_CSWAP_U64(uint8_t cond, uint64_t *a, uint64_t *b) */
.globl KARSIS_CT_CSWAP_U64
.type KARSIS_CT_CSWAP_U64, @function
KARSIS_CT_CSWAP_U64:
    movzbl %dil, %eax
    andl $1, %eax
    negq %rax
    movq (%rsi), %rcx
    movq (%rdx), %r8
    movq %rcx, %r9
    xorq %r8, %r9
    andq %rax, %r9
    xorq %r9, %rcx
    xorq %r9, %r8
    movq %rcx, (%rsi)
    movq %r8, (%rdx)
    ret
.size KARSIS_CT_CSWAP_U64, .-KARSIS_CT_CSWAP_U64

/* uint8_t KARSIS_CT_EQ_ZERO_U64(uint64_t x) */
.globl KARSIS_CT_EQ_ZERO_U64
.type KARSIS_CT_EQ_ZERO_U64, @function
KARSIS_CT_EQ_ZERO_U64:
    movq %rdi, %rax
    negq %rax
    orq %rdi, %rax
    shrq $63, %rax
    xorl $1, %eax
    ret
.size KARSIS_CT_EQ_ZERO_U64, .-KARSIS_CT_EQ_ZERO_U64

/* uint8_t KARSIS_CT_LT_U64(uint64_t a, uint64_t b) */
.globl KARSIS_CT_LT_U64
.type KARSIS_CT_LT_U64, @function
KARSIS_CT_LT_U64:
    movq %rdi, %rax
    xorq %rsi, %rax
    movq %rdi, %rcx
    subq %rsi, %rcx
    xorq %rsi, %rcx
    orq %rcx, %rax
    xorq %rdi, %rax
    shrq $63, %rax
    ret
.size KARSIS_CT_LT_U64, .-KARSIS_CT_LT_U64

/* uint64_t KARSIS_CT_SHL_U64(uint64_t x, uint8_t k) */
.globl KARSIS_CT_SHL_U64
.type KARSIS_CT_SHL_U64, @function
KARSIS_CT_SHL_U64:
    movzbl %sil, %ecx
    andl $63, %ecx
    movq %rdi, %rax
    shlq %cl, %rax
    ret
.size KARSIS_CT_SHL_U64, .-KARSIS_CT_SHL_U64

/* uint64_t KARSIS_CT_SHR_U64(uint64_t x, uint8_t k) */
.globl KARSIS_CT_SHR_U64
.type KARSIS_CT_SHR_U64, @function
KARSIS_CT_SHR_U64:
    movzbl %sil, %ecx
    andl $63, %ecx
    movq %rdi, %rax
    shrq %cl, %rax
    ret
.size KARSIS_CT_SHR_U64, .-KARSIS_CT_SHR_U64

.section .note.GNU-stack,"",@progbits
