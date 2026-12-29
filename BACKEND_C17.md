# Karsis C17 / `x86_64-linux-gnu` Backend, ABI & Runtime Profile

**Document Type:** Backend, ABI & Runtime Profile (Companion to `SPECIFICATION.md`)  
**Language Version:** Draft 0.5 (Prototype Freeze Candidate)  
**Date:** December 2026  

---

## 1. Scope and Relationship to `SPECIFICATION.md`

This document specifies the normative **ISO C17 backend, ABI, lowering, and runtime profile** for Karsis (primary target `x86_64-linux-gnu`; portable notes for `aarch64`, `riscv64`, `riscv32`, and ARM Cortex-M). It accompanies the target-agnostic [Karsis Programming Language Specification](SPECIFICATION.md).

Abstract language semantics, syntax, type checking, Value Range Analysis (VRA), borrow/aliasing rules, abstract `secret` non-interference, capability levels (Level 1 Core, Level 2 OS-access, Level 3 Low-Level), and standard library API contracts live in `SPECIFICATION.md`. This profile specifies how a conforming C17 backend realizes them:

- Toolchain requirements and hardening flags (Section 2)
- Identifier mangling, escaping, and canonical type mangling (Section 3)
- Exact C memory layouts and type lowering (Section 4)
- Output layout, `--mode=lib` C/C++ ABI, and boundary validation (Section 5)
- Constant-time `secret` lowering, TU isolation, and `karsis_ct_<arch>.S` (Section 6)
- `--hardened-checks=on` runtime verification lowering (Section 7)
- Fail-fast trap & producer-cancellation runtime (`KARSIS_FAULT_UNWIND`, Section 8)
- `pthread`/`CreateThread` stream, channel, cancel-pipe, and FD-table mechanics (Section 9)
- Compiler/backend power-on self-test (`--self-test=on`) (Section 10)
- Reference C17 runtime and stub templates (Annex A)

---

## 2. Target Toolchain and Compiler Flags

### 2.1 Supported Compilers and C Standard

Conforming C backends target **GCC and Clang** with **`-std=gnu17`** (external `--mode=lib` headers remain C11/C17-compatible; MSVC is unsupported). Generated TUs shall reject fast-math modes:

```c
#if defined(__FAST_MATH__) || (defined(__FINITE_MATH_ONLY__) && __FINITE_MATH_ONLY__)
#error "Karsis requires strict IEEE 754 semantics (-ffast-math / -ffinite-math-only prohibited)"
#endif
```

`defer` lowers via direct CFG exit-edge emission (never `__attribute__((cleanup))`). Backends shall not emit GNU nested functions or unsafe `__builtin_unreachable()` near `secret` values or hardened checks.

Freestanding `--metal` builds shall supply `memset`, `memcpy`, `memmove`, and `memcmp` (GCC/Clang may emit implicit calls even with `-fno-builtin`).

### 2.2 Recommended Hardening and Isolation Flags

Enable these defense-in-depth flags alongside `KARSIS_SCRUB_STACK` and `KARSIS_WIPE_BYTES` (they do not replace explicit scrubbing):

| Flag | Scope | Purpose |
| :--- | :--- | :--- |
| `-std=gnu17` | All TUs | Baseline C17 dialect with GNU inline-asm/builtins. |
| `-fzero-call-used-regs=all` | All TUs (target-gated) | Clears call-clobbered regs on return (omitted where unsupported; excludes callee-saved regs). |
| `-fno-delete-null-pointer-checks` | All TUs | Keeps defensive null-pointer checks. |
| `-ftrivial-auto-var-init=zero` | All TUs | Zero-initializes automatic storage. |
| `-fno-shrink-wrap` | All TUs / secret TUs | Places prologue frame setup and callee-saved spills before `KARSIS_SP_LOW_UPDATE`. |
| `-fno-lto` | `<pkg>_secret*.c`, `karsis_ct_<arch>.S` | Blocks cross-TU inlining/IPO across `KARSIS_NOIPA`. |
| `-fno-builtin` | `<pkg>_secret*.c` | Prevents replacing barriered loops/wipes with builtins. |
| `-fno-tree-loop-distribute-patterns` | `<pkg>_secret*.c` | Prevents rewriting barriered loops into `memcpy`/`memset`/SIMD. |
| `-mno-red-zone` | x86-64 `secret` builds, `--metal` `metalTrap`/interrupt code | Keeps 128-byte red zone below `RSP` from escaping `KARSIS_SCRUB_STACK` or interrupt clobbering. |
| `-ftls-model=initial-exec` | Optional on `<pkg>_secret*.c` with `-fPIC` | Avoids `__tls_get_addr` in `secret` prologues (non-`dlopen` shared libs). |
| `-fstack-usage` (GCC) / `-fstack-size-section` (Clang) | Optional / audit only | Static stack-depth audit (not default; GCC emits `.su` files into cwd). |

### 2.3 Backend-Specific Toolchain Flags

Beyond `SPECIFICATION.md` Clause 15.5 flags, the C17 backend supports:

- `--pointer-tags=tbi|lam48|lam57|uai|none` (default `none`): Strips architectural pointer tags in `KARSIS_UNTAGGED_ADDR` for `--mode=lib` boundary checks on 64-bit targets (Section 5.3).
- `--c-prefix=<p>`: Optional short-name alias macro prefix inside `#ifndef KARSIS_NO_SHORT_NAMES` in `--mode=lib` headers (Section 5.4).

---

## 3. Identifier Mangling and Canonical Type-Mangling Grammar

### 3.1 `KARSIS_` Prefix and Keyword / Macro Escaping

Identifiers containing uppercase `KARSIS` are reserved for lowering (`SPECIFICATION.md` Clause 5.2(2)). Because C/C++ keywords and C stdlib macros are permitted in Karsis source (Clause 5.2(3)), the backend mangles:

- **Package-scoped symbols:** injective length-prefixed `<len><name>` segments without `__` (reserved in ISO C17 §7.1.3 and C++).
- **Package paths:** `<PkgPath>` = `<segCount>_<len1><seg1>_<len2><seg2>...`.
- **Library prefix:** `<LibPrefix>` = `<len><libname>` from `karsis.mod` `name` (omitted only in single-file mode).
- **Locals and parameters:** `KARSIS_V_<len><name>` (escapes C/C++ keywords and macros like `NULL`, `EOF`, `errno`, `OVERFLOW`, `OK`, `ERROR` in `cMacroCollisions`).
- **Non-exported `struct`/`box` fields:** `KARSIS_F_<len><field>`. In `--mode=lib`, exported `public` fields stay unmangled; collisions are rejected.
- **Internal functions:** `KARSIS_IMPL_<LibPrefix>_<PkgPath>_<len><Name>`.
- **Internal `--mode=lib` files:** `KARSIS_INTERNAL_<LibPrefix>_` prefix (never leading `_`, avoiding C17 UB).
- **Include guards:** `#ifndef KARSIS_HDR_<LibPrefix>_<PkgPath>_H` / `#define KARSIS_HDR_<LibPrefix>_<PkgPath>_H`.
- **Enum constants:** `#define KARSIS_ENUM_<LibPrefix>_<PkgPath>_<len><EnumName>_<len><Member> ((int32_t)<val>)` (`i32` min emitted as `((int32_t)(-2147483647 - 1))`, not `-2147483648`).

### 3.2 Canonical Type-Mangling Grammar (`<canonical>`)

Wrapper typedefs and `#ifndef KARSIS_DEF_<canonical>` guards derive recursively from the canonical type (`int` → `i32`, `as` aliases erased, `char` distinct from `ui8`):

- **Fundamental types:** `i8`, `i16`, `i32`, `i64`, `ui8`, `ui16`, `ui32`, `ui64`, `size_t`, `float`, `double`, `bool`, `char`.
- **Compound wrappers:**
  - `ARR_<N>_<canon(T)>` for `[N]T`
  - `VIEW_<canon(T)>` for `view[T]`
  - `IMVIEW_<canon(T)>` for `immut view[T]`
  - `OPT_<canon(T)>` for `T?`
  - `BIT_<N>` for `bitset[N]`
  - `PTR_<canon(T)>` for `T*`
  - `IMPTR_<canon(T)>` for `immut T*`
  - `STR_<N>_<canon(T)>` for `stream[T, N]`
  - `VEC_<canon(T)>` for `vec[T]`
  - `SLOT_<canon(T)>` for `slot[T]`
  - `SLOT_HANDLE` for `slot.Handle`
- **User-defined types:** `<LibPrefix>_<PkgPath>_<len><Name>`, plus `_G<argCount>_<len1><arg1>_..._<lenN><argN>` for generic instantiations:
  - Integer compile-time arguments encode decimal digits prefixed with `n` for negative values (so `Offset[-1]` encodes `_G1_2n1`).
  - `bool` arguments encode `t`/`f` (`true`/`false`).
  - `enum` arguments encode `E<canon(EnumType)>_<len><Member>`.
  - Type arguments encode `<canon(Arg)>`.
- **`secret` wrapper** (internal only, never exported in `--mode=lib`): `SEC_<canon(T)>`.

---

## 4. Exact C Memory Layouts and Type Lowering

### 4.1 Fundamental Types, `enum`, and Empty Aggregates

- **`int`:** Lowers to `int32_t` (except `main` return type: platform `int`). `void main()` lowers to `int main(void) { ... return 0; }`.
- **`bool`:** Lowers unconditionally to **`uint8_t`** (`0`/`1`) everywhere — params, returns, `bool*`, `view[bool]`, `extern const bool`, `KARSIS_OPT_<canon(T)>.valid`, `[N]bool`, and `struct` fields — avoiding split-ABI pointer mismatches and GCC/Clang SSA `i1` assumptions that could delete `-O2` boundary checks.
- **`char`:** Lowers to **`uint8_t`** (`[0, 255]`, not signed plain `char`), keeping zero-copy `view[char]`/`view[ui8]` layout and ordering identical. `const char *` casts stay inside the stdlib OS bridge.
- **`enum`:** Underlying type `int32_t`, emitted as `typedef int32_t <mangled_enum_name>;` with `#define KARSIS_ENUM_... ((int32_t)<val>)` (`sizeof(E) == 4`, uniform `E*`/`view[E]` ABI across C11/C17/C23/C++, valid `switch`/`static_assert` ICEs).
- **Empty `struct`/`box`:** Emitted with dummy member `uint8_t KARSIS_EMPTY;` per ISO C17 §6.7.2.1 (`sizeof(T) >= 1`, `alignof(T) == 1`).
- **Field Layout:** `struct` fields stay **flat** in declaration order with standard C17 alignment (no reordering). `[N]S` stays contiguous AoS. Constructors/methods lower to free functions taking a receiver pointer first.
- **C `const` Rule:** Emit `const` **only** on exported `--mode=lib` globals and `immut` pointees (`const T*`), never on internal locals or `<metal>` hardware cells (or `box`es containing them), avoiding ISO C17 §6.7.4/6 carve-outs.

### 4.2 Wrapper Structs (`[N]T`, `view[T]`, `T?`, `slot.Handle`)

Wrap each typedef in `#ifndef KARSIS_DEF_<canonical>`, emitted inline in each header that uses it in topological order right after its element type (no shared primitive-wrapper header that could collide across `--mode=lib` libs):

```c
typedef struct KARSIS_ARR_<N>_<canon(T)> { T data[N]; } KARSIS_ARR_<N>_<canon(T)>;
typedef struct KARSIS_VIEW_<canon(T)>    { T *data; size_t len; } KARSIS_VIEW_<canon(T)>;
typedef struct KARSIS_IMVIEW_<canon(T)>  { const T *data; size_t len; } KARSIS_IMVIEW_<canon(T)>;
typedef struct KARSIS_OPT_<canon(T)>     { T value; uint8_t valid; } KARSIS_OPT_<canon(T)>;
typedef struct KARSIS_SLOT_HANDLE        { uint32_t idx; uint32_t gen; uint64_t instance_id; } KARSIS_SLOT_HANDLE;
```

- **Zero-Copy `view[char]`/`view[ui8]`:** Reconstruct the target `struct` by value (no pointer punning).
- **`NULL + 0` Guard:** Sub-slicing `view[T]`/`vec[T]` uses `.data = (hi > lo) ? (v.data + lo) : NULL` (avoids ISO C17 §6.5.6/9 `NULL + 0` UB).
- **Padding Zero-Init (`KARSIS_ZERO_DECL` / `KARSIS_ZERO_OBJ`):** Structs and `KARSIS_OPT_<canon(T)>` for `NIL` or crossing `--mode=lib`/`secret` boundaries zero `.value`, `.valid`, and padding in place via `KARSIS_ZERO_DECL` (`{}` in C23; `{0}` in C11/C17 — may warn `-Wmissing-braces` and skip padding, so follow with `KARSIS_ZERO_OBJ`) or `KARSIS_ZERO_OBJ(obj)` (`memset(&(obj), 0, sizeof(obj))`, or `__builtin_memset(&(obj), 0, sizeof(obj))` on `--metal`). Per ISO C17 §6.2.6.1/6, by-value struct copy/return may omit padding; copy into a `KARSIS_ZERO_OBJ` destination or zeroed out-param.
- **`<string.h>` Guard:** Guard lowered `memcpy`/`memcmp`/`memmove`/`memset` (and `read`/`write`) on `view[T]` with `if (len > 0)`.

### 4.3 `bitset[N]` Storage and Shift Lowering

- Storage: `uint8_t` (`N <= 8`), `uint16_t` (`N <= 16`), `uint32_t` (`N <= 32`), `uint64_t` (`N <= 64`), or `struct { uint8_t bytes[(N + 7) / 8]; }` little-endian (`bytes[0]` = bits `0..7`) for `N > 64`.
- `N < 32`: Cast to `uint32_t` before `~`, `<<`, and masking (avoids signed-promotion UB, e.g., `(~b) << k`).
- `32 < N < 64`: Operate in `uint64_t`; mask high bits with `(~(uint64_t)0) >> (64 - N)`.
- `N == 32`, `N == 64`: Omit mask (avoids `1u << 32` / `1ULL << 64` UB).
- `N > 64`: Mask trailing byte `bytes[(N + 7) / 8 - 1]` with `(uint8_t)(0xFFu >> ((8u - (N & 7u)) & 7u))` (`0xFFu` if `N % 8 == 0`). Shift in whole-byte `byteShift = k / 8` + bit `bitShift = k % 8` steps (zero-fill vacated bytes/bits, avoid shift-by-8 when `bitShift == 0`, mask trailing byte after `<<`).

### 4.4 Range-Loop and Left-to-Right Evaluation Lowering

- **Inclusive Ranges (`for i := range a..b`):** Check `if (i == end) break;` **before** stepping `i` by `±1` (`continue` jumps to check-and-step latch) for overflow-free `[MIN, MAX]` termination.
- **Left-to-Right Evaluation:** Materialize subexpressions into temporaries left-to-right whenever order is observable (`SPECIFICATION.md` Clause 8.2).
- **`KARSIS_U128`:** Under `#ifdef __SIZEOF_INT128__`, use `typedef __extension__ unsigned __int128 KARSIS_U128;` (silences `-Wpedantic`) for `ct.wideningMul` and overflow-safe range math.

---

## 5. Transpilation Output Layout, `--mode=lib` Export ABI & Boundary Validation

### 5.1 Output Layout Modes

1. **Single-File (`--mode=single`):** One `.c` file plus `karsis_ct_<arch>.S`/`karsis_runtime` and, if `secret` is present, `<pkg>_secret.c`/`<pkg>_secret_<id>.c`.
2. **Application (`--mode=app`, has `main`):** One header/source pair per package mirroring `karsis/code/` (`include/karsis/pack.h`, `src/karsis/pack.c`; subpackages at `include/karsis/<dir>/<pkg>.h`, `src/karsis/<dir>/<pkg>.c`), plus `<pkg>_secret.c` (GCC) or `<pkg>_secret_<id>.c` (Clang) when `secret` code is present. Emit `#line` directives back to `.krs`/`.krx` sources.
3. **Library (`--mode=lib`, no `main`):** Same hierarchy. **`karsis.mod` is mandatory** so `<LibPrefix>` derives deterministically from `name` (no fallback).

### 5.2 Shared Versioned `karsis_runtime` & `extern "C"` Headers

All shared TLS (`KARSIS_ACTIVE_ENV`, `KARSIS_SP_LOW`, `KARSIS_CLEANUP_LIST`, `KARSIS_FAULT_UNWIND`) and `karsis_ct_<arch>.S` primitives live in one **shared, versioned `karsis_runtime` object** keyed to **`(target, libc/CRT)`** and linked once per executable, preventing collisions across multiple `--mode=lib` libraries.

Generated `.h` headers:
- Put system `#include`s (`<stdint.h>`, `<stddef.h>`, etc.) **outside** `#ifdef __cplusplus extern "C" { #endif`.
- Emit `#ifndef KARSIS_HDR_<LibPrefix>_<PkgPath>_H` / `#define KARSIS_HDR_<LibPrefix>_<PkgPath>_H`.
- Wrap declarations in `#ifdef __cplusplus extern "C" { #endif` / `#ifdef __cplusplus } #endif`.
- Emit `#ifndef KARSIS_DEF_<canonical>` guards for wrapper typedefs in topological order.
- Never emit `restrict` on exported `--mode=lib` pointer/view params (validated dynamically at entry).

Exported C ABI rules:
- Export only non-generic, non-`service`, single-return (or `void`), non-variadic `public` declarations (and non-generic `public` constructors/methods of non-generic `public struct`s) using C-compatible types (`int`/`i32`, `i8`..`i64`, `ui8`..`ui64`, `size_t`, `float`, `double`, `bool`, `char`, `public enum`, `public struct`, `[N]T`, `T?`, concrete `T*` excluding `Iface*`, `view[T]`/`immut view[T]`); exported globals emit `extern const`.
- Exclude: `interface`, `bitset[N]`, any `T` with `containsSecret(T)`, multiple returns, `box`, `vec[T]`, `slot[T]`, `stream[T, N]`.
- Emit `service` functions, generics, non-C-ABI `public` methods, `private` declarations, and internal helpers in `KARSIS_INTERNAL_<LibPrefix>_` files.
- With `-fPIC` on `<pkg>_secret*.c` in shared `--mode=lib` builds, pass `-ftls-model=initial-exec` (link statically or via `DT_NEEDED`; `dlopen()` is unsupported where POSIX rejects `initial-exec` TLS in dlopened objects).

### 5.3 External Boundary Validation (`KARSIS_UNTAGGED_ADDR` / `KARSIS_BOUNDARY_FAIL`)

Before calling `KARSIS_IMPL_`, every exported `--mode=lib` wrapper checks:

1. **Pointers and Views:**
   - `T*`: `KARSIS_UNTAGGED_ADDR(ptr) != 0`, `(KARSIS_UNTAGGED_ADDR(ptr) % alignof(T)) == 0`, `KARSIS_UNTAGGED_ADDR(ptr) <= UINTPTR_MAX - sizeof(T)`.
   - `view[T]` (`len == 0`): normalize `if (v.len == 0) v.data = NULL;`.
   - `view[T]` (`len > 0`): `KARSIS_UNTAGGED_ADDR(v.data) != 0`, aligned `data`, `len <= UINTPTR_MAX / sizeof(T)`, `KARSIS_UNTAGGED_ADDR(data) <= UINTPTR_MAX - len * sizeof(T)`.
   - `KARSIS_UNTAGGED_ADDR(p)`: converts to `uintptr_t`; for `--pointer-tags=tbi|lam48|lam57|uai`, strips tags and sign-extends from canonical VA bit `B` (`55` AArch64 TBI/MTE, `47` Intel LAM-48, `56` Intel LAM-57, `56` AMD UAI):
     ```c
     ((a & ((UINT64_C(1) << (B + 1)) - 1)) ^ (UINT64_C(1) << B)) - (UINT64_C(1) << B)
     ```
     With `--pointer-tags=none`, it is `(uintptr_t)p`.
2. **Disjointness:** No mutable pointer/view (skipping `len == 0` views) overlaps any other pointer/view (mutable or `immut`), checked in `KARSIS_UNTAGGED_ADDR` `uintptr_t` arithmetic (never cross-object C `<`/`>`).
3. **Scalars & Enums:** `uint8_t`-lowered `bool <= 1`; `enum` values (direct or inside `T*`/`view[T]`/`[N]T`/`T?` with `valid == 1`, copied via `memcpy` to `int32_t`) match declared enumerators.
4. **Structs & Nullables:** Check `private` field invariants and recursive `bool`/`enum` validity. On entry, `T?` with `valid == 0` ignores `.value` bytes; `valid > 1` fails. Outgoing `NIL` and padding bytes are zeroed via `KARSIS_ZERO_DECL` / `KARSIS_ZERO_OBJ(obj)`.
5. **Preconditions:** All `require:` preconditions hold.

**Failure (`KARSIS_BOUNDARY_FAIL`):** Calls `KARSIS_CLEANUP_ALL()` then noreturn `KARSIS_SCRUB_AND_TRAP()`.

**Normal Return with `secret`:** Exported `--mode=lib` entry points reaching `secret` save `prev_sp_low`, call `KARSIS_SP_LOW_SET(KARSIS_GET_SP())` on entry, and run `KARSIS_SCRUB_STACK_AND_RESET()`, `KARSIS_SCRUB_REGS()`, and restore `prev_sp_low` on return (one active stack per OS thread; user-space fibers, stackful coroutines, and `sigaltstack` are unsupported while a `secret` frame is live).

### 5.4 Dual C17 / C++20 Convenience Macros (Informative `--mode=lib` Header Snippet)

```c
/* Place system #includes (<stdint.h>, <stddef.h>, etc.) OUTSIDE extern "C" { ... }.
   `<canon(T)>` normalizes `int` to `i32`; generated headers emitting `KARSIS_OPT_i32`
   also emit `typedef KARSIS_OPT_i32 KARSIS_OPT_int;` so `KARSIS_OPT_NONE(int)` / `KARSIS_OPT_SOME(int, v)` work directly. */
static inline KARSIS_IMVIEW_ui8 KARSIS_AS_BYTES_VIEW(KARSIS_IMVIEW_char v) {
#ifdef __cplusplus
    return KARSIS_IMVIEW_ui8{v.data, v.len};
#else
    return (KARSIS_IMVIEW_ui8){.data = v.data, .len = v.len};
#endif
}
static inline KARSIS_IMVIEW_char KARSIS_AS_CHAR_VIEW(KARSIS_IMVIEW_ui8 v) {
#ifdef __cplusplus
    return KARSIS_IMVIEW_char{v.data, v.len};
#else
    return (KARSIS_IMVIEW_char){.data = v.data, .len = v.len};
#endif
}
#ifdef __cplusplus
#define KARSIS_STR_VIEW(lit) (KARSIS_IMVIEW_char{reinterpret_cast<const uint8_t*>("" lit ""), sizeof("" lit "") - 1}) /* Not usable in C++20 constexpr due to reinterpret_cast */
#define KARSIS_OPT_NONE(T)   (KARSIS_OPT_##T{})
#define KARSIS_OPT_SOME(T, v) (KARSIS_OPT_##T{(v), 1}) /* Note: aggregate init may leave padding unzeroed; follow with KARSIS_ZERO_OBJ when crossing secret/--mode=lib boundaries */
#else
#define KARSIS_STR_VIEW(lit) ((KARSIS_IMVIEW_char){.data = (const uint8_t*)("" lit ""), .len = sizeof("" lit "") - 1})
#if defined(__STDC_VERSION__) && __STDC_VERSION__ >= 202311L
#define KARSIS_OPT_NONE(T)   ((KARSIS_OPT_##T){})
#else
#define KARSIS_OPT_NONE(T)   ((KARSIS_OPT_##T){0})
#endif
#define KARSIS_OPT_SOME(T, v) ((KARSIS_OPT_##T){.value = (v), .valid = 1}) /* Note: aggregate init may leave padding unzeroed; follow with KARSIS_ZERO_OBJ when crossing secret/--mode=lib boundaries */
#endif
```

Generated `--mode=lib` headers may optionally emit short-name alias macros (including `KARSIS_OPT_int` and `enum` member aliases) guarded by `#ifndef KARSIS_NO_SHORT_NAMES` when `--c-prefix=<p>` is supplied.

---

## 6. Constant-Time `secret` Lowering & Hardware Isolation

Implements the **Level 3 — Low-Level** `secret`/CT guarantees in `SPECIFICATION.md` Clauses 4, 7.5, and 16.7. Because C17 cannot forbid compiler spills or mask-to-branch rewrites, branchlessness and zeroization rely on:

1. Separately assembled, non-LTO `karsis_ct_<arch>.S` (`x86_64`, `aarch64`, `riscv64`, Cortex-M),
2. Companion `<pkg>_secret.c` (GCC) or `<pkg>_secret_<id>.c` (Clang) TUs compiled with `-fno-lto -fno-shrink-wrap -fno-builtin -fno-tree-loop-distribute-patterns -mno-red-zone` (no Clang `optnone`),
3. `KARSIS_NOIPA` and hidden scalar out-parameters,
4. `KARSIS_SP_LOW` tracking plus `KARSIS_SCRUB_REGS()` / `KARSIS_SCRUB_STACK()` / `KARSIS_SCRUB_AND_TRAP()`, and
5. Disassembly/object-code verification tests.

### 6.1 Companion TU Isolation & Cross-Package Generic Ownership

- **GCC (`__GNUC__ && !__clang__`):** Emit all package `secret` functions into **`<pkg>_secret.c`** with `-fno-lto -fno-shrink-wrap -fno-builtin -fno-tree-loop-distribute-patterns -mno-red-zone -fzero-call-used-regs=all -ftrivial-auto-var-init=zero -mindirect-branch=thunk -mfunction-return=thunk` and `KARSIS_NOIPA` (`__attribute__((noipa))`).
- **Clang (`__clang__`):** Emit each `KARSIS_NOIPA` (`__attribute__((noinline))`) `secret` function in its own **`<pkg>_secret_<id>.c`** TU (since `noinline` alone does not defeat intra-TU IPA) with `-fno-lto -fno-shrink-wrap -fno-builtin -fno-tree-loop-distribute-patterns -mno-red-zone -fzero-call-used-regs=all -ftrivial-auto-var-init=zero` (no `optnone`; reserve `noinline, optnone` for `setjmp` stubs via `KARSIS_STUB_ATTR`; optional `-mretpoline -mfunction-return=thunk-extern`).
- **Cross-Package Generics:** Monomorphizations of imported `[type T]` generics with `containsSecret(T)` in any param/return (e.g., `slice.copy[secret ui8]`) belong to the **caller package's** `<pkg>_secret*.c` with **`static` linkage** (caller `<PkgPath>`).
- **Hidden Out-Parameters:** Return `secret` scalars (including `ct.addCarry`, `ct.subBorrow`, `ct.wideningMul`) via hidden out-params (`void fn(T_1 *KARSIS_RET_1, T_2 *KARSIS_RET_2, ...)`) registered as caller wipe nodes — **never** call `KARSIS_SCRUB_REGS()` in a C epilogue before `return KARSIS_RES`. (Non-`secret` returns in `--mode=lib` wrappers / `service` stubs may hold `KARSIS_RES` across `KARSIS_SCRUB_REGS()`.)

### 6.2 Minimal Assembly CT Core (`karsis_ct_<arch>.S`)

Companion TUs use **`-fzero-call-used-regs=all -ftrivial-auto-var-init=zero`**. `KARSIS_SPEC_BARRIER()` uses intrinsics (`__builtin_ia32_lfence()` on x86-64; `dsb sy; isb` on AArch64). `KARSIS_WIPE_BYTES(ptr, len)` uses C17 **`memset_explicit()`** (fallback: POSIX `explicit_bzero()`, or `volatile unsigned char *` loop + barrier on `--metal`).

On `x86_64`, `aarch64`, `riscv64`, and Cortex-M, `karsis_ct_<arch>.S` (linked once inside `karsis_runtime`) exports only:

- `void KARSIS_SCRUB_REGS(void);` — clears caller-saved GPRs and SIMD/FP regs; sets status flags (`OF`, `SF`, `ZF`, `AF`, `PF`, `CF`) to deterministic constants (e.g. `xorl %eax, %eax` on x86-64: clears `OF`/`SF`/`AF`/`CF`, sets `ZF=1`/`PF=1`, no `pushfq`/`popfq`) keeping `DF == 0` (SysV AMD64 ABI); preserves callee-saved/reserved regs (Win64 `xmm6`–`xmm15`, AArch64 `x18` on Darwin/Windows, AArch64 `v8`–`v15` [scrubs `v0`–`v7`, `v16`–`v31`], RISC-V `gp`/`tp`); gates AVX/AVX-512/RVV on feature flags/CPUID.
- `void KARSIS_SCRUB_STACK(uintptr_t sp_low);` — leaf stub wiping `[sp_low, SP)` on downward stack when `sp_low != UINTPTR_MAX && sp_low < SP` (excluding own frame).
- `KARSIS_NORETURN void KARSIS_SCRUB_AND_TRAP(void);` — fused `stack_wipe [sp_low, SP) + scrub_all_regs + trap/halt/_Exit`.
- `uintptr_t KARSIS_GET_SP(void);` — leaf helper returning **caller's** real `SP` (e.g., `lea 8(%rsp), %rax` on x86-64), replacing `__builtin_frame_address(0)`.
- `uint64_t KARSIS_CT_SELECT_U64(uint8_t cond, uint64_t a, uint64_t b);`
- `void KARSIS_CT_CSWAP_U64(uint8_t cond, uint64_t *a, uint64_t *b);`
- `uint8_t KARSIS_CT_EQ_ZERO_U64(uint64_t x);`
- `uint8_t KARSIS_CT_LT_U64(uint64_t a, uint64_t b);`
- `uint64_t KARSIS_CT_SHL_U64(uint64_t x, uint8_t k);` (masks `k & 63u`, avoiding non-CT `__aeabi_llsl`/`__ashldi3` on 32-bit targets; portable fallback splits 32-bit limbs).
- `uint64_t KARSIS_CT_SHR_U64(uint64_t x, uint8_t k);` (masks `k & 63u`, same rationale).
- *(Optional when hardware `MUL` is not CT)*: `uint64_t KARSIS_CT_MUL_U64(uint64_t a, uint64_t b);`, `void KARSIS_CT_WIDENING_MUL_U64(uint64_t a, uint64_t b, uint64_t *lo, uint64_t *hi);`.

### 6.3 `KARSIS_SP_LOW` High-Water Stack Tracking

- `KARSIS_THREAD_LOCAL uintptr_t KARSIS_SP_LOW = UINTPTR_MAX;`
- `KARSIS_SP_LOW_UPDATE(sp)`: `if (sp < KARSIS_SP_LOW) KARSIS_SP_LOW = sp;`
- `KARSIS_SP_LOW_SET(sp)`: unconditionally sets `KARSIS_SP_LOW = sp;` (producer entry, trap asm stubs before C runs, synchronous `--mode=lib` entry points reaching `secret`).
- `static inline void KARSIS_SCRUB_STACK_AND_RESET(void)`: reads `KARSIS_SP_LOW`, calls `KARSIS_SCRUB_STACK(sp_low)`, resets `KARSIS_SP_LOW = KARSIS_GET_SP()`.
- Call `KARSIS_SP_LOW_UPDATE(KARSIS_GET_SP())` on `main` entry (if reaching `secret`), `--mode=lib` entry points reaching `secret`, and `<pkg>_secret*.c` prologues **after** frame setup/spills (via `-fno-shrink-wrap`).
- Call `KARSIS_SCRUB_STACK_AND_RESET()` + `KARSIS_SCRUB_REGS()` at **every non-`secret` → `secret` call-return boundary** and normal exit of `main()` and `--mode=lib` entry points reaching `secret`.
- Register `{ void *ptr; size_t len; }` wipe nodes on `KARSIS_CLEANUP_LIST` for stack `[N](secret T)`, address-taken `secret` locals, and `secret` out-param slots (plus wipe on normal exit).
- Live `secret` scalars across opaque stdlib bridge/libc calls are ill-formed (callee frames may extend below `sp_low`).
- On `x86_64-linux-gnu`, compile hosted and `--mode=lib` `secret` builds with **`-mno-red-zone`**.

### 6.4 Inline-Asm Barriers & Portable Reference Lowering Formulas

Typed `static inline` barriers prevent spilling `secret` scalars to `volatile` stack slots:

```c
static inline uint32_t KARSIS_SECRET_BARRIER_U32(uint32_t v) {
    __asm__ __volatile__("" : "+r"(v));
    return v;
}
/* On 32-bit targets where sizeof(uintptr_t) < 8, split into two 32-bit limbs: */
static inline uint64_t KARSIS_SECRET_BARRIER_U64(uint64_t v) {
#if UINTPTR_MAX < UINT64_MAX
    uint32_t lo = KARSIS_SECRET_BARRIER_U32((uint32_t)v);
    uint32_t hi = KARSIS_SECRET_BARRIER_U32((uint32_t)(v >> 32));
    return ((uint64_t)hi << 32) | lo;
#else
    __asm__ __volatile__("" : "+r"(v));
    return v;
#endif
}
```

Higher-level `<ct>` and `<slice>` `secret` primitives in `<pkg>_secret*.c` use these barriered formulas:

- **`ct.select[T](cond, a, b)`:** `uint32_t` for `<= 32`-bit types (`ba = BARRIER(a); bb = BARRIER(b); mask = BARRIER(0u - (BARRIER(cond) & 1u)); return (T)BARRIER((ba & mask) | (bb & ~mask));`); `uint64_t` with `KARSIS_SECRET_BARRIER_U64` for `ui64`/`bitset[33..64]`.
- **`ct.cswap[T](cond, a, b)`:** `sizeof(T) == 8`: call `KARSIS_CT_CSWAP_U64(cond, a, b)`. `sizeof(T) < 8`: load into `uint64_t va = *a, vb = *b;`, call `KARSIS_CT_CSWAP_U64(cond, &va, &vb);`, write back `*a = (T)va; *b = (T)vb;`, wipe `va`/`vb` via `KARSIS_WIPE_BYTES` (never `(uint64_t*)a`).
- **`!secretBool` and `secret bool` `&`/`|`/`^`:** `(uint8_t)((BARRIER_U32(b) ^ 1u) & 1u)` and `(uint8_t)BARRIER_U32(BARRIER_U32(a) op BARRIER_U32(b))`.
- **`secret bitset[N]` (`N <= 64`) bitwise/shift & `b[idx]`:** Compute in `uint32_t` (`N <= 32`) or `uint64_t` (`32 < N <= 64`) with input/output barriers and Section 4.3 masking (`ct.maskToBitset[N]` shares the mask). Read `b[idx]`: `(uint8_t)((BARRIER(b) >> idx) & 1u)`; write: `mask = (W)1 << idx; b = (T)((BARRIER(b) & ~mask) | ((BARRIER((W)val) & (W)1) << idx));`.
- **`==`, `!=`:** `diff = BARRIER_U64((uint64_t)a ^ (uint64_t)b); neg = BARRIER_U64(0ULL - diff); eq = (uint8_t)(1u ^ (((BARRIER_U64(diff | neg)) >> 63) & 1u)); ne = (uint8_t)(eq ^ 1u);`. In `ct.eq`: `uint32_t` accumulator for `sizeof(T) <= 4` (`acc32 = BARRIER_U32(acc32 | (uint32_t)(a.data[i] ^ b.data[i]));`), else `uint64_t`; barrier every iteration, no early exit.
- **`<`, `<=`, `>`, `>=` (unsigned only):** `(ux ^ ((ux ^ uy) | ((ux - uy) ^ uy))) >> 63` with `KARSIS_SECRET_BARRIER_U64` on inputs/intermediates (`a > b`: `lt(b, a)`, `a <= b`: `lt(b, a) ^ 1u`, `a >= b`: `lt(a, b) ^ 1u`).
- **`ct.rotl` / `ct.rotr`:** `(T)BARRIER_U32(((uint32_t)BARRIER_U32(x) << (k & (B - 1u))) | ((uint32_t)BARRIER_U32(x) >> ((0u - k) & (B - 1u))))` (swap shifts for `rotr`) for `B <= 32` (`B - 1u` = `7u`/`15u`/`31u`); `uint64_t` + `BARRIER_U64` + `& 63u` for `B == 64`. Both masks prevent shift-by-width UB at `k == 0`.
- **`ct.wrapAdd` / `ct.wrapSub` / `ct.wrapMul`:** `B <= 32`: `uint32_t` with input/output barriers, truncate to `(T)` (avoids signed-promotion UB). `ui64`: `uint64_t` with `BARRIER_U64` (route `wrapMul` to `karsis_ct_<arch>.S` on cores lacking CT hardware `MUL`).
- **`ct.wideningMul`:** `ui32`: `uint64_t p = BARRIER_U64((uint64_t)BARRIER_U32(a) * (uint64_t)BARRIER_U32(b)); lo = (uint32_t)p; hi = (uint32_t)(p >> 32);`. `ui64`: `KARSIS_U128` under `#ifdef __SIZEOF_INT128__`, else 32-bit limbs with barriered `uint64_t` partial products (or `KARSIS_CT_WIDENING_MUL_U64`).
- **`ct.addCarry` / `ct.subBorrow`:** Barrier `cin = BARRIER(carryIn) & 1u;` (and `borrowIn`), compute `s`/`d`, extract carry-out `BARRIER(((a & b) | ((a | b) & ~s)) >> (B - 1))` / borrow-out `BARRIER(((~a & b) | ((~(a ^ b)) & d)) >> (B - 1))`.
- **`<slice>` `secret`-element (`swap`, `fill`, `copy`, `shiftLeft`):** Route to `karsis_ct_<arch>.S`, or barrier every read, write via `volatile T*` (`*((volatile T*)&dst.data[i]) = v;`, both `*a`/`*b` in `swap`), emit `__asm__ __volatile__("" ::: "memory")` (blocks loop-distribution/DSE), zero vacated tail in `shiftLeft`, wipe temp `tmp` via `KARSIS_WIPE_BYTES` + `KARSIS_SCRUB_REGS()`.
- **`declassify(expr)` / `ct.declassifySlice`:** Left-to-right statement-level temporary, then `KARSIS_SPEC_BARRIER()`:
  - Scalars/bitsets `sizeof(T) <= sizeof(uintptr_t)`: `T KARSIS_DEC_1 = (T)(expr); __asm__ __volatile__("" : "+r"(KARSIS_DEC_1) :: "memory"); KARSIS_SPEC_BARRIER();`
  - Scalars `> sizeof(uintptr_t)`: two 32-bit `"+r"` barriers (or `volatile` reload temp wiped via `KARSIS_WIPE_BYTES`) before `KARSIS_SPEC_BARRIER()`.
  - `[N](secret T)`: element-wise copy into `KARSIS_DEC_1`, then `__asm__ __volatile__("" : : "r"(&KARSIS_DEC_1) : "memory"); KARSIS_SPEC_BARRIER();` (no `(T)(expr)` array cast).
  - RHS of `&&`/`||`: evaluate inside RHS branch only; `for` conditions: re-evaluate every iteration at condition entry.

---

## 7. `--hardened-checks=on` C Lowering

Under `--hardened-checks=on` (`SPECIFICATION.md` Clauses 11.4, 15.5):

- **Observation Emission (No Polymorphic Macro):** Emit a fresh local temporary with explicit unqualified type `T KARSIS_OBS_<id>` (portable without `typeof_unqual` or GNU statement expressions):
  - **Scalar integer/pointer (`sizeof(T) <= sizeof(uintptr_t)`):**
    ```c
    int32_t KARSIS_OBS_1 = KARSIS_V_x;
    __asm__ __volatile__("" : "+r"(KARSIS_OBS_1));
    ```
  - **Aggregates, element-wise array checks, or scalars `> sizeof(uintptr_t)`:**
    ```c
    volatile T KARSIS_OBS_VOL_1 = KARSIS_V_x;
    T KARSIS_OBS_1 = KARSIS_OBS_VOL_1;
    ```
- **Branch & Fault:** `if (KARSIS_UNLIKELY(!(cond))) { KARSIS_FAULT_UNWIND(); }`, with `KARSIS_UNLIKELY(x)` = `__builtin_expect(!!(x), 0)` and `KARSIS_TRAP()` = `__builtin_trap()`. Guarded ops and exhaustive `switch`es consume `KARSIS_OBS_<id>` (`default: KARSIS_FAULT_UNWIND();` if omitted).
- **Overflow Guards:** Use `__builtin_add_overflow`/`__builtin_sub_overflow`/`__builtin_mul_overflow` (and `KARSIS_U128` on 64-bit range math). For `math.checkedAdd`/`checkedSub`/`checkedMul`, emit `if (ov) res = 0;` afterward. (On 32-bit `--metal`, 64-bit `__builtin_mul_overflow` and `/` or `%` may emit `__muldi3`, `__divdi3`, `__udivdi3`, `__moddi3`, `__umoddi3`, `__aeabi_ldivmod`, `__aeabi_uldivmod`.)
- **Internal `T?` Check:** Verify `valid <= 1` before branching on `.valid`.
- **`KARSIS_FAULT_UNWIND()`:** See Section 8 and Annex A. On `--metal` (no `service`, no `setjmp`/`longjmp`), wipe the core's `KARSIS_CLEANUP_LIST` (in `metalTrap`, both trap and interrupted thread nodes/frames) and halt via `KARSIS_TRAP()`/`metal.halt()` (mask IRQs around per-core slot updates on non-single-instruction targets like AArch64 `TPIDR_EL1`).
- **`defer`:** Not linked on `KARSIS_CLEANUP_LIST`; emitted on normal CFG exit edges, so never runs on `KARSIS_FAULT_UNWIND()`.

---

## 8. Fail-Fast Trap & Producer-Cancellation Runtime

- Dynamic scoped resources (Karex containers, local `stream[T, N]` endpoints, non-`defer` bridge cleanups like `io.read[secret ui8]` `termios` restore, `secret` wipe nodes) link stack-allocated `kind`-tagged nodes onto `thread_local` LIFO **`KARSIS_CLEANUP_LIST`** (per-core/per-thread slots on `--metal`).
- `service` functions compile as ordinary functions (no `setjmp`/`longjmp` recovery, fault rings, or epochs).
- On contract fault, `KARSIS_FAULT_UNWIND()` runs `KARSIS_CLEANUP_ALL()` (guarded by `in_fatal_cleanup` against re-entry) then noreturn `KARSIS_SCRUB_AND_TRAP()`. On `--metal`, it wipes the core's `secret` nodes/frames and halts.
- `KARSIS_ACTIVE_ENV` (`setjmp`/`longjmp`) is used only for `stream[T, N]` orphan producer cancellation (`is_producer == 1`, `cancel_fd`): clears `KARSIS_ACTIVE_ENV = NULL;`, runs `KARSIS_CLEANUP_ALL()`, and calls `longjmp(env->buf, 1)`.
- Reference C templates: Annex A.

---

## 9. Concurrency, Stream (`pthread` / `CreateThread`), and FD-Table Runtime Mechanics

C17 hosted implementation of `SPECIFICATION.md` Clauses 13, 16.1, 16.2, 16.9, and 16.10.

### 9.1 `pthread` / `CreateThread` Streams, Channels, and Cancellation

- **Spawn & Staging:** After synchronous `require:` checks, caller embeds/initializes **`KARSIS_PROD_ARGS_T`** inside channel state (never caller stack), copying by-value args and staged inbound streams before `pthread_create` (POSIX, OS-guarded stack via `pthread_attr_setstacksize`) or `CreateThread` (Windows).
- **Affine Move & Cleanup List:** After `require:` passes, caller unlinks moved inbound streams from its `thread_local KARSIS_CLEANUP_LIST`. `KARSIS_PRODUCER_ENTRY_<fn>` sets `KARSIS_SP_LOW_SET(KARSIS_GET_SP())` and links them onto its **own** `KARSIS_CLEANUP_LIST` via producer-frame nodes. On spawn failure, caller closes+joins staged inbound streams (for `fs.readStream`/`net.readStream`, also closes the descriptor, advances `gen`, clears `BUSY`/`read-busy`) before faulting.
- **1-Packet Channel & Ordering:** Each `stream[T, N]` holds one `[N]T` packet with release-acquire `write_closed`/`read_closed` and atomic `joined`. Read `close` and producer `join` are idempotent. Release `--max-streams` slot strictly **after** thread `join`.
- **Cancellation (`cancel_pipe` / Wait Target):** Consumer close signals the producer's `(mtx*, cond*)` / `cancel_pipe` (or bounded-timeout poll fallback), unblocking:
  - `str <- arr` sends,
  - inbound `for pkt := range s` receives,
  - `time.sleep`, and
  - pollable I/O (`<net>`, `fs.readStream`/`net.readStream`/`io.readStream`, TTY/pipe `<io>`).
  Non-pollable regular-file syscalls (`fs.open`, `fs.stat`, `fs.rename`, regular-file `read`) are best-effort / OS-bounded.

### 9.2 Static FD-Table Mechanics & Stream Adapters

- **Generational Table:** `fs.File`, `fs.Dir`, `net.TcpListener`, `net.TcpConn`, and `net.UdpSocket` are 64-bit handles (32-bit index + 32-bit `gen` starting at `1`; retire at `UINT32_MAX`) in a thread-safe static table sized by `--max-fds=<N>`.
- **Per-Slot Fields:** OS descriptor, `gen`, `owning_thread`, and stream flags (`BUSY` for `fs.readStream`; `read-busy` for `net.readStream`, keeping `conn.write`/`conn.shutdownWrite` usable).
- **`fs.readStream`/`net.readStream` Handshake:** Under slot lock before releasing producer, caller sets `BUSY`/`read-busy`, and sets `slot.owning_thread` race-free via either:
  - (a) a per-spawn start latch held until caller writes `slot.owning_thread = producer_tid` (release order), **or**
  - (b) producer self-registration (`slot.owning_thread = current_tid()` under lock after verifying `slot.gen == expected_gen`).
  On short chunks (`count < N`), zero `buf[count:N]` before sending. For `net.readStream`, 1-bit `fault_cancelled` distinguishes clean EOF / `break` (`0`: clear `read-busy`, close `s` only) from I/O error / cancellation (`1`: close `conn` and `s`).
- **OS Bridge:**
  - **`SIGPIPE`/`MSG_NOSIGNAL`:** Socket sends pass `MSG_NOSIGNAL`; non-socket `write()` relies on hosted `main` setting `SIG_IGN` for `SIGPIPE` (`--mode=lib` never mutates it).
  - **`io.read[secret ui8]`:** Unbuffered syscalls only (never `FILE*`); drains/zeroes the 2-byte `io.readLine` CRLF pushback buffer; disables TTY echo on terminal `stdin` and registers a non-`defer` `KARSIS_CLEANUP_LIST` node restoring `termios` before return and on `KARSIS_FAULT_UNWIND()`.
  - **`fs.File.readSecret` / `fs.readFile[secret ui8]` / `os.getenv[secret ui8]` / `os.randomBytes[secret ui8]`:** Unbuffered syscalls into `secret` storage; wipe `buf` via `KARSIS_WIPE_BYTES` on partial-read error.
  - **`os.exit(code)`:** Runs `KARSIS_CLEANUP_ALL()` on calling thread only, wipes `KARSIS_ACTIVE_ENV->buf` if non-`NULL`, then invokes fused noreturn `stack_wipe [sp_low, SP) + scrub_all_regs + _Exit(code)`.

### 9.3 `<metal>` C17 Lowering Notes

- `metal.Atomic[T]`: GCC/Clang `__atomic_load_n`, `__atomic_store_n`, `__atomic_compare_exchange_n(..., /*weak=*/false, ...)`, `__atomic_fetch_add`, `__atomic_thread_fence` (never `<stdatomic.h>` or hidden locks).
- `metal.SpinLock[T]`: Atomic `owner_cpu`, sentinel `UINT32_MAX` (`--max-cpus < UINT32_MAX`).
- `metal.PerCpu[T]`: Static array or `.percpu` section with per-core 1-bit `in_use` guard.
- `metal.Thread[STACK_BYTES].stack` / `metal.ThreadPool`: `alignas(16)` on target ABI.
- `metalTrap` exit stub: Two-stage trampoline on disjoint IST/MSP stacks (x86-64 `iretq`, ARM Cortex-M PendSV): (1) `KARSIS_SCRUB_STACK_AND_RESET()` before restoring `prev_sp_low`, (2) restore all 7 fields `(prev_lock_depth, prev_in_trap, prev_orig_can_preempt, prev_irqs_enabled, prev_sp_low, prev_sp, prev_cleanup_list)`, (3) zero popped software trap-frame bytes leaving hardware return-frame words intact, (4) leave trap stack and call `metalSchedule()` if `need_resched && !in_trap && lock_depth == 0`.

---

## 10. Compiler/Backend Power-On Self-Test (`--self-test=on`)

Under `--self-test=on`, emit:

- Compile-time `KARSIS_STATIC_ASSERT` ABI checks (`sizeof(int32_t) == 4`, `sizeof(uint8_t) == 1`, `sizeof(size_t)` word size, wrapper `struct` layouts).
- Zero-I/O, zero-heap `KARSIS_POST_RUNTIME_<LibPrefix>_<PkgPath>(void)` (prototype in `include/karsis/<root_pkg>.h` for `--mode=lib`), run at `main` entry before user code (`"+r"`/`volatile` inputs defeat `-O2` folding; traps via `KARSIS_TRAP()` on failure):
  1. `bitset[N]` LSB `b[0]` indexing and padding-bit masking;
  2. `[N]T` wrapper value-copy isolation;
  3. `secret` stack/register scrubbing and trap primitives (hosted only);
  4. `ct.select` truth table;
  5. `ct.rotl`/`ct.rotr` vectors (8-, 16-, 32-, 64-bit) for `k == 0`, `1`, `B - 1` (e.g., `ct.rotl[ui8](0x81, 1) == 0x03`, `ct.rotr[ui8](0x03, 1) == 0x81`).

Wipe DSE resistance and branchlessness are verified by disassembly/object-code test suites.

---

## Annex A (Informative) — Reference C17 Lowering & Runtime Templates

```c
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

#if !defined(KARSIS_METAL)
typedef struct KARSIS_ENV_T {
    jmp_buf buf;
    KARSIS_CLEANUP_NODE_T *cleanup_mark;
    uint8_t is_producer;
} KARSIS_ENV_T;

extern KARSIS_THREAD_LOCAL KARSIS_ENV_T *KARSIS_ACTIVE_ENV; /* Producer cancellation only; hosted (!metal) builds */

KARSIS_NORETURN void KARSIS_FAULT_UNWIND(void) {
    /* Cleanup loops pop each node from `KARSIS_CLEANUP_LIST` *before* invoking its cleanup
       action, preventing double-free/re-entry if a secondary fault occurs; a thread-local
       `in_fatal_cleanup` guard traps immediately on re-entry into fatal unwinding. */
    if (KARSIS_ACTIVE_ENV != NULL && KARSIS_ACTIVE_ENV->is_producer) {
        KARSIS_ENV_T *env = KARSIS_ACTIVE_ENV;
        KARSIS_ACTIVE_ENV = NULL; /* Clear before cleanup so secondary faults never re-enter longjmp */
        KARSIS_CLEANUP_ALL(); /* Wipes secret nodes, frees Karex, closes+joins moved inbound streams, closes outbound write endpoint, & closes producer FDs */
        longjmp(env->buf, 1);
    }
    KARSIS_CLEANUP_ALL();
    /* Single noreturn assembly stub: wipes [sp_low, SP), scrubs all regs, and traps.
       Never emit separate C calls to KARSIS_SCRUB_ALL_REGS() before KARSIS_TRAP(). */
    KARSIS_SCRUB_AND_TRAP();
}
#endif /* !defined(KARSIS_METAL) */

// On GCC use __attribute__((noipa)) (defeats IPA/LTO).
// On Clang emit each `KARSIS_NOIPA` `secret` function in its own `<pkg>_secret_<id>.c` TU
// compiled with `-fno-lto -fno-shrink-wrap -mno-red-zone` (no `optnone`), since `__attribute__((noinline))`
// alone does not isolate intra-TU calls. Reserve `noinline, optnone` strictly for `setjmp` stubs
// where intra-procedural optimization is not needed.
#if defined(__GNUC__) && !defined(__clang__)
#define KARSIS_NOIPA __attribute__((noipa))
#define KARSIS_STUB_ATTR __attribute__((noipa))
#elif defined(__clang__)
#define KARSIS_NOIPA __attribute__((noinline)) /* One TU per secret fn (`<pkg>_secret_<id>.c`) with -fno-lto */
#define KARSIS_STUB_ATTR __attribute__((noinline, optnone))
#else
#error "Karsis C17 lowering requires GCC or Clang for KARSIS_NOIPA"
#endif

// Stream producer thread entry boundary (independent 1:1 OS thread env)
// Caller unlinks moved inbound streams from its own `thread_local KARSIS_CLEANUP_LIST` after
// `require:` passes and stages them in `args` (if OS thread spawn fails, caller immediately
// closes+joins all staged inbound streams — and for fs/net readStream, closes the handle and
// advances its generation, clearing BUSY — before faulting); producer links them using
// producer-frame cleanup nodes (never caller-stack nodes) as its first step.
// Producer body is outlined into KARSIS_NOIPA KARSIS_PRODUCER_BODY_<fn>(...) so the
// `setjmp != 0` branch reads zero non-volatile locals modified after `setjmp`.
KARSIS_STUB_ATTR void KARSIS_PRODUCER_ENTRY_<fn>(KARSIS_PROD_ARGS_T *args) {
    KARSIS_SP_LOW_SET(KARSIS_GET_SP()); /* Initialize per-thread KARSIS_SP_LOW unconditionally to entry SP */
    KARSIS_ENV_T KARSIS_PRODUCER_ENV = { .cleanup_mark = KARSIS_CLEANUP_MARK(), .is_producer = 1 };
    KARSIS_LINK_STAGED_STREAMS(args); /* Producer-frame nodes on this thread's KARSIS_CLEANUP_LIST */
    if (setjmp(KARSIS_PRODUCER_ENV.buf) != 0) {
        KARSIS_ACTIVE_ENV = NULL;
        KARSIS_WIPE_BYTES(&KARSIS_PRODUCER_ENV.buf, sizeof(KARSIS_PRODUCER_ENV.buf));
        KARSIS_SCRUB_STACK_AND_RESET();
        KARSIS_SCRUB_REGS();
        return; /* Returns cleanly to KARSIS_PRODUCER_THUNK_<fn> */
    }
    KARSIS_ACTIVE_ENV = &KARSIS_PRODUCER_ENV;
    KARSIS_PRODUCER_BODY_<fn>(args); /* Runs body + scope-exit `defer`s */
    KARSIS_ACTIVE_ENV = NULL;
    KARSIS_WIPE_BYTES(&KARSIS_PRODUCER_ENV.buf, sizeof(KARSIS_PRODUCER_ENV.buf));
    /* Unwind only still-armed cleanup nodes to cleanup_mark (skipping any inbound stream
       already forwarded downstream or closed via `break`), preventing double-join / UAF. */
    KARSIS_CLEANUP_TO(KARSIS_PRODUCER_ENV.cleanup_mark);
    /* If this producer touches `secret`, scrub stack and registers on normal exit as well. */
    KARSIS_SCRUB_STACK_AND_RESET();
    KARSIS_SCRUB_REGS();
}

/* OS thread-entry thunk matching pthread_create (void *(*)(void *)) / Win32 CreateThread (DWORD WINAPI) */
#if defined(_WIN32)
static DWORD WINAPI KARSIS_PRODUCER_THUNK_<fn>(LPVOID p) {
    KARSIS_PRODUCER_ENTRY_<fn>((KARSIS_PROD_ARGS_T *)p);
    return 0u;
}
#else
static void *KARSIS_PRODUCER_THUNK_<fn>(void *p) {
    KARSIS_PRODUCER_ENTRY_<fn>((KARSIS_PROD_ARGS_T *)p);
    return NULL;
}
#endif

// Hardened check (--hardened-checks=on): transpiler emits the observation directly
// (never a polymorphic C macro):
//   - Scalar integer/pointer with sizeof(T) <= sizeof(uintptr_t):
int32_t KARSIS_OBS_1 = KARSIS_V_x;
__asm__ __volatile__("" : "+r"(KARSIS_OBS_1));
//   - Aggregates or scalars > sizeof(uintptr_t) (e.g., uint64_t on 32-bit targets):
//     volatile T KARSIS_OBS_VOL_1 = KARSIS_V_x; T KARSIS_OBS_1 = KARSIS_OBS_VOL_1;
if (KARSIS_UNLIKELY(!(cond_A(KARSIS_OBS_1) && cond_B(KARSIS_OBS_1)))) {
    KARSIS_FAULT_UNWIND();
}
/* Subsequent guarded operation consumes KARSIS_OBS_1 directly */
```
