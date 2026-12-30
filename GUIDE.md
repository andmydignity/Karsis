# The Karsis Programmer's Guide

*Draft 0.6 — Practical language reference for writing safe, bounded systems code in Karsis.*

Karsis is a contract-based systems programming language with C/Go-style syntax. It eliminates constructs whose safety cannot be statically bounded: there is no recursion, no pointer arithmetic, no implicit narrowing, no `NULL`, no hidden heap allocation, and no silent integer overflow.

## Contents

1. [Execution Modes](#1-execution-modes)
2. [Getting Started and Tooling](#2-getting-started-and-tooling)
3. [Syntax, Types, and Conversions](#3-syntax-types-and-conversions)
4. [Control Flow, Errors, and Cleanup](#4-control-flow-errors-and-cleanup)
5. [Functions, Methods, and No Recursion](#5-functions-methods-and-no-recursion)
6. [User-Defined Types and Generics](#6-user-defined-types-and-generics)
7. [Pointers, Views, and Borrowing](#7-pointers-views-and-borrowing)
8. [Contracts and Value Range Analysis](#8-contracts-and-value-range-analysis)
9. [Secret Data and `declassify`](#9-secret-data-and-declassify)
10. [Dynamic Containers (Karex Mode)](#10-dynamic-containers-karex-mode)
11. [Concurrency with `stream` and `service`](#11-concurrency-with-stream-and-service)
12. [Standard Library Overview](#12-standard-library-overview)

---

## 1. Execution Modes

Every Karsis source file declares its memory model by extension:

- **Standard Mode (`.krs`):** Zero heap allocation. All storage is static or stack-allocated. Dynamic containers (`vec[T]`, `slot[T]`) are rejected.
- **Karex Mode (`.krx`):** Permits scope-governed heap allocation *exclusively* through `vec[T]` and `slot[T]`. Memory is freed automatically on scope exit.

A directory cannot mix `.krs` and `.krx` files. A `.krs` package cannot import a `.krx` package, while a `.krx` package may import both.

---

## 2. Getting Started and Tooling

Save the following as `main.krs`:

```karsis
import std/io

fn main() {
    _ = io.println("Hello, Karsis!")
}
```

Unused return values are compile-time errors, so the `io.Err` returned by `io.println` is explicitly discarded with `_`.

### Project Layout

Karsis uses a flat, directory-based package layout where every directory is one package:

```text
my_app/
├── karsis.mod      // Optional manifest: name, Karsis version, direct deps
├── karsis.lock     // Integrity lockfile (present only when deps/ is non-empty)
├── main.krs        // Executable entry point (omit for a library)
├── net/
│   └── client.krs  // Subpackage imported via `import "net/client"`
└── deps/           // Optional vendored external packages
```

A minimal `karsis.mod`:

```text
name = "my_app"
karsis = "0.6"
require crypto_util 1.0
```

- All files in a directory share one package namespace and can access each other's package-private items without `import`.
- An optional `package <name>` header may appear at the top of a file; all files in a directory must agree on the name.
- Imports are explicit, qualified, non-transitive, and acyclic: `import std/io`, `import "net/client"`, or `import std/conv as c`.
- Top-level declarations and struct/box members are package-private by default; add `pub` to export them to other packages (constructors are automatically `pub`, bounded by their enclosing type's visibility).

### Building with `karsis`

`karsis` auto-detects whether you are compiling a single file or a directory package:

```bash
karsis main.krs                # Single-file executable
karsis .                       # Directory app package
karsis --lib .                 # Force exported library output (even with main)
karsis --hardened-checks .     # Enable runtime contract & switch fault checks
karsis --metal .               # Bare-metal / kernel mode (allows `import std/metal`)
```

Common flags: `--target=<triple>`, `--out-dir=<path>` (default `build/`), `--emit-c`, `--max-streams=<N>` (default `64`), `--max-cpus=<N>`, and `--max-fds=<N>`. Pass flags *before* the input path. Karsis is **one-way interoperable**: `--lib` exports foreign-compatible `pub` functions (with boundary validation), but Karsis code cannot import external C/FFI symbols.

---

## 3. Syntax, Types, and Conversions

### Lexical Rules and Formatting

- **Comments:** `// line` and `/* block */`.
- **Automatic Semicolon Insertion (ASI):** Semicolons are optional at line ends (Go rules). Opening `{` and continuing `else` **must** stay on the same line (no Allman braces).
- **Identifiers:** User names cannot start with `_`, end with `_`, contain `__`, or contain uppercase `KARSIS` (the standalone blank identifier `_` is allowed).
- **Naming conventions:** `PascalCase` for types, `camelCase` for functions/fields/locals, `UPPER_SNAKE_CASE` for `const` and `enum` members.
- **Colons:** `:` is reserved exclusively for loop labels (`outer: for ...`), slices (`arr[lo:hi]`), ternaries, and field invariants—never on `pub`, `case`, `default`, `require`, `ensure`, or `const require`.
- **Numeric literals:** No C integer suffixes (`u`, `l`, `ll`); `f`/`F` on float literals is allowed. Leading-zero octal (`010`) is prohibited—use `0o10`. Hex (`0x1F`) and binary (`0b1010`) work as usual.
- **Strings and chars:** `'a'` has type `char` (an unsigned 8-bit byte `0..255`, *not* a Unicode code point). String literals must be valid UTF-8 and have type `[L]char` (including trailing `'\0'`).
- **Ranges vs. slices:** `a..b` is an *inclusive* integer range (`1..4` yields `1, 2, 3, 4`; `4..1` steps down by `-1`). `arr[lo:hi]` is a *half-open* slice `[lo, hi)`.

### Fundamental Types

Karsis requires explicit numeric widths—there is no un-sized `int`, `float`, `double`, or `size_t`.

| Type | Meaning | Notes |
| :--- | :--- | :--- |
| `i8`, `i16`, `i32`, `i64` | Exact-width signed integers | Expose `T.min` and `T.max` |
| `u8`, `u16`, `u32`, `u64` | Exact-width unsigned integers | Expose `T.min` and `T.max` |
| `usize` | Platform unsigned size type | Exposes `usize.min` / `usize.max` |
| `f32`, `f64` | IEEE 754 floating-point | Excluded from `==`/`!=` and VRA |
| `bool` | Boolean (`true` / `false`) | No implicit integer conversion |
| `char` | Unsigned 8-bit byte (`[0, 255]`) | Ordering allowed; no implicit math |
| `void` | Absence of a return value | Return type only |

`T{}` yields the zero/default value for any default-initializable type (`0`, `+0.0`, `false`, `'\0'`, `nil` for `T?`, all-zero `bitset[N]`, `0` enumerator, or recursively zero-initialized `[N]T` / constructorless `struct`).

### Compound Types

- **Fixed-size arrays (`[N]T`):** `N` must be a `const usize > 0`. Literals: `[4]i32{1, 2, 3, 4}`, `[4]i32{}`, `[4]i32{1..4}`. `.len` is an immutable `usize`. Nested arrays match left-to-right: `[2][3]i32` has `.len == 2`.
- **Views (`view[T]` / `immut view[T]`):** Non-owning, bounds-checked slices with `.len`. Fixed-size arrays `[N]T` **implicitly coerce to `view[T]`** (and `immut`/`const [N]T` to `immut view[T]`) wherever expected. Sub-slice with `arr[lo:hi]`, `arr[:hi]`, `arr[lo:]`, or `arr[:]`. Views over second-class types, `T?`, or `slot[T]` are prohibited.
- **Bitsets (`bitset[N]`):** Fixed-width bit vectors where `b[0]` is LSB. Bitwise operators (`&`, `|`, `^`, `~`, `<<`, `>>`) exist *only* for `bitset[N]` (and `&`, `|`, `^` on `secret bool`)—never on integers. Shift counts must be unsigned, non-`secret`, and statically `< N`.
- **Nullable (`T?`):** Holds a `T` or `nil`. `nil` is *not* a memory address. You may only compare against `nil`, assign, or narrow via a branch:

```karsis
fn useOpt(i32? x) void {
    if x != nil {
        // Inside this branch, x is narrowed to `i32`
        i32 y = x + 1
        _ = y
    }
}
```

Flow narrowing works on locals and parameters—never directly on `struct`/`box` fields (copy the field to a local first). Taking `&x` on a `T?` is prohibited. `T?` cannot wrap `T*`, `view[T]`, `box`, `vec[T]`, `slot[T]`, `stream[T, N]`, or another `T?`.

### Declarations, Modifiers, and Conversions

Every variable must be initialized at declaration, shadowing an outer variable is illegal, and every local/return value must be used (or discarded with `_`). Globals must be `const` or `immut` and cannot hold `secret` data.

```karsis
const usize BUF_CAP = 64         // Compile-time constant
immut i32 limit = 10             // Runtime-immutable binding
x := 42                          // Short declaration (inferred `i32`)
immut msg := "hello"             // `[6]char`; coerces to `immut view[char]` (.len == 5)
type UserId = u64                // Type alias
```

**Implicit conversions** are strictly limited to:
- Lossless same-signedness widening (`i8`→`i16`→`i32`→`i64`; `u8`→`u16`→`u32`→`u64`; `u8..u32`→`usize`; `f32`→`f64`).
- Named lvalue `[N]T` (or slice) → `view[T]`; string literal → `[N]char` (`N >= L`), `immut view[char]`, or `immut view[u8]`.
- Untyped numeric literals adopting their target/sibling type when in range.
- Mutable → `immut` qualification (`T*` → `immut T*`, `view[T]` → `immut view[T]`, etc.).
- Lifting `T` or `nil` → `T?`.
- Untyped literals (`0`, `1`, `true`, `false`) → `secret T`.

**Explicit conversions** use Go-style syntax `TargetType(expr)`:
- Integer casts (`u8(n)`, `usize(k)`) must be **statically proved in range** by VRA—truncating/wrapping casts are rejected.
- Direct float-to-int casts are ill-formed; use `math.tryToI64(x)` which returns `(i64 val, bool ok)`.
- Zero-copy view bridges `view[char](bytes)` and `view[u8](chars)` convert between `u8` and `char` slices without copying.

---

## 4. Control Flow, Errors, and Cleanup

### `if` and `switch`

`if` and `else` work as in C/Go. When an `if` condition is a compile-time `const bool` (e.g., `if metal.HAS_MMU { ... }`), the compiler skips semantic and VRA checks on the untaken branch.

`switch` has **no implicit fallthrough**, and each `case`/`default` forms its own lexical block (no colons):

- User-defined (closed) `enum` switches must cover every variant or include `default`.
- **Integer**, **`char`**, and **open standard library `enum`** (`io.Err`, `conv.Err`, `metal.Err`) switches **must** include an explicit `default` branch.

```karsis
fn classify(char ch) i32 {
    switch ch {
        case '0', '1', '2', '3', '4', '5', '6', '7', '8', '9' {
            return 1
        }
        case ' ', '\t', '\n' {
            return 2
        }
        default {
            return 0
        }
    }
}
```

### Loops and Labels

- **Bounded `for`:** 3-clause (`for i := 0; i < n; i++`), condition-only (`for lo < hi`), or `range`:
  - `for i := range 0..9` (inclusive; `i` is `immut`).
  - `for idx, val := range arr` (works on `[N]T`, `view[T]`, `vec[T]`, `slot[T]`; `val` is a copy).
  - Non-`range` `for` loops must have statically proved termination.
- **Unbounded `loop` and `for pkt := range str`:** Permitted *only* in `main`, `service` functions, and `stream` producer functions.
- **Labeled `break` / `continue`:** Exit or advance an outer loop cleanly, running active block cleanups along the way:

```karsis
outer: for i := range 0..9 {
    for j := range 0..9 {
        if i * j > 20 {
            break outer
        }
    }
}
```

### Error Handling, `try`, and `defer`

Karsis has no exceptions. Recoverable errors are scoped `enum` values with an `OK` enumerator, returned as the final (or sole) return value. `try expr` propagates any error `!= E.OK` after running active `defer`s:

```karsis
fn copyHeader(view[u8] buf, fs.File f) (usize n, io.Err err) {
    n = try f.read(buf)
    err = io.Err.OK
    return
}
```

`defer` schedules cleanup on normal exit of its **enclosing lexical block** (LIFO order, including inside loop bodies and `switch` cases). Non-`void` deferred calls must discard their result (`defer _ = f.close()`). `defer` cannot appear in constructors, and cannot contain `return` or outward `break`/`continue`.

### Scoped Access: `with` and `try with`

`with` and `try with` bind a non-escaping pointer for the duration of a block, automatically enforcing lock/borrow release on exit (including `break`, `continue`, or `return`). They are used with `slot[T].with(h, elem)` (Section 10) and `std/metal`'s `SpinLock`/`PerCpu` (`lock.with(data) { ... }`, `lock.try with(data) { ... } else { ... }`).

---

## 5. Functions, Methods, and No Recursion

- **No overloading:** Every function in a scope has a unique name.
- **Declaration syntax:** `fn name[typeParams](params) returnSpec { ... }`.
- **Multiple & named returns:** Return lists must be all-named or all-unnamed. Return multiple values with `return {a, b}`, or bare `return` when named. Named returns must be definitely assigned before use or bare `return`.
- **Variadic parameters:** At most one, placed last (`i32... nums`). Inside the function, it has type `immut view[i32]`. Forward a slice or array with `slice...`.
- **Entry point & `service`:** Programs define `fn main()` returning nothing (CLI args come from `os.argc()` / `os.argv()`, and non-zero exit codes use `os.exit(code)`). A `service` is a top-level free function permitted to run unbounded `loop` / stream loops; it can be called **only** directly from `main`.
- **Methods & constructors:** Defined inline inside `struct`/`box` bodies using `fn`. Receiver is `this` (mutable by default; append `immut` after parameters for read-only `this`). A `struct` may have at most one constructor named after the type (automatically `pub`); it must definitely assign every field before returning or calling methods on `this`.
- **No recursion:** Direct and mutual recursion are prohibited across both uninstantiated and monomorphized call graphs (and across `struct`/`box` field containment). Stack depth is always statically bounded.

```karsis
fn sumAndDiff(i32 a, i32 b) (i32 sum, i32 diff) {
    sum = a + b
    diff = a - b
    return
}
```

---

## 6. User-Defined Types and Generics

### `struct`, `enum`, `interface`, and `box`

- **`struct`:** Value aggregate whose members are package-private by default; prefix individual fields or methods with `pub` to export them (bounded by the enclosing struct's visibility). No inheritance. Cannot contain second-class fields (`T*`, `view[T]`, `vec[T]`, `slot[T]`, `box`, `stream`). Constructorless `struct`s with all-`pub` fields support aggregate literals `Point{x, y}` (use named fields across packages for stability).
- **`enum`:** Scoped, distinct `i32`-backed enumerators (`Color.RED`). Supports only `==`, `!=`, and `switch`. No ordering (`<`/`>`) or integer casts.
- **`interface`:** Go-style structural satisfaction—any `struct` with matching `pub` methods satisfies it without explicit declaration. Interfaces are **parameter-only** (`Iface`, `immut Iface`, `Iface*`, `immut Iface*`) and statically dispatched (no vtables, no returning or storing interfaces).
- **`box`:** Second-class aggregate allowed to hold second-class fields (`T*`, `view[T]`, `vec[T]`, `slot[T]`, nested `box`, `[N]BoxType`)—*not* `stream[T, N]`. Has methods, no user constructors (created with `BoxName{...}`), cannot be copied/returned, and cannot implement interfaces.

### Generics (`[...]`)

Compile-time parameters use square brackets `[...]` (`type` or `const` integer/`bool`/`enum` values):

```karsis
pub interface Measurable {
    fn count() (usize n) immut {
        ensure n <= 1024
    }
}

pub struct Pair[type T] {
    pub T first
    pub T second
}

fn swapFirst[type T](view[T] dst, T val) void {
    require dst.len > 0
    dst[0] = val
}
```

At call sites, `[...]` can be omitted whenever all parameters are uniquely deduced from arguments (e.g., `swapFirst(arr, 10)`). Partial leading prefixes are also allowed (e.g., `binary.toBytes[binary.Endian.LE](dst, x)`).

---

## 7. Pointers, Views, and Borrowing

Karsis pointers (`T*` / `immut T*`) are non-nullable, non-copyable, indivisible handles:

- **No `*` or `->` operators:** Reading, writing, and member access (`.`) dereference automatically.
- **No pointer arithmetic or address inspection:** You cannot cast pointers to integers, index non-array pointers, return pointers, store them in ordinary `struct`s, or take `&p` on a pointer variable.
- **No-Aliasing Rule:** Passing overlapping mutable borrows into the same call (or `BoxName{...}` initializer) is a compile-time error:
  - `swap(&a, &a)` → **rejected**.
  - `copy(arr[0:5], arr[3:8])` → **rejected**.
  - `copy(arr[0:mid], arr[mid:arr.len])` → **allowed** when VRA proves disjointness.
- **Whole-Root Borrow-Freeze:** While a local `view[T]` or `box` holds an *immutable* borrow of root `r`, mutating `r` is forbidden. While it holds a *mutable* borrow of `r`, all other reads, writes, and borrows of `r` are forbidden. Wrap short borrows in `{ ... }` to release them early, or use `slice.splitAt` to obtain two simultaneous mutable halves.

```karsis
fn addOne(i32* p) void {
    p += 1  // Mutates the pointed-to i32 automatically
}

fn splitAndFill(view[i32] buf, usize mid) void {
    require mid <= buf.len
    left, right := slice.splitAt(buf, mid)
    // `left` and `right` are statically disjoint; both may be used mutably
    if left.len > 0 { left[0] = 1 }
    if right.len > 0 { right[0] = 2 }
}
```

---

## 8. Contracts and Value Range Analysis

Karsis statically verifies **Value Range Analysis (VRA)** obligations at compile time. Programs that cannot be proved safe are rejected.

### What the Compiler Checks Automatically

1. **Array and view bounds:** `0 <= idx < len` and `0 <= lo <= hi <= len`.
2. **Non-zero integer divisors** for `/` and `%`.
3. **Integer overflow/underflow freedom** for `+`, `-`, `*`, `++`, `--`, unary `-`, and signed `T.min / -1`.
4. **Explicit integer cast bounds** (`TargetType(expr)`).
5. **Loop termination** for non-`range` `for` loops.
6. **Non-`nil` checks** before narrowed `T?` access or `T(x)` unwrapping.
7. **`require`, `ensure`, and field invariants.**

### Writing Contracts

- `require` and `ensure` go at the top of a function, method, or constructor body (comma-separated or block form, no colons). If a function declares `ensure`, its return values must be named.
- `const require` asserts compile-time facts (top-level, type body, or prolog).
- Non-`pub` fields (scalars and 1D integer/`char` arrays) may declare invariants with `:`.
- **Chained comparisons** (`0 <= x < 100`) and **element-wise 1D array comparisons** (`0 < arr < 100`) work in both contracts and `if` conditions.
- **No floats in contracts:** `f32`/`f64` are excluded from VRA and contracts.
- **Guarded `nil` contracts:** Use canonical order `x == nil || P(x)` (parenthesize `&&` inside `P(x)`).

```karsis
struct BoundedBuf[usize N] {
    const require N > 0
    [N]i32 items: 0 <= items <= 1000
    usize count: count <= N

    BoundedBuf() {
        this.items = [N]i32{}
        this.count = 0
    }

    pub fn at(usize idx) (i32 res) immut {
        require idx < N
        ensure 0 <= res <= 1000
        res = this.items[idx]
        return
    }
}
```

### Practical Tips to Satisfy VRA

- **Guard inputs explicitly:** Check `if b != 0` before dividing, or `if i < buf.len` before indexing.
- **Avoid overflow in arithmetic:** Use `math.checkedAdd`/`checkedSub`/`checkedMul` (returning `(T res, bool overflow)`) when inputs are unbounded.
- **Use `std/math` bounds helpers:** `math.clamp(x, lo, hi)`, `math.min(a, b)`, and `math.max(a, b)` propagate range bounds automatically.
- **Binary search midpoint:** Write `mid := lo + (hi - lo) / 2` (with `lo < hi`) so both overflow-freedom and loop termination are proved automatically.
- **Interface contracts (LSP):** An implementing method's `require` must be equal or weaker than the interface's, and its `ensure` must satisfy the interface's `ensure`.

### Hardened Runtime Checks (Fail-Fast Abort)

With `--hardened-checks`, the compiler also emits optimizer-resistant runtime checks for contracts and exhaustive switches (to guard against hardware bit-flips or memory corruption). On any runtime contract failure, Karsis uses a **fail-fast abort** model: unexecuted `defer`s do *not* run, active `secret` storage is wiped, and the process terminates immediately (no in-process `service` recovery or restart). External supervision handles restarts if needed.

---

## 9. Secret Data and `declassify`

The `secret` qualifier marks sensitive cryptographic or authentication data for non-interference and automatic zeroization on scope exit.

### What Can Be `secret`

- Unsigned fixed-width integers: `secret u8`, `secret u16`, `secret u32`, `secret u64`.
- `secret bool` and `secret bitset[N]` (`N <= 64`).
- Arrays with element qualifier: `[N](secret T)` (never `secret [N]T`).
- Views and pointers: `view[secret T]`, `immut view[secret T]`, `secret T*`, `immut secret T*`.

Types containing `secret` are **prohibited** in: `const`, globals, `struct` fields, `vec[T]`, `slot[T]`, `stream[T, N]`, `service` signatures, by-value `[N]T` params/returns, and `--lib` exports. (They are allowed as borrowed members inside local `box`es.)

### What You Cannot Do with `secret` Values

- Branch or loop on them (`if`, `switch`, `for`, `&&`, `||`, chained comparisons).
- Index or slice with them (`arr[secIdx]`, `arr[secLo:secHi]`) or shift bitsets by them.
- Perform raw integer arithmetic (`+`, `-`, `*`, `/`, `%`, `++`, `--`, unary `-`).
- Use them (or `declassify(...)`) inside `require`, `ensure`, `const require`, or field invariants.

Instead, use the `std/ct` module (constant-time ops: `wrapAdd`, `wrapSub`, `wrapMul`, `addCarry`, `subBorrow`, `wideningMul`, `and`, `or`, `xor`, `not`, `shl`, `shr`, `rotl`, `rotr`, `eq`, `isZero`, `select`, `selectSlice`, `cswap`, `wipe`, `toBytes`, `fromBytes`). Promote public non-literal values with `secret(expr)` (or `immut view[secret T]` for slices).

### Crossing the Boundary with `declassify`

`declassify(expr)` is the sole way to convert a `secret` scalar, `bitset[N]`, or `[N](secret T)` back to non-`secret`. For views, use `ct.declassifySlice(dst, src)`.

```karsis
import std/ct

fn verifyTag(immut view[secret u8] mac, immut view[u8] expected) bool {
    // Compare all bytes in constant time, then explicitly declassify the bool
    secret bool match = ct.eq(mac, secret(expected))
    return declassify(match)
}
```

Stack-allocated `secret` locals and arrays are automatically zeroized on scope exit, return, or fault abort.

---

## 10. Dynamic Containers (Karex Mode)

Available only in `.krx` files, `vec[T]` and `slot[T]` are second-class heap containers freed automatically when their scope exits. Neither may store `secret`-containing types, and element pointers (`&v[i]`, `&s[h]`) are prohibited.

### `vec[T]` (Contiguous Dynamic Array)

`vec[T]` accepts any non-`secret` first-class type, **including nullable `vec[T?]`**:

```karsis
fn vecDemo() void {
    v := vec[i32]{10, 20, 30}
    _ = v.push(40)
    v.reserve(16)
    first := v.tryGet(0)   // Returns `i32?` (nil if out of bounds)
    if first != nil {
        _ = first
    }
    sub := v[0:2]          // Borrowed `view[i32]` (Borrow-Freeze applies)
    _ = sub
    last := v.pop()        // Returns `i32?` (does not double-nest for vec[U?])
    _ = last
}
```

Key methods: `.push(val)` → `usize`, `.pop()` → `T?`, `.reserve(n)`, `.get(i)` / `.set(i, val)` / `v[i]`, `.tryGet(i)` → `T?`, `.len()`, `.capacity()`, `.isEmpty()`, `.clear()`.

### `slot[T]` (Generational Slot Map)

`slot[T]` stores non-nullable, non-`secret` first-class values (`slot[T?]` is **prohibited**) and returns opaque `slot[T].Handle` values with generation counters to prevent use-after-reuse bugs:

```karsis
fn slotDemo() void {
    s := slot[i32]{}
    h := s.insert(100)
    s.with(h, elem) {      // Bounds + generation checked; freezes `s` for block
        elem += 5
    }
    _ = s.remove(h)        // Returns bool; safe on already-removed handles
    _ = s.tryGet(h)        // Returns `i32?` (nil because `h` is now stale)
}
```

Key methods: `.insert(val)` → `Handle`, `.with(h, elem) { ... }`, `.get(h)` / `.set(h, val)` / `s[h]`, `.tryGet(h)` → `T?`, `.contains(h)`, `.liveCount()`, `.isEmpty()`, `.capacity()`, `.remove(h)` → `bool`, `.clear()`.

### Container Safety Rules

- **Iteration lock:** During `for k, x := range v` (or `s`), structural mutators (`.push`, `.pop`, `.reserve`, `.insert`, `.remove`, `.clear`) are prohibited; in-place element writes are allowed.
- **No self-aliasing in one expression:** Statements like `v.push(v[0])`, `v.set(i, v.get(j))`, or `v[i] += v[j]` are rejected; bind the read value to a temporary first.
- **OOM / stale handle:** Bounds violations, stale `slot` handles (on `s[h]` / `s.with`), and OOM trigger the fail-fast trap.

### Data-Oriented Layout (`tiled` & `cold`)

Prefix `[N]S`, `vec[S]`, or `slot[S]` with `tiled` (where `S` is a flat, non-`secret` struct) to store elements in cache/SIMD-friendly 8-lane AoSoA chunks on C17 (ignored transparently on TS). Mark rarely-used struct fields with `cold` to split them into a separate parallel array outside the hot chunks:

```karsis
struct Particle {
    f32 x
    f32 y
    cold i32 debugId
}
tiled [64]Particle ps = tiled [64]Particle{}
```

Element addresses (`&ps[i]`, `&ps[i].x`), implicit `view[S]` coercion, and raw `--lib` exports of `tiled` containers are rejected at compile time.

---

## 11. Concurrency with `stream` and `service`

Hosted builds provide structured concurrency via `stream[T, N]`—a non-copyable, 1-packet-buffered channel transferring `[N]T` packets (`N > 0`). **`stream[T?, N]` and `secret`-containing elements are prohibited.** `stream` is also unavailable in `--metal` builds.

- **Producer:** A free function returning exactly one named `stream[T, N]`. It cannot take pointers, views, `box`es, or `secret`s. Send packets with `str <- arr`. Normal exit closes `str` implicitly.
- **Consumer:** Receives via `for pkt := range str` inside `main`, a `service`, or another producer.
- **Affine ownership:** Passing a stream to a function moves ownership; it cannot be copied, reassigned, stored in a `box`, or used after being moved.
- **Structured close & join:** When the read endpoint leaves scope (or `break`s early), the stream closes, cancels the producer, and joins it automatically. Producers can poll `str.isClosed()` to exit early.

```karsis
fn producer() (stream[u8, 16] out) {
    [16]u8 pkt = [16]u8{}
    pkt[0] = 42
    out <- pkt
    return
}

service fn consumer(stream[u8, 16] inp) void {
    for pkt := range inp {
        _ = pkt[0]
    }
}

fn main() {
    s := producer()
    consumer(s)
}
```

`service` functions cannot call other `service` functions, cannot take or return `secret` types, and `main` may not hold live `secret` locals across a `service` call.

---

## 12. Standard Library Overview

All standard library modules are strictly zero-heap (`.krs`) and imported with the `std/` prefix (e.g., `import std/io`). Hosted modules (`std/io`, `std/fs`, `std/net`, `std/os`) share the open error enum `io.Err` (`OK = 0`); `conv.Err` and `metal.Err` are freestanding.

| Module | Level | Summary |
| :--- | :--- | :--- |
| `std/io` | Hosted | Console I/O (`print`, `println`, `eprint`, `read`, `readLine`, `flush`), `Chunk[N]`, `Reader`/`Writer` interfaces, `readStream`, `parseStream`, `copyN`, `writeAll`, `readFull`, `termInfo`. |
| `std/fs` | Hosted | Generational `File` and `Dir` handles, `open`, `openDir`, `readFile`, `writeFile`, `stat`, `remove`, `mkdir`, `rename`, `fs.readStream`. |
| `std/net` | Hosted | Generational `TcpListener`, `TcpConn` (incl. `readSecret`), `UdpSocket`, `ipv4`/`ipv6`, `tcpListen`, `tcpConnect`, `udpBind`, `net.readStream`. |
| `std/os` | Hosted | `argc`, `argv`, `getenv` (supports `secret u8`), `cwd`, `chdir`, `randomBytes`, `exit`. |
| `std/time` | Pure / Hosted | Pure: `Duration`, `DateTime`, `ns`..`sec`, `from[Unit]`, `to[Unit]`, UTC conversion. Hosted: `now`, `unixNow`, `utcNow`, `diff`, `sleep`, `Deadline`. |
| `std/conv` | Core | `parse[T]`, `parseRadix`, `fmt[T]`, `fmtRadix`, `fmtFloat[T]` (hosted), and fixed-capacity `StrBuf[N]` with sticky errors. |
| `std/math` | Core | Constants (`PI`, `TAU`, `E`, `SQRT2`), IEEE 754 float ops (`sqrt`, `tryToI64`), unified `abs`/`min`/`max`/`clamp`, and `checkedAdd`/`Sub`/`Mul`. |
| `std/slice` | Core | `swap`, `fill`, `copy`, `shiftLeft`, `splitAt`, `find`, `eq`, `startsWith`, `endsWith`, `findSub`, `cstrLen`. |
| `std/binary` | Core | `Endian`, `toBytes`, `fromBytes` for explicit-endian integer serialization. |
| `std/ct` | Core / Low | Constant-time `eq`, `isZero`, `select`, `selectSlice`, `xorSlice`, `cswap`, `wipe`, `declassifySlice`, `wrapAdd`/`Sub`/`Mul`, `addCarry`, `subBorrow`, `wideningMul`, `trunc`, `maskToBitset`, `rotl`/`rotr`, `toBytes`/`fromBytes`. |
| `std/atomic` | Core | Standalone `atomic.Bool` with `AtomicOrder` (shared with `std/metal`), `load`, `store`, and `swap`. |
| `std/metal` | Low (`--metal`) | Bare-metal/kernel primitives: `PhysAddr`, `VirtAddr`, `PageFrame`, `MmioWindow`/`Reg`, paging, barriers, IRQ control, `Context`/`ThreadPool`, `Atomic[T]`, `SpinLock[T]`, `PerCpu[T]`. |

Formatting and printing with `conv.StrBuf` (no `printf` exists in Karsis):

```karsis
import std/conv
import std/io

fn printTotal(i32 total) void {
    buf := conv.StrBuf[64]()
    buf.str("total=")
    buf.fmt(total)
    if buf.err() == conv.Err.OK {
        _ = io.println(buf.raw()[:buf.len()])
    }
}
```
