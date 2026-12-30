# Karsis Programming Language Specification

**Document Type:** Language Specification  
**Language Version:** Draft 0.6 (Syntax & Stdlib Cleanup)  
**Date:** December 2026  

---

## 1. Scope

This specification defines the target-agnostic syntax, static semantics, dynamic semantics, type system, contract verification model, memory model, project structure, standard library contracts, and conformance requirements of the Karsis programming language.

Karsis is a specialized, contract-based systems programming language designed for high-assurance software operating under adversarial conditions. Its design follows a subtractive philosophy: rather than accumulating abstraction layers that introduce unverified assumptions and expand the attack surface, Karsis restricts or eliminates language constructs whose safety cannot be statically bounded or verified.

Karsis is not intended to be a general-purpose programming language. Its syntax is derived from C and Go. A conforming implementation may compile Karsis directly to native machine code or lower it to a target language (such as ISO C17, TypeScript, or WebAssembly). Target-specific ABI, memory layout, mangling, lowering, and runtime details are defined in separate backend profiles; see [BACKEND_C17.md](targets/c17/BACKEND_C17.md) for the reference **ISO C17 / `x86_64-linux-gnu` Backend, ABI & Runtime Profile**.

---

## 2. Normative References

The following documents are referenced in this specification as normative baselines where explicitly stated:

- **ISO/IEC 9899:2024 (C23)** — *Information technology — Programming languages — C* (baseline for C-inherited syntax and operator precedence).
- **IEEE 754** — *IEEE Standard for Floating-Point Arithmetic* (representation of `f32` and `f64`).
- **[BACKEND_C17.md](targets/c17/BACKEND_C17.md)** — Reference Karsis C17 / `x86_64-linux-gnu` Backend, ABI & Runtime Profile (normative for C23-lowering backends).

---

## 3. Terms, Definitions, and Conventions

### 3.1 Normative Terminology

In this specification:

- **shall** indicates a mandatory requirement for conforming programs or implementations.
- **shall not** indicates a strict prohibition.
- **should** indicates a recommendation that may be omitted only with technical justification.
- **may** indicates an optional capability or permissible behavior.
- **ill-formed** denotes a program that violates a syntactic or static semantic rule; a conforming implementation shall issue a diagnostic and reject translation.
- **implementation-defined** denotes behavior that each conforming implementation shall define and document.

### 3.2 Technical Definitions

- **Contract:** A compile-time and runtime boolean specification expressed via `require` (precondition), `ensure` (postcondition), or private field invariants.
- **Value Range Analysis (VRA):** Static abstract interpretation performed by the compiler over integer values using Interval + Congruence (Strided Interval) Analysis augmented with integer-only Difference-Bound Constraints (`x - y <= c`) over local integer variables, `.len`, and constants.
- **Second-Class Type:** A type whose values cannot be freely copied, stored in ordinary `struct` types, or returned arbitrarily, and whose lifetime is strictly tied to lexical scope or call boundaries.
- **Karex Mode:** An opt-in execution mode (`.krx`) that enables scope-governed dynamic heap containers (`vec[T]` and `slot[T]`).

---

## 4. Conformance, Execution Modes, and Capability Levels

Karsis defines two execution modes by source file extension:

1. **Standard Mode (`.krs`):** Heap allocation is prohibited; all storage is static or stack-allocated. `vec[T]` and `slot[T]` are ill-formed.
2. **Karex Mode (`.krx`):** Permits scoped, linear heap allocation exclusively via `vec[T]` and `slot[T]` (Clause 14).

Karsis defines **three progressive capability levels** across targets from browsers/VMs to bare-metal kernels:

| Level | Name | Required Capabilities | Typical Targets |
| :--- | :--- | :--- | :--- |
| **Level 1** | **Core** | Pure language semantics, type system, VRA, borrow/aliasing checker, `<conv>`, `<math>`, `<slice>`, `<ct>` (**abstract** constant-time / non-interference semantics), and pure `<time>` (`Duration`, `NS..SEC`, `from`, `to`, `isZero`). | Any conforming backend (C23, TypeScript/JS, WebAssembly, embedded). |
| **Level 2** | **OS-access (Hosted)** | Level 1, plus `<io>`, `<fs>`, `<net>`, `<os>`, OS-backed `<time>` (`now`, `unixNow`, `diff`, `sleep`, `Instant.elapsed`), and hosted concurrent `stream[T, N]`. | Hosted OS targets (Linux, macOS, Windows, etc.). |
| **Level 3** | **Low-Level** | Level 1 (optionally Level 2), plus `<metal>` bare-metal/kernel primitives (Clause 16.8) and **hardware-level** `secret`/constant-time guarantees (no branch-predictor, cache, register, or stack leakage; isolated companion TU; register/stack scrubbing; speculation barriers — [BACKEND_C17.md](targets/c17/BACKEND_C17.md) Section 6). | Systems/crypto/bare-metal C17 and native backends. |

A conforming implementation shall reject ill-formed programs with a diagnostic and enforce static VRA verification and runtime checks per Clauses 11.4, 14, and 15.3 (defensive checks governed by `--hardened-checks`).

---

## 5. Lexical Elements

### 5.1 Comments

Comments follow C conventions: single-line comments beginning with `//` and delimited comments enclosed in `/* ... */`.

### 5.2 Identifiers and Reserved Names

1. Identifiers follow C lexical rules (letter followed by letters, digits, or underscores). Aside from the standalone blank identifier `_`, user identifiers shall **not** begin with `_`, end with `_`, or contain `__` (preventing reserved-identifier conflicts across target languages and mangling schemes).
2. Any identifier containing the all-uppercase substring `KARSIS` (e.g., `KARSIS`, `KARSIS_UNLIKELY`, `KARSIS_PRIVATE`, `foo_KARSIS_bar`) is reserved for implementation lowering and shall not appear in user code.
3. Keywords defined solely by a target language (such as ISO/IEC 9899 (C), ISO/IEC 14882 (C++), TypeScript/JavaScript, Go, or Rust) that are not Karsis keywords are **permitted** as identifiers in Karsis source programs. Each backend language profile maintains its own set of target-reserved keywords and colliding macros, and escapes any colliding identifier during lowering (e.g., prefixing with `KARSIS_` or target-specific prefixes guaranteed disjoint from user code by rule 2) so emitted target code never contains bare target keywords in identifier position. (For C17 identifier mangling, `<PkgPath>` encoding, and `cMacroCollisions` escaping, see [BACKEND_C17.md](targets/c17/BACKEND_C17.md) Section 3.)
4. **Standard Naming Convention:** Types (`struct`, `box`, `enum`, `interface`) use `PascalCase`; functions, methods, fields, parameters, and local variables use `camelCase`; `enum` members and `const` constants use `UPPER_SNAKE_CASE`.

### 5.3 Keywords

Unless explicitly modified by this specification, keywords inherited from C retain their C semantics.

- **Control Flow:** `if`, `else`, `for`, `range`, `loop`, `switch`, `case`, `default`, `break`, `continue`, `defer`, `with`, `try`, `return`, `require`, `ensure`
- **Modifiers:** `const`, `immut`, `secret`, `tiled`, `cold`, `pub`, `service`
- **Declarations & User-Defined Types:** `fn`, `struct`, `enum`, `interface`, `box`
- **Fundamental and Built-in Types:** `bool`, `char`, `i8`, `i16`, `i32`, `i64`, `u8`, `u16`, `u32`, `u64`, `usize`, `f32`, `f64`, `void`, `bitset`, `view`, `stream`, `vec`, `slot`
- **Compile-Time Type Parameter / Alias:** `type`
- **Special Values, Queries, and Directives:** `nil`, `true`, `false`, `this`, `sizeof`, `alignof`, `declassify`, `package`, `import`, `as`

*(Karsis 0.6 notes: `try with` replaces `tryWith`; `pub` replaces `public:`/`private:` with default package-private visibility; `int`, `float`, `double`, `size_t`, `ui8`..`ui64`, and `NIL` are removed in favor of explicit widths `i32`, `f32`, `f64`, `usize`, `u8`..`u64`, and lowercase `nil`; `fn` introduces functions and methods; `type` introduces type aliases at top level and generic type parameters inside `[...]`.)*

### 5.4 Literals and Ranges

- Integer, floating-point, and boolean literals follow C lexical conventions, with four Karsis-specific rules: (1) a `.` following decimal digits begins a floating-point fractional part only when immediately followed by a decimal digit (so `1..10` lexes unambiguously as `int_lit`, `..`, `int_lit` rather than `1.`); (2) C integer, bit-precise, decimal floating-point, and encoding suffixes/prefixes (`u`, `U`, `l`, `L`, `ll`, `LL`, `wb`, `WB`, `df`, `dd`, `dl`, `DF`, `DD`, `DL`, `u8`) are excluded (`f`/`F` on `f32` literals remain permitted) — unsuffixed numeric literals (and pure-literal constant subexpressions such as `-9223372036854775807 - 1`, evaluated at arbitrary precision before range-checking) adopt their target or sibling-operand numeric type via bidirectional type propagation (e.g., `u8 x = y + 1`, `usize i = n + 1`), defaulting to `i32` (`i32` range; ill-formed if out of range without an explicit type or cast) or `f64` (or `f32` with `f`/`F` suffix) only when unconstrained (such as `x := 10` or unconstrained generic calls, Clause 7.6); (3) character literals (e.g., `'a'`, `'\n'`, `'\0'`) have canonical type **`char`** (a raw unsigned 8-bit byte, **not** a Unicode code point and not C's `i32`, Clause 6.1); (4) C-style leading-zero octal integer literals (e.g., `010`, `00`) are prohibited; multi-digit integer literals beginning with `0` followed by a decimal digit are ill-formed, and octal literals shall use the explicit `0o`/`0O` prefix (e.g., `0o10`, `0O755`), while `0`, `0x`/`0X`, and `0b`/`0B` retain their standard meanings.
- Compile-time **string literals** shall contain **valid UTF-8 byte sequences**. Their canonical expression type is `[L]char` (where `L` is the byte length including the terminating `'\0'`, e.g., `s := "hello"` infers `[6]char`), and they implicitly convert to `[N]char` (`N >= L`), `immut view[char]` (`.len == L - 1`), or `immut view[u8]` (`.len == L - 1`) per Clause 6.6.1.
- **Range Literal (`a..b`):** Produces the inclusive sequence of integer values from `a` to `b`. If `a <= b`, values step by `+1`; if `a > b`, values step by `-1` (e.g., `1..4` yields `1, 2, 3, 4`; `4..1` yields `4, 3, 2, 1`).

### 5.5 Punctuators and Semicolons

- **Automatic Semicolon Insertion (ASI):** The statement terminator `;` is optional following Go's context-free automatic semicolon insertion rule: when input is tokenized, a `;` is automatically inserted immediately after a line's final token if that token is an identifier, literal (integer, floating-point, character, string, `true`, or `false`), `nil`, `this`, `immut`, `break`, `continue`, `return`, `++`, `--`, `)`, `]`, or `}`, **provided the token is not inside parenthesized `(...)` delimiters** (allowing multi-line parameter lists and call arguments without mandatory trailing commas). (Because `immut`, `)`, `]`, and `}` trigger ASI at line end, Allman-style braces on declarations or headers such as `fn f() f32 immut\n{`, `fn f()\n{`, or `[N]T\n{`, as well as splitting `else` onto a new line after `}` as `}\nelse`, are not permitted; the opening `{` and any continuing `else` shall appear on the same line.) Inside `require { ... }`, `ensure { ... }`, `const require { ... }`, and `enum { ... }` blocks, both `,` and `;` (including ASI-inserted `;`) act as item/predicate separators. Note that `return_stmt` requires `;` (or ASI-inserted `;`) after its optional expression or braced multi-value list, and a bare `return` triggers ASI at line end.
- **Role of `:`:** In Karsis 0.6, `:` is reserved exclusively for loop labels (`outer: for ...`, `outer: loop ...`), slice bounds (`arr[lo:hi]`), and (where applicable) ternary expressions (`c ? a : b`). `pub` replaces `pub `/`` section labels; `case` and `default` use braced blocks (`case X { ... }`, `default { ... }`); and `require`, `ensure`, and `const require` omit `:`.
- `:=` denotes short variable declaration with type inference (equivalent to Go).
- `_` denotes the blank identifier used to discard values (equivalent to Go).
- `[]` delimits compile-time arguments (Clause 7.6), prefix array types (`[N]T`), and indexing/slicing (`arr[i]`, `arr[lo:hi]`).
- `<-` denotes the stream send operation (Clause 13).

---

## 6. Types

### 6.1 Fundamental Types

| Type | Category | Description |
| :--- | :--- | :--- |
| `i8`, `i16`, `i32`, `i64` | Signed integer | Exact-width two's-complement signed integers. |
| `u8`, `u16`, `u32`, `u64` | Unsigned integer | Exact-width unsigned integers. |
| `usize` | Unsigned integer | Platform size / index type. |
| `f32`, `f64` | Floating-point | Single- and f64-precision IEEE 754 floating-point types. |
| `bool` | Boolean | Logical truth value (`true` / `false`). |
| `char` | Byte / Character | Raw unsigned 8-bit byte (`[0, 255]`, **not** a Unicode code point) with VRA domain `[0, 255]` on all targets. Used for UTF-8 byte sequences (string literals contain valid UTF-8, Clause 5.4). Supports ordering (`<`, `<=`, `>`, `>=`, `==`, `!=`) and VRA-checked explicit conversions to/from integer types (Clause 6.6.2), with no implicit numeric conversion. |
| `void` | Empty | Absence of a return value. |

*(For exact C17 scalar lowering — `i32`→`int32_t`, `u8`→`uint8_t`, `usize`→`size_t`, `f32`→`float`, `f64`→`double`, `bool`→`uint8_t`, `char`→`uint8_t` — see [BACKEND_C17.md](targets/c17/BACKEND_C17.md) Section 4.1.)*

Every integer fundamental type (`i8`..`i64`, `u8`..`u64`) and `usize` exposes compile-time `const` bounds **`T.min`** and **`T.max`** (e.g., `i32.min`, `u64.max`, `usize.max`) for portable generic contracts (`safeNeg`/`safeDiv`, `math.abs`, Clause 16.5.3). Unconstrained unsuffixed integer literals default to `i32` (ill-formed if out of range without an explicit type or cast); unconstrained unsuffixed floating-point literals default to `f64` (`f`/`F` suffix selects `f32`). Standalone empty composite literals **`T{}`** yield the zero/default value for any default-initializable first-class type: fundamental types yield `0`/`+0.0`/`false`/`'\0'`; `T?{}` yields `nil` (concrete or generic); `bitset[N]{}` yields all zeros; `enum`s with a `0` enumerator yield `0`; eligible constructorless `struct`s and `[N]T` arrays zero-initialize recursively (Clauses 6.2(1), 6.4.1); `box`es containing `slot[T]` run `slot[T]{}` initialization allocating a fresh `instanceId >= 1` rather than raw zero-fill (Clause 6.4.4).

### 6.2 Compound Types

1. **Fixed-Size Arrays (`[N]T`):** `T` shall be a first-class type, except inline `[N]BoxType` is permitted **solely as a `box` field** (Clause 6.4.4; non-copyable, initialized in-place, prohibited in `struct`s, locals, parameters, and returns). `N` shall be a `const usize` expression with `N > 0` (zero-length arrays and VLAs are prohibited). Array literals are `[N]T{e1, e2, ...}`, default/zero-initialized `[N]T{}` (valid for fundamental types — `0`, `+0.0`, `false` — `T?` yielding `nil`, `bitset[N]`, `enum`s with a `0` enumerator, and constructorless `struct`s with all-`pub` fields — or package-internal when zero satisfies all package-private invariants — whose field types are recursively default-initializable; `[N](T?){}` initializes elements to `nil`; ill-formed for `struct`s with constructors, inaccessible package-private fields, non-default-initializable fields, or invariants violated by zero), and range-expanded `[N]T{a..b}` (compile-time constant integer `a`, `b` with inclusive length `N`). `.len` is an immutable `usize` equal to `N`. Dimensions match left-to-right: `[N][M]T` is `N` elements of `[M]T` (`.len == N`, indexed `a[0..N-1][0..M-1]`); `[N](T?)` is an array of nullable elements; `([N]T)?` is a nullable array.
2. **Views (`view[T]`):** Non-owning, bounded slice over contiguous `T` elements with `usize` `.len`. Second-class (Clause 6.3); the canonical sequence parameter type to avoid monomorphization bloat.
    - **Length and Sub-Slicing:** A sub-slice of a named lvalue array, `view[T]`, or contiguous `vec[T]` (Clause 14.1) is `arr[lo:hi]` (half-open `[lo, hi)`, `0 <= lo <= hi <= len`; distinct from inclusive `a..b`). Omitted bounds default as `arr[:hi]` = `arr[0:hi]`, `arr[lo:]` = `arr[lo:arr.len]`, `arr[:]` = `arr[0:arr.len]` (Annex C.6). Slicing a temporary rvalue array is ill-formed **except** immediate `expr[lo:hi]` passed directly as an `immut view[T]` call argument (or wrapped in zero-copy `view[u8](expr[lo:hi])`/`view[char](expr[lo:hi])` there, Clause 6.6.2); the temporary lives in a call-scoped caller-frame slot and cannot escape (never assignable to a local `view[T]` or `box` field). Backends should elide the `[N]T` copy on immediate `b.raw()[:b.len()]`/`chunk.raw()[:chunk.len()]` call-arg slices by slicing in place when the backing buffer is neither mutated nor mutably aliased by another parameter (including `this`) during the call (Clause 8.1). Bounds shall be statically proved by VRA, with optional runtime checks under `--hardened-checks` (Clause 11.4). *(C17 `NULL + 0` guards and layout: [BACKEND_C17.md](targets/c17/BACKEND_C17.md) Section 4.2.)*
    - **Mutability:** `view[T]` allows element mutation; `immut view[T]` (or a `const`/`immut` `view[T]` binding, Annex C.1/C.5) is read-only. Slicing a package-private array field with an invariant yields `immut view[T]` (Clause 11.2).
    - **Element Requirements:** `T` shall be first-class and non-nullable (including `struct`s and `vec[T]` sub-slices, Clause 14.1). Views over second-class types, `T?`, or `slot[T]` are ill-formed. *(C-exported `view[T]` elements are restricted to C-compatible types: [BACKEND_C17.md](targets/c17/BACKEND_C17.md) Section 5.2.)*
3. **Bitsets (`bitset[N]`):** Fixed-width sequence of `N` bits (`const`, `N > 0`), with `b[0]` as LSB (`2^0`). Bitwise operators (`&`, `|`, `^`, `~`, `<<`, `>>`) apply exclusively to `bitset[N]` (plus non-short-circuiting `&`, `|`, `^` on `secret bool`, Clause 7.5) with C semantics, except `~` and `<<` always zero padding bits `>= N` (preserving canonical `==`/`!=` and `TargetUint(b) < 2^N`).
    - **Logical Layout:** Little-endian from bit `0`; tail bits `>= N` are always `0`. *(`secret bitset[N]` requires `N <= 64`; wider secret bit vectors use `[N](secret u8)` or `[K](secret u64)`, Clause 7.5. C17 widths/masking: [BACKEND_C17.md](targets/c17/BACKEND_C17.md) Section 4.3.)*
    - **Construction and Conversion:** `bitset[N]{}` (zeros) or `bitset[N](u)` from unsigned `u` when `N <= bitwidth(u)` and VRA proves `u < 2^N` (`N == bitwidth(u)` is always valid). For `N < bitwidth(u)`, `secret bitset[N](u)` requires non-`secret` `u` (use `ct.maskToBitset[N, T](u)` in Clause 16.7 for `secret` inputs). `TargetUint(b)` converts to an unsigned integer when `N <= bitwidth(TargetUint)`.
    - **Bit Access and Shifts:** `b[idx]` (`0 <= idx < N`, VRA-proved) reads/writes `bool` (or `secret bool` on `secret bitset[N]`) and is non-addressable (`&b[idx]` is ill-formed). Shifts (`<<`, `>>`) require an unsigned, non-`secret` count statically proved `< N` by VRA and zero-fill vacated bits (guaranteeing constant-time shift latency).
4. **Nullable Types (`T?`):** Value of `T` or `nil`. `T` shall be first-class and non-nullable (`T*?`, `view[T]?`, `box?`, `stream[T, N]?`, `vec[T]?`, `slot[T]?`, and `T??` are ill-formed).
    - `nil` denotes absence of a value, not a memory address.
    - An unnarrowed `T?` supports only `== nil`, `!= nil`, assignment, and `nil` initialization. Flow-sensitive narrowing applies **exclusively** to local variables and parameters (never `struct`/`box` fields): where VRA proves `x != nil` (e.g., `if x != nil { ... }`, RHS of `x != nil && ...` and `x == nil || ...`), `x` narrows to `T` for all `T` operations except `&x` (reads, copies `y := x`, `T` arguments, `x.field = val`, indexing, arithmetic, and methods including mutable ones like `f.read(buf)`). Assigning `nil` or a `T?` not proved `!= nil` ends narrowing and clears any guarded-`nil` payload predicate `P(x)` (Clause 11.1). Copying an invariant-bearing scalar, 1D `[N]T`, or `T?` field to a local (`l := s.field`) transfers its invariant onto `l`. Explicit `T(x)` unwraps when VRA proves `x != nil` (except for `struct`s declaring a 1-argument `T(T?)` constructor; use `if x != nil` directly).
    - `&x` on any `T?` is statically **ill-formed** (invoke methods on narrowed `T?`, or unwrap `v := T(x)` when a `T*` argument is needed).
5. **Variadic Parameters (`T... name`):** At most one per function, placed last. Inside the body, `name` has type `immut view[T]` (`T` shall be a non-`secret` valid `view[T]` element type per Clause 6.2(2); `secret T...` is ill-formed). Call sites pass zero or more `T` arguments or forward an array/`immut view[T]` via `slice...`.

### 6.3 Second-Class Types

No local variable of a second-class type (`view[T]`, `box`, `vec[T]`, `slot[T]`, `stream[T, N]`), nor any second-class `box` member (`T*`, `view[T]`, `vec[T]`, `slot[T]`, nested `box`, or inline `[N]BoxType`), may be reassigned as a whole after initialization.

1. **Pointers (`T*`):**
    - `T` shall be a first-class, non-nullable type or an `interface` (`Iface*`, Clause 6.4.3). `T**`, `view[T]*`, `box*`, `stream[T, N]*`, `vec[T]*`, `slot[T]*`, and `T?*` are ill-formed.
    - Non-nullable: never `NULL` or `nil`; `T*?` is ill-formed.
    - Indivisible and non-copyable: cannot be assigned to variables, stored in ordinary `struct`s, or returned. Permitted only as function arguments or `box` fields.
    - Pointer arithmetic is prohibited.
    - Dereferencing is always automatic; address values cannot be inspected or cast to integers.
2. **Views (`view[T]`):** Non-owning, non-copyable slice handles bound to their source's lifetime. Cannot be returned or stored in ordinary `struct`s; permitted only as arguments, single-binding locals, or `box` fields.
3. **Streams (`stream[T, N]`):** Non-copyable, indivisible channels transferring `[N]T` packets (Clause 13).
4. **Boxes (`box`):** Second-class aggregates allowed to hold second-class members (Clause 6.4.4). Passed by type name (`BoxName`, or deeply/transitively read-only `immut BoxName` — lowered by non-aliasing reference without `*`); cannot be copied or returned.
5. **Karex Containers (`vec[T]`, `slot[T]`):** Scope-bound dynamic containers exclusive to Karex mode (Clause 14). Element pointers (`&v[i]`, `&s[h]`) are prohibited. Cannot be copied, returned, or stored in ordinary `struct`s; permitted only as `box` fields or arguments by type name (`vec[T]`, `slot[T]`, `immut vec[T]`, `immut slot[T]` — lowered by non-aliasing reference without `*`).

### 6.4 User-Defined Types

#### 6.4.1 Structures (`struct`)

- A `struct` may declare compile-time parameters `[...]` on its type header (e.g., `struct Arbitrary[usize Z]`), which form part of the type's identity.
- A `struct` contains data members, at most one constructor, and methods. Data members and methods are **package-private by default**; prefixing a declaration with `pub` marks it publicly accessible (per-declaration visibility replaces C++-style `pub `/`` section labels). Constructors are **automatically `pub`** (effective visibility is still bounded by the enclosing `struct`: a `pub` member/constructor on a non-`pub` `struct` is accessible only within the defining package, while on a `pub struct` it is accessible everywhere).
- Inheritance is prohibited.
- Methods shall be defined inline within the `struct` body using `fn`; out-of-line method definitions (e.g., via `::`) are prohibited.
- Non-`pub` members (both data members and methods) are **package-private**: accessible only to methods of the same type and to functions within the same defining package (Clause 15.1), and inaccessible from other packages. Package-private data members may declare invariants using `:` syntax; `pub` data members shall not declare invariants.
- A `struct` shall not contain second-class types. Both the uninstantiated and instantiated `struct` containment graphs (including `[N]T` and `T?` members) shall form directed acyclic graphs (DAGs; Clause 10.3). A `struct` (or `box`) with zero data members is permitted (e.g., stateless `interface` implementors; see [BACKEND_C17.md](targets/c17/BACKEND_C17.md) Section 4.1 for C17 dummy-field sizing).
- If a `struct` defines no constructor and has only `pub` fields, it may be instantiated anywhere via aggregate literal syntax `TypeName{arg1, arg2, ...}` (or `TypeName[...]{...}`), initializing all fields in declaration order, or via empty aggregate literal `TypeName{}` (default/zero-initialized under the same eligibility rules as `[N]T{}` in Clause 6.2(1); for `box`es, `BoxName{}` is prohibited whenever `BoxName` directly or transitively contains any `T*` or `view[T]` member or non-default-initializable `struct` field, Clause 6.4.4).
- **Cross-Package Struct Literal Stability (v1.0 Rule):** Across package boundaries, struct literals should (for v1.0 stability, must) use **named fields** rather than positional order.
- A `struct` with package-private fields and no constructor — or a `box` with package-private fields — shall not be instantiated via aggregate literal (including `TypeName{}`) outside its defining package.

#### 6.4.2 Enumerations (`enum`)

- Enumerations are **scoped**: enumerators are accessed via `EnumName.Member` (e.g., `io.Err.END_OF_FILE`).
- An `enum` declaration shall contain at least one enumerator, separated by `,` or `;` (including ASI-inserted `;` at line ends), with an optional trailing `,` or `;` before `}`.
- Enumerator values default to sequential numbering starting from `0`, may specify explicit compile-time constant integer values fitting in `i32` (`(-2147483647 - 1)` to `2147483647`), and shall all be distinct within the same `enum`.
- Enumerations are the standard mechanism for representing error codes (Clause 10.5) and support only `==`, `!=`, and `switch` (no relational ordering `<`/`>` or implicit/explicit integer casts).
- Every `enum` has a canonical signed 32-bit underlying representation (`i32`). *(For C17 lowering — `typedef int32_t` and `#define KARSIS_ENUM_...` — see [BACKEND_C17.md](targets/c17/BACKEND_C17.md) Sections 3.1 and 4.1.)*
- **Open Standard Library Enums:** Standard library error enums (e.g., `io.Err`, `conv.Err`, `metal.Err`) are **open** — a `switch` statement on an open stdlib enum **shall** include an explicit `default:` branch so adding new variants in future revisions never breaks existing code (Clause 9.1, Clause 16.0(4)).

#### 6.4.3 Interfaces (`interface`)

- **Declaration Syntax:** An `interface` declares a block of method signatures with optional `require` and `ensure` contracts:
  ```karsis
  interface Iface {
      (i32 res) funcA(i32 x, i32 y, i32 z) {
          require: { 0 < x < 200, 0 < y < 100 }
          ensure:  { 10 < res < 100 }
      }
  }
  ```
- Interfaces follow Go-style structural satisfaction: any concrete `struct` implementing the required method signatures as **`pub`** methods satisfies the interface without explicit declaration (package-private methods shall not satisfy an interface). Signature matching compares **canonical types** (`i32` == `i32`, `as` aliases are transparent), and concrete methods satisfying an interface shall not declare extra method-level `[...]` compile-time parameters beyond those of their enclosing `struct`. Second-class `box` types shall not implement interfaces.
- Interfaces are **parameter-only compile-time constraints**: `interface` types are permitted exclusively as function or method parameters (`Iface`, `immut Iface`, `Iface*`, `immut Iface*`) and are ill-formed as return types, `struct`/`box` fields, local variables, or type arguments (`[N]Iface`, `Iface?`, `view[Iface]`, `vec[Iface]`, `slot[Iface]`, `stream[Iface, N]`).
- Functions may accept interface parameters by value (`Iface`, `immut Iface`) or pointer (`Iface*` / `immut Iface*`), each lowered/monomorphized to the concrete `struct` or `struct*` type; within the function body, only methods declared in the interface may be invoked on the parameter, and an `Iface*`/`immut Iface*` parameter may be forwarded to another matching `Iface*`/`immut Iface*` parameter (mirroring Clause 8.1 pointer forwarding; value reassignment of `Iface` remains ill-formed). Taking `&x` of a by-value `Iface` parameter yields `Iface*` (or `immut Iface*` for `immut Iface`), which may be forwarded to a matching `Iface*`/`immut Iface*` parameter. Each `interface` parameter in a function or method signature is resolved **independently** per call site (e.g., `merge(io.Reader* a, io.Reader* b)` permits `a` and `b` to bind to distinct concrete types).
- Dynamic dispatch via virtual method tables (`vtable`) is prohibited. Implementations shall lower interface calls to concrete types (monomorphization or static dispatch).
- Method contracts on implementing types shall obey the Liskov Substitution Principle relative to the interface's `require` and `ensure` clauses (Clause 11.3).

#### 6.4.4 Boxes (`box`)

- A `box` is a second-class `struct` that may contain second-class members (`T*`, `view[T]`, `vec[T]`, `slot[T]`, nested `box`es) and **methods** (no user constructors; instantiated solely via `BoxName{...}` / `BoxName[...]{...}`). `stream[T, N]` members are **prohibited** inside a `box`.
- Non-copyable; cannot be returned or escape its defining lexical scope. Both uninstantiated and instantiated `box` containment graphs (nested `box`, `[N]BoxType`, `struct`, `[N]T`, `T?`; excluding borrowed `T*`/`view[T]`) shall be DAGs (Clause 10.3).
- `T*` and `view[T]` members are initialized once in `BoxName{...}` (from `&lvalue`, forwarded `p`/`b.p`, sub-slice, `immut` string literal, or global `const`/`immut`) and cannot be rebound. Passing `b.p` to a pointer-shaped parameter (`T*`/`immut T*`/`Iface*`/`immut Iface*`) forwards it (Clause 8.1); assigning `b.p = rhs` auto-dereferences `b.p` (and `rhs` if `T*`) to write the underlying `T`. `BoxName{}` is **ill-formed** if `BoxName` directly or transitively contains any `T*`/`view[T]`, any non-default-initializable `struct` field (Clause 6.4.1), or any package-private field whose invariant is violated by zero.
- `vec[T]`, `slot[T]`, nested `box`, and inline `[N]BoxType` (permitted **solely** as a `box` field, Clause 6.2(1)) members are **owned inline** (auto-released on scope exit) and initialized exclusively in-place in `BoxName{...}` (`Outer{Inner{&x}}`, or `Outer{}` when recursively default-initializable — where `slot[T]` runs `slot[T]{}` allocating `instanceId >= 1`, not zero-fill, Clause 14.2) — never copied, moved, aliased from an existing variable/parameter, or reassigned as a whole (`o.inner = Inner{&b}` is ill-formed).

#### 6.4.5 Type Aliases (`as`)

- Syntax: `<existing_type> as <alias_name>` (e.g., `i32 as number`, `immut view[char] as Str`, permitting `immut`-qualified view/pointer aliases).
- Equivalent to C `typedef`. The alias is visible within the defining scope and all nested scopes. All qualifier and placement restrictions (such as prohibitions on `immut` in `struct` fields or return types, f64-`secret`, and `secret` in disallowed positions) are checked **after full alias expansion**. Redundant `immut` applied to an already-`immut` `as` alias (e.g., `immut Str` where `immut view[char] as Str`) is idempotent (or may be diagnosed as redundant; f64-`immut` never changes semantics). Cyclic `as` type aliases (direct or mutual) are statically **ill-formed**.

### 6.5 Compile-Time Type Parameter (`type`)

`type` is a compile-time generic type parameter keyword permitted **exclusively** inside `[...]` parameter lists (e.g., `func[type T](view[T] v)`), resolved via monomorphization. A `[type T]` parameter may instantiate to any concrete non-`void` first-class type (including `secret`-qualified scalars and `bitset[N]` when permitted by the generic body, e.g., `slice.copy[secret u8]`, but never as the element type of `vec[secret T]`, `slot[secret T]`, or `stream[secret T, N]`, Clauses 7.5, 13.1, 14.1, 14.2). It shall not instantiate to `type`, `void`, `interface`, or second-class types (`T*`, `view[T]`, `box`, `vec[T]`, `slot[T]`, `stream[T, N]`). Using `type` outside a `[...]` parameter list (as a local variable, parameter, return type, or field) is ill-formed.

### 6.6 Type Conversions

#### 6.6.1 Implicit Conversions

Implicit conversions are restricted exclusively to the following cases:

1. **Widening and equal-width lossless conversion (same numeric category and signedness):**
    - Signed to signed of **equal or greater** width: `i8`/`i16` → `i32`/`i32`; `i32` ↔ `i32`; `i32`/`i32` → `i64`.
    - Unsigned to unsigned of equal or greater width among `u8`, `u16`, `u32`, `u64`, plus one-way `u8`/`u16`/`u32` → `usize` (lossless on all 32-/64-bit targets). Fixed-width unsigned widening also applies when **both** sides are `secret`-qualified (`secret u8` → `secret u32`); non-`secret` to `secret` non-literal promotion remains prohibited (Rule 7). `u64` → `usize` and `usize` → fixed-width unsigned require explicit VRA-checked casts (Clause 6.6.2; literals convert per Rule 4).
    - `f32` → `f64`.
2. **Array to view:** Named lvalue `[N]T` (or `arr[lo:hi]`) → `view[T]`; named lvalue `immut [N]T`/`const [N]T` (or sub-slice) → `immut view[T]`. Slicing a temporary rvalue array is ill-formed **except** immediate `expr[lo:hi]` passed directly as an `immut view[T]` call argument (Clause 6.2(2)).
3. **Compile-time string literal:** Byte length `L` (including `'\0'`) converts to `[N]char` for `const N >= L` (zero-padded) or to `immut view[char]`/`immut view[u8]` with `.len == L - 1`.
4. **Compile-time constant literals:** Unsuffixed integer literals (and pure-literal integer constant subexpressions, Clause 5.4) adopt a target/sibling integer type if exact value fits (e.g., `u8 b = 10`, `u8 x = y + 1`, `const i64 M = -9223372036854775807 - 1`), or `f32`/`f64` if within finite IEEE 754 range (round-to-nearest-even). Unsuffixed floating-point literals adopt only `f32`/`f64` (never integers) if within finite range.
5. **Mutability qualification:** `T*`, `view[T]`, `BoxName`, `vec[T]`, `slot[T]` → `immut T*`, `immut view[T]`, `immut BoxName`, `immut vec[T]`, `immut slot[T]`.
6. **Nullable lifting:** First-class non-nullable `T` or `nil` → `T?`.
7. **Secret promotion (literals only):** Untyped compile-time literals (`0`, `1`, `true`, `false`, or pure-literal integer constant subexpressions fitting the target `secret`-eligible unsigned type) and `bitset[N]{}` (`N <= 64`) → `secret T` / `secret bitset[N]`. Non-literal values, arrays, and views do **not** implicitly promote; use explicit `secret(expr)` (Clause 6.6.2). Mutable `view[T]`/`[N]T` shall **not** convert (implicitly or explicitly) to mutable `view[secret T]`, and `T*`/`immut T*` shall **not** convert to `secret T*`/`immut secret T*`. Implicit `secret` → non-`secret` is **prohibited**; use `declassify(expr)` (Clause 7.5).

Implicit conversions from Rules 1–7 may compose sequentially (e.g., `[N]T` → `view[T]` → `immut view[T]`, or widening `i16` → `i32` → `i32?`), provided every individual step satisfies Rules 1–7 (note that Rule 1 numeric widening and Rule 6 nullable lifting do **not** participate in generic `[type T]` deduction in Clause 7.6 when determining candidate instantiations).

The following implicit conversions are **prohibited** (for non-literal expressions):

- Narrowing conversions.
- Conversions between signed and unsigned integer types.
- Conversions between integer types and floating-point types.

#### 6.6.2 Explicit Conversions (Casts)

Explicit type conversions use Go-style functional conversion syntax: `TargetType(expression)` (e.g., `u8(x)`, `f32(d)`, `usize(n)`, `bitset[8](u)`, `view[char](bytes)`).

- For any numeric conversion between integer types (narrowing integer conversions, signed↔unsigned conversions, and `usize`↔fixed-width unsigned conversions), the compiler shall statically prove via VRA that the source value lies within the representable range of `TargetType`; otherwise, the conversion is ill-formed. For `usize` targets, the provable upper bound is `SIZE_MAX` on the selected `--target` (at minimum `UINT32_MAX` across all 32- and 64-bit targets; portable target-independent code should enforce an explicit upper bound fitting in `u32` when converting fixed-width unsigned values to `usize`). Wrapping or silent truncation conversions are prohibited.
- **Floating-Point Conversions:** Narrowing `f32(doubleExpr)` and integer→floating conversions (`f32(i)`, `f64(i)`) are always well-formed (following IEEE 754 round-to-nearest-even; `f64` values exceeding `FLT_MAX` convert to `±Inf`, and `NaN` remains `NaN`). Because `f32` and `f64` are excluded from VRA (Clause 11.1), direct floating-point-to-integer casts `IntType(fp)` are **ill-formed** — callers convert floating-point values to integers via `<math>`'s explicit range-checked `math.tryToI64(x)` (generic over `f32`/`f64`, Clause 16.5.2), returning `(i64 val, bool ok)` (`ok == false` on `NaN`, `±Inf`, or out-of-range). Explicit conversions shall **never** strip `secret` qualification: casting a `secret` expression yields a `secret`-qualified target type (e.g., `u64(secretU32)` yields `secret u64`, and casting a `secret` operand to a type ineligible for `secret` is ill-formed; stripping `secret` requires explicit `declassify(expr)`, Clause 7.5; truncating between `secret` unsigned integer types uses `ct.trunc`, Clause 16.7).
- **Zero-Copy Byte/Char View Conversions:** Because `u8` and `char` share identical unsigned 8-bit `[0, 255]` representation (Clause 6.1), explicit conversions `view[char](expr)` (from `view[u8]` / `immut view[u8]`) and `view[u8](expr)` (from `view[char]` / `immut view[char]`) are permitted as zero-copy view conversions preserving `.len`, mutability qualification, and alias provenance (Clause 8.1), enabling zero-copy bridging between `<fs>`/`<net>` byte buffers and `<conv>`/`<io>` text APIs.
- **Explicit `secret` Promotion (`secret(expr)`):** Explicit conversion `secret(expr)` promotes: (a) any non-`secret` scalar `T` or `bitset[N]` (`N <= 64`) eligible for `secret` (Clause 7.5: `u8`..`u64`, `bool`, `bitset[N]` with `N <= 64`) to `secret T` (e.g., `secret(pubB)`, `ct.select(cond, secA, secret(pubB))`, `declassify(ct.eq(mac, secret(expectedPublicMac)))`); and (b) any `[N]T`, `immut [N]T`, `view[T]`, or `immut view[T]` (where `T` is `secret`-eligible) to **`immut view[secret T]`** (read-only, preserving `.len` and alias provenance per Clause 8.1; immediate rvalue sub-slices `expr[lo:hi]` wrapped in `secret(expr[lo:hi])` directly in an `immut view[secret T]` call-argument position share Clause 6.2(2)'s call-scoped temporary lifetime). Mutable `view[T]` / `[N]T` shall **not** convert to mutable `view[secret T]`, and pointer `T*` / `immut T*` shall **not** convert to `secret T*` or `immut secret T*`. Passing an already-`secret` value or an ineligible type to `secret(expr)` is ill-formed (untyped literals use `secret u8(0)` / `secret bitset[8](0)` or implicit literal promotion per Clause 6.6.1(7)).

---

## 7. Declarations, Initialization, and Scope

### 7.1 Mandatory Initialization and Inference

- Every variable shall be initialized at its point of declaration; uninitialized declarations are ill-formed.
- Short declaration with type inference uses `:=` (e.g., `x := 10`, `immut a, b := expr`). Every non-`_` LHS identifier in a `:=` declaration shall be **newly declared** in the current lexical block; redeclaring any existing variable with `:=` is **ill-formed** (consistent with Clause 7.2's prohibition on variable shadowing; assign to existing variables with `=`). A short declaration whose LHS consists solely of `_` (e.g., `_, _ := f()`) declares no bindings and is vacuously permitted to discard return values. When qualified with `const` or `immut`, the qualifier applies to all declared LHS identifiers. For `immut v := arr[lo:hi]` (where `arr` is mutable), `v` has type `immut view[T]`; for `immut b := BoxName{&x}`, `b` has type `immut BoxName` with deeply/transitively read-only access (Clause 6.3(4)), and any borrows stored inside `b` freeze their roots as immutable borrows (Clause 8.1).

### 7.2 Prohibition of Variable Shadowing

Declaring an identifier in an inner scope that matches an identifier already visible in an enclosing scope is ill-formed. Because `struct` and `box` data members are accessed exclusively via `this.<member>`, constructor or method parameters sharing the name of a data member do not shadow that member (and conforming verifiers shall namespace member state as `this.<member>` separately from parameter `<param>`).

### 7.3 Unused Values

Every declared variable and every non-`void` function return value shall be used. Unused variables or ignored return values are compile-time errors (identical to Go). Values may be explicitly discarded by assigning them to `_`.

### 7.4 Global Immutability

Global variables shall not be mutable, and shall not satisfy `containsSecret(T)` (Clause 7.5 — prohibiting `secret`-qualified types, `[N](secret T)`, and `secret T*` / `view[secret T]` inside global `box`es, preventing unzeroized static-storage secrets). All global bindings shall be `const` or `immut`. Global `immut` bindings shall be initialized exclusively with compile-time constant expressions, constant-initialized `<metal>` hardware cells (`metal.Atomic`, `metal.SpinLock`, `metal.PerCpu`, `metal.ThreadPool`, or `metal.mmioWindow[BASE, LEN]()`), or constant-initialized `box`es whose fields are exclusively compile-time constants or constant-initialized `metal.Atomic`/`metal.SpinLock`/`metal.MmioWindow[LEN]` values (`metal.PerCpu` and `metal.ThreadPool` remain prohibited as `box` fields per Clauses 16.8.5–16.8.6).

### 7.5 Modifiers

- `const`: Compile-time constant expression; value shall be known at compile time. Compile-time constant expressions consist solely of literals, `nil`, `enum` members, `const` bindings, `[...]` compile-time value parameters, `sizeof`/`alignof`, `bitset[N]{}`/`bitset[N](const_uint)`, constant composite literals (`[N]T{...}`, constructorless `Struct{...}` whose elements/fields are constant expressions), and built-in arithmetic, logical, comparison, and cast operators (user-defined function and method calls are excluded from compile-time constant evaluation).
- `secret`: Information-theoretic **non-interference** qualifier (`secret T`; duplicate `secret secret T` is ill-formed) for side-channel-resistant and zeroized data. May qualify **unsigned** fixed-width integers (`u8`..`u64`), `bool`, **`bitset[N]` with `N <= 64`** (wider secret bit vectors shall use `[N](secret u8)` or `[K](secret u64)`), local fixed-size arrays `[N](secret T)` (canonical spelling only — prefix `secret [N]T` is **not** permitted, Annex C.4), views `view[secret T]` / `immut view[secret T]` (`secret view[T]` is ill-formed; mutable `view[secret T]` may refer only to caller-owned `secret` storage, never static or unzeroized non-`secret` storage), and pointers `secret T*` / `immut secret T*` (prohibited with `const` at any scope, and prohibited on signed integers `i32`/`i8`..`i64`, `char`, `f32`, `f64`, `usize`, `enum`, `bitset[N]` with `N > 64`, `T?`, `struct`, `box`, and `secret T...` variadics).
    - **Recursive `containsSecret(T)` Predicate:** `containsSecret(T)` is `true` iff `T` is `secret`-qualified, or is `[N]U`, `view[U]`, `U*`, `struct`, or `box` transitively containing `U` with `containsSecret(U)` (`vec[U]`, `slot[U]`, `stream[U, N]` evaluated on `U`). Types satisfying `containsSecret(T)` are **prohibited** in: `vec[T]`, `slot[T]`, `stream[T, N]` (and producer parameters), `struct` fields, global `const`/`immut` bindings, `metal.SpinLock[T]`/`metal.PerCpu[T]`, `service` parameters/returns (including `view[secret T]` and `secret T*`), by-value `[N]T` parameters/returns, and exported `--mode=lib` C ABI signatures — **exempting only** borrowed `secret T*`/`immut secret T*`/`view[secret T]`/`immut view[secret T]` members inside local `box`es. Any local binding or temporary with `containsSecret(T)` (including `[N](secret T)` and `for _, x := range secretArr` copies) directly inside `main` (including inner `{ ... }` blocks) is **ill-formed** when `main` invokes any `service` (move `secret` work into helper functions).
    - **Taint Propagation & Nominal Checking:** Unary/binary ops, `secretArr[i]`, `secretBits[i]` (yielding `secret bool`), and compound shifts (`b <<= k`, `b >>= k`) with a `secret` operand propagate `secret`. Non-short-circuiting `&`, `|`, `^` are permitted on `secret bool`. Function signatures check `secret` nominally (passing `secret` to non-`secret` is ill-formed; `secret` scalar/`bitset[N]`/`view[secret T]` parameters and `secret` scalar/`bitset[N]` returns are permitted).
    - **Non-Interference Rules:** `secret`-qualified values are statically **ill-formed** in: (a) control-flow conditions (`if`, `switch`, `for`, `for ... range a..b` bounds, `&&`/`||`, chained comparisons, element-wise array comparisons); (b) `require:`, `ensure:`, `const require:`, and package-private field invariants (where `declassify(...)` is also **prohibited**); (c) array/`view`/`vec`/`slot`/`bitset[N]` indices and sub-slice bounds `arr[lo:hi]`; (d) bitset shift counts (`<<`, `>>`, `<<=`, `>>=`); and (e) **all** raw integer arithmetic (`+`, `-`, `*`, `/`, `%`, `+=`, `-=`, `*=`, `/=`, `%=`, `++`, `--`, unary `-`). Exempt from Clause 11.4, runtime checks shall never emit secret-dependent branches; constant-time `secret` unsigned arithmetic lives in `<ct>` (`wrapAdd`, `wrapSub`, `wrapMul`, `addCarry`, `subBorrow`, `wideningMul`, `trunc`, `rotl`, `rotr`, Clause 16.7).
    - **Explicit Declassification (`declassify(expr)` & `ct.declassifySlice`):** `declassify(expr)` is the sole expression boundary converting a `secret` scalar, `secret bitset[N]` (`N <= 64`), or `[N](secret T)` to non-`secret` `T`/`bitset[N]`/`[N]T`; prohibited inside `require:`, `ensure:`, `const require:`, and package-private field invariants. Both `declassify(expr)` and `ct.declassifySlice[T](dst, src)` (`immut view[secret T]` → `view[T]`, Clause 16.7; non-`secret` input is ill-formed) lower as non-hoistable statement-level boundaries in **exact left-to-right order (Clause 8.2)** (inside RHS branch for `&&`/`||`; re-evaluated each iteration in `for` conditions). On **Level 3** backends, declassification emits a speculation barrier at exit ([BACKEND_C17.md](targets/c17/BACKEND_C17.md) Section 6).
    - **Mandatory Zeroization & Capability-Level Guarantees:** Every stack-allocated `[N](secret T)`, `secret` out-parameter slot, and `secret` scalar shall be zeroed on scope/full-expression exit (normal exit, `return`, `os.exit()`, orphan producer cancellation, Clause 11.4 fault abort).
      - **Level 1 (Core):** Source-level non-interference and object zeroization.
      - **Level 3 (Low-Level):** Adds **hardware-level** constant-time execution (no branch-predictor, cache, register, or stack leakage) via isolated companion TUs, separately assembled CT cores, register/stack scrubbing, and speculation barriers ([BACKEND_C17.md](targets/c17/BACKEND_C17.md) Section 6).
- `immut`: Runtime-immutable binding (logical immutability enforced by Karsis's type system). When applied to a pointer or view (`immut T*`, `immut view[T]`), it specifies read-only access to the pointed-to or viewed data. When placed after a method's parameter list (e.g., `f32 sumReturn() immut`), it marks the `this` receiver as read-only (`immut`); otherwise `this` is mutable. On `struct`/`box` fields, `immut` is permitted exclusively on borrowed reference members inside a `box` (`immut T*`, `immut view[T]`) and is prohibited on first-class `struct` fields (use package-private fields without mutators instead), on owned inline `box` members (`vec[T]`, `slot[T]`, nested `box` — use an `immut OuterBox` parameter for transitive read-only access per Clause 6.3(4)), and on function/method return types.
- package-private / `pub`: Access specifiers for `struct`/`box` members (both fields and methods) and top-level declarations (functions, `struct`, `box`, `enum`, `interface`, constants). A top-level declaration marked package-private (or unannotated) is strictly **package-private** and inaccessible outside its defining package (Clause 15.1).
- `service`: Marks a long-running top-level free function permitted to use unbounded `loop` and `for pkt := range str` statements (`service` is prohibited in `--metal` builds, on `struct`/`box` methods, and on `stream[T, N]` producer functions; Clause 10.4). Unbounded `loop` and `for pkt := range str` statements are permitted in `main`, `service` functions, and `stream[T, N]` producer functions (Clause 9.2(2)).

### 7.6 Compile-Time Arguments (`[]`)

Square brackets `[...]` specify compile-time arguments (e.g., `Arbitrary[10](...)`, `func[usize N](...)`, `func[type T](...)`), eliminating `<`/`>` parsing ambiguities. Compile-time parameters may be `type` or `const` value parameters of integer (`i32`, `i8`..`i64`, `u8`..`u64`, `usize`), `bool`, or `enum` type (floating-point and aggregate value parameters are prohibited; implementation-provided stdlib intrinsics may accept compile-time function identifiers). Because Karsis has no function pointers, `ident[...](...)` in expression position parses context-freely as a generic call or type conversion.

At call sites, `[...]` may be omitted when every compile-time parameter is uniquely deduced by **exact structural matching** against value arguments: `[N]T`→`view[T]` decay, string literal `[L]char`→`immut view[char]`/`immut view[u8]` (`.len == L - 1`), `mut`→`immut`, `secret` pattern matching (`view[secret T]`/`secret T`), and direct `T`→`T?` unwrapping for explicitly `U?` parameters participate (e.g., `slice.copy(dstArr, srcArr)`, `sumAndDiff(&a)`, `ct.select(c, a, b)`). A **leading prefix** of `[...]` arguments may be supplied, leaving trailing parameters deduced (e.g., `ct.trunc[u8](x)`, `ct.maskToBitset[12](u)`, `io.parseStream[T]`, `slice.toBytes[Order]`, `ct.toBytes[Order]`). `const` integer/`bool`/`enum` unification requires exact type match and value equality.

In mixed calls with concrete arguments and sibling arguments needing implicit conversion (e.g., `math.clamp(x, 0.0, 1.0)`, `math.clamp(n, 0, 100)`, `ct.select(cond, secA, 0)`, `slice.fill(secDst, 0)`), deduction is **order-independent**: the compiler collects candidate instantiations from all concrete typed arguments (excluding Clause 6.6.1(1) numeric widening and Clause 6.6.1(6) nullable lifting from **candidate collection**) and succeeds iff a **unique** candidate accepts every sibling argument via only: literal propagation (Clause 6.6.1(4)), literal-only `secret` promotion (Clause 6.6.1(7)), array-to-view decay (Clause 6.6.1(2)), string literal→`immut view[char]`/`immut view[u8]` (Clause 6.6.1(3)), `T`→`T?` lifting (Clause 6.6.1(6), once `U` is fixed), or `mut`→`immut` (Clause 6.6.1(5)). Non-literal public values passed to `secret` parameters still require explicit `secret(...)`. When **no** argument has a concrete type, widening/narrowing does not deduce `T`; unconstrained unsuffixed numeric literals adopt their Clause 5.4 defaults (`i32` or `f64`, e.g., `math.min(1, 2)`, `b.fmt(42)`, `b.fmtFloat(3.14, 2)`). `const` value arguments are normalized to canonical typed compile-time values before instantiation identity and mangling (`S[1 + 1]` == `S[2]`). Non-deducible multi-parameter generics (e.g., `slice.fromBytes[T, Order]`, `ct.fromBytes[T, Order]`) require explicit `[...]` arguments for those positions.

**Package-Wide Type-Name Pre-Scan:** Before parsing bodies and expressions, implementations shall pre-scan all files in the current package (plus `pub` type declarations of directly imported packages) to collect all type names (`struct`, `box`, `enum`, `interface`, top-level `as` aliases, imported package qualifiers/aliases), enabling single-pass disambiguation of `T(x)`, `T{...}`, and `[N]T` (Annex C.5–C.6). Local `as` aliases (Clause 6.4.5) extend the active scope's type-name set for subsequent statements.

---

## 8. Expressions and Operators

### 8.1 Pointer Operations

- Reads and assignments through a pointer `p` of type `T*` automatically dereference `p` to operate on the underlying `T` value (including primitive types such as `i32*`).
- Member access on a pointer to a `struct` (or `interface`) uses `.` (automatic dereference); the `->` operator does not exist in Karsis.
- The unary dereference operator `*` does not exist in Karsis.
- Pointer address arithmetic (`+`, `-`, `++`, `--` on the pointer address itself, indexing on a non-array pointer `T*`) and pointer-to-integer conversions are prohibited. Taking the address of a pointer variable (`&p` where `p` has type `T*`) is ill-formed. Only named lvalues (local variables, array elements `arr[i]`, and `struct` fields; never rvalues, `T?`, `bitset[N]` bits, or `vec[T]`/`slot[T]` elements) are addressable with `&expr`; taking the address of an invariant-bearing package-private field or any element thereof (`&this.field`, `&s.field`, `&this.array[i]`) yields `immut T*` (Clause 11.2). For a pointer `p` to a numeric type `T*`, arithmetic operators (`+`, `-`, `++`, `--`, compound assignments) operate on the automatically dereferenced `T` value and never advance the pointer address. On a pointer to a fixed-size array `([N]T)*` (e.g., inside `metal.SpinLock[[64]i32].with`), indexing (`p[i]`), sub-slicing (`p[lo:hi]`, implicitly yielding `view[T]` — or `immut view[T]` when `p` is `immut ([N]T)*`), and `.len` operate on the automatically dereferenced `[N]T` array with standard VRA bounds checking.
- Passing a pointer variable `p` of type `T*` forwards the pointer **only** when the expected parameter type is explicitly pointer-shaped (`T*`, `immut T*`, `Iface*`, `immut Iface*`, or a pointer-shaped generic parameter such as `U*`, `immut U*`), or during `box` aggregate literal initialization (`Box{p}`, Clause 6.4.4, where the field expects a pointer `T*` rather than a `T` value); in all other value, assignment (`b.f = p`), and type-inference contexts (such as `x := p` or calling `f[type U](U x)`), `p` automatically dereferences to a value of type `T`. Reading or writing `p` in an expression accesses the pointed-to `T`.
- **No-Aliasing Rule:** Passing pointers, `view[T]`, `box`, or `vec[T]`/`slot[T]` referencing the same object or overlapping subobjects/ranges to two or more parameters in one call — or fields in one `BoxName{e1, e2, ...}` literal — where at least one target is mutable is ill-formed *(except identical-aliasing on `ct.selectSlice`/`ct.xorSlice`, Clause 16.7)*. Example: `f(&a, &a)`, `f(arr[0:5], arr[3:8])`, `Pair{&a, &a}` fail; VRA-proved disjoint `Pair{v[0:mid], v[mid:v.len]}` passes. Half-open `[lo1, hi1)` and `[lo2, hi2)` overlap iff `lo1 < hi2 && lo2 < hi1` (empty ranges are vacuously disjoint). Method `this` and all mutable/`immut` pointer/`view[T]`/`vec[T]`/`slot[T]`/nested-`box` members inside a `box` parameter participate recursively in alias checking. If VRA cannot prove disjointness for indexed pointers/sub-slices (`f(&arr[i], &arr[j])`), the call/initializer is ill-formed. For modular checking across packages: (a) local `v := base[lo:hi]` inherits `base` and snapshots `lo`/`hi` (including variables) into immutable creation-time SSA bounds, with re-slicing chains (`v2 := v1[a:b]`) composing offsets relative to the root's snapshot; (b) zero-copy `view[char](buf)`/`view[u8](buf)` (Clause 6.6.2) preserves `buf`'s alias provenance, `[lo, hi)` range, and mutability.
- **Lexical Borrow-Freeze Rule (Whole-Root + `immut`/Mutable):** Applies uniformly to any borrow root `r` (local, array, `T*`/`view[T]` param/local, `box`/`b.p`, or `with`-bound `T* data`). Borrows freeze the **entire root `r`** (no hierarchical field-path trees and no disjoint sub-slice tracking for local borrows):
  - Multiple **`immut`** borrows of `r` may coexist; while any `immut` borrow of `r` is alive, reading `r` is allowed, while mutating `r` or creating any **mutable** borrow of `r` is ill-formed.
  - While a **mutable** borrow of `r` is alive, reading, mutating, or forming **any** new borrow of `r` is ill-formed (use an inner `{ ... }` block to end the borrow early, or `slice.splitAt` when two simultaneous mutable halves of a slice are needed).
  - On exit of a mutable borrow's scope — and immediately after any call taking a mutable borrow of `r` — VRA widens `r` to its type/invariant domain and clears any guarded-`nil` payload predicate `P(r)` (Clause 11.1).

### 8.2 Arithmetic, Bitwise, and Floating-Point Restrictions

- **Evaluation Order & Sibling Conflict:** Function arguments, binary operands, and assignments (LHS address/index, then RHS, then LHS write) evaluate strictly **left-to-right**. `&&` and `||` establish a sequence boundary (`iter.next() && iter.next()` is valid). Within any non-short-circuiting full-expression (e.g., `bump(&x) + x`, `a[i] = bump(&i)`), a mutable borrow or write conflicting with a sibling read/write/borrow of the same or overlapping object is ill-formed. Plain assignment reading its own target (`x = x + 1`, `arr[i] = arr[i] + 1`) is valid because the store follows RHS evaluation. For `vec[T]`/`slot[T]`, receiver-mutating calls and desugared element writes that read the same container (`v.set(i, v.get(j))`, `v.push(v[0])`, `v[i] += v[j]`, `v[i] = v[i] + 1`, `v[i].field = v[j].field`) violate Clause 8.1 No-Aliasing and sibling-conflict rules (use `v[i] += 1` or bind the read value to a temporary first).
- **Floating-Point & Aggregate Equality:** `==` and `!=` are prohibited on `f32`/`f64`, `struct`, and `[N]T` (except comparing nullable `f32?`, `f64?`, `struct?`, or `([N]T)?` against `nil`). Use `slice.eq` for non-`secret` `==`-comparable `[N]T`, and explicit methods for `struct`s, floats, and nested arrays. `==`/`!=` are permitted on `bitset[N]`. Backends shall enforce strict IEEE 754 without fast-math ([BACKEND_C17.md](targets/c17/BACKEND_C17.md) Section 2.1).
- **Bitwise Operations:** Prohibited on all arithmetic types (`i32`, `i8`..`i64`, `u8`..`u64`, `usize`, `f32`, `f64`). Permitted on `bitset[N]`; non-short-circuiting `&`, `|`, `^` are also permitted on `secret bool` (Clause 7.5).
- **Increment/Decrement (`++`, `--`):** Statements only, not expressions (`a[i++]` and `f(i, i++)` are ill-formed).
- **Integer Arithmetic Typing and Overflow / UB Safety:** No C-style implicit promotion to `i32`. `T op T` yields `T`; `i32 op i32` / `i32 op i32` yields `i32`; mixed-width same-signedness widens the narrower operand (Clause 6.6.1(1)). Unary `+x` returns the operand's exact type. Unary `-x` on unsigned types is **ill-formed**. Raw arithmetic (`+`, `-`, `*`, `/`, `%`, `++`, `--`, unary `-`) on `secret` integers is ill-formed (Clause 7.5(e)).
    - **Mandatory Static VRA Proofs (Ill-Formed if Unproved):** (1) `[N]T` and `view[T]` bounds (`0 <= idx < len`, `0 <= lo <= hi <= len`; `vec[T]`/`slot[T]` are runtime-checked per Clause 14); (2) non-zero **integer** divisor for `/` and `%` (FP division follows IEEE 754); (3) non-`secret` integer overflow/underflow freedom (`+`, `-`, `*`, `++`, `--`, unary `-`, signed `MIN_INT / -1` and `MIN_INT % -1`, including inside contracts/invariants); (4) `require:`/`ensure:` contracts, package-private field invariants, and `T?` non-`nil` checks.
    - **Explicit Checked Arithmetic:** Unproved overflow is statically ill-formed rather than a runtime trap, preventing attacker-triggered arithmetic DoS. When inputs cannot be proved overflow-free, add explicit bounds guards or use `math.checkedAdd`/`checkedSub`/`checkedMul` (returning `(T res, bool overflow)`, always `(0, true)` on overflow). Constant-time `secret` unsigned arithmetic lives in `<ct>` (Clause 16.7).
- **Compile-Time Size/Alignment (`sizeof(T)`, `alignof(T)`):** Evaluate to `const usize` (`sizeof(i32) == 4`, `sizeof(E) == 4`). Permitted for all first-class types (non-`void` fundamentals, `enum`, `bitset[N]`, `T?`, `struct`, `[N]T`); ill-formed for `void`, `box`, or second-class types.

### 8.3 Chained and Element-Wise Comparisons

- **Chained Comparisons:** Monotonic ascending (`<`, `<=`) or descending (`>`, `>=`) chains such as `a < b < c` (mixing directions unparenthesized is ill-formed) evaluate as `(a < b) && (b < c)` in both contracts and expressions, evaluating `b` once.
- **Element-Wise Array Comparisons:** Scalar-vs-1D-array chains (e.g., `0 < arr < 100`) test every element. The array must be a 1D `[N]T` of integer or `char` elements (`[N][M]T`, `view[T]`, `f32`/`f64`, `struct`, `enum`, `bool`, `T?` are ill-formed), with at most one array operand per chain. **Only untyped compile-time integer literals** (e.g., `-1 < ui8Arr < 300`) compare in mathematical `ℤ` without truncation (widened in `QF_BV` per Clause 11.5(3)); typed `const` integers compare as their declared type. Permitted in `require:`, `ensure:`, package-private field invariants, `const require:` (on `const` 1D integer/`char` arrays), and `if` conditions (lowered to an `O(N)` loop; array-smashing VRA; `O(1)` per element write `this.arr[i] = val` on invariant fields; `O(N)` on whole-array assignment `this.arr = other` and runtime checks under `--hardened-checks` / `--mode=lib`). Scalar-vs-scalar always uses scalar comparison.

---

## 9. Statements and Control Flow

### 9.1 Selection Statements

- `if` and `else` follow C/Go semantics (unparenthesized top-level `composite_lit` operands in `if`, `switch`, and `for` header expressions are prohibited to avoid ambiguity with the block-opening `{`, Annex C.5). When an `if` condition is a compile-time `const bool` expression (Clause 7.5, e.g., `if metal.HAS_MMU { ... }`, `if metal.HAS_ATOMIC_64 { ... }`, `if metal.HAS_MMIO_64 { ... }`), the compiler evaluates it at compile time and skips semantic, capability, and VRA checking of the statically untaken branch (requiring only syntactic validity), enabling portable multi-architecture code without a preprocessor.
- `switch` operates on integer, `char`, `bool`, and `enum` operands with compile-time constant `case` expressions, and does **not** perform implicit fallthrough between cases. Each `case` and `default` clause introduces an implicit lexical block (as in Go), scoping both local variable declarations and `defer` statements to that branch with zero runtime flags. When switching on an `enum` value, the `switch` shall be **exhaustive**:
  - For **user-defined (closed) `enum`s**, the `switch` shall handle every declared enumerator or provide a `default` branch (ill-formed otherwise); if no explicit `default` branch is written, conforming backends emit a defensive trap path on invalid discriminant values under `--hardened-checks` (see [BACKEND_C17.md](targets/c17/BACKEND_C17.md) Section 7).
  - For **open standard library `enum`s** (e.g., `io.Err`, `conv.Err`, `metal.Err`, Clauses 6.4.2 and 16.0(4)), as well as **integer** and **`char`** tags, a `switch` **shall** include an explicit `default:` branch.

### 9.2 Iteration Statements

1. **Bounded Loop (`for`):** Go `for` syntax: 3-clause, condition-only, and `range` (`for k := range c`, `for _, x := range c`, `for k, x := range c` over arrays, `view[T]`, `vec[T]`, and `slot[T]`, skipping vacant slots; on inline `[N]BoxType` fields inside a `box`, only index-only `for k := range boxArr` is allowed because `box` is non-copyable). `x` is a **value copy** (for `[N](secret T)`/`view[secret T]`, a `secret` local wiped each iteration). `k` is `usize` for arrays/`view[T]`/`vec[T]` and `slot[T].Handle` for `slot[T]`. Single-variable `for i := range a..b` (two-variable form is ill-formed) evaluates `a` and `b` once, infers `i32` for untyped literals or the common widened type (Clause 6.6.1(1)), and steps `+1` (`a <= b`) or `-1` (`a > b`). Range induction variables `i`/`k` are implicitly `immut`. Non-`range` `for` loops shall have VRA-proved termination (ill-formed otherwise); portability baseline accepts an integer loop-variant over locals, `.len`, and constants advancing strictly monotonically along every back-edge (including `continue`) toward a VRA-proved bound under: (a) single-variable monotonic step (`++`/`--`/`+= k`/`-= k`, constant `k > 0`, unmodified bound, no contradicting write), or (b) midpoint binary-search narrowing (`lo = m + 1` or `hi = m`, `m = lo + (hi - lo) / k` or `lo + diff / k`, Clause 11.1). VRA tracks integer DBM constraints (`x - y <= c`) over locals, immutable `.len` (`0 <= v.len <= SIZE_MAX / sizeof(T)`; not `vec.len()`/`slot.capacity()`), and constants.
2. **Infinite Loop (`loop`), Stream Range, and `service` Calls:** `loop` and `for pkt := range str` are permitted only in `main`, `service` functions, and `stream[T, N]` producer functions (Clause 13.1). `service` calls (Clause 10.4) are permitted exclusively directly from `main` (nested `service`-to-`service` calls and `service` in `--metal` builds are ill-formed).
3. **Iteration Lock:** During `for ... range c` (`[N]T`, `view[T]`, `vec[T]`, `slot[T]`), structural mutators (`.push`, `.pop`, `.reserve`, `.insert`, `.remove`, `.clear`) on `c` and passing `c` (or any `box` containing `c`, including mutable `this`) as a mutable argument are ill-formed; in-place element writes (`arr[k] = val`, `v[k] = val`, `v.set(k, val)`, `s[k] = val`, `s.set(k, val)`) are permitted.

### 9.3 Jump and Deferral Statements

- `break` and `continue` follow C/Go semantics: `break` exits the innermost enclosing `for`, `loop`, or `switch` (never an outer loop when inside a `switch`), while `continue` advances the innermost enclosing `for` or `loop`. A `for`, `for ... range`, or `loop` statement may be prefixed with a label (`label: for ... { ... }`); `break label` exits the named enclosing loop and `continue label` advances the named enclosing loop, executing all active intermediate scope-exit actions (`defer`s, local drops, `secret` wipes) in reverse declaration order before transferring control. Duplicate active loop labels, unknown labels, and jumps crossing a `defer` boundary are ill-formed.
- `try expr` is error-propagation syntax sugar for calls returning an error enum `E` (containing an `OK` enumerator) as their sole or final return value: if `expr` yields `E` (or `(T1, ..., Tn, E)`), the enclosing function or method shall have the exact same enum `E` as its final return type (no implicit conversions). When the returned error differs from `E.OK`, active scope-exit actions (`defer`s, `ensure`, `secret` wipes) run and the enclosing function returns `err` (with zero values for any preceding return slots); otherwise `try expr` yields the non-error value(s) (or `void` if `expr` returns only `E`). Using `try` inside `defer`, `require:`, `ensure:`, `const require:`, package-private field invariants, the right-hand side of short-circuit `&&`/`||`, `else if` conditions, or `for` loop conditions is statically ill-formed.
- `defer` schedules a call/expression, assignment, `++`/`--`, or `{ ... }` block on normal exit of its **enclosing lexical block** (`{ ... }`, or an implicit `switch` `case`/`default` block, Clause 9.1). All block-scoped cleanups (`defer`, borrow ends, Karex frees, `stream[T, N]` close+joins, `secret` wipes, `<metal>` `.with` guards) share a **single LIFO scope-exit stack** (exact reverse declaration order; zero runtime flags). Thus a `defer` sees only bindings declared *before* it. Bodies are verified (narrowing, VRA, bounds, Borrow-Freeze, Iteration Lock) against every normal exit edge (`fallthrough`, `break`, `continue`, `return`) of their enclosing block. `return`, outward `break`/`continue`, and stream send (`str <- ...`) inside a `defer` are ill-formed; `defer` inside a `struct` constructor is **ill-formed**. On `return`, return expressions evaluate first, then active cleanups run innermost-outward, then `ensure`/invariants verify (statically; dynamically under `--hardened-checks`). Non-`void` deferred calls must discard their return (`defer _ = f.close()`, Clause 7.3). Allowed inside loop bodies, running on every loop-body exit with statically bounded active count.
- `return` may return:
    - A single expression (`return expr`);
    - Multiple values via braced list syntax: `return {A, B}` (containing at least two expressions; single-value returns use `return expr`);
    - Named return values declared in the function signature via bare `return`. In a named-return function, `return expr` (or `return {A, B}`) is also permitted and binds the expression(s) to the named return variable(s) for `ensure` checking and Clause 7.3 usage tracking.

---

## 10. Functions, Methods, and Recursion

### 10.1 Function Declarations and Overloading

- Function overloading is prohibited. Every function within a scope shall have a unique name.
- Functions may return multiple values using parenthesized return lists, which shall be either **all-named** or **all-unnamed** (mixing named and unnamed return items in the same signature is ill-formed, matching Go):

```karsis
(f32 sum, f32 difference) sumAndDiff[usize N](immut Arbitrary[N]* arb)
```

- Multi-return function calls are permitted exclusively as the right-hand side of a multi-target short declaration (`a, b := f()`), a multi-target assignment (`a, b = f()`), or a directly matching `return f()` statement; using a multi-return call in any other expression context (e.g., `g(f())` or `return {f(), 0}`) is ill-formed.
- If a function declares an `ensure` contract, its return values shall be named.
- Named return variables are not implicitly zero-initialized on entry; the compiler shall statically verify **definite assignment** of every named return variable before it is read and along every normal exit path before a bare `return` (ill-formed otherwise), **except** for a stream producer's named `stream[T, N]` return variable (Clause 13.1), which is pre-initialized on entry by the runtime and **implicitly closed via `str.close()` on normal exit** if not already closed (explicit `str.close()` before `return` remains optional for early close). Invoking a `noreturn` standard library terminator (`os.exit`, `metal.halt`) terminates control flow along that path, satisfying definite-return and definite-assignment requirements without a trailing `return`.

### 10.2 Methods and Constructors

- A `struct` may declare at most one constructor, bearing the name of the type (`box`es do not declare user constructors, Clause 6.4.4). Compile-time parameters `[...]` are declared on the `struct`/`box` header and are in scope within the constructor and methods without redeclaration. Constructors do not specify a return type and do not require a `return` statement. A constructor shall statically ensure **definite assignment** of every data member of `this` along every normal exit path: reads, `&` address-taking, sub-slicing (`this.<arr>[lo:hi]`), method calls on `this.<field>` (e.g., `this.<field>.m()`), and partial subobject writes (e.g., `this.<arr>[i] = v`, `this.<subStruct>.f = v`) on `this.<field>` before whole-field definite assignment of `this.<field>` are ill-formed, and **any** whole-`this` use (`this.<method>()`, `&this`, or passing/copying `this` as a value or argument) before all fields of `this` are definitely assigned is ill-formed.
- Methods access the receiver instance via `this`, which is a non-reassignable lvalue of type `Self` (or `immut Self` in `immut` methods). By default, `this` is mutable; placing `immut` after the parameter list (e.g., `f32 sumReturn() immut`) makes `this` read-only (`immut`). In `struct` methods, `&this` yields `Self*` (or `immut Self*`) and value-position `this` copies `Self`; in `box` methods, `&this` is ill-formed (as `BoxName*` is prohibited per Clause 6.3(1)) and `this` may be passed directly to `BoxName` or `immut BoxName` parameters (subject to Clause 8.1 no-aliasing). Methods may declare additional method-level `[...]` compile-time parameters beyond those of their enclosing `struct` or `box` (except when satisfying an `interface` method, Clause 6.4.3).

### 10.3 Prohibition of Recursion

Direct and mutual recursion are **prohibited** on **both**: (1) the uninstantiated symbol/generic call graph (direct, mutual, generic `[...]`, and `defer`-body edges; skips statically untaken `if const_bool` branches per Clause 9.1, while keeping generic-dependent branches — prevents `boom[N + 1]()` and `countdown[N - 1]()`); and (2) the **monomorphized** call graph (adding resolved `interface`-dispatch edges `I.m -> S.m` and `defer`-body edges only for concrete instantiated types, avoiding false cycles across unrelated implementors). Both graphs shall be **DAG**s, guaranteeing terminating compilation and statically bounded stack depth. Likewise, uninstantiated and instantiated `struct`/`box` **containment graphs** (fields/elements including `[N]T`, `T?`, nested `box`, `[N]BoxType`; excluding borrowed `T*`/`view[T]` inside `box`es) shall be DAGs (prohibiting `struct Node[N] { Node[N - 1] next }` or `struct Wrap[T] { Wrap[[2]T] inner }`).

### 10.4 Entry Point and Service Functions

- `main` is the program entry point, declared with signature `i32 main()` or `void main()` (command-line arguments are accessed via `<os>` `os.argc()` / `os.argv()`, Clause 16.9; `void main()` returns exit code `0` to the host OS). Before `main` exits normally, all active streams are closed and any remaining spawned producers are joined.
- `service` marks a long-running top-level free function allowed to use `loop` and `for pkt := range str`. `service` on `struct`/`box` methods, `stream[T, N]` producers, or in `--metal` builds (Clause 15.5) is **ill-formed**. Calling a `service` is permitted **exclusively from `main`** (nested `service`-to-`service`, ordinary-function, and producer calls are **ill-formed**). On normal return, inbound `stream[T, N]` arguments remain owned by `main` and close+join at scope exit. *(`service` cannot accept/return `containsSecret(T)` types, and `main` may not hold live `containsSecret(T)` locals/temporaries across a `service` call, Clause 7.5. `--metal` scheduling uses `<metal>` `Context`/`initContext`/`switchContext`/`ThreadPool`, Clause 16.8.5.)*

### 10.5 Error Handling

Karsis does not define a built-in `error` type. Recoverable application-level errors are represented using scoped `enum` types, typically returned alongside results via multiple return values. Contract violations are handled separately by the fail-fast runtime trap mechanism (Clause 11.4).

---

## 11. Contracts and Value Range Analysis (VRA)

### 11.1 Value Range Analysis Model

Conforming implementations shall perform static Value Range Analysis using **Interval + Congruence (Strided Interval) Analysis** with **integer-only Difference-Bound Constraints** (`x - y <= c`, weights in mathematical `ℤ` over locals, `.len`, and constants; floats excluded from DBM to avoid `±Inf`/`NaN` and rounding unsoundness), exact transitive closure for small DBMs (≥32 distinct nodes), symmetric branch refinement across `&&`, `||` (joining branch states), `!` (De Morgan), and `==`/`!=` (`[0, hi]` with `x != 0` → `[1, hi]`), explicit lossless cast range checks including untyped literals (`i32(10000000000)` rejected), and a **sound midpoint transfer rule**: when DBM proves `lo < hi`, constant `k >= 2` (seeing through `const k`, including mixed-width widened per Clause 6.6.1(1), and local `diff := hi - lo`), and `hi - lo` cannot overflow (automatic for unsigned; for signed, requires `lo >= 0` or `hi.max - lo.min <= MAX_T` in `ℤ`), fused `m = lo + (hi - lo) / k` (with `lo`/`hi` unmodified in SSA) discharges the outer `+` overflow check and emits `lo - m <= 0` and `m - hi <= -1`.

Implementations shall also support:
- **(a) Additive DBM & Arithmetic Rules:** single-step edges for `y = x + c` / `y = x - c` (constant `c`), emitting `y - x <= c` and `x - y <= -c` (matching `arr[off:off+n]`/`arr[base:base+c]`); additive-offset refinement/queries on both sides of `<`, `<=`, `>`, `>=`, `==` (e.g., `x + c op y + d`, discharging `off + 4 <= buf.len` from `off + 8 <= buf.len`); closure-preserving DBM shifts on overflow-free `i++`/`i--`/`i += c`/`i -= c`; division monotonicity (`y = x / k` emits `y - x <= 0` for `x >= 0`, constant `k >= 1`); unary `-` congruence (`-(r mod m) ≡ -r mod m`); and negated chained comparisons (`!(a op1 b op2 c)` joining negated pairs).
- **(b) Intra-procedural `this.<field>` tracking:** scalar/integer/`bool` fields tracked like locals across branches/assignments; widened/havoced on whole-`this` write or non-`immut` call.
- **(c) `<math>` symbolic transfers (integer only):** `math.clamp(x, lo, hi)` → `[lo.min, hi.max]` and `lo <= res <= hi`; `math.min(a, b)` → `[min(a.min, b.min), min(a.max, b.max)]`, `res <= a`, `res <= b`; `math.max(a, b)` → `[max(a.min, b.min), max(a.max, b.max)]`, `a <= res`, `b <= res`.
- **(d) Constructor `require:` narrowing:** identical to functions/methods.
- **(e) Element-range envelopes:** tight `[min, max]` over leaf elements for `const` and literal arrays (including nested `[M][N]T`).
- **(f) Inline `ensure:` bounds on `CallExpr` arguments:** single named scalar `ensure:` postconditions evaluated in a temporary state seeded with argument intervals.
- **(g) Package-private inferred return summaries:** because recursion is prohibited (Clause 10.3), the checker may compute bottom-up scalar return intervals for **package-private** functions/methods omitting `ensure:` (optionally shown via `--show-inferred`). `pub` functions and `interface` methods never expose inferred summaries; explicit `ensure:` always supersedes inference.
- **(h) `switch` arm refinement:** non-`secret` `case c1, c2, ...` joins `tag == ci`; `default` refines `tag != ci` for seen constant cases.
- **(i) Sub-slice / view-copy `.len` DBM edges:** `v.len == target.len` (`target[:]`), `v.len == hi` and `v.len <= target.len` (`target[:hi]`/`target[0:hi]`), `v.len <= target.len` (`lo >= 0`), and `v.len == other.len` (view copies).
- **(j) `for i := range lo..hi` DBM edges:** `lo <= i` and `i <= hi` when `lo <= hi` is proved.

For truncated-toward-zero remainder (`%`, `(-3) % 4 == -3`), VRA proves `x % m == r` from congruence only when constant `m != 0`, `x ≡ r (mod |m|)` (with `|m|` in `ℤ` so `m == MIN_T` cannot overflow), and either `0 < r < |m|` with `x >= 0`, `-|m| < r < 0` with `x <= 0`, or `r == 0`. Assuming `x % m == r` (constant `m > 0`) refines to `⊥` if `r < 0` or `r >= m`; otherwise refines `x >= r` (if `r > 0`) and always `x ≡ r (mod m)`. In the `else` branch of `if x % m == 0` (`m > 0`), VRA refines `x >= 1` when `x >= 0`.

Arrays use sound element-summary (array-smashing) joined with declared element-wise invariants, with widening/narrowing at loop headers (and widening root `r` on return from a mutable-borrow call, Clause 8.1). `bool` models as `[0, 1]`; `bitset[N]` as `[0, 2^N - 1]` for `N <= 64` (opaque for `N > 64` except `==`/`!=` against `bitset[N]{}`); `enum` as its discriminant integers; `T?` as `maybe_nil` paired with payload Interval + Congruence + DBM state.

For **guarded `nil` disjunctions** — canonical order `x == nil || P(x)` only (flipped `nil == x || P(x)` is not matched) — `P(x)` shall contain no nested `||` and reference only `{x, constants, .len, snapshotted scalar params}` (`.len` on `x` or another visible binding/param; snapshotted params are first-class scalar value params passed as plain identifiers or `.len`, otherwise dropped from `ensure:` propagation while `require:` checks evaluate against caller expressions directly). Parenthesize `&&` inside `P(x)` (`x == nil || (0 <= x && x < arr.len)`), since `,`/`;` separate top-level clauses and never bind inside `||`. For `([N]T)?`, only `.len` or Clause 8.3 element-wise comparisons are allowed. `P(x)` is recovered whenever `x != nil` is proved (`else` of `if x == nil`, after `if x == nil { return }` or `if x == nil || !P(x) { return }`, RHS of `x != nil && P(x)`) and copy-propagates on `y := x`. By contrast, the `else` of `if x == nil || P(x)` proves `x != nil && !P(x)`. Reassigning `x` (or mutating a referenced mutable scalar param in a callee) clears `P(x)` unless the new value proves it. Discharging `x == nil || P(x)` case-splits on `x == nil` vs `x != nil` and verifies `P(x)` on the payload. Struct fields do **not** auto-narrow (copy to a local first, Clause 6.2(4)).

Top-level `const require:` assertions run as a single package-wide DAG phase in `ℤ` (they do not narrow domains or prove fixed-width overflow). `f32` and `f64` are **excluded** from VRA and contracts (use `math.tryToI64`, Clause 16.5.2). VRA is used to:

1. Verify `require` preconditions at every call site (function boundaries);
2. Verify `ensure` postconditions and package-private field invariants;
3. Prove termination of `for` loops (call-graph recursion is prohibited per Clause 10.3);
4. Prove `[N]T` / `view[T]` bounds, integer non-zero divisors, and non-`nil` status before `T(x)` or narrowed access;
5. Prove non-`secret` integer arithmetic overflow/underflow freedom (Clause 8.2).

### 11.2 Contract Syntax

Contracts may be written in either single-line comma-separated form or block form:

```karsis
// Single-line form
require: -200 < X < 200, X % 4 == 0;

// Block form
require: {
    -200 < X < 200
    X % 4 == 0
}
```

- Contract predicates (`require:`, `ensure:`, field invariants) shall be **pure expressions** (no user function/method calls or `declassify(...)`). Integer arithmetic inside them shall be statically proved overflow-free left-to-right under preceding predicates (all prolog `require:` clauses assumed during every `ensure:` well-definedness/overflow check). Floats (`f32`/`f64`), `this.<field>`, and dereferencing mutable or `immut` `T*`/`view[T]` contents are prohibited in `require:`/`ensure:`. General `||` is prohibited except top-level guarded `nil` (`x == nil || P(x)`, no nested `||`); `const require:` allows any pure `const bool` expression including `||`. Element-wise array comparisons (`0 < arr < 100`) are allowed on 1D integer/`char` `[N]T` in `require:`, `ensure:`, invariants, and `const require:` (Clause 8.3); array congruences (`arr % 4 == 0`) are ill-formed. Supported predicates: inequalities, scalar congruences, chained comparisons, `nil` checks, booleans (`b`, `!b`, `b == true`/`false`), and `enum` `==`/`!=`. `,`, `;`, and `&&` are equivalent conjunctions (newlines also separate in block form, Annex C.3), but `,`/`;` always separate **top-level** clauses and never bind inside `||` (parenthesize `&&` inside guarded-`nil` `P(x)`).
- `require` and `ensure` appear exclusively in the prolog of a function/method/constructor body (or `interface` method signature).
- `require`: caller preconditions referencing value params, `const` bindings, by-value `struct` `pub` fields, and immutable properties (`.len`, `T.min`/`T.max`, Clause 6.1). In guarded-`nil` `x == nil || P(x)`, `P(x)` references only `{x, constants, .len, snapshotted scalar params}` (Clause 11.1), imposing no implicit `immut` constraint on other params.
- `ensure`: return postconditions referencing named returns, value params, `const` bindings, by-value `struct` `pub` fields, and immutable properties (`.len`, `T.min`/`T.max`). `void` functions and constructors vacuously satisfy Clause 10.1's named-return rule. Referenced first-class value params are implicitly `immut` inside the body; referencing a `view[T]`/`box`'s immutable `.len` does not make viewed elements `immut`.
- **Compile-Time Assertions (`const require:`):** Allowed at top level, inside `struct`/`box` bodies (checked eagerly at instantiation), in contract prologs, and inside bodies (including `if const_bool`, Annex C.5; lazy per-method on generic types). Evaluated at compile time in arbitrary-precision `ℤ` with truncated-toward-zero `/` and `%` (so cannot prove fixed-width overflow; typed `const` declarations remain range-checked in their target type) and any pure `const bool` expression (including `||`, excluding `declassify(...)`). Top-level assertions run as a package-wide DAG phase before body verification (Clause 11.1); generic assertions check post-monomorphization.
- **Field Invariants:** Declared with `:` on package-private owned scalar fields (integer, `char`, `bool`, `enum`, `bitset[N]`, or `T?` over them — `T?` allows guarded-`nil` predicates) or 1D integer/`char` `[N]T` fields of a `struct`/`box` (prohibited on `struct` fields and borrowed `T*`/`view[T]` `box` members). Must be a **single-field predicate** referencing only the field, constants, and enclosing `[...]` params (1D `[N]T` invariants must be element-wise relational per Clause 8.3; explicit indexing like `arr[k]` is prohibited for `O(1)` element-write checks). Established by the constructor (or package-internal literal for constructorless types, Clause 6.4.1) and proved by VRA (and runtime-checked under `--hardened-checks`, `O(1)` per element write `this.arr[i] = val`) at every assignment/mutation. Taking `&this.field`, `&s.field`, `&this.array[i]`, or slicing `this.array[lo:hi]` on an invariant-bearing package-private field yields **`immut T*`** / **`immut view[T]`**.

### 11.3 Interface Contracts and Liskov Substitution Principle

When a concrete type implements an `interface`:

- The concrete method's `require` preconditions shall be no stronger (i.e., equal or weaker) than the interface method's `require` preconditions (i.e., `Iface.require => Concrete.require`, under positional parameter alpha-renaming between the interface and concrete signatures, matching canonical types per Clause 6.4.3). An omitted `require:` or `ensure:` clause is treated as `true`.
- The concrete method's `ensure` postconditions shall satisfy `(Iface.require && Concrete.ensure) => Iface.ensure` (with positional parameter/return alpha-renaming between the interface and concrete signatures; generic `struct` concrete methods are checked upon monomorphization against each instantiated `interface` method signature).
- Parameter mutability (`immut` vs. mutable on `T*`, `view[T]`, `box`, `vec[T]`, `slot[T]`; top-level `immut` on pass-by-value parameters is ignored for signature matching, so a concrete method may freely declare or omit top-level `immut` on a by-value parameter) and variadic parameter status (`T...`) shall match identically between the interface and concrete method signatures. If the interface method has an `immut` receiver (`this`), the concrete method shall also have an `immut` receiver; if the interface method has a mutable receiver, the concrete method may have either a mutable or `immut` receiver.
- If the compiler cannot statically prove these contract relationships via Value Range Analysis (VRA), the program is ill-formed.

### 11.4 Runtime Verification and Fail-Fast Trap Model

Contracts are statically verified by VRA. When **`--hardened-checks`** is enabled (Clause 15.5, default off), conforming implementations shall additionally emit runtime contract checks guarded against optimizer elimination (to guard against transient hardware faults such as bit-flips or memory corruption; see [BACKEND_C17.md](targets/c17/BACKEND_C17.md) Section 7). (External boundary checks and `slot[T]`/`vec[T]` runtime bounds checks remain always enabled regardless of `--hardened-checks`.)

Karsis does **not** perform in-process `service` fault recovery or restart on runtime contract failure. Runtime contract failure follows a **fail-fast scrub-and-trap** protocol:

1. Any unexecuted `defer` statements are **not** executed during a runtime contract failure, as program state may be corrupted.
2. On a hosted task (or inside a `stream[T, N]` producer), the runtime wipes all active `secret` stack wipe nodes, scrubs the active stack frame range and registers, and terminates immediately (trap/abort). External supervision (e.g., OS process manager or container orchestrator) is responsible for restarting a terminated process if desired.
3. On freestanding `--metal` builds, runtime contract faults wipe the core's `secret` nodes and frames and halt immediately via trap / `metal.halt()`.

### 11.5 Static Verifier (VRA)

Karsis uses a single built-in, deterministic **Value Range Analysis (VRA)** verifier with zero external solver dependencies (Interval + Strided-Interval + DBM; widen after 2 iterations, cap 8 passes, up to 2 narrowing passes, plus monotonic and midpoint `lo + (hi - lo) / k` loop-variant templates). Unconverged loops widen changing entries to `Top` (or fail soundly). There is no optional SMT backend: every conforming Karsis program must be provable by VRA alone so libraries and applications remain portable without external solvers.

---

## 12. Memory Model and Representation

### 12.1 Absence of Heap Allocation

In Standard Mode (`.krs`), no heap allocation occurs. All objects reside in static storage or on the call stack (or equivalent non-heap frames on managed targets).

### 12.2 `nil` Representation

For every nullable type `T?`, validity (`nil` vs. present) is encoded explicitly and separately from the payload value (no niche encoding and no implicit bitsets), separating the validity flag from data fields under hardware bit-flips and ensuring `sizeof`/`alignof` availability for all `T?` types. Constructing a `nil` value initializes both the payload and validity flag (and any padding bytes on ABI/secret boundaries) to zero. *(For exact C17 `KARSIS_OPT_<canon(T)>` struct layout and `<canonical>` mangling grammar, see [BACKEND_C17.md](targets/c17/BACKEND_C17.md) Sections 3.2 and 4.2.)*

### 12.3 Deterministic Struct and Array Layout

All `struct` fields are laid out in exact **declaration order** (implementations shall **not** automatically reorder `struct` fields). Fixed-size `struct` arrays `[N]S` remain contiguous AoS (preserving uniform layout and pointer semantics across all functions). *(For exact C17 alignment and padding-zeroization rules, see [BACKEND_C17.md](targets/c17/BACKEND_C17.md) Sections 4.1–4.2.)*

### 12.4 Tiled Containers (`tiled`) and Cold Fields (`cold`)

For cache- and SIMD-friendly data-oriented layout without sacrificing struct syntax, the **`tiled`** layout modifier may prefix `[N]S`, `vec[S]`, or `slot[S]` (e.g., `tiled [1024]Particle`, `tiled vec[Entity]`, `tiled slot[Entity]`). Individual `struct` fields may be marked **`cold`** (e.g., `cold i32 debugId`).

- **Element restrictions:** `S` shall be a flat `struct` with no `secret` fields and no `tiled`, `vec`, `slot`, `stream`, `view`, pointer, `box`, or `interface` fields.
- **No element pointers or views:** Taking the address of a tiled element (`&items[i]`) or its field (`&items[i].x`), implicit `[N]S` → `view[S]` coercion, and exporting raw `tiled` containers across `--lib` C ABI boundaries are ill-formed.
- **Target semantics:** On C17, `tiled` lowers containers to AoSoA chunks of width `W = 8` (`hot[idx >> 3].field[idx & 7u]`), splitting any `cold` fields into a separate parallel `cold[idx]` array outside the hot chunks. Higher-level backends such as TypeScript may transparently ignore `tiled` and `cold` with identical observable semantics.

---

## 13. Concurrency and Streams

### 13.1 `stream[T, N]` Semantics

`stream[T, N]` is a second-class, indivisible, non-copyable **concurrent** channel that transmits fixed-size packets of `N` elements of first-class type `T` (`[N]T`, with `N > 0`; `containsSecret(T)` shall be `false`, Clause 7.5). `stream[T, N]` is **ill-formed** in freestanding `--metal` builds (where bare-metal scheduling is built in pure Karsis on `<metal>`'s `Context`/`initContext`/`switchContext` and `ThreadPool` primitives, Clause 16.8.5). OS descriptor handle types (`fs.File`, `fs.Dir`, `net.TcpConn`, `net.TcpListener`, `net.UdpSocket`) shall not be used as `stream[T, N]` element types or user-defined producer value parameters (preventing cross-task FD ownership races; the implementation-provided stdlib stream adapters `fs.readStream` and `net.readStream` in Clauses 16.2.2 and 16.10.2 transfer ownership internally).

**Concurrency, Not Necessarily Parallelism:** `stream` and `service` define **concurrent** execution semantics — **parallelism is not required**. Conforming backends may realize concurrent producer execution using OS threads (e.g., `pthread`/`CreateThread` in [BACKEND_C17.md](targets/c17/BACKEND_C17.md) Section 9.1), `async`/generators, green threads, or cooperative state machines, provided all synchronization, structured-concurrency, cancellation, and fault-isolation contracts below are upheld.

1. **Directional Roles and Split Ownership:**
    - A free function returning `stream[T, N]` is the **producer**; its return list shall be **exactly one** named `stream[T, N]` (multi-return producers, `service` producers, and `struct`/`box` methods returning `stream[T, N]` are ill-formed).
    - A function taking `stream[T, N]` is the **consumer**.
    - The channel splits into unique, non-copyable endpoints: write endpoint (producer) and read endpoint (caller → consumer). Neither can be copied, stored in a `box` (Clause 6.4.4), or reassigned (`s = prodB()` is ill-formed). Passing `s` consumes it via affine move (subsequent use or moving an outer-scope `s` inside a loop is ill-formed). **Except for `service` calls** (where `main` retains close+join ownership across restarts while `s` is statically unusable after the call), **affine move transfers sole close+join ownership to the callee** after the callee's `require:` checks pass synchronously in the caller. Unmoved streams close+join LIFO on scope exit (downstream before upstream).
2. **Concurrent Execution, Buffering, and Static Bounds:**
    - Calling a producer checks `require:` synchronously in the **caller** (before affine-move transfer of inbound streams), copies by-value args and staged streams into channel-owned state, spawns a concurrent unit, and returns the read endpoint. On spawn failure, the caller closes+joins staged inbound streams (and for `fs.readStream`/`net.readStream`, closes the descriptor, advances its generation, and clears `BUSY`) before faulting.
    - **Non-Recursive Producers:** Producers shall not be directly or mutually recursive.
    - **Producer Parameters:** Prohibited: `T*`, `view[T]`, `box`, `containsSecret(T)` (Clause 7.5), and OS handles (except stdlib adapters). Permitted: non-`secret` first-class values and inbound `stream[T, N]` read endpoints.
    - Fixed buffer capacity of **1 packet** (`[N]T`). `str <- arr` blocks/suspends when full; `for ... range` blocks/suspends when empty until a packet arrives or the stream closes.
    - **Concurrency Cap (`--max-streams`):** Static cap (Clause 15.5) checked against worst-case simultaneously live producers over the monomorphized call graph (producer calls inside `loop` reclaim per iteration).
    - Packet send synchronizes-with receive; `write_closed`/`read_closed` transitions synchronize release-acquire.
    - **Structured Concurrency (Close & Join):** On read-endpoint scope exit (normal, `return`, or `break`), the runtime closes the read endpoint (triggering producer orphan cancellation) and **joins** the producer before releasing channel state (both operations are **idempotent**); **the joining caller** releases the concurrency slot **after** `join` completes.
3. **Producer Operations, Orphan Prevention, and Faults:**
    - Send: `str <- arr` (`arr` of type `[N]T`).
    - Normal exit **implicitly calls `str.close()`** if not already closed (explicit early close remains allowed).
    - **Orphan Prevention & Cancellation:** Closing/dropping the read endpoint immediately marks the write endpoint closed. Blocked/subsequent `str <- arr`, inbound `for pkt := range s`, `time.sleep`, and **pollable I/O** (`<net>`, `fs.readStream`/`net.readStream`/`io.readStream`, TTY/pipe `<io>`) observe cancellation promptly (non-pollable regular-file syscalls like reads, `fs.open`, `fs.stat`, `fs.rename` are **best-effort / OS-bounded**). On closure, the producer wipes `secret` state, closes+joins owned inbound streams, closes its write endpoint and OS descriptors, frees Karex memory, and exits cleanly (no cross-frame `defer`s or `service` restarts). Cooperative polling via `str.isClosed()` is permitted.
    - **Producer Contract Faults:** Each producer is its own termination boundary: on fault, it cleans up all owned resources (wipe `secret`, free Karex, close OS descriptors, close+join owned write and inbound read endpoints) and terminates without cross-task unwinding.
4. **Consumer Operations and Restart Semantics:**
    - Consumers iterate via `for pkt := range str` (or `for _ := range str`), permitted in `main`, `service`, and producer functions (Clause 9.2(2)). Pending packets in the 1-packet slot drain before loop exit after `str.close()`.
    - `continue` advances to the next packet; `break` exits and immediately closes the read endpoint (idempotent with scope-exit close+join).
    - On `service` restart after a runtime fault (Clause 11.4), only streams **created by** that `service` close; inbound `stream[T, N]` parameters remain owned by the caller and stay open (already-closed streams exit `for pkt := range str` cleanly). Passing a `service`'s inbound `stream[T, N]` parameter into **any** callee inside that `service` is ill-formed.

```karsis
(stream[u8, 64] str) tx() {
    [64]u8 arr = [64]u8{}
    // ...
    str <- arr
    str.close() // Optional; implicit on normal exit
    return
}

service void rx(stream[u8, 64] str) {
    for pkt := range str {
        _ = pkt // Processes each [64]u8 packet until stream closes
    }
}
```

---

## 14. Karex Mode (`.krx`)

Karex mode enables controlled dynamic heap storage exclusively through `vec[T]` and `slot[T]`. Both are second-class types whose heap memory is automatically released upon exiting their defining scope (and during contract-failure unwinding).

### 14.1 `vec[T]`

- **Construction:** `v := vec[T]{}` or `v := vec[T]{e1, e2, ...}` (desugars to `v := vec[T]{}; v.reserve(N); _ = v.push(e1); ...`; range-expanded `vec[T]{a..b}` is ill-formed — use `for i := range a..b` with `.push`). `T` shall be first-class (including nullable `U?`) with `!containsSecret(T)` (Clause 7.5).
- **Contiguous Storage & View Borrowing:** AoS contiguous layout (no tombstones/bitsets/AoSoA). `v[lo:hi]` yields a `view[T]`/`immut view[T]`, runtime-checked for `0 <= lo <= hi <= v.len()` (Clause 11.4 trap on failure), under Clause 8.1 Borrow-Freeze (mutable borrow freezes all access to `v`; `immut` borrow freezes mutators).
- **Core Operations:** `.push(val)` → `usize` index; `.pop()` → `T?` (no f64-nesting if `T` is `U?`; `nil` if empty); `.reserve(usize n)` → `void` (ensures capacity `>= n` without changing `.len()`, Clause 11.4 fault on overflow/OOM); `.get(idx)` / `.set(idx, val)` / `v[idx]` (bounds-checked non-addressable value read/write; single-hop `v[i].field = val`, `v[i] += val`, `v[i]++`/`v[i]--` lower as get→modify→set with no address escape; package-private invariant fields stay package-internal with checks per Clause 11.2; mutating methods and sub-slice borrows on `v[idx]` are ill-formed; `immut` methods run on a copy; `v.set(i, v.get(j))`, `v.push(v[0])`, `v[i] += v[j]`, `v[i].field = v[j].field` violate Clause 8.2 sibling-conflict rules — use a temporary); `.tryGet(idx)` → `T?` (no f64-nesting; `nil` if OOB or `nil`, no fault); `.len()` → `usize`; `.capacity()` → `usize`; `.isEmpty()` → `bool`; `.clear()` → `void` (resets `.len()` to `0`, retains capacity).
- **Allocation Failure (OOM):** Check `newCap * sizeof(T)` for `usize` overflow before allocating/growing; overflow or OOM triggers the Clause 11.4 fail-fast trap.
- Element pointers (`&v[i]`) are prohibited; use `v[lo:hi]`.

### 14.2 `slot[T]`

- **Opaque `slot[T].Handle`:** Target-chosen opaque first-class handle returned by `.insert(val)` and yielded by `for h, x := range s`, carrying generation/liveness protection against ABA reuse and cross-instance confusion (`sizeof(slot.Handle)` is target-defined; C17 layout: [BACKEND_C17.md](targets/c17/BACKEND_C17.md) Section 4.2). `slot.Handle{}` is the always-invalid sentinel; supports `==` and `!=`.
- **Construction and Operations:** `s := slot[T]{}` (non-empty literals ill-formed; `T` shall be first-class, non-nullable, `!containsSecret(T)`, Clause 7.5). Each instance has a unique identity (ID/index exhaustion triggers Clause 11.4 fault).
  - `.insert(val)` → `slot.Handle` (reuses vacant slots with incremented generation; saturating slots retire).
  - `s.with(h, elem) { ... }` (also `T* elem`/`immut T* elem`; shorthand binds `immut T*` on `immut slot[T]`, `T*` on mutable `slot[T]`): checks bounds/generation/instance (Clause 11.4 fault if invalid), binds non-escaping pointer for the block, freezing all access to `s` for mutable `T*` or all mutators for `immut T*` (Clause 8.1).
  - `.get(h)` / `.set(h, val)` / `s[h]`: checked non-addressable value-copy read/write (single-hop `s[h].field = val`, `s[h] += val`, `s[h]++`/`s[h]--` lower as get→modify→set; package-private invariant fields stay package-internal per Clause 11.2; mutating methods and sub-slices on `s[h]` are ill-formed; `immut` methods run on a copy; `s[h1] += s[h2]`, `s[h] = s[h] + 1`, `s[h1].field = s[h2].field` violate Clause 8.2 sibling-conflict rules — use a temporary; Clause 11.4 fault on invalid handle).
  - `.tryGet(h)` → `T?` (`nil` if stale/vacant/OOB/mismatched, no fault); `.contains(h)` → `bool`; `.liveCount()` → `usize`; `.isEmpty()` → `bool`; `.capacity()` → `usize` (high-water); `.remove(h)` → `bool` (no fault on invalid); `.clear()` → `void` (marks active slots vacant, increments generation, retires saturating slots, resets `.liveCount()` to `0`, keeps capacity).
- Accessing an element via a stale handle whose generation counter does not match the slot's current generation (or whose slot is vacant) shall trigger a runtime contract fault (Clause 11.4), preventing silent use-after-reuse.
- `slot[T]` is subject to the same second-class, lexical-scope cleanup, and pointer-prohibition rules as `vec[T]`.

---

## 15. Project, Module, and Package Structure

### 15.1 Packages and Imports

Karsis uses a **Go-style directory-based package system** with a single unified `import` mechanism:

- **Packages (`package`):** Every source directory is one **package**. All `.krs` (or `.krx`) files in a directory share one namespace (no duplicate top-level symbols) and access each other's package-private declarations without `import`.
  - Optional leading `package <ident>` (defaults to `main` in single-file mode or directory name in project mode). All files in a directory shall agree on package name.
  - **Package-Private Visibility:** package-private/unannotated top-level declarations and package-private `struct`/`box` members are accessible across the defining package only.
  - **Cross-Package Struct Literals:** Should (for v1.0 stability, must) use named fields (Clause 6.4.1).
- **Unified `import` Directive:** Imports from `std/`, `karsis/code/`, `deps/`, or `karsis/libs/` into the current file:
  - Standard library modules use the `std/` prefix (`import std/io`, `import std/math`, `import std/binary`, …) and bind to their trailing segment qualifier (`io`, `math`, `binary`, …). Optional `as <alias>` overrides the qualifier. Ambiguous paths matching both `karsis/code/` and `karsis/libs/` are ill-formed.
  - **Qualified Access:** Always accessed via package qualifier (`io.print(...)`, `http.listen(...)`).
  - **Non-Transitive:** Exposes only directly declared `pub` items of the imported package.
  - **Acyclic:** Package imports shall form a DAG.
  - **Mode & Capability Isolation:** A directory shall not mix `.krs` and `.krx`. `.krs` packages shall not import `.krx` packages; `.krx` may import both. In `--metal` builds, `.krx` and hosted symbols (`fs.*`, `net.*`, `os.*`, `io.print`/`stdin`/`stdout`, `time.now`/`sleep`/…, and hosted `math` transcendentals unless target-provided) are **ill-formed** — enforced **per symbol** rather than per module so pure types/functions in `std/io` and `std/time` remain usable in `--metal` (Clause 16.0(3)).

### 15.2 Standard Project Directory Layout and Dependency Manifest

```text
project_root/
├── karsis.mod  # Optional package manifest (name, Karsis version, direct dependencies)
├── karsis.lock # Cryptographic lockfile (only when deps/ is non-empty)
├── main.krs    # Executable entry (omit for a library)
├── net/
│   └── http.krs # Subpackage imported via `import "net/http"`
└── deps/       # Optional vendored external packages
```

- **Manifest Format & Supply-Chain Integrity:** `karsis.mod` uses UTF-8 line-oriented directives (`name = "<pkg>"`, `karsis = "<version>"`, and `require <pkg> <version>` lines; `<pkg>` shall be a valid Karsis identifier per Clause 5.2). `karsis.lock` records each vendored package in `deps/<pkg>/` as `<pkg> <version> sha256:<hex>`, computed over the byte-wise UTF-8 lexicographically sorted relative paths (`/`-separated; symlinks inside or at `deps/<pkg>` are rejected) and raw byte contents of all `.krs`/`.krx` files under `deps/<pkg>/` (`"<relpath>\0<len>\0<bytes>"`, `<len>` in decimal ASCII). Toolchains verify all packages in `deps/` against `karsis.lock` prior to compilation, rejecting any mismatched, symlinked, or unverified dependency (when `deps/` is empty or absent, `karsis.lock` is omitted).

### 15.3 Package Entry Points and Build Output

All invocations compile a package starting from a file or directory — there is no separate single-file vs. project mode:

1. **Executable (package defines `main`):** Passing a file (`karsis main.krs`) compiles a 1-file package; passing a directory (`karsis .`) compiles the directory and its imported subpackages under `project_root/`.
2. **Exported Library (no `main`, or `--lib` passed):** Exports non-generic, non-`service`, single-return, non-variadic `pub` items compatible with the backend's foreign ABI. The symbol prefix derives from `karsis.mod`'s `name` (or the directory/file stem if omitted). Entry points emit dynamic **external boundary validation** (pointers/views, disjointness, scalar/`bool`/`enum` validity, `struct` invariants, `require:` preconditions), trapping on violation. *(C17 details: [BACKEND_C17.md](targets/c17/BACKEND_C17.md) Section 5.)*

### 15.4 Interoperability Boundary (One-Way Export)

Karsis supports **one-way interoperability** only: Karsis projects export target-compatible interfaces for consumption by external codebases, but Karsis source code shall not import or call external FFI symbols. All contracts, VRA invariants, and pointer guarantees remain strictly enclosed within Karsis code.

### 15.5 Standard Toolchain Flags

Conforming Karsis compilers and transpilers should support the following standardized command-line flags (for C backend-specific compiler flags such as `-std=gnu17`, `-fno-lto`, `-mno-red-zone`, `--pointer-tags`, and `--c-prefix`, see [BACKEND_C17.md](targets/c17/BACKEND_C17.md) Section 2):

| Flag | Default | Description |
| :--- | :--- | :--- |
| `--target=<triple>` | Host target | Selects the target architecture, endianness, pointer/`usize` width, and ABI (e.g., `x86_64-linux-gnu`, `aarch64-none-elf`, `riscv64-linux-gnu`, `riscv32-none-elf`, `thumbv7em-none-eabihf`). |
| `--metal` | Off | Enables Level 3 bare-metal / kernel mode, permitting `import metal` (Clause 16.8) and the pure subset of `<time>`, and prohibiting `stream[T, N]` (Clause 13.1), `.krx` Karex files, and Level 2 OS modules (`<io>`, `<fs>`, `<os>`, `<net>`). Ill-formed to omit when importing `metal`. |
| `--lib` | Off | Forces exported-library output (Clause 15.3) even if the package defines `main`. |
| `--out-dir=<path>` | `build/` | Directory under which generated artifacts are emitted. |
| `--max-streams=<N>` | `64` | Static simultaneously-live concurrent producer concurrency cap (`N >= 1`) verified against the monomorphized call graph (Clause 13.1(2)). |
| `--max-cpus=<N>` | Target-defined | Static per-CPU array dimension (`1 <= N < UINT32_MAX`, reserving `UINT32_MAX` as the `metal.SpinLock` unlocked sentinel) for `metal.PerCpu[T]` (Clause 16.8.6). |
| `--max-fds=<N>` | Target-defined | Static descriptor table capacity (`N >= 1`) for `<fs>` and `<net>` handles (Clauses 16.2.1, 16.10.1). |
| `--hardened-checks` | Off | Emits optimizer-resistant runtime contract and exhaustive-`switch` checks against hardware bit-flips and memory corruption (Clause 11.4; see [BACKEND_C17.md](targets/c17/BACKEND_C17.md) Section 7). |
| `--self-test=on\|off` | `off` | Emits compile-time ABI assertions and a compact runtime power-on self-test invoked at `main` entry prior to any user code (see [BACKEND_C17.md](targets/c17/BACKEND_C17.md) Section 10). |

---

## 16. Standard Library (`karsis/std/`)

### 16.0 General Provisions

1. **Zero-Heap Guarantee:** All `karsis/std/` modules shall be Standard Mode (`.krs`) with zero heap allocation; variable-length I/O and formatting use caller-provided `view[T]`/`[N]T` buffers. (Non-portable operations like host `getaddrinfo` are excluded; DNS belongs in `karsis/libs/dns` over `<net>`.) Hosted `stream[T, N]` channel state ([BACKEND_C17.md](targets/c17/BACKEND_C17.md) Section 9.1) is the sole runtime-managed exception, freed deterministically on join/unwind.
2. **Module Import and Namespacing:** Imported via `import std/<name>` and accessed through the module qualifier `<name>` (e.g., `import std/io` → `io.println(...)`; Clause 15.1).
3. **Implementation Bridge, Per-Symbol `hosted`, and `.krs` Stdlib:** Despite Clause 15.4, stdlib modules may bridge internally to OS syscalls, math runtime routines, or hardware primitives. In Karsis 0.6, the `hosted` capability gate applies **per symbol** rather than per module—so `import std/io` and `import std/time` are permitted in `--metal` builds when only freestanding types/functions (`io.Reader`, `io.Writer`, `io.Chunk`, `io.Parsed`, `time.Duration`, `time.Deadline`, `time.ns`/`us`/`ms`/`sec`) are used, while OS-backed symbols (`io.print`, `io.stdin`, `time.now`, `time.sleep`, `fs.*`, `net.*`, `os.*`) are rejected at the call site in `--metal`. Backends should keep the intrinsic surface minimal and implement higher-level facilities (`std/conv`/`StrBuf`, `std/slice`, `std/binary`, pure `std/time`, `std/io` adapters/parsers) directly in `.krs`. Bridges shall validate all OS-returned values (e.g., `n <= buf.len`), transparently retry `EINTR`, and guard empty views (`len == 0`).
4. **Error Reporting (`Err`, `OK = 0`, Open Enums):** Recoverable errors are returned as scoped `enum` values alongside results; callers must handle or discard them (`_ = ...`, Clause 7.3), including in `defer`. Every error enum is named `Err` with `OK = 0`:
   - **Hosted (Level 2 — `<io>`, `<fs>`, `<os>`, `<net>`):** share `io.Err` (22 variants, Clause 16.1.1). Invalid paths (empty, embedded NUL, `path.len >= fs.MAX_PATH`) return `io.Err.INVALID_ARG`; operations on stream-exclusive handles return `io.Err.BUSY`.
   - **Freestanding (`<conv>` Level 1, `<metal>` Level 3):** `conv.Err` (Clause 16.4.1) and `metal.Err` (Clause 16.8.1) stay independent of `<io>`.
   - **Open Enum Rule:** `switch` on `io.Err`, `conv.Err`, or `metal.Err` **shall** include an explicit `default:` branch (Clauses 6.4.2, 9.1).
5. **Uniform Parameter Ordering and Return Shapes:**
   - `dst` precedes `src` (copy, transfer, serialize).
   - Input key/value/path precedes output `buf` (query, parse, format).
   - `err`/`ok` is always the final return element.
   - `T?` = absence; `(T?, Err)` = fallible handle/struct; `(T, Err)` = fallible scalar/count (`n` for counts); `(T, bool)` = binary arithmetic/range outcomes.
6. **Locale Independence and UTF-8:** Strictly UTF-8 and locale-independent (decimal `'.'`, booleans `"true"`/`"false"`); no mutable global locale state.


### 16.1 `<io>` — Input and Output *(Level 2 — Hosted)*

The `<io>` module provides synchronous console I/O, stream-based asynchronous I/O, and canonical `Reader`/`Writer` interfaces for zero-overhead composition across libraries.

*(Note: Heterogeneous `printf`-style formatting is intentionally omitted to avoid compiler magic and format-string attack surfaces; callers format into fixed buffers using `<conv>` and output via `io.print` / `io.write`.)*

#### 16.1.1 Types and Interfaces

```karsis
// Single open error enum shared by all Level 2 hosted modules (<io>, <fs>, <os>, <net>)
public enum Err {
    OK = 0,
    END_OF_FILE,
    END_OF_DIR,
    NOT_FOUND,
    PERMISSION_DENIED,
    ALREADY_EXISTS,
    IS_DIR,
    NOT_DIR,
    NOT_EMPTY,
    NO_SPACE,
    ADDR_IN_USE,
    CONN_REFUSED,
    CONN_RESET,
    BROKEN_PIPE,
    TIMED_OUT,
    CLOSED,
    BUSY,              // Always used for stream-exclusive handles
    TABLE_FULL,
    LIMIT_EXCEEDED,
    BUFFER_TOO_SMALL,
    INVALID_ARG,       // Covers invalid paths (empty, NUL, >= fs.MAX_PATH) & invalid args
    IO_FAIL            // Covers I/O and OS failures
}

public struct Chunk[usize N] {
    const require: N > 0

    [N]u8 buf
    usize count: count <= N
    Err code
pub 
    Chunk([N]u8 buf, usize count, Err code) {
        require: count <= N
        this.buf = buf
        this.count = count
        this.code = code
    }
    [N]u8 raw() immut {
        return this.buf
    }
    (usize res) len() immut {
        ensure: res <= N
        res = this.count
        return
    }
    Err err() immut {
        return this.code
    }
}

public interface Reader {
    (usize n, Err err) read(view[u8] buf) {
        ensure: { n <= buf.len }
    }
}

public interface Writer {
    (usize n, Err err) write(immut view[u8] data) {
        ensure: { n <= data.len }
    }
}
```

**Error Variant Mapping (Hosted Modules):**
- `IS_DIR`: returned by `fs.open` (write mode on a directory), `fs.readFile`, `fs.writeFile`, `fs.remove` (on a directory where file removal is expected or platform-specific), and `fs.rename` (incompatible target) when the target path names a directory.
- `NOT_DIR`: returned by `fs.openDir` and path-traversal operations (`fs.open`, `fs.stat`, `fs.remove`, `fs.mkdir`, `fs.rename`, `os.chdir`) when a required directory component is not a directory.
- `NOT_EMPTY`: returned by `fs.remove` when attempting to remove a non-empty directory.
- `NO_SPACE`: returned by `f.write`, `f.flush`, `fs.writeFile`, `fs.mkdir`, and `fs.open` (when creating a file) when the underlying storage device is out of space or quota.
- `ADDR_IN_USE`: returned by `net.tcpListen` and `net.udpBind` when the requested local address/port is already bound.
- `CONN_REFUSED`: returned by `net.tcpConnect` when the remote peer actively refuses the connection.
- `CONN_RESET`: returned by `conn.read`, `conn.write`, `ln.accept`, `sock.recvFrom`, and `sock.sendTo` when the peer resets the connection.
- `BROKEN_PIPE`: returned by `io.write`, `io.ewrite`, `io.print`, `io.println`, `io.eprint`, `io.eprintln`, `f.write` (on pipes/FIFOs), and `conn.write` when the write peer has closed. *(For POSIX `MSG_NOSIGNAL`/`SIGPIPE` bridge handling, see [BACKEND_C17.md](targets/c17/BACKEND_C17.md) Section 9.2.)*
- `TIMED_OUT`: returned by `net.tcpConnect`, `conn.read`, `conn.write`, `sock.recvFrom`, and `sock.sendTo` when an explicit operation timeout expires.
- `END_OF_DIR`: returned exclusively by `d.next`. `LIMIT_EXCEEDED`: returned by `io.copyN` when input exceeds `maxBytes`, and by `fs.Dir.next` when an OS directory entry name exceeds `fs.MAX_NAME`.

#### 16.1.2 Console Output (`stdout` / `stderr`)

- `stderr` operations (`eprint`, `eprintln`, `ewrite`) shall be **unbuffered**, ensuring diagnostic output is not lost on a runtime trap.
- `stdout` buffering, if any, is managed inside the implementation-provided OS bridge (synchronized for concurrent use) and flushed via `io.flush()`.
- `io.print`, `io.println`, `io.eprint`, and `io.eprintln` shall **loop until all bytes are written** (returning `Err.IO_FAIL` immediately if an underlying OS write makes zero forward progress, or `Err.BROKEN_PIPE` if the peer closes).

| Signature | Description |
| :--- | :--- |
| `pub fn io.print(immut view[char] s) Err` | Writes all bytes of `s` to `stdout`. |
| `pub fn io.println(immut view[char] s) Err` | Writes all bytes of `s` followed by `'\n'` to `stdout`. |
| `pub fn io.eprint(immut view[char] s) Err` | Writes all bytes of `s` to `stderr` (unbuffered). |
| `pub fn io.eprintln(immut view[char] s) Err` | Writes all bytes of `s` followed by `'\n'` to `stderr` (unbuffered). |
| `pub fn io.write(immut view[u8] data) (usize n, Err err)` | Writes raw bytes to `stdout`; `ensure n <= data.len`. |
| `pub fn io.ewrite(immut view[u8] data) (usize n, Err err)` | Writes raw bytes to `stderr` (unbuffered); `ensure n <= data.len`. |
| `pub fn io.flush() Err` | Flushes buffered `stdout` data. |

#### 16.1.3 Console Input (`stdin`)

| Signature | Description |
| :--- | :--- |
| `pub fn io.read[type T](view[T] buf) (usize n, Err err)` | Reads up to `buf.len` bytes from `stdin` into `buf` (`T` shall be `u8` or `secret u8`, deduced from `buf` per Clause 7.6; `ensure n <= buf.len`). If `buf.len == 0`, returns `(0, Err.OK)` immediately without invoking an OS read. Returns `Err.END_OF_FILE` when input ends, or `Err.IO_FAIL` on I/O error. When `T` is `u8`, drains any prior `io.readLine` pushback bytes first before reading from the OS descriptor. When `T` is `secret u8`, reads directly into `secret` storage via **unbuffered OS syscalls** without passing through unzeroized non-`secret` buffers (draining and zeroing any prior `io.readLine` pushback bytes first), wipes `buf` on any partial-read error, disables TTY echo for the duration of the read when `stdin` is a terminal, and restores prior terminal attributes both before returning and during Clause 11.4 fault unwinding (see [BACKEND_C17.md](targets/c17/BACKEND_C17.md) Section 9.2). |
| `pub fn io.readLine(view[char] buf) (usize n, Err err)` | Reads a line from `stdin` (excluding trailing `'\n'`, and stripping a single trailing `'\r'` immediately preceding `'\n'` on CRLF terminals) into `buf`; `ensure n <= buf.len`. If `buf.len == 0`, returns `(0, Err.END_OF_FILE)` at EOF or `(0, Err.BUFFER_TOO_SMALL)` on any non-EOF input (including `"\n"` or `"\r\n"`), without consuming input bytes (any peeked byte is preserved in the pushback buffer). For `buf.len > 0`, an empty line (`"\n"` or `"\r\n"`) returns `(0, Err.OK)` and consumes the line terminator. If the line has **exactly** `buf.len` content bytes immediately followed by `'\n'` or `"\r\n"`, returns `(buf.len, Err.OK)` and consumes the line terminator. At EOF with bytes already read (no trailing `'\n'`), returns `(n, Err.OK)` and returns `(0, Err.END_OF_FILE)` on the next call. If the line exceeds `buf.len`, returns `(buf.len, Err.BUFFER_TOO_SMALL)` and leaves the unread remainder in `stdin` for subsequent reads. |

#### 16.1.4 Stream Adapters

- Stream producers (`io.readStream[N]`, `fs.readStream[N]`, and `net.readStream[N]`) read chunks of up to `N` bytes into `Chunk[N]` using polled/bounded-timeout OS reads (so consumer cancellation and `main` exit join never hang indefinitely). On any short chunk (`count < N`), the producer **shall zero `buf[count:N]`** before sending the `Chunk[N]` so stale bytes never leak through `Chunk.raw()`.
- Passing a handle to `fs.readStream[N](f)` (Clause 16.2.2) or `net.readStream[N](conn)` (Clause 16.10.2) atomically commits the **stream-exclusive (`BUSY`) mark** (`read-busy` for `net.readStream`, leaving `conn.write`/`conn.shutdownWrite` usable for full-duplex I/O per Clause 16.10.2; combined read/write `BUSY` for `fs.readStream`) before releasing the producer (for the exact C17 FD-table slot lock, `service_epoch` save/reset, `owning_thread` handshake, and `fault_cancelled` flag mechanics, see [BACKEND_C17.md](targets/c17/BACKEND_C17.md) Section 9.2). If spawning fails, the caller synchronously closes the handle and clears `BUSY`/`read-busy` before faulting. Concurrent direct operations on any copy of the handle return `io.Err.BUSY` (except `conn.write`/`conn.shutdownWrite` on `TcpConn`). For `fs.readStream`, the adapter unconditionally closes the handle upon EOF, cancellation, or runtime fault. For `net.readStream`, on clean peer half-close EOF or consumer `break`, the adapter clears `read-busy`, restores ownership to the caller's service epoch, and closes **only `s`** (leaving `conn` open for `conn.write`/`conn.shutdownWrite`/`conn.close()`); on I/O error or fault unwind, it closes both `conn` and `s`. If the handle is already closed or already `BUSY`/`read-busy` when called, the adapter does **not** modify the existing slot; instead it emits a single terminal `io.Chunk[N]` with `io.Err.CLOSED` (or `io.Err.BUSY`) and closes `s`.

| Signature | Description |
| :--- | :--- |
| `pub fn io.readStream[usize N]() (stream[Chunk[N], 1] s)` | Producer that reads chunks of up to `N` bytes from `stdin` (draining any prior `io.readLine` pushback bytes first, and zeroing `buf[count:N]` on short chunks). Sends `Chunk[N]` with `err() == Err.OK` for data (including short final chunks where `len() < N`), or a final chunk with `err() != Err.OK` on I/O failure before closing `s`. `const require N > 0`. |

*(To stream chunks from open file or TCP handles without creating circular imports, use `fs.readStream[N](f)` [Clause 16.2.2] and `net.readStream[N](conn)` [Clause 16.10.2].)*

#### 16.1.5 Utilities

| Signature | Description |
| :--- | :--- |
| `pub fn io.copyN(Writer* dst, Reader* src, view[u8] scratch, usize maxBytes) (usize n, Err err)` | Copies up to `maxBytes` bytes from `src` to `dst` using the caller-supplied `scratch` buffer (`require scratch.len > 0`; `ensure n <= maxBytes`), looping on partial `dst.write` calls until each chunk is fully written. When `maxBytes == 0`, performs no copy; if `n == maxBytes` is reached (including `maxBytes == 0`), `io.copyN` performs a **1-byte EOF probe** via `src.read` into `scratch[0:1]`: if the probe returns `Err.END_OF_FILE`, `io.copyN` returns `(n, Err.OK)`; if the probe reads 1 byte, that probed byte is **discarded** and `io.copyN` returns `(n, Err.LIMIT_EXCEEDED)`; any other probe error is returned as `(n, err)`. If either `src.read` or `dst.write` returns `(0, Err.OK)` (no forward progress without `END_OF_FILE`), `io.copyN` immediately stops and returns `(n, Err.IO_FAIL)`, guaranteeing strict forward progress and static VRA termination within at most `maxBytes + 1` iterations. Returns `Err.OK` upon `END_OF_FILE`, `Err.LIMIT_EXCEEDED` if more than `maxBytes` bytes are available, or any underlying I/O error. |
| `pub fn io.writeAll(Writer* dst, immut view[u8] data) Err` | Loops on partial `dst.write` calls until all `data.len` bytes are written. Returns `Err.IO_FAIL` immediately if `dst.write` returns `(0, Err.OK)` (no forward progress), or any underlying write error. |
| `pub fn io.readFull(Reader* src, view[u8] buf) Err` | Loops on partial `src.read` calls until all `buf.len` bytes are read. Returns `Err.IO_FAIL` immediately if `src.read` returns `(0, Err.OK)` (no forward progress), `Err.END_OF_FILE` if EOF is reached before `buf.len` bytes are filled, or any underlying read error. |
| `pub fn io.termInfo() (TermInfo info, Err err)` | Queries terminal properties for `stdout` without exposing raw OS `ioctl`/`termios` structs. `public struct TermInfo { pub  usize cols; usize rows; bool isTty; bool supportsUtf8 }`. When `stdout` is attached to an interactive terminal, sets `isTty = true` and populates `cols` and `rows` from the OS window size (defaulting to `80×24` when unavailable or non-TTY). Sets `supportsUtf8` from the locale environment (`LC_ALL`/`LANG`). |

*(For `cstrLen`, see `slice.cstrLen` in Clause 16.6.)*

#### 16.1.6 Stream Parsers

Stream parsers consume delimited text tokens from a `stream[Chunk[N], 1]` (such as `io.readStream`, `fs.readStream`, or `net.readStream`) using a fixed internal stack buffer of `public const usize io.MAX_TOKEN_LEN = 128` bytes (zero heap; tokens exceeding `MAX_TOKEN_LEN` emit `conv.Err.BUFFER_TOO_SMALL` and discard the remaining bytes of that overlong token up to the next `delim` or EOF before resuming normal parsing). Tokens split across `Chunk[N]` boundaries are reassembled transparently.

```karsis
public struct Parsed[type T] {
pub 
    T value
    conv.Err err
    Err ioErr
}
```

| Signature | Description |
| :--- | :--- |
| `pub fn io.parseStream[type T, usize N](stream[Chunk[N], 1] in, char delim) (stream[Parsed[T], 1] out)` | Parses `delim`-separated values of type `T` in `{i32, i8..i64, u8..u64, usize, f32, f64, bool}` from `in` into `out` via `conv.parse[T]`; `const require N > 0` (callers may write `io.parseStream[T](in, delim)` and deduce trailing `N` from `in` per Clause 7.6; callers inspecting `Parsed[T].err` should `import conv`). Strictly byte-delimited on `delim` (does **not** implicitly strip `'\r'` when `delim == '\n'`; callers handling CRLF input should strip a trailing `'\r'`). Empty tokens (e.g., consecutive delimiters or trailing delimiter at EOF) emit `Parsed[T]{T{}, conv.Err.EMPTY, Err.OK}` — except zero bytes before EOF, which emit nothing and close `out`. Partial trailing tokens at EOF without a final `delim` are parsed as a final token. On an upstream chunk with `chunk.err() != Err.OK`, emits a final `Parsed[T]{T{}, conv.Err.OK, chunk.err()}` before closing `out`. |


### 16.2 `<fs>` — File System *(Level 2 — Hosted)*

The `<fs>` module provides zero-heap file and directory operations using caller-provided buffers, generational file handles, and `io.Reader`/`io.Writer` integration. All recoverable errors use `io.Err` (Clause 16.1.1).

#### 16.2.1 Types and Path Safety

- **`public const usize fs.MAX_PATH = 4096`** (maximum accepted path length in bytes) and **`public const usize fs.MAX_NAME = 255`** (static staging cap for `fs.Dir.next` directory entry names).
- **Path Validation:** Any `path` containing an embedded NUL byte (`'\0'`) or having `path.len == 0` or `path.len >= fs.MAX_PATH` shall be rejected with `io.Err.INVALID_ARG` before invoking OS syscalls (preventing path-truncation vulnerabilities).

```karsis
public enum OpenMode {
    READ,         // Open existing file read-only
    WRITE_TRUNC,  // Create or truncate for writing
    WRITE_NEW,    // Atomic create-only; returns io.Err.ALREADY_EXISTS if present
    WRITE_APPEND, // Create or open for appending
    READ_WRITE    // Open or create for reading and writing
}

public enum SeekOrigin {
    START,
    CURRENT,
    END
}

public struct FileInfo {
pub 
    u64 size
    bool isDir
    bool readOnly
}
```

*(POSIX permission bit management such as `chmod`/`FilePerm` is intentionally out of scope for the portable standard library.)*

- **`public struct File`:** An opaque, **generational handle** into a thread-safe, implementation-managed static descriptor table sized by `--max-fds=<N>` (zero heap; returns `(nil, io.Err.TABLE_FULL)` when all slots are in use). Copying a `File` handle never causes f64-close undefined behavior: calling `f.close()` invalidates the slot's generation, and any subsequent operation or duplicate `close()` returns `io.Err.CLOSED`. Handles opened inside a `service` invocation are automatically closed upon Clause 11.4 `service` unwind (see [BACKEND_C17.md](targets/c17/BACKEND_C17.md) Section 9.2 for `service_epoch` tracking). Attempting to write to a `READ`-only file returns `io.Err.PERMISSION_DENIED`. `File` implements both `io.Reader` and `io.Writer`.

- **`public struct Dir`:** An opaque generational directory-iterator handle backed by the same thread-safe static descriptor table as `File` (safe against f64-close and automatically closed on Clause 11.4 `service` unwind).

#### 16.2.2 File and Directory Iteration Operations

| Signature | Description |
| :--- | :--- |
| `pub fn fs.open(immut view[char] path, OpenMode mode) (File? file, io.Err err)` | Validates `path` and opens/creates the file. Returns `(nil, err)` on failure (`err != io.Err.OK`). |
| `pub fn f.read(view[u8] buf) (usize n, io.Err err)` | Implements `io.Reader`; reads up to `buf.len` bytes (`ensure n <= buf.len`). Returns `io.Err.END_OF_FILE` at EOF, `io.Err.CLOSED` if `f` is closed, `io.Err.BUSY` if owned by `fs.readStream`, or `io.Err.IO_FAIL` on I/O error. |
| `pub fn f.readSecret(view[secret u8] buf) (usize n, io.Err err)` | Reads up to `buf.len` bytes from `f` directly into `secret` storage (`ensure n <= buf.len`) via **unbuffered OS syscalls** without passing through unzeroized buffers, wiping `buf` on any partial-read error. Explicit method because `io.Reader.read` cannot be generic (Clauses 6.4.3, 10.2). Returns `io.Err.END_OF_FILE` at EOF, `io.Err.CLOSED` if `f` is closed, `io.Err.BUSY` if owned by `fs.readStream`, or `io.Err.IO_FAIL` on I/O error. |
| `pub fn f.write(immut view[u8] data) (usize n, io.Err err)` | Implements `io.Writer`; writes up to `data.len` bytes (`ensure n <= data.len`). Returns `io.Err.PERMISSION_DENIED` if opened `READ`-only, `io.Err.BUSY` if owned by `fs.readStream`, or `io.Err.CLOSED` if closed. |
| `pub fn f.seek(i64 offset, SeekOrigin origin) (u64 pos, io.Err err)` | Repositions the file offset and returns the new 64-bit byte position from start. Returns `io.Err.BUSY` if owned by `fs.readStream`, or `io.Err.CLOSED` if closed. |
| `pub fn f.flush() io.Err` | Flushes OS buffers for `f` to storage. Returns `io.Err.BUSY` if owned by `fs.readStream`, or `io.Err.CLOSED` if closed. |
| `pub fn f.stat() (FileInfo? info, io.Err err) immut` | Queries metadata for the open file descriptor `f`, avoiding TOCTOU races with path-based `fs.stat`. Returns `(nil, io.Err.BUSY)` if owned by `fs.readStream`, `(nil, io.Err.CLOSED)` if closed, or `(nil, io.Err.IO_FAIL)` on OS error. |
| `pub fn f.close() io.Err` | Closes the descriptor and advances the slot's generation. Safe against f64-close (`io.Err.CLOSED`); returns `io.Err.BUSY` if owned by `fs.readStream`. |
| `pub fn fs.readStream[usize N](File f) (stream[io.Chunk[N], 1] s)` | Stream producer adapter for `File` (`const require N > 0`). Transfers ownership per Clause 16.1.4, reads bounded chunks of up to `N` bytes (zeroing `buf[count:N]` on short chunks and checking cancellation between chunks), reports I/O errors via `Chunk.err()`, and unconditionally closes `f` and `s`. |
| `pub fn fs.openDir(immut view[char] path) (Dir? dir, io.Err err)` | Validates `path` and opens a directory for iteration. Returns `(nil, err)` on failure. |
| `pub fn d.next(view[char] nameBuf) (usize n, bool isDir, io.Err err)` | Reads the next directory entry name (excluding `.` and `..`) into `nameBuf` (`ensure n <= nameBuf.len`). Returns `io.Err.END_OF_DIR` when exhausted. Uses a fixed static staging buffer of `fs.MAX_NAME` (255) bytes (returning `io.Err.LIMIT_EXCEEDED` if an OS entry name exceeds `fs.MAX_NAME`, or `io.Err.IO_FAIL` on other OS errors). On `io.Err.BUFFER_TOO_SMALL`, the entry is **not** skipped and `(0, false, io.Err.BUFFER_TOO_SMALL)` is returned. |
| `pub fn d.close() io.Err` | Closes the directory iterator and advances its generation (`io.Err.CLOSED` on f64-close). |

#### 16.2.3 Whole-File and Directory Utilities

| Signature | Description |
| :--- | :--- |
| `pub fn fs.readFile[type T](immut view[char] path, view[T] buf) (usize n, io.Err err)` | Reads the entire file at `path` into `buf` (`T` shall be `u8` or `secret u8`, deduced from `buf` per Clause 7.6; `ensure n <= buf.len`). Returns `io.Err.BUFFER_TOO_SMALL` if the file exceeds `buf.len`, `io.Err.NOT_FOUND`, `io.Err.PERMISSION_DENIED`, `io.Err.INVALID_ARG`, or `io.Err.IO_FAIL` on error. When `T` is `secret u8`, reads directly into `secret` storage via unbuffered OS syscalls without passing through unzeroized buffers, and wipes `buf` on any partial-read error. |
| `pub fn fs.writeFile(immut view[char] path, immut view[u8] data) io.Err` | Creates or truncates `path` and writes all bytes of `data`. |
| `pub fn fs.stat(immut view[char] path) (FileInfo? info, io.Err err)` | Queries metadata for `path`, returning `(nil, err)` on failure (e.g., `io.Err.NOT_FOUND` if absent; callers creating files exclusively shall use `OpenMode.WRITE_NEW` rather than checking `stat` + `open` to avoid TOCTOU races). |
| `pub fn fs.remove(immut view[char] path) io.Err` | Removes a file or empty directory at `path`. |
| `pub fn fs.mkdir(immut view[char] path) io.Err` | Creates a directory at `path`. |
| `pub fn fs.rename(immut view[char] oldPath, immut view[char] newPath) io.Err` | Atomically renames or moves `oldPath` to `newPath` when supported by the OS. |


### 16.3 `<time>` — Clocks, Durations, and Sleep *(Pure: Level 1; Clocks/Sleep: Level 2)*

The `<time>` module provides monotonic timing, wall-clock Unix timestamps, pure UTC calendar conversion (`time.DateTime`), monotonic deadlines, and bounded sleep primitives with zero heap allocation. The pure subset (`time.Duration`, `time.DateTime`, `time.NS..SEC`, `time.from[...]`, `Duration.to[...]`, `Duration.isZero()`, `SystemTime.toUTC()`, `DateTime.toSystemTime()`, and `time.noDeadline()`) is **Level 1 Core** (freestanding and permitted in `--metal` builds); clock/sleep functions (`time.now`, `time.unixNow`, `time.diff`, `time.sleep`, `time.after`, `Instant.elapsed`, `Deadline.expired`, and `Deadline.remaining`) are **Level 2 Hosted-only**.

#### 16.3.1 Constants and Types

```karsis
public const u64 time.NS  = 1
public const u64 time.US  = 1000
public const u64 time.MS  = 1000000
public const u64 time.SEC = 1000000000

public struct Duration {

    u64 nanos // Structurally non-negative
pub 
    u64 to[u64 Unit]() immut {
        const require: Unit > 0
        return this.nanos / Unit // Truncates toward zero
    }
    bool isZero() immut {
        return this.nanos == 0
    }
}

public struct Instant {

    u64 monoNs // Monotonic clock reading in nanoseconds
pub 
    Duration elapsed() immut { /* Clamps to time.from[time.NS](0) on clock regression, matching time.diff */ }
}

public struct Deadline {

    u64 deadlineNs // 0 denotes no deadline; otherwise monotonic expiry timestamp in ns
pub 
    bool expired() immut { /* True iff deadlineNs != 0 and now >= deadlineNs */ }
    (Duration rem, bool hasRem) remaining() immut { /* (0, false) if no deadline or expired; (rem, true) otherwise */ }
}
// Constructors: Deadline time.after(Duration d) [Hosted], Deadline time.noDeadline() [Pure]

public struct SystemTime {

    i64 secs // Floor whole seconds since 1970-01-01T00:00:00Z (negative before epoch)
    u32 nanos: 0 <= nanos < 1000000000 // Non-negative fractional nanoseconds added to secs
pub 
    i64 asSecs() immut { return this.secs }
    (u32 ns) subsecNanos() immut {
        ensure: ns < 1000000000
        return this.nanos
    }
    DateTime toUTC() immut { /* Pure UTC proleptic Gregorian conversion (Level 1 / --metal safe) */ }
}

public struct DateTime {
pub 
    i32 year   // Proleptic Gregorian year (e.g., 2026; 0 = 1 BCE)
    u8 month  // 1..12
    u8 day    // 1..31
    u8 hour   // 0..23
    u8 min    // 0..59
    u8 sec    // 0..60 (60 reserved for leap seconds)
    u32 nanos // 0..999999999
    SystemTime toSystemTime() immut { /* Pure UTC proleptic Gregorian conversion to Unix epoch (Level 1 / --metal safe) */ }
}
```

#### 16.3.2 Functions

| Signature | Description |
| :--- | :--- |
| `pub fn time.ns(u64 val) Duration` / `us` / `ms` / `sec` | Ergonomic duration constructors returning `val` nanoseconds/microseconds/milliseconds/seconds (`require val <= u64.max / Unit`). *(Level 1)* |
| `pub fn time.from[u64 Unit](u64 val) Duration` | Constructs a non-negative `Duration` equal to `val * Unit` nanoseconds (`const require Unit > 0`; `require val <= u64.max / Unit`). Works with built-in units (`time.NS`, `time.US`, `time.MS`, `time.SEC`) and custom `const u64` multipliers (e.g., `const u64 MIN = 60 * time.SEC; timeout := time.from[MIN](5)`). |
| `pub fn time.now() Instant` | Returns the current monotonic clock `Instant`. *(Level 2)* |
| `pub fn time.diff(Instant end, Instant start) (Duration delta, bool underflow)` | Returns the elapsed `Duration` (`end - start`). If `end < start`, returns `(time.from[time.NS](0), true)`. *(Level 2)* |
| `pub fn time.unixNow() SystemTime` | Returns the current wall-clock UTC time since the Unix epoch. *(Level 2)* |
| `pub fn time.utcNow() DateTime` | Returns the current wall-clock UTC calendar time (`time.unixNow().toUTC()`). *(Level 2)* |
| `pub fn time.sleep(Duration d)` | Suspends the calling task for at least `d` (cancellable on producer tasks per Clause 13.1(3)). Because `Duration` is structurally non-negative (`u64`), no call-site precondition is required. *(Level 2)* |
| `pub fn time.cancelNone() Cancel` | Returns a zero-heap cancellation token with no deadline and no atomic cancel flag. *(Level 1)* |
| `pub fn time.cancelWithDeadline(Deadline dl) Cancel` | Returns a cancellation token governed by `dl`. *(Level 1)* |
| `pub fn time.cancelWithFlag(Deadline dl, immut atomic.Bool* flag) Cancel` | Returns a cancellation token combining `dl` with an external shared `atomic.Bool` stop flag (non-allocating; safe to share across tasks). *(Level 1)* |
| `pub fn Cancel.cancelled() bool immut` | Returns `true` if the attached `atomic.Bool` flag is non-`nil` and `true`. *(Level 1)* |
| `pub fn Cancel.expired() bool immut` | Returns `true` if the attached `Deadline` has expired. *(Level 2)* |
| `pub fn Cancel.done() bool immut` | Returns `true` if `cancelled()` or `expired()`. *(Level 2)* |
| `pub fn Cancel.remaining() (Duration rem, bool active) immut` | Returns `(0, false)` if cancelled, no deadline is set, or expired; otherwise returns `deadline.remaining()`. *(Level 2)* |


### 16.4 `<conv>` — Parsing and Formatting *(Level 1 — Core)*

The `<conv>` module provides zero-heap string-to-value parsing, value-to-buffer formatting, and the fixed-capacity stack string builder `StrBuf[usize N]`. All formatting functions write into caller-supplied `view[char]` buffers without appending a NUL terminator and return the exact byte count written.

#### 16.4.1 Types

```karsis
// Open freestanding error enum (Level 1 — Core / --metal safe)
public enum Err {
    OK = 0,
    EMPTY,
    INVALID_SYNTAX,
    OVERFLOW,
    BUFFER_TOO_SMALL
}
```

#### 16.4.2 Parsing Functions (`immut view[char]` → Value)

| Signature | Description |
| :--- | :--- |
| `pub fn conv.parse[type T](immut view[char] s) (T val, Err err)` | Generic parser for `T` in `{i32, i8..i64, u8..u64, usize, f32, f64, bool}` (ill-formed for other types). Signed integers (`i32`, `i8`..`i64`): strict base-10 signed (no whitespace, optional leading `-`, no leading `+`, ASCII digits `0`–`9`; returns `Err.EMPTY`, `Err.INVALID_SYNTAX`, or `Err.OVERFLOW` if outside `T`'s range). Unsigned integers (`u8`..`u64`, `usize`): strict base-10 unsigned (no whitespace or sign; returns `Err.OVERFLOW` if outside `T`'s range). `f32` / `f64`: strict finite decimal floating-point (no whitespace, optional `-`, digits with optional `.digits` and optional `e`/`E`[±]`digits`; rejects `NaN`/`Inf` with `Err.INVALID_SYNTAX`). `bool`: exact `"true"` or `"false"` (no whitespace). |
| `pub fn conv.parseRadix(immut view[char] s, u8 base) (u64 val, Err err)` | Parses a strict unsigned 64-bit integer in base `base` (no whitespace or sign, ASCII digits `0`–`9`/`a`–`z`/`A`–`Z` < `base`; `require 2 <= base <= 36`). Returns `Err.EMPTY` if `s.len == 0`, `Err.INVALID_SYNTAX` on any invalid character, or `Err.OVERFLOW` if the value exceeds `u64`. |

#### 16.4.3 Formatting Functions (Value → `view[char]`)

All `conv.fmt*` functions return `n == 0` whenever `err != conv.Err.OK`.

| Signature | Description |
| :--- | :--- |
| `pub fn conv.fmt[type T](T v, view[char] buf) (usize n, Err err)` | Formats `v` into `buf` for `T` in `{i32, i8..i64, u8..u64, usize, bool}` (internally widened to `i64`/`u64`; deduced from `v` per Clause 7.6; ill-formed for other types; `ensure n <= buf.len`). Integers format in base 10; `bool` formats as `"true"` or `"false"`. Returns `(0, Err.BUFFER_TOO_SMALL)` if `buf` is insufficient. |
| `pub fn conv.fmtRadix(u64 v, u8 base, view[char] buf) (usize n, Err err)` | Formats `v` in base `base` using lowercase ASCII digits `'0'`–`'9'` and `'a'`–`'z'` (`require 2 <= base <= 36`); `ensure n <= buf.len`. Returns `(0, Err.BUFFER_TOO_SMALL)` if `buf` is insufficient. |
| `pub fn conv.fmtFloat[type T](T v, u8 precision, view[char] buf) (usize n, Err err)` | **Hosted-only** (not required on `--metal` freestanding targets, avoiding large Ryu-printf lookup tables in bare-metal images). Formats finite `v` for `T` in `{f32, f64}` (deduced from `v`; an unconstrained unsuffixed floating-point literal defaults to `f64` per Clause 7.6; `require precision <= 9` for `f32`, `precision <= 17` for `f64`; `ensure n <= buf.len`) in **fixed decimal notation** (no scientific exponent notation) with `precision` fractional digits using IEEE 754 **round-to-nearest-even**. Negative zero (`-0.0`) preserves its sign (e.g., `"-0"` when `precision == 0`, `"-0.00"` when `precision == 2`). Returns `(0, Err.INVALID_SYNTAX)` if `v` is `NaN` or `±Inf`, or `(0, Err.BUFFER_TOO_SMALL)` if `buf` is insufficient. |

*(For delimited stream parsing, see `io.parseStream` in Clause 16.1.6.)*

#### 16.4.4 Fixed-Capacity String Builder (`StrBuf[usize N]`)

`StrBuf[usize N]` is a freestanding (`--metal`-safe), zero-heap stack buffer builder with a **sticky error flag**: once any append fails (e.g., `Err.BUFFER_TOO_SMALL` or `Err.INVALID_SYNTAX`), the first error is preserved and all subsequent append calls become no-ops until `reset()` is called.

```karsis
public struct StrBuf[usize N] {
    const require: N > 0

    [N]char data
    usize count: count <= N
    Err code
pub 
    StrBuf() {
        this.data = [N]char{}
        this.count = 0
        this.code = Err.OK
    }
    (usize res) len() immut {
        ensure: res <= N
        res = this.count
        return
    }
    Err err() immut {
        return this.code
    }
    [N]char raw() immut {
        return this.data
    }
    void reset() {
        this.count = 0
        this.code = Err.OK
    }
    // Appends bytes; sets Err.BUFFER_TOO_SMALL if count + s.len > N.
    void str(immut view[char] s) { ... }
    // Appends one character; sets Err.BUFFER_TOO_SMALL if count == N.
    void ch(char c) { ... }
    // Appends formatted value via conv.fmt[T] (T in {i32, i8..i64, u8..u64, usize, bool}).
    // Unconstrained unsuffixed integer literals (e.g., b.fmt(42)) default to `i32` (Clause 7.6).
    void fmt[type T](T v) { ... }
    // Appends formatted integer via conv.fmtRadix (require: 2 <= base <= 36).
    void fmtRadix(u64 v, u8 base) { ... }
    // Appends formatted f32 via conv.fmtFloat[T] (T in {f32, f64}; require: precision <= 9 for f32, <= 17 for f64).
    // Unconstrained unsuffixed floating-point literals (e.g., b.fmtFloat(3.14, 2)) default to `f64` (Clause 7.6).
    void fmtFloat[type T](T v, u8 precision) { ... }
}
```

- **Sticky Error Semantics:** If `this.code != Err.OK`, `str`, `ch`, `fmt`, `fmtRadix`, and `fmtFloat` return immediately without modifying `this.data`, `this.count`, or `this.code`. On insufficient capacity, `this.data[0:this.count]` remains unchanged and `this.code` is set to `Err.BUFFER_TOO_SMALL`; on `fmtFloat` with `NaN` or `±Inf`, `this.code` is set to `Err.INVALID_SYNTAX`.
- **No NUL Terminator & `reset()` Stale Tail:** `b.raw()` returns the backing `[N]char` (matching `io.Chunk[N].raw()`). Because `b.raw()[0:b.len()]` (or `b.raw()[:b.len()]`) is an immediate rvalue sub-slice passed directly as an `immut view[char]` argument (Clause 6.2(2)), it is permitted in calls such as `io.print(b.raw()[:b.len()])` and `io.println(b.raw()[:b.len()])`; for byte APIs such as `fs.writeFile`, wrap with the zero-copy conversion `view[u8](b.raw()[:b.len()])` (Clauses 6.2(2), 6.6.2). Backends should elide the full `[N]char`/`[N]u8` copy on immediate `b.raw()[:b.len()]` / `chunk.raw()[:chunk.len()]` call-arg slices by slicing the backing buffer in place when it is neither mutated nor mutably aliased by any other parameter (including `this`) for the duration of the call (Clause 6.2(2)). Calling `b.reset()` resets `this.count = 0` and `this.code = Err.OK` without clearing stale bytes at indices `>= this.count` in `this.data`; callers shall always slice to `b.len()`. `StrBuf[N]` declares a 0-argument constructor so it is constructed via `conv.StrBuf[N]()` (never aggregate literal `StrBuf[N]{}`).
- **No `secret` Elements:** `StrBuf[N]` stores non-`secret` `char` data only; formatting `secret` values into `StrBuf` is ill-formed without explicit `declassify`.


### 16.5 `<math>` — Contracted Mathematics *(Level 1 — Core)*

The `<math>` module provides zero-heap IEEE 754 floating-point (`T` in `{f32, f64}`) and integer mathematical operations, plus checked non-`secret` integer arithmetic. Floating-point functions follow strict IEEE 754 semantics (`NaN`/`±Inf` propagation; no floating-point VRA contracts per Clause 11.1). Integer functions carry VRA-verifiable `require` and `ensure` contracts.

**Karsis 0.6 Unified Math Names:** `math.abs`, `math.min`, `math.max`, and `math.clamp` are unified generic intrinsics over both floating-point (`f32`, `f64`) and integer (`i8`..`i64`, `u8`..`u64`, `usize`) types, replacing the separate `absInt`, `fmin`, `fmax`, and `fclamp` names (floating-point instantiations follow IEEE 754 `NaN` semantics; integer instantiations carry VRA contracts: `x > T.min` for signed `abs`, `lo <= hi` for `clamp`).

**Freestanding `--metal` Rule:** Basic IEEE 754 / soft-float operations (`sqrt`, `abs`, `floor`, `ceil`, `round`, `isNan`, `isInf`, `isFinite`, `min`, `max`, `clamp`, `tryToI64`), all integer operations, and all checked operations (`checkedAdd`, `checkedSub`, `checkedMul`) are always available in freestanding `--metal` builds. Transcendental functions (`sin`, `cos`, `tan`, `atan2`, `log`, `exp`, `pow`) are hosted-only unless explicitly supplied by the target's freestanding math runtime.

#### 16.5.1 Constants

```karsis
public const f64 math.PI    = 3.14159265358979323846
public const f64 math.TAU   = 6.28318530717958647692
public const f64 math.E     = 2.71828182845904523536
public const f64 math.SQRT2 = 1.41421356237309504880
```

*(For single-precision `f32` constants, use zero-cost compile-time conversions such as `f32(math.PI)`.)*

#### 16.5.2 Floating-Point Operations (`T` in `{f32, f64}`)

All signatures below are generic over `[type T]` where `T` shall be `f32` or `f64` (ill-formed for other types; deduced from typed arguments per Clause 7.6).

| Signature | Contract / Behavior |
| :--- | :--- |
| `pub fn math.sqrt[type T](T x) T` | Square root of `x` (returns `NaN` for `x < 0.0`). |
| `pub fn math.abs[type T](T x) T` | Absolute value of `x` (`>= 0.0` for finite/infinite inputs; `NaN` propagates `NaN`). |
| `pub fn math.sin[type T](T x) T` | Sine of `x` in radians (`[-1.0, 1.0]` for finite `x`; `NaN` for `±Inf`/`NaN`). Hosted-only unless target-provided on `--metal`. |
| `pub fn math.cos[type T](T x) T` | Cosine of `x` in radians (`[-1.0, 1.0]` for finite `x`; `NaN` for `±Inf`/`NaN`). Hosted-only unless target-provided on `--metal`. |
| `pub fn math.tan[type T](T x) T` | Tangent of `x` (radians). Hosted-only unless target-provided on `--metal`. |
| `pub fn math.atan2[type T](T y, T x) T` | Two-argument arctangent in radians. Hosted-only unless target-provided on `--metal`. |
| `pub fn math.log[type T](T x) T` | Natural logarithm (returns `-Inf` for `0.0`, `NaN` for `x < 0.0`). Hosted-only unless target-provided on `--metal`. |
| `pub fn math.exp[type T](T x) T` | Exponential `e^x`. Hosted-only unless target-provided on `--metal`. |
| `pub fn math.pow[type T](T base, T exp) T` | Raises `base` to `exp`; `math.pow(0.0, 0.0) == 1.0` (matching IEEE 754 `pow`). Hosted-only unless target-provided on `--metal`. |
| `pub fn math.floor[type T](T x) T` | Largest integer value `<= x`. |
| `pub fn math.ceil[type T](T x) T` | Smallest integer value `>= x`. |
| `pub fn math.round[type T](T x) T` | Nearest integer value (ties away from zero). |
| `pub fn math.isNan[type T](T x) bool` | Returns `true` iff `x` is IEEE 754 `NaN`. |
| `pub fn math.isInf[type T](T x) bool` | Returns `true` iff `x` is `±Inf`. |
| `pub fn math.isFinite[type T](T x) bool` | Returns `true` iff `x` is neither `NaN` nor `±Inf`. |
| `pub fn math.min[type T](T a, T b) T` | IEEE 754 `fmin`: returns the smaller value (`-0.0` is treated as less than `+0.0`). If one operand is `NaN`, returns the non-`NaN` operand; if both are `NaN`, returns `NaN`. |
| `pub fn math.max[type T](T a, T b) T` | IEEE 754 `fmax`: returns the larger value (`+0.0` is treated as greater than `-0.0`). If one operand is `NaN`, returns the non-`NaN` operand; if both are `NaN`, returns `NaN`. |
| `pub fn math.clamp[type T](T val, T lo, T hi) T` | Clamps `val` to `[lo, hi]` (returns `NaN` if `val`, `lo`, or `hi` is `NaN`, or if `lo > hi`). |
| `pub fn math.tryToI64[type T](T x) (i64 val, bool ok)` | Range-checked truncation toward zero to `i64`: returns `(0, false)` if `x` is `NaN`, `±Inf`, `< -9223372036854775808.0`, or `>= 9223372036854775808.0` (exact IEEE 754 power-of-two bounds). |

#### 16.5.3 Integer Operations and Checked Arithmetic

| Signature | Contract / Behavior |
| :--- | :--- |
| `pub fn math.abs[type T](T x) (T res)` | Compiler intrinsic: any non-`secret` signed integer `T` (`i32`, `i8`..`i64`). Precondition: `x > T.min` (Clause 6.1, e.g., `-128` for `i8`, `-2147483648` for `i32`/`i32`, `-9223372036854775808` for `i64`); `ensure res >= 0`. |
| `pub fn math.min[type T](T a, T b) (T res)` | Any non-`secret` integer `T` (`i32`, `i8`..`i64`, `u8`..`u64`, `usize`). Returns the smaller of `a` and `b`; `ensure res <= a, res <= b`. |
| `pub fn math.max[type T](T a, T b) (T res)` | Any non-`secret` integer `T`. Returns the larger of `a` and `b`; `ensure res >= a, res >= b`. |
| `pub fn math.clamp[type T](T val, T lo, T hi) (T res)` | Any non-`secret` integer `T`. `require lo <= hi`; `ensure lo <= res <= hi`. |
| `pub fn math.checkedAdd[type T](T a, T b) (T res, bool overflow)` | Checked non-`secret` integer addition (`T` in `i32`, `i8`..`i64`, `u8`..`u64`, `usize`): returns `(a + b, false)` if in range, or `(0, true)` on overflow without triggering a Clause 11.4 runtime fault. |
| `pub fn math.checkedSub[type T](T a, T b) (T res, bool overflow)` | Checked non-`secret` integer subtraction (`T` in `i32`, `i8`..`i64`, `u8`..`u64`, `usize`): returns `(a - b, false)` if in range, or `(0, true)` on overflow/underflow without faulting. |
| `pub fn math.checkedMul[type T](T a, T b) (T res, bool overflow)` | Checked non-`secret` integer multiplication (`T` in `i32`, `i8`..`i64`, `u8`..`u64`, `usize`): returns `(a * b, false)` if in range, or `(0, true)` on overflow without faulting. |


### 16.6 `<slice>` — Generic Slice and Pointer Utilities *(Level 1 — Core)*

*(In Karsis 0.6, `Endian`, `toBytes`, and `fromBytes` move to `std/binary` (Clause 16.12) and are shared by `std/slice` and `std/ct`.)*

The `<slice>` module is freestanding (`--metal` safe) and provides zero-heap generic slice, byte-order, and pointer utilities. Generic functions over `[type T]` require only valid `T*` or `view[T]` element types (Clauses 6.2(2) and 6.3(1), including `secret`-qualified scalars where applicable) without requiring operator overloading or floating-point equality. When `swap`, `fill`, `copy`, or `shiftLeft` are instantiated with a `secret`-qualified element type `T`, **Level 3** backends route the loop through barriered constant-time code and wipe temporaries (see [BACKEND_C17.md](targets/c17/BACKEND_C17.md) Section 6.4).

```karsis
public enum Endian {
    LE, // Little-endian
    BE  // Big-endian
}
```

| Signature | Contract / Behavior |
| :--- | :--- |
| `pub fn slice.swap[type T](T* a, T* b)` | Exchanges `*a` and `*b` (non-aliasing enforced statically by Clause 8.1). |
| `pub fn slice.fill[type T](view[T] dst, T val)` | Sets every element of `dst` to `val`. |
| `pub fn slice.copy[type T](view[T] dst, immut view[T] src)` | Copies all elements from `src` into `dst[0:src.len]`; `require dst.len >= src.len` (disjointness enforced by Clause 8.1). |
| `pub fn slice.shiftLeft[type T](view[T] buf, usize offset)` | Shifts `buf[offset:buf.len]` left to `buf[0:buf.len - offset]` in place (`require offset <= buf.len`; handles overlapping ranges safely — for `secret T`, also **zeroes the vacated tail `buf[buf.len - offset:buf.len]`** — enabling ring/parse-buffer compaction without weakening Clause 8.1 no-aliasing). |
| `pub fn slice.splitAt[type T](view[T] buf, usize mid) (view[T] left, view[T] right)` | Compiler intrinsic (exempt from the single-root borrow-freeze rule for the returned pair): splits `buf` into two disjoint mutable sub-slices `buf[0:mid]` and `buf[mid:buf.len]` (`require mid <= buf.len`). Both `left` and `right` inherit `buf`'s borrow root so `buf` itself remains frozen until both exit scope; for `immut view[T]`, yields `(immut view[T], immut view[T])`. |
| `pub fn slice.find[type T](immut view[T] haystack, T needle) (usize? idx)` | Returns the index of the first occurrence of `needle` in `haystack`, or `nil` if absent (`T` shall be a non-`secret` `==`-comparable type); `ensure idx == nil \|\| idx < haystack.len` (with `haystack.len` snapshotted to an immutable SSA value at the call site per Clause 11.1). |
| `pub fn slice.eq[type T](immut view[T] a, immut view[T] b) bool` | Returns `true` iff `a.len == b.len` and all corresponding elements are equal (`T` shall be a non-`secret` `==`-comparable type). |
| `pub fn slice.startsWith[type T](immut view[T] haystack, immut view[T] prefix) bool` | Returns `true` iff `haystack.len >= prefix.len` and `haystack[:prefix.len]` equals `prefix` (`T` shall be a non-`secret` `==`-comparable type; freestanding, pure). |
| `pub fn slice.endsWith[type T](immut view[T] haystack, immut view[T] suffix) bool` | Returns `true` iff `haystack.len >= suffix.len` and `haystack[haystack.len - suffix.len:]` equals `suffix` (`T` shall be a non-`secret` `==`-comparable type; freestanding, pure). |
| `pub fn slice.findSub[type T](immut view[T] haystack, immut view[T] needle) (usize? idx)` | Returns the starting index of the first contiguous occurrence of `needle` in `haystack`, or `nil` if absent (returns `0` when `needle.len == 0`; `T` shall be a non-`secret` `==`-comparable type; `ensure idx == nil \|\| idx <= haystack.len`); freestanding, pure. |
| `pub fn slice.cstrLen(immut view[char] buf) (usize n)` | Returns the index of the first `'\0'` byte in `buf`, or `buf.len` if none is present (`ensure n <= buf.len`), enabling printing fixed `[N]char` buffers via `buf[0:slice.cstrLen(buf)]`. |
| `pub fn slice.toBytes[Endian Order, type T](view[u8] dst, T x)` | Serializes non-`secret` unsigned `T` (`u16`/`u32`/`u64`) into `dst` with compile-time byte order `Order` (`Endian.LE` or `Endian.BE`; callers may write `slice.toBytes[slice.Endian.LE](dst, x)` and deduce trailing `T` per Clause 7.6; `require dst.len >= sizeof(T)`). |
| `pub fn slice.fromBytes[type T, Endian Order](immut view[u8] src) T` | Deserializes non-`secret` unsigned `T` (`u16`/`u32`/`u64`) from `src` with compile-time byte order `Order` (`Endian.LE` or `Endian.BE`; explicit `[...]` arguments required at call sites per Clause 7.6; `require src.len >= sizeof(T)`). |


### 16.7 `<ct>` — Constant-Time Primitives *(Level 1: Abstract; Level 3: Hardware-Level)*

The `<ct>` module is freestanding (`--metal` safe) and isolates security-sensitive constant-time cryptographic and arithmetic primitives so security-critical imports are explicitly auditable (`import ct`). Level 1 backends provide the abstract constant-time semantics and non-interference checking; **Level 3** backends additionally guarantee hardware-level branchlessness, cache/register/stack isolation, and speculation barriers (see [BACKEND_C17.md](targets/c17/BACKEND_C17.md) Section 6).

For ergonomics, `<ct>` **re-exports `ct.Endian`** (`slice.Endian` as `Endian`, Clause 16.6) so callers do not need a separate `import slice` for `Endian.LE` / `Endian.BE`. *(Convention Summary: `<ct>` `[type T]` denotes the **unqualified element/scalar base type** — e.g., `ct.select[u64]` operates on `secret u64`; `<slice>` `[type T]` matches the **full element type verbatim** including `secret`, e.g., `slice.copy[secret u8]`. If a caller passes a `secret`-qualified type argument to **any** `<ct>` function — e.g., `ct.select[secret u8]` or `ct.eq[secret u8]` — implementations should emit a diagnostic hint such as `"did you mean ct.<fn>[u8]?"`.)*

| Signature | Contract / Behavior |
| :--- | :--- |
| `pub fn ct.eq[type T](immut view[secret T] a, immut view[secret T] b) secret bool` | Constant-time element-wise equality comparison (`T` in `u8`..`u64`, `bool`, or `bitset[N]` with `N <= 64`, deduced from arguments per Clause 7.6; returns `false` — implicitly promoted to `secret bool` — immediately if `a.len != b.len`; otherwise compares all elements branchlessly without early exit; requires explicit `declassify(...)` before branching). |
| `pub fn ct.isZero[type T](immut view[secret T] a) secret bool` | Constant-time all-zero test (`T` in `u8`..`u64`, `bool`, or `bitset[N]` with `N <= 64`, deduced from `a`): returns `true` (promoted to `secret bool`) iff every element of `a` is zero (vacuously `true` when `a.len == 0`), accumulating all elements branchlessly without early exit. |
| `pub fn ct.select[type T](secret bool cond, secret T a, secret T b) secret T` | Branchless constant-time selection (`T` shall be a non-`secret` `secret`-eligible scalar type or `bitset[N]` with `N <= 64`; untyped compile-time literals promote implicitly per Clause 6.6.1(7), while non-literal public values require explicit `secret(expr)` per Clause 6.6.2): returns `a` when `cond` is `true`, `b` when `false`, without conditional jumps. |
| `pub fn ct.selectSlice[type T](secret bool cond, view[secret T] dst, immut view[secret T] a, immut view[secret T] b)` | Branchless element-wise constant-time selection (`T` shall be a non-`secret` `secret`-eligible scalar type or `bitset[N]` with `N <= 64`; `require dst.len >= a.len, a.len == b.len`): sets `dst[i] = ct.select(cond, a[i], b[i])` for all `i < a.len`. **In-place aliasing exemption** from Clause 8.1: `dst` may identically alias `a` and/or `b` (same base pointer and length; partial overlaps remain ill-formed). |
| `pub fn ct.wipe[type T](view[secret T] dst)` | Zeroizes all elements of `dst` (`T` shall be a non-`secret` `secret`-eligible scalar type or `bitset[N]` with `N <= 64`, deduced from `dst`), providing explicit in-place clearing of borrowed `view[secret T]` buffers before returning or reusing them. |
| `pub fn ct.xorSlice[type T](view[secret T] dst, immut view[secret T] a, immut view[secret T] b)` | Branchless element-wise constant-time XOR (`T` in `u8`..`u64`, `bool`, or `bitset[N]` with `N <= 64`; `require dst.len >= a.len, a.len == b.len`): sets `dst[i] = ct.xor(a[i], b[i])` for all `i < a.len` (or barriered `^` for `bool`/`bitset[N]`). **In-place aliasing exemption** from Clause 8.1: `dst` may identically alias `a` and/or `b` (same base pointer and length; partial overlaps remain ill-formed). |
| `pub fn ct.cswap[type T](secret bool cond, secret T* a, secret T* b)` | Branchless constant-time conditional swap (`T` shall be a non-`secret` `secret`-eligible scalar type or `bitset[N]` with `N <= 64`; pointees shall already be `secret`-qualified since `T*` does not convert to `secret T*`, Clauses 6.6.1(7) and 6.6.2): swaps `*a` and `*b` iff `cond` is `true` without branches. |
| `pub fn ct.and[type T](secret T a, secret T b) secret T` | Constant-time bitwise AND for `secret` unsigned fixed-width integers (`T` in `u8`..`u64`). |
| `pub fn ct.or[type T](secret T a, secret T b) secret T` | Constant-time bitwise OR for `secret` unsigned fixed-width integers (`T` in `u8`..`u64`). |
| `pub fn ct.xor[type T](secret T a, secret T b) secret T` | Constant-time bitwise XOR for `secret` unsigned fixed-width integers (`T` in `u8`..`u64`). |
| `pub fn ct.not[type T](secret T a) secret T` | Constant-time bitwise NOT for `secret` unsigned fixed-width integers (`T` in `u8`..`u64`). |
| `pub fn ct.shl[type T](secret T x, u8 k) secret T` | Constant-time logical shift-left of `secret` unsigned `T` (`u8`..`u64`) by non-`secret` `k` (`require k < u8(sizeof(T) * 8)`; in loops over `usize i`, cast explicitly as `u8(i)`). |
| `pub fn ct.shr[type T](secret T x, u8 k) secret T` | Constant-time logical shift-right of `secret` unsigned `T` (`u8`..`u64`) by non-`secret` `k` (`require k < u8(sizeof(T) * 8)`; in loops over `usize i`, cast explicitly as `u8(i)`). |
| `pub fn ct.declassifySlice[type T](view[T] dst, immut view[secret T] src)` | Compiler intrinsic: copies `src` into `dst[0:src.len]` and explicitly declassifies each element (`T` shall be a non-`secret` `secret`-eligible scalar type or `bitset[N]` with `N <= 64`; passing a non-`secret` `src` argument is ill-formed; `require dst.len >= src.len`), wiping temporaries and emitting a speculation barrier on Level 3 targets (Clause 7.5). |
| `pub fn ct.wrapAdd[type T](secret T a, secret T b) secret T` | Constant-time modular addition (`(a + b) mod 2^B`) for `secret` unsigned fixed-width integers (`T` shall be `u8`, `u16`, `u32`, or `u64`; ill-formed otherwise). |
| `pub fn ct.wrapSub[type T](secret T a, secret T b) secret T` | Constant-time modular subtraction (`(a - b) mod 2^B`) for `secret` unsigned fixed-width integers (`u8`..`u64`). |
| `pub fn ct.wrapMul[type T](secret T a, secret T b) secret T` | Constant-time modular multiplication (`(a * b) mod 2^B`) for `secret` unsigned fixed-width integers (`u8`..`u64`). |
| `pub fn ct.addCarry[type T](secret T a, secret T b, secret bool carryIn) (secret T sum, secret bool carry)` | Constant-time addition with carry-in and carry-out for multi-limb cryptography (`T` in `u32`, `u64`). |
| `pub fn ct.subBorrow[type T](secret T a, secret T b, secret bool borrowIn) (secret T diff, secret bool borrow)` | Constant-time subtraction with borrow-in and borrow-out (`T` in `u32`, `u64`). |
| `pub fn ct.wideningMul[type T](secret T a, secret T b) (secret T lo, secret T hi)` | Constant-time full-width `B x B -> 2B` multiplication returning low and high limbs (`T` in `u32`, `u64`). |
| `pub fn ct.trunc[type Dst, type Src](secret Src x) secret Dst` | Constant-time low-bit truncation from wider or equal unsigned `secret Src` to unsigned `secret Dst` (`Dst`, `Src` in `u8`..`u64`; callers may write `ct.trunc[Dst](x)` and deduce trailing `Src` per Clause 7.6; `const require sizeof(Dst) <= sizeof(Src)`). |
| `pub fn ct.maskToBitset[usize N, type T](secret T u) secret bitset[N]` | Branchlessly masks `u` (`T` in `u8`..`u64`, `const require 0 < N <= 64, N <= sizeof(T) * 8`) to its low `N` bits, enabling construction of non-power-of-two `secret bitset[N]` values without branching on `u`. |
| `pub fn ct.rotl[type T](secret T x, u8 k) secret T` | Constant-time bitwise rotate-left of `secret` unsigned `T` (`u8`..`u64`) by non-`secret` `k` (`require k < u8(sizeof(T) * 8)`; in loops over `usize i`, cast explicitly as `u8(i)`). |
| `pub fn ct.rotr[type T](secret T x, u8 k) secret T` | Constant-time bitwise rotate-right of `secret` unsigned `T` (`u8`..`u64`) by non-`secret` `k` (`require k < u8(sizeof(T) * 8)`; in loops over `usize i`, cast explicitly as `u8(i)`). |
| `pub fn ct.toBytes[ct.Endian Order, type T](view[secret u8] dst, secret T x)` | Constant-time serialization of `secret` unsigned `T` (`u16`/`u32`/`u64`) into `dst` with compile-time byte order `Order` (`ct.Endian.LE` or `ct.Endian.BE`, identical to `slice.Endian`, zero runtime branch; callers may write `ct.toBytes[ct.Endian.LE](dst, x)` and deduce trailing `T` per Clause 7.6; `require dst.len >= sizeof(T)`). |
| `pub fn ct.fromBytes[type T, ct.Endian Order](immut view[secret u8] src) secret T` | Constant-time deserialization into `secret` unsigned `T` (`u16`/`u32`/`u64`) from `src` with compile-time byte order `Order` (`ct.Endian.LE` or `ct.Endian.BE`, identical to `slice.Endian`, zero runtime branch; explicit `[...]` arguments required per Clause 7.6; `require src.len >= sizeof(T)`). |

*(Bitwise AND/OR/XOR/NOT and logical shifts on `secret` unsigned integers are provided directly via `ct.and`/`ct.or`/`ct.xor`/`ct.not`/`ct.shl`/`ct.shr`, and bitset shifts continue to use `secret bitset[N]` (`N <= 64`) per Clause 6.2(3).)*


### 16.8 `<metal>` — Architecture-Independent Bare-Metal and Kernel Primitives *(Level 3 — Low-Level)*

The `<metal>` module provides portable, contract-verified hardware abstractions sufficient to implement an SMP OS kernel without inline assembly or raw pointer-to-integer casts. Backends lower `<metal>` primitives to target-specific instructions (e.g., x86-64, AArch64, RISC-V; see [BACKEND_C17.md](targets/c17/BACKEND_C17.md) Section 9.3).

- **Privilege Isolation:** `import metal` is permitted only when compiling for bare-metal / kernel targets (enabled via `--metal`, Clause 15.5); importing `metal` in ordinary user-space targets is ill-formed. `service` functions and `stream[T, N]` are prohibited in `--metal` builds.
- **Zero-Heap Guarantee:** All `<metal>` operations are strictly `.krs` (zero heap allocation).

#### 16.8.1 Target Constants and Error Codes

```karsis
public const usize metal.PAGE_SIZE         // Target page size in bytes (e.g., 4096); const require: metal.PAGE_SIZE > 0 and a power of two
public const usize metal.MIN_STACK_SIZE    // Minimum kernel thread stack size in bytes (e.g., 4096)
public const u64   metal.MAX_VIRT_ADDR     // Maximum addressable virtual address (0xFFFFFFFF on 32-bit; 0xFFFFFFFFFFFFFFFF on 64-bit targets including canonical high-half kernel direct maps)
public const u32   metal.MAX_CPUS          // Static core count configured by --max-cpus=<N>
public const bool   metal.HAS_ATOMIC_64     // True iff target supports native 64-bit lock-free atomics
public const bool   metal.HAS_MMIO_64       // True iff target supports native single-access 64-bit MMIO
public const bool   metal.HAS_MMU           // True iff target has a hardware MMU (false on e.g. Cortex-M)

// Open freestanding error enum (Level 3 / --metal safe)
public enum Err {
    OK = 0,
    UNALIGNED,
    ALREADY_MAPPED,
    NOT_MAPPED,
    SLOT_BUSY,         // Reserved for pure-Karsis scheduler packages (e.g., on top of metal.ThreadTable)
    OUT_OF_MEMORY,
    UNSUPPORTED,       // Reserved for BSP / unsupported target operations
    FAULT              // Reserved for BSP / hardware fault reporting
}
```

#### 16.8.2 Strong Address and Page-Frame Types

```karsis
public struct PhysAddr {

    u64 raw
pub 
    PhysAddr(u64 raw) { this.raw = raw }
    u64 value() immut { return this.raw }
    PageFrame? toPageFrame() immut {
        if this.raw % u64(metal.PAGE_SIZE) == 0 {
            return PageFrame(this.raw) // Discharged by Clause 11.1 congruence rule
        }
        return nil
    }
}

public struct VirtAddr {

    u64 raw
pub 
    VirtAddr(u64 raw) { this.raw = raw }
    u64 value() immut { return this.raw }
    bool isPageAligned() immut { return this.raw % u64(metal.PAGE_SIZE) == 0 }
}

public struct PageFrame {

    u64 raw: raw % u64(metal.PAGE_SIZE) == 0
pub 
    PageFrame(u64 raw) {
        require: raw % u64(metal.PAGE_SIZE) == 0
        this.raw = raw
    }
    u64 value() immut { return this.raw }
    PhysAddr toPhysAddr() immut { return PhysAddr(this.raw) }
}
```

*(Because `PageFrame` enforces `raw % u64(metal.PAGE_SIZE) == 0` via Strided-Interval VRA at construction, all page-table and physical-page APIs accepting `PageFrame` are structurally guaranteed to be page-aligned.)*

#### 16.8.3 Memory-Mapped Device Windows and Registers (`metal.MmioWindow`, `metal.Reg[BITS, ACCESS]`)

```karsis
public enum RegAccess {
    RO, // Read-only
    WO, // Write-only
    RW  // Read-write
}
```

- **`public struct MmioWindow[usize LEN]`:** Opaque (contains package-private base address; cannot be aggregate-initialized via `MmioWindow[LEN]{}`), compile-time length-parameterized handle representing a declared fixed-address hardware MMIO device region, preventing arbitrary integer-to-pointer writes over kernel stacks, page tables, or spinlocks:
  - Constructed exclusively via `MmioWindow[LEN] metal.mmioWindow[u64 BASE, usize LEN]()` (`const require LEN > 0, BASE % 8 == 0, u64(LEN) <= metal.MAX_VIRT_ADDR, BASE <= metal.MAX_VIRT_ADDR - u64(LEN) + 1`; enforcing 8-byte alignment on `BASE` statically ensures `.reg` alignment depends solely on `offset`).
  - Provides `(Reg[BITS, ACCESS] reg) win.reg[usize BITS, RegAccess ACCESS](usize offset) immut` with `const require BITS == 8 || BITS == 16 || BITS == 32 || BITS == 64, LEN >= usize(BITS / 8)` and `require { offset <= LEN - usize(BITS / 8), offset % usize(BITS / 8) == 0 }`.
- **`public struct Reg[usize BITS, RegAccess ACCESS]`:** Opaque aligned MMIO register of width `BITS` (`BITS == 64` is ill-formed when `metal.HAS_MMIO_64 == false`), obtainable exclusively via `MmioWindow[LEN].reg[BITS, ACCESS](offset)`:
  - `bitset[BITS] reg.read() immut`: Volatile aligned hardware load. Calling `.read()` on `RegAccess.WO` is ill-formed.
  - `void reg.write(bitset[BITS] val) immut`: Volatile aligned hardware store. Calling `.write()` on `RegAccess.RO` is ill-formed.

#### 16.8.4 Paging, Physical Memory, and Barriers

*(Invoking any paging primitive in this clause — `pageRootGet`, `pageRootSet`, `pageRootSetAsid`, `mapPage`, `unmapPage`, `tlbFlushPage`, `tlbFlushAsid`, `tlbFlushAll` — on a target where `metal.HAS_MMU == false`, such as ARM Cortex-M, is compile-time ill-formed. **`metal.physMapSet`**, **`metal.physZeroPage`**, and **`metal.fence`** remain available on all `--metal` targets, including `HAS_MMU == false`. SMP TLB shootdown is pure Karsis on top of `metal.MmioWindow` IPIs, `metal.Atomic`, `metalTrap`, and `metal.tlbFlushPage` / `tlbFlushAsid`.)*

```karsis
public struct PageFlags {
pub 
    bool read
    bool write
    bool exec
    bool user
    bool cacheable // Ignored when `device == true` (`device` takes precedence for MMIO mappings)
    bool device
}

public enum PageSize {
    BASE,
    HUGE_2M,
    HUGE_1G
}

public enum BarrierKind {
    ACQUIRE,
    RELEASE,
    FULL,
    DEVICE_IO,
    INSTRUCTION
}
```

| Signature | Description |
| :--- | :--- |
| `pub fn metal.physMapSet(VirtAddr directMapBase, PageFrame physBase, u64 pageCount)` | Sets the physical-to-virtual direct-map window of `pageCount` pages of size `metal.PAGE_SIZE` (default: `directMapBase = 0`, `physBase = 0`, full range on identity-mapped boot and `HAS_MMU == false` targets). Traps if `pageCount == 0`, `!directMapBase.isPageAligned()`, `(pageCount - 1) > metal.MAX_VIRT_ADDR / u64(metal.PAGE_SIZE)`, `physBase.value() > u64.max - (pageCount - 1) * u64(metal.PAGE_SIZE) - (u64(metal.PAGE_SIZE) - 1)`, or `directMapBase.value() > metal.MAX_VIRT_ADDR - (pageCount - 1) * u64(metal.PAGE_SIZE) - (u64(metal.PAGE_SIZE) - 1)`. Stored globally with `SEQ_CST` ordering (or plain store + `BarrierKind.FULL` on `!HAS_ATOMIC_64` single-core boot targets). Used by `mapPage`, `unmapPage`, and `physZeroPage`. |
| `pub fn metal.pageRootGet() PageFrame` | Reads the active address-space root (`CR3` / `TTBR0_EL1` / `satp`). |
| `pub fn metal.pageRootSet(PageFrame root)` | Activates `root` and emits required architecture synchronization (`isb` / `sfence.vma`). |
| `pub fn metal.pageRootSetAsid(PageFrame root, u16 asid)` | Activates `root` tagged with address-space ID / PCID `asid` and emits required architecture synchronization (on targets without hardware PCID/ASID, falls back to `pageRootSet(root)` + `tlbFlushAll()`). |
| `pub fn metal.mapPage(PageFrame root, VirtAddr va, PageFrame pa, PageSize size, PageFlags flags, immut view[PageFrame] scratchTables) (usize used, Err err)` | Maps `va` to `pa` at granularity `size` (`BASE` = `metal.PAGE_SIZE`, `HUGE_2M`, `HUGE_1G`; returns `(0, Err.UNSUPPORTED)` if unsupported, `(0, Err.UNALIGNED)` if misaligned, `(0, Err.ALREADY_MAPPED)` if already mapped including overlapping superpages) with `flags`, zeroing and consuming `scratchTables[0:used]` for intermediate levels (`ensure used <= scratchTables.len`). Returns `(0, Err.OUT_OF_MEMORY)` without consuming frames if insufficient scratch frames are provided. |
| `pub fn metal.unmapPage(PageFrame root, VirtAddr va) Err` | Unmaps `va` from `root` (`Err.UNALIGNED`, `Err.NOT_MAPPED`; superpages unmap only when `va` is aligned to that superpage granularity). |
| `pub fn metal.tlbFlushPage(VirtAddr va)` | Invalidates TLB entries for `va`. |
| `pub fn metal.tlbFlushAsid(u16 asid)` | Invalidates non-global TLB entries tagged with `asid` (falls back to `tlbFlushAll()` on targets without PCID/ASID). |
| `pub fn metal.tlbFlushAll()` | Invalidates all non-global TLB entries. |
| `pub fn metal.physZeroPage(PageFrame page)` | Zeroes all `metal.PAGE_SIZE` bytes of physical `page` using a non-eliminable wipe so freed pages that may have held `secret` data are cleared. |
| `pub fn metal.fence(BarrierKind kind)` | Emits the target memory or instruction barrier. |

#### 16.8.5 Interrupts, Traps, and CPU Control

*(Scheduling **policy** — runqueues, priorities, FPU strategy — stays user/library-defined in pure Karsis with zero C/asm FFI. `<metal>` provides the minimal context-switch **mechanism** primitives below plus an optional thread-table schema.)*

```karsis
public enum TrapKind {
    IRQ,
    PAGE_FAULT,
    SYSCALL,
    TIMER,
    ILLEGAL_INST,
    OTHER
}

public struct TrapInfo {
pub 
    TrapKind kind
    VirtAddr faultAddr
    u32 vector
}
```

- **Trap Entry Hook & Deferred Preemption:** Bare-metal/kernel programs receive hardware traps and interrupts by defining `public void metalTrap(TrapInfo info, TrapHandle th)`. `public box TrapHandle` is an opaque compiler-provided second-class handle (cannot be copied, assigned, returned, or aggregate-initialized). `metal.switchContext` is **prohibited inside `metalTrap`** and while `lock_depth > 0`; instead, `metalTrap` requests deferred preemption via `th.requestResched()`, and the trap exit stub invokes the user-defined **`public void metalSchedule()`** hook (required whenever `th.requestResched()` is called anywhere in the program) cleanly on the interrupted thread's stack with local IRQs masked after restoring trap state (for the exact 7-field save/restore frame and two-stage trampoline, see [BACKEND_C17.md](targets/c17/BACKEND_C17.md) Section 9.3). Any runtime contract failure or `metal.halt()` inside `metalTrap` wipes active trap and interrupted-thread `secret` state before halting immediately.

| Signature | Description |
| :--- | :--- |
| `pub fn metal.irqDisable()` | Masks local CPU interrupts (`cli` / `daifset` / `csrci`). |
| `pub fn metal.irqEnable()` | Unmasks local CPU interrupts (`sti` / `daifclr` / `csrsi`). Traps dynamically if `lock_depth > 0 \|\| (in_trap && !orig_can_preempt)`. |
| `pub fn metal.irqSave() bool` | Atomically reads the current local IRQ enable state and masks local CPU interrupts, returning `true` iff IRQs were previously enabled. |
| `pub fn metal.irqRestore(bool prev)` | Restores local CPU interrupts to `prev` (unmasking only if `prev == true`; traps dynamically if `prev == true` while `lock_depth > 0 \|\| (in_trap && !orig_can_preempt)`). |
| `pub fn metal.irqEnabled() bool` | Returns `true` if local CPU interrupts are currently enabled. |
| `pub fn metal.waitForInterrupt()` | Suspends the core until the next interrupt (`hlt` / `wfi`). Prohibited inside `SpinLock.with`, `SpinLock.try with`, and `PerCpu.with` blocks (statically ill-formed lexically; traps dynamically if `lock_depth > 0 \|\| (in_trap && !orig_can_preempt)`). |
| `pub fn metal.pause()` | Spin-wait pipeline hint (`pause` / `yield`). |
| `pub fn metal.cpuId() (u32 id)` | Returns the dense logical CPU index of the current core (`ensure id < metal.MAX_CPUS`). On preemptive SMP kernels, callers should invoke `cpuId()` with local IRQs masked to avoid core-migration races. |
| `pub fn metal.hwCpuId() u64` | Returns the raw hardware core / hart / APIC identifier. |
| `pub fn metal.halt()` | Disables local interrupts, wipes active `secret` cleanup nodes (and, when called inside `metalTrap`, also the interrupted thread's `secret` nodes), scrubs registers/stack on Level 3 targets, and halts the core indefinitely (`noreturn`). |
| `pub fn th.requestResched()` | Sets the current core's deferred-preemption `need_resched` flag inside `metalTrap`. Programs calling `th.requestResched()` shall define `public void metalSchedule()`. |
| `public box Context` | Opaque, non-copyable, default-initializable (`metal.Context{}`) execution-context cell storing target callee-saved registers, `SP`, and runtime stack/cleanup state. |
| `pub fn metal.initContext[entryFn](Context ctx, view[u8] stack, u64 arg)` | Initializes `ctx` with a fresh initial stack frame invoking the compile-time entry function identifier `void entryFn(u64 arg)` (per Clause 7.6; `stack` shall be ABI-aligned, non-empty, and outlive the thread; traps if misaligned or too small). |
| `pub fn metal.switchContext(Context save, immut Context restore)` | Saves the current execution context into `save` and restores `restore` (`save` and `restore` shall not alias). **Requires local IRQs masked on entry and exit**, and is **prohibited inside `metalTrap` and while `lock_depth > 0`**. **Transitive `may_switch` Taint:** Any function calling (directly or indirectly) `metal.switchContext` or `metal.ThreadPool.switchTo` is tainted `may_switch`; keeping live `secret` scalars across a call to any `may_switch` function is statically **ill-formed**. |
| `public box ThreadPool[usize MAX_THREADS, usize STACK_BYTES]` | **Compiler-intrinsic global container** (`const require MAX_THREADS > 0, STACK_BYTES >= 4096`), initialized via `metal.ThreadPool[MAX_THREADS, STACK_BYTES]()` and usable directly as an `immut` global (prohibited as a local or `box` field). Exposes `void markRunning(usize idx) immut` (`require idx < MAX_THREADS`), `void initSlot[entryFn](usize idx, u64 arg) immut` (`require idx < MAX_THREADS`), and `void switchTo(usize saveIdx, usize restoreIdx) immut` (`require saveIdx < MAX_THREADS, restoreIdx < MAX_THREADS, saveIdx != restoreIdx`; acquiring-side SMP `running` handoff; inherits all `switchContext` rules). |

**Optional Pure-Karsis Thread-Table Schema** (local-only; pair with `ThreadPool` for global `immut` stacks):

```karsis
public enum ThreadState {
    EMPTY,
    READY,
    RUNNING,
    BLOCKED,
    EXITED
}

public box Thread[usize STACK_BYTES] {
pub 
    ThreadState state
    u8 priority
    u64 wakeTick
    Context ctx
    [STACK_BYTES]u8 stack // ABI-aligned (e.g., alignas(16))
}

public box ThreadTable[usize MAX_THREADS, usize STACK_BYTES] {
    const require: MAX_THREADS > 0, STACK_BYTES >= 4096
pub 
    [MAX_THREADS]Thread[STACK_BYTES] slots
    usize current
}
```

#### 16.8.6 SMP Atomics (`metal.Atomic[T]`)

```karsis
public enum AtomicOrder {
    RELAXED,
    ACQUIRE,
    RELEASE,
    ACQ_REL,
    SEQ_CST
}
```

- **`public box Atomic[type T]` (Compiler-Provided Hardware Cell Intrinsic):** A non-copyable lock-free hardware atomic cell where `T` shall be `bool`, `u32`, or `u64` (ill-formed for other types; `Atomic[u64]` is ill-formed when `metal.HAS_ATOMIC_64 == false`). May be declared as an `immut` global (e.g., `public immut metal.Atomic[u32] LOCK = metal.Atomic[u32](0)`):
  - `metal.Atomic[T](init)`: Intrinsic initializer for the atomic cell.
  - `T load[AtomicOrder ORDER]() immut`: Atomic load (`ORDER` in `RELAXED`, `ACQUIRE`, `SEQ_CST`).
  - `void store[AtomicOrder ORDER](T val) immut`: Atomic store (`ORDER` in `RELAXED`, `RELEASE`, `SEQ_CST`).
  - `(T prev, bool ok) compareExchange[AtomicOrder ORDER](T expected, T desired) immut`: **Strong** atomic CAS (no spurious failures). Accepts any `AtomicOrder` for success; failure ordering is derived automatically (`RELEASE`→`RELAXED`, `ACQ_REL`→`ACQUIRE`, others unchanged).
  - `T fetchAdd[AtomicOrder ORDER](T delta) immut`: Atomic wrapping fetch-and-add (`T` in `u32`, `u64`; ill-formed for `bool`; any `AtomicOrder`).
- **`public box SpinLock[type T]` (Compiler-Provided IRQ-Safe Synchronized Global Cell Intrinsic):** A non-copyable, **non-fair** (CAS test-and-set) spinlock-protected cell (`T` non-`secret`, first-class, non-nullable, `!containsSecret(T)`) storing an atomic `owner_cpu` (`--max-cpus < UINT32_MAX`), declarable as an `immut` global:
  - `metal.SpinLock[T](init)`: Intrinsic initializer for the locked value.
  - **Scoped Lock (`LOCK.with(T* data) { ... }`, `LOCK.with(immut T* data) { ... }`, or shorthand `LOCK.with(data) { ... }`):** Saves and masks local IRQs, increments `lock_depth`, acquires the lock (re-entrant acquisition on the owning core traps), and binds a non-escaping `T*` / `immut T*`. Prohibits `irqEnable`, `waitForInterrupt`, and `switchContext` while held. Releases lock, decrements `lock_depth`, and restores IRQs on every exit path.
  - **Non-Blocking Attempt (`LOCK.try with(T* data) { ... }`, `LOCK.try with(immut T* data) { ... }`, or shorthand `LOCK.try with(data) { ... }`, with optional `else { ... }`):** Single non-blocking CAS attempt; executes `else` if already locked (or re-entrant). `break`, `continue`, and `return` target the enclosing loop/function and release the lock before transferring control.
- **`public box PerCpu[type T]` (Compiler-Provided Core-Local Storage Intrinsic):** A non-copyable per-core storage cell (`T` non-`secret`, first-class, non-nullable, `!containsSecret(T)`) declarable **exclusively** as an `immut` global:
  - `metal.PerCpu[T](init)`: Intrinsic initializer for every core's slot with `init`.
  - **Scoped Zero-Copy Access (`PERCPU.with(T* data) { ... }`, `PERCPU.with(immut T* data) { ... }`, or shorthand `PERCPU.with(data) { ... }`):** Saves/masks local IRQs, increments `lock_depth`, sets a per-core `in_use` guard (re-entrant `.with` traps), binds non-escaping `T*` / `immut T*`, and restores state on every exit path. Prohibits `irqEnable`, `waitForInterrupt`, and `switchContext`. For small types (`sizeof(T) <= 64` bytes), `T read() immut` and `void write(T val) immut` are also provided.


### 16.9 `<os>` — Process and Environment *(Level 2 — Hosted)*

The `<os>` module provides zero-heap OS process controls and environment/argument access. All recoverable errors use `io.Err` (Clause 16.1.1).

- **Boundary with `<fs>` and `<net>` (No Overlap):** Filesystem tree operations reside exclusively in `<fs>` (Clause 16.2). Process state (`argc`/`argv`, environment variables, working directory `cwd`/`chdir`, `randomBytes`, `exit`) resides exclusively in `<os>`. Network sockets reside exclusively in `<net>` (Clause 16.10).

| Signature | Description |
| :--- | :--- |
| `pub fn os.argc() usize` | Returns the number of command-line arguments. |
| `pub fn os.argv(usize idx, view[char] buf) (usize n, io.Err err)` | Copies argument `idx` into `buf` (`ensure n <= buf.len`). Returns `io.Err.INVALID_ARG` if `idx >= os.argc()`, or `io.Err.BUFFER_TOO_SMALL` if `buf` is insufficient. |
| `pub fn os.getenv[type T](immut view[char] key, view[T] buf) (usize n, io.Err err)` | Copies the environment variable `key` into `buf` (`T` shall be `char` or `secret u8`, deduced from `buf` per Clause 7.6; `ensure n <= buf.len`). Rejects empty keys or keys containing embedded NUL (`'\0'`) with `io.Err.INVALID_ARG`; returns `io.Err.NOT_FOUND` if absent or `io.Err.BUFFER_TOO_SMALL` if `buf` is insufficient. When `T` is `secret u8`, copies directly into `secret` storage without passing through unzeroized buffers, and wipes `buf` on any error (note: the host OS process environment block itself lies outside Karsis's zeroization boundary). |
| `pub fn os.cwd(view[char] buf) (usize n, io.Err err)` | Copies the process's current working directory path into `buf` (`ensure n <= buf.len`). |
| `pub fn os.chdir(immut view[char] path) io.Err` | Changes the process's current working directory. Rejects empty paths, embedded NUL, or `path.len >= fs.MAX_PATH` with `io.Err.INVALID_ARG`. |
| `pub fn os.randomBytes[type T](view[T] buf) io.Err` | Fills `buf` (`T` shall be `u8` or `secret u8`, deduced from `buf` per Clause 7.6) with cryptographically secure random bytes from the host OS CSPRNG. When `T` is `secret u8`, writes directly into `secret` storage (looping until all `buf.len` bytes are filled, and wiping `buf` on any partial-read error). |
| `pub fn os.exit(i32 code)` | Wipes active `secret` storage on the **calling thread/task only** (sibling tasks' `secret` buffers are not wiped by `os.exit`), performs Level 3 scrubbing when present, and terminates the process immediately with `code` (`noreturn`; does not run `defer` and does **not** join live streams). Prohibited inside `stream[T, N]` producers. |


### 16.10 `<net>` — TCP and UDP Networking *(Level 2 — Hosted)*

The `<net>` module provides zero-heap TCP and UDP network sockets backed by generational handles. All recoverable errors use `io.Err` (Clause 16.1.1).

- **Zero-Heap & Generational Handles:** All socket handles (`TcpListener`, `TcpConn`, `UdpSocket`) are opaque generational handles backed by the same thread-safe static descriptor table sized by `--max-fds=<N>` as `fs.File` (Clause 16.2.1), returning `(nil, io.Err.TABLE_FULL)` when exhausted, preventing f64-close UB, and automatically closing upon Clause 11.4 `service` unwind.
- **DNS Resolution Externalized:** Host `getaddrinfo` (which may allocate on the heap, `dlopen` plugins, or block uncancellably) is intentionally excluded from `karsis/std/`, keeping Clause 16.0(1)'s Zero-Heap Guarantee free of heap-allocating host APIs. Hostname resolution can be implemented in **pure Karsis** as a zero-heap UDP DNS client under `karsis/libs/dns` using `net.udpBind`, `sendTo`, and `recvFrom` (and optionally parsing `/etc/hosts` via `<fs>`).

#### 16.10.1 Types

```karsis
public struct IpAddr {
pub 
    [16]u8 octets
    bool v6
}

public struct SocketAddr {
pub 
    IpAddr ip
    u16 port
}
```

- `IpAddr net.ipv4(u8 a, u8 b, u8 c, u8 d)` (places `a, b, c, d` in `octets[0..3]` with `octets[4..15] == 0` and `v6 == false`; the `<net>` bridge ignores `octets[4..15]` when `!v6`) / `IpAddr net.ipv6([16]u8 octets)` (`v6 == true`): Construct IPv4 and IPv6 addresses.
- **`public struct TcpListener`**, **`public struct TcpConn`**, **`public struct UdpSocket`**: Opaque generational handles. `TcpConn` implements `io.Reader` and `io.Writer` (enabling zero-overhead use with `io.copyN`).

#### 16.10.2 TCP and UDP Operations

| Signature | Description |
| :--- | :--- |
| `pub fn net.tcpListen(SocketAddr addr) (TcpListener? ln, io.Err err)` | Binds (with `SO_REUSEADDR` enabled so rapid restarts avoid `TIME_WAIT` `ADDR_IN_USE` errors) and listens on TCP `addr`. Returns `(nil, err)` on failure (`err != io.Err.OK`, e.g., `io.Err.ADDR_IN_USE`). |
| `pub fn ln.localAddr() (SocketAddr addr, io.Err err) immut` | Returns the bound local `SocketAddr` of `ln` (`(SocketAddr{}, io.Err.CLOSED)` if closed). |
| `pub fn ln.accept() (TcpConn? conn, SocketAddr peer, io.Err err)` | Accepts an incoming TCP connection (uses polled/cancellable OS waits when inside a producer). On error (`err != io.Err.OK`), returns `(nil, SocketAddr{}, err)`. |
| `pub fn ln.close() io.Err` | Closes the listener and advances its handle generation (safe against f64-close → `io.Err.CLOSED`). |
| `pub fn net.tcpConnect(SocketAddr addr, time.Duration timeout) (TcpConn? conn, io.Err err)` | Opens an outbound TCP connection to `addr` within `timeout` (`time.from[time.NS](0)` waits indefinitely, subject to cancellation in producers). Returns `io.Err.CONN_REFUSED` or `io.Err.TIMED_OUT` on failure. |
| `pub fn conn.peerAddr() (SocketAddr addr, io.Err err) immut` | Returns the remote peer's `SocketAddr` for `conn` (`(SocketAddr{}, io.Err.CLOSED)` if closed). |
| `pub fn conn.read(view[u8] buf) (usize n, io.Err err)` | Implements `io.Reader`; reads up to `buf.len` bytes (`ensure n <= buf.len`). Returns `io.Err.BUSY` if the slot's **read-busy** flag is held by `net.readStream`, or `io.Err.CLOSED` if closed. |
| `pub fn conn.readSecret(view[secret u8] buf) (usize n, io.Err err)` | Reads up to `buf.len` bytes directly into a `secret u8` buffer (`ensure n <= buf.len`), matching `fs.File.readSecret`. Returns `io.Err.BUSY` if **read-busy** is held by `net.readStream`, or `io.Err.CLOSED` if closed. |
| `pub fn conn.write(immut view[u8] data) (usize n, io.Err err)` | Implements `io.Writer`; writes up to `data.len` bytes (`ensure n <= data.len`). Full-duplex safe alongside `net.readStream` (`net.readStream` sets only **read-busy**). Returns `io.Err.CLOSED` if closed. |
| `pub fn conn.shutdownWrite() io.Err` | Half-closes the write direction so peers observe EOF while `conn.read` / `net.readStream` continues draining incoming data. Returns `io.Err.CLOSED` if closed. |
| `pub fn conn.setTimeout(time.Duration timeout) io.Err` | Sets read/write I/O timeout on `conn` (`time.from[time.NS](0)` clears the timeout / waits indefinitely). Returns `io.Err.BUSY` if **read-busy** is held by `net.readStream`, or `io.Err.CLOSED` if closed. |
| `pub fn net.readStream[usize N](TcpConn conn) (stream[io.Chunk[N], 1] s)` | Stream producer adapter for `TcpConn` (`const require N > 0`). Sets only **read-busy** (leaving `conn.write`/`conn.shutdownWrite` usable for full-duplex I/O), transfers ownership per Clause 16.1.4, reads chunks of up to `N` bytes (zeroing `buf[count:N]` on short chunks and using polled/bounded-timeout OS reads), and reports I/O errors via `Chunk.err()`. On clean EOF or consumer `break`, clears `read-busy`, restores caller service-epoch ownership, and closes only `s`; closes `conn` only on I/O error or fault unwind. |
| `pub fn conn.close() io.Err` | Closes `conn` and advances its handle generation. Returns `io.Err.BUSY` if owned by `net.readStream` (read-busy), or `io.Err.CLOSED` on f64-close. |
| `pub fn net.udpBind(SocketAddr addr) (UdpSocket? sock, io.Err err)` | Binds a UDP socket to `addr` (e.g., `io.Err.ADDR_IN_USE`). |
| `pub fn sock.recvFrom(view[u8] buf) (usize n, SocketAddr peer, io.Err err)` | Receives a UDP datagram into `buf` (`ensure n <= buf.len`) and returns the sender's `SocketAddr`. If the incoming datagram exceeds `buf.len`, excess bytes are discarded and `(buf.len, peer, io.Err.BUFFER_TOO_SMALL)` is returned. On other errors, returns `(0, SocketAddr{}, err)`. |
| `pub fn sock.sendTo(immut view[u8] data, SocketAddr dst) (usize n, io.Err err)` | Sends `data` to `dst` (`ensure n <= data.len`). Returns `io.Err.INVALID_ARG` on address-family mismatch between `sock` and `dst`. |
| `pub fn sock.close() io.Err` | Closes `sock` and advances its handle generation. |

---

### 16.11 `<atomic>` — Freestanding Atomics *(Level 1 — Core)*

The `<atomic>` module provides zero-heap atomic primitives usable both in hosted programs and under `--metal` (no `HostedOnly` restriction; lowers to hardware atomic builtins). In Karsis 0.6, `AtomicOrder` (`RELAXED`, `ACQUIRE`, `RELEASE`, `ACQ_REL`, `SEQ_CST`) lives in `std/atomic` so both hosted and `--metal` code share a single ordering enum.

| Declaration | Semantics |
| :--- | :--- |
| `pub enum atomic.AtomicOrder` | Memory ordering: `RELAXED`, `ACQUIRE`, `RELEASE`, `ACQ_REL`, `SEQ_CST`. |
| `pub struct atomic.Bool` | Wraps a single `bool` accessed with sequentially consistent (`__ATOMIC_SEQ_CST`) operations. Constructible via `atomic.Bool(bool)` or zero-init `atomic.Bool{}`. |
| `pub fn load() bool immut` | Atomically loads and returns the current boolean value. |
| `pub fn store(bool v)` | Atomically stores `v` into `b` (requires mutable receiver). |
| `pub fn swap(bool v) bool` | Atomically replaces `b` with `v` and returns the previous value (requires mutable receiver). |

---

### 16.12 `<binary>` — Endianness and Byte Serialization *(Level 1 — Core)*

The `<binary>` module is freestanding (`--metal` safe) and provides the canonical `Endian` enum and compile-time byte-order serialization/deserialization helpers (replacing the duplicate definitions previously split between `<slice>` and `<ct>`):

```karsis
pub enum Endian {
    LE, // Little-endian
    BE  // Big-endian
}
```

| Signature | Contract / Behavior |
| :--- | :--- |
| `pub fn toBytes[Endian Order, type T](view[u8] dst, T x)` | Serializes non-`secret` unsigned `T` (`u16`/`u32`/`u64`) into `dst` with compile-time byte order `Order` (`require dst.len >= sizeof(T)`). |
| `pub fn fromBytes[type T, Endian Order](immut view[u8] src) T` | Deserializes non-`secret` unsigned `T` (`u16`/`u32`/`u64`) from `src` with compile-time byte order `Order` (`require src.len >= sizeof(T)`). |

*(Secret byte serialization remains in `std/ct` using `binary.Endian`.)*

---

## Future / Planned Directions (Informative)

No unimplemented draft items are currently queued in this section.

---

## Annex A (Informative) — Reference Lowering to ISO C17

The complete reference lowering to ISO C17 — including identifier/type mangling, exact C memory layouts, `--mode=lib` C/C++ export ABI and boundary validation, companion `<pkg>_secret.c` TU isolation, `karsis_ct_<arch>.S`, `--hardened-checks` fail-fast scrub-and-trap emission, `pthread`/`CreateThread` stream/channel/cancel-pipe runtime mechanics, FD-table locking, and reference C templates — has been separated into the companion backend profile: **[BACKEND_C17.md](targets/c17/BACKEND_C17.md)**.

---

## Annex B (Informative) — Complete Example

```karsis
pub struct Arbitrary[usize Z] {
    const require 0 < Z < 100

    i32 x: -200 < x < 200, x % 4 == 0
    f32 y
    [Z]i32 array: 0 < array < 100 // Applies to every element

    pub [60]char name // Public fields cannot declare invariants

    pub Arbitrary(i32 x, f32 y, [Z]i32 arr, [60]char nam) {
        require -200 < x < 200, x % 4 == 0, 0 < arr < 100
        this.x = x
        this.y = y
        this.array = arr
        this.name = nam
    }

    pub fn sumReturn() f32 immut {
        return f32(this.x) + this.y
    }

    pub fn diffReturn() f32 immut {
        return f32(this.x) - this.y
    }
}

fn sumAndDiff[usize N](immut Arbitrary[N]* arb) (f32 sum, f32 difference) {
    sum = arb.sumReturn()        // Automatic dereference
    difference = arb.diffReturn()
    return                       // Returns named values sum and difference
}

fn main() i32 {
    a := Arbitrary[10](12, 20.0f, [10]i32{1..10}, "Lol")
    x, y := sumAndDiff(&a)
    _ = x
    _ = y
    return 0
}
```

---

## Annex C (Normative) — Formal Grammar (EBNF)

This annex specifies the complete concrete syntax of Karsis using ISO/IEC 14977 EBNF notation (`[ ... ]` optional, `{ ... }` zero or more repetitions, `|` alternation, `"..."` terminal tokens). Semicolons `;` shown below may be omitted where inserted by Automatic Semicolon Insertion (Clause 5.5).

### C.1 Translation Unit and Top-Level Declarations

```ebnf
translation_unit = [ package_decl ] { import_dir } { top_level_decl } ;

package_decl     = "package" ident ";" ;
import_dir       = "import" ( ident | string_lit ) [ "as" ident ] ";" ;

top_level_decl   = type_alias
                 | const_require
                 | global_decl
                 | struct_decl
                 | box_decl
                 | enum_decl
                 | interface_decl
                 | func_decl ;

vis_mod          = "pub" ;
local_type_alias = "type" ident "=" type ";" ;
type_alias       = [ vis_mod ] local_type_alias ;
const_require    = "const" "require" contract_body ;

/* `secret` shall not appear in `global_decl` with either `const` or `immut` (Clauses 7.4, 7.5);
   `const`/`immut` on a `view[T]` global binding implies read-only element access (`immut view[T]`). */
global_decl      = [ vis_mod ] ( "const" | "immut" ) unqual_type ident "=" expr ";"
                 | [ vis_mod ] ( "const" | "immut" ) ident ":=" expr ";" ;
```

### C.2 User-Defined Types

```ebnf
struct_decl      = [ vis_mod ] "struct" ident [ type_params ]
                   "{" { struct_item } "}" [ ";" ] ;

box_decl         = [ vis_mod ] "box" ident [ type_params ]
                   "{" { box_item } "}" [ ";" ] ;

struct_item      = const_require
                 | [ vis_mod ] field_decl
                 | [ vis_mod ] ctor_decl
                 | [ vis_mod ] method_decl ;

box_item         = const_require
                 | [ vis_mod ] field_decl
                 | [ vis_mod ] method_decl ; /* Boxes have methods, no user constructors (Clause 6.4.4) */

field_decl       = type ident [ ":" contract_list ] ";" ; /* For guarded-nil invariants (`x == nil || P(x)`), parenthesize `&&` inside `P(x)` because `,` separates top-level clauses (Cl. 11.1–11.2) */

ctor_decl        = ident "(" [ param_list ] ")" fn_block [ ";" ] ;

method_decl      = "fn" ident [ type_params ] "(" [ param_list ] ")" [ return_spec ] [ "immut" ] fn_block [ ";" ] ;

enum_decl        = [ vis_mod ] "enum" ident
                   "{" enum_member { ( "," | ";" ) enum_member } [ "," | ";" ] "}" [ ";" ] ;
enum_member      = ident [ "=" expr ] ;

interface_decl   = [ vis_mod ] "interface" ident "{" { iface_method } "}" [ ";" ] ;
iface_method     = "fn" ident "(" [ param_list ] ")" [ return_spec ] [ "immut" ]
                   ( ";" | "{" { require_clause | ensure_clause } "}" [ ";" ] ) ;
```

### C.3 Functions, Parameters, and Contracts

```ebnf
func_decl        = [ vis_mod ] [ "service" ] "fn" ident
                   [ type_params ] "(" [ param_list ] ")" [ return_spec ] fn_block [ ";" ] ;

/* Leading `const_require` clauses in `fn_block` are parsed greedily as part of the contract
   prolog before the first `stmt`. */
fn_block         = "{" { require_clause | ensure_clause | const_require } { stmt } "}" ;

return_spec      = unqual_type
                 | "(" unqual_type ident { "," unqual_type ident } [ "," ] ")"
                 | "(" unqual_type "," unqual_type { "," unqual_type } [ "," ] ")" ;

type_params      = "[" type_param { "," type_param } [ "," ] "]" ;
/* Note: stdlib compiler intrinsics (e.g. `metal.initContext[entryFn]`) may additionally accept
   compile-time function identifiers inside `[...]` (Clause 7.6). */
type_param       = "type" ident
                 | unqual_type ident ;

type_args        = "[" type_arg { "," type_arg } [ "," ] "]" ;
type_arg         = unqual_type | const_arg_expr ;
const_arg_expr   = expr ;

param_list       = variadic_param [ "," ]
                 | param { "," param } [ "," variadic_param ] [ "," ] ;
/* `immut T... name` is permitted on variadic parameters (elements are already `immut view[T]`, Clause 6.2(5)). */
param            = type ident ;
variadic_param   = type "..." ident ;

require_clause   = "require" contract_body ;
ensure_clause    = "ensure" contract_body ;
contract_body    = contract_list ";"
                 | "{" [ expr { ( "," | ";" ) expr } [ "," | ";" ] ] "}" [ ";" ] ;
contract_list    = expr { "," expr } ;
```

### C.4 Types

```ebnf
/* Parenthesized grouping is required for `[N](T?)`, `([N]T)?`, `[N](secret T)`, and `([N]T)*`;
   splitting `"secret"` out of `unqual_type` prevents `secret T?`, `secret T?*`, and prefix
   `secret [N]T` (use canonical `[N](secret T)`), and `[ "?" ]` prevents nested `T??`. */
type             = [ "immut" ] unqual_type ;
unqual_type      = { array_prefix } unqual_core
                 | "secret" unqual_core [ "*" ]
                 | unqual_core [ "?" | "*" ] ;
unqual_core      = "(" unqual_type ")"
                 | base_type ;
array_prefix     = "[" expr "]" ;

base_type        = fundamental_type
                 | builtin_generic
                 | "slot" "." "Handle"
                 | qualified_ident [ type_args ] ;

fundamental_type = "bool" | "char"
                 | "i8" | "i16" | "i32" | "i64"
                 | "u8" | "u16" | "u32" | "u64"
                 | "usize" | "f32" | "f64" | "void" ;

builtin_generic  = "bitset" "[" const_arg_expr "]"
                 | "view" "[" unqual_type "]"
                 | "stream" "[" unqual_type "," const_arg_expr "]"
                 | "vec" "[" unqual_type "]"
                 | "slot" "[" unqual_type "]" ;

qualified_ident  = ident [ "." ident ] ;
```

### C.5 Statements

```ebnf
/* Parsing Note: In `stmt` and `expr`, disambiguating prefix array types `[N]T` and `[...]`
   type arguments from indexing uses balanced-bracket lookahead after `[` and the Clause 7.6
   package-wide type-name pre-scan. */
block            = "{" { stmt } "}" ;

stmt             = const_require
                 | local_type_alias
                 | var_decl
                 | short_decl
                 | assign_stmt
                 | inc_dec_stmt
                 | stream_send_stmt
                 | if_stmt
                 | switch_stmt
                 | for_stmt
                 | loop_stmt
                 | with_stmt
                 | try_with_stmt
                 | defer_stmt
                 | return_stmt
                 | break_stmt
                 | continue_stmt
                 | expr_stmt
                 | block [ ";" ] ;

/* `const` and `secret` shall not be combined in `var_decl_body` (Clause 7.5). `const`/`immut`
   on a `view[T]` binding implies read-only element access (`immut view[T]`, Clause 6.2(2)). */
var_decl_body    = ( "const" unqual_type | type ) ident "=" expr ;
var_decl         = var_decl_body ";" ;

short_decl_body  = [ "const" | "immut" ] lhs_ident { "," lhs_ident } ":=" expr ;
short_decl       = short_decl_body ";" ;
lhs_ident        = ident | "_" ;

assign_body      = "_" "=" expr
                 | postfix_expr assign_op expr
                 | assign_lhs "," assign_lhs { "," assign_lhs } "=" expr ;
assign_stmt      = assign_body ";" ;
assign_lhs       = "_" | postfix_expr ;
assign_op        = "=" | "+=" | "-=" | "*=" | "/=" | "%="
                 | "&=" | "|=" | "^=" | "<<=" | ">>=" ;

inc_dec_body     = postfix_expr ( "++" | "--" ) ;
inc_dec_stmt     = inc_dec_body ";" ;
stream_send_stmt = postfix_expr "<-" expr ";" ;

/* Unparenthesized top-level `composite_lit` operands in `if`, `for`, and `switch` header
   expressions are prohibited to avoid ambiguity with the block-opening `{` (parenthesize
   when needed, e.g., `if (Point{1, 2}).eq(p) { ... }`; nested literals inside calls such as
   `if p.eq(Point{1, 2}) { ... }` are already delimited by parentheses). */
if_stmt          = "if" expr block [ "else" ( if_stmt | block ) ] [ ";" ] ;

switch_stmt      = "switch" expr "{" { case_clause } [ default_clause ] "}" [ ";" ] ;
case_clause      = "case" expr { "," expr } block [ ";" ] ;
default_clause   = "default" block [ ";" ] ;

for_stmt         = [ ident ":" ] "for" for_header block [ ";" ] ;
for_header       = for_range_hdr
                 | for_3clause_hdr
                 | expr ;
for_range_hdr    = [ [ type ] lhs_ident ":=" ] "range" range_expr
                 | lhs_ident [ "," lhs_ident ] ":=" "range" expr ;
for_3clause_hdr  = [ simple_stmt ] ";" [ expr ] ";" [ post_stmt ] ;
post_stmt        = assign_body | inc_dec_body ;
simple_stmt      = var_decl_body | short_decl_body | assign_body | inc_dec_body ;

loop_stmt        = [ ident ":" ] "loop" block [ ";" ] ;
/* `with_stmt` covers `SpinLock.with(d)`, `PerCpu.with(d)`, and `slot[T].with(h, elem)`. */
with_stmt        = postfix_expr "." "with" "(" [ expr "," ] [ type ] ident ")" block [ ";" ] ;
/* `try with` is a dedicated statement with an optional `else block` (never nested inside
   expressions, `const`, `for`-init, or `defer`). `break`, `continue`, and `return` inside
   a `with`, `try with`, or `else` block target the enclosing loop/function and release the
   lock on exit. (`postfix_expr` stops before `.with(` / `.try with(`.) */
try_with_stmt    = postfix_expr "." "try" "with" "(" [ type ] ident ")" block [ "else" block ] [ ";" ] ;

defer_stmt       = "defer" ( assign_stmt | inc_dec_stmt | expr_stmt | block [ ";" ] ) ;
return_stmt      = "return" [ expr | "{" expr ( "," | ";" ) expr { ( "," | ";" ) expr } [ "," | ";" ] "}" ] ";" ;
break_stmt       = "break" [ ident ] ";" ;
continue_stmt    = "continue" [ ident ] ";" ;
expr_stmt        = expr ";" ;
```

### C.6 Expressions

```ebnf
expr             = logic_or ;
logic_or         = logic_and { "||" logic_and } ;
logic_and        = bit_or { "&&" bit_or } ;
bit_or           = bit_xor { "|" bit_xor } ;
bit_xor          = bit_and { "^" bit_and } ;
bit_and          = equality { "&" equality } ;
equality         = relational { ( "==" | "!=" ) relational } ;

/* Monotonic chained comparisons (`a < b <= c` or `a > b >= c`) and element-wise array comparisons */
relational       = shift
                   [ ( ( "<" | "<=" ) shift { ( "<" | "<=" ) shift } )
                   | ( ( ">" | ">=" ) shift { ( ">" | ">=" ) shift } ) ] ;

shift            = additive { ( "<<" | ">>" ) additive } ;
additive         = multiplicative { ( "+" | "-" ) multiplicative } ;
multiplicative   = unary { ( "*" | "/" | "%" ) unary } ;

unary            = ( "+" | "-" | "&" | "!" | "~" | "try" ) unary
                 | postfix_expr ;

/* Because Karsis has no function pointers, `ident[...](...)` is unambiguously a generic call
   or type conversion (Clause 7.6). */
postfix_expr     = primary { postfix_op } ;
postfix_op       = [ type_args ] "(" [ arg_list ] ")"
                 | "[" [ expr ] ":" [ expr ] "]"
                 | "[" expr "]"
                 | "." ident ;

arg_list         = arg { "," arg } [ "," ] ;
arg              = expr [ "..." ] ;

primary          = ident
                 | fundamental_type "." ( "min" | "max" ) /* Semantically restricted to integer types and `usize` (Cl. 6.1) */
                 | "this"
                 | "nil" | "true" | "false"
                 | int_lit | float_lit | char_lit | string_lit
                 | ( "sizeof" | "alignof" ) "(" unqual_type ")"
                 | "declassify" "(" expr ")" /* Prohibited inside require:, ensure:, const require:, and private field invariants (Cl. 7.5(b)) */
                 | conversion_expr
                 | composite_lit
                 | "(" expr ")" ;

/* Go-style explicit conversions (`u8(x)`, `bitset[8](u)`, `view[char](buf)`, `secret(expr)`);
   disambiguated from function calls via the Clause 7.6 package-wide declaration pre-scan (matching
   `composite_lit`), and disambiguated from single-argument `struct` constructor invocations
   by the typechecker (which resolves `T(arg)` to a constructor call whenever `T` is a user-defined
   `struct` with a matching constructor; `box`es do not declare user constructors, Clause 6.4.4).
   Leading `(` and outer `[ "?" ]` are disallowed to prevent C-style `(T)(x)` / `(Point){1, 2}`. */
conversion_expr  = [ "secret" ] base_type "(" expr ")"
                 | "secret" "(" expr ")" ;

composite_lit    = "secret" base_type /* `"secret"` permitted semantically only for `bitset[N]` with `N <= 64` */
                   "{" [ expr { "," expr } [ "," ] ] "}"
                 | { array_prefix } base_type
                   "{" [ range_expr | expr { "," expr } [ "," ] ] "}"
                 | base_type "?" "{" "}" /* Standalone empty nullable composite literal; yields nil (Cl. 6.1) */
                 | array_prefix { array_prefix } "(" [ "secret" ] { array_prefix } base_type [ "?" ] ")"
                   "{" [ range_expr | expr { "," expr } [ "," ] ] "}" ;
range_expr       = additive ".." additive ;
```

### C.7 Lexical Terminals

Lexical tokens `ident`, `int_lit`, `float_lit`, `char_lit`, and `string_lit` follow ISO/IEC 9899:2024 (C23) lexical rules (Clauses 5.2 and 5.4, subject to Karsis keyword/reserved-name exclusions in Clauses 5.2–5.3, exclusion of C integer type suffixes, prohibition of leading-zero octal `int_lit`s in favor of the `0o`/`0O` prefix, the `float_lit` decimal-digit rule after `.` so `1..10` lexes unambiguously as `int_lit`, `..`, `int_lit`, and canonical `char`/`[L]char` literal typing in Clause 5.4).
