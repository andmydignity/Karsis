# Karsis Programming Language Specification

**Document Type:** Language Specification
**Date:** December 2026

## 1 Scope

This specification defines the syntax, static semantics, dynamic semantics, type system, contract verification model, memory model, package structure, standard library, and conformance requirements of the Karsis programming language.

Karsis is a statically verified, contract-based systems programming language. It omits constructs whose memory, termination, or control-flow safety cannot be statically bounded or verified.

A conforming implementation may compile Karsis to native machine code or lower it to a target language. Target-specific ABI, memory layout, symbol mangling, and runtime profiles are outside the scope of this specification.

## 2 Normative references

The following documents are referred to in the text in such a way that some or all of their content constitutes requirements of this document:

* **ISO/IEC 9899:2024**, *Information technology — Programming languages — C* (baseline for C-derived lexical structure and operator precedence where explicitly referenced).

* **ISO/IEC 14977:1996**, *Information technology — Syntactic metalanguage — Extended BNF* (notation used in Annex B).

* **IEEE 754-2019**, *IEEE Standard for Floating-Point Arithmetic* (representation and semantics of `f32` and `f64`).

## 3 Terms and definitions

### 3.1 Normative terminology

For the purposes of this document, the following verbal forms apply:

* **shall** indicates a requirement;

* **shall not** indicates a prohibition;

* **should** indicates a recommendation;

* **may** indicates a permission;

* **ill-formed** denotes a program violating a syntactic or static semantic requirement, which a conforming implementation shall reject with a diagnostic;

* **implementation-defined** denotes behavior that each conforming implementation shall define and document.

### 3.2 Technical definitions

* **contract**: A compile-time and optionally runtime boolean specification expressed by `require` (precondition), `ensure` (postcondition), or a package-private field invariant.

* **Value Range Analysis (VRA)**: Static abstract interpretation over integer values combining Interval and Congruence (Strided Interval) Analysis with integer-only Difference-Bound Constraints (`x - y <= c`) over local integer variables, `.len`, and constants.

* **second-class type**: A type whose values cannot be copied, stored in ordinary `struct` types, or returned from functions, and whose lifetime is strictly bound to lexical scope or call boundaries.

* **Karex mode**: An opt-in execution mode (`.krx` source files) enabling scope-governed dynamic heap containers (`vec[T]` and `slot[T]`).

## 4 Conformance, execution modes, and capability levels

### 4.1 Execution modes

Karsis defines two execution modes determined by source file extension:

1. **Standard mode (`.krs`)**: Heap allocation is prohibited; all storage is static or stack-allocated. `vec[T]` and `slot[T]` are ill-formed.

2. **Karex mode (`.krx`)**: Scoped, linear heap allocation is permitted exclusively via `vec[T]` and `slot[T]` (Clause 14).

### 4.2 Capability levels

Karsis defines three progressive capability levels:

| Level | Name | Required capabilities | 
| ----- | ----- | ----- | 
| Level 1 | Core | Core language semantics, type system, VRA, borrow and aliasing checks, `std/atomic`, `std/binary`, `std/conv` (excluding hosted `conv.fmtFloat`), `std/ct` (abstract non-interference and zeroization), `std/math` (excluding hosted transcendentals), `std/slice`, freestanding `std/io` (`Reader`, `Writer`, `Chunk`, `Parsed`), and freestanding `std/time` (`Duration`, `DateTime`, `Deadline`, `Cancel`, `NS`..`SEC`, `ns`..`sec`, `from`, `to`, `isZero`, `toUTC`, `toSystemTime`, `noDeadline`, `cancelNone`, `cancelWithDeadline`, `cancelWithFlag`, `Cancel.cancelled`). | 
| Level 2 | Hosted (OS-access) | Level 1, plus hosted `std/io`, `std/fs`, `std/net`, `std/os`, hosted `std/time` (`now`, `unixNow`, `utcNow`, `diff`, `sleep`, `after`, `Instant.elapsed`, `Deadline.expired`, `Deadline.remaining`, `Cancel.expired`, `Cancel.done`, `Cancel.remaining`), hosted `conv.fmtFloat`, hosted `std/math` transcendentals, and concurrent `stream[T, N]`. | 
| Level 3 | Low-level | Level 1 (optionally Level 2), plus `std/metal` (Clause 16.8) and hardware-level `secret` constant-time guarantees (no branch-predictor, cache, register, or stack leakage; isolated compilation unit; register and stack scrubbing; speculation barriers). | 

### 4.3 Conforming implementations

A conforming implementation shall reject ill-formed programs with a diagnostic, enforce static VRA verification, enforce always-on boundary and Karex container checks (Clauses 14 and 15.3), and emit hardened runtime checks when `--hardened-checks` is enabled (Clause 11.4).

## 5 Lexical elements

### 5.1 Comments

Single-line comments begin with `//` and terminate at end of line. Delimited comments are enclosed in `/*` and `*/` and do not nest.

### 5.2 Identifiers and reserved names

1. Identifiers follow ISO/IEC 9899:2024 lexical rules (an ASCII letter followed by letters, digits, or underscores). Except for the standalone blank identifier `_`, user identifiers shall not begin with `_`, end with `_`, or contain `__`.

2. Any identifier containing the uppercase substring `KARSIS` is reserved for implementation lowering and shall not appear in user code.

3. Keywords of target languages that are not Karsis keywords are permitted as Karsis identifiers. Implementations shall escape target-colliding identifiers and macros during lowering using a namespace disjoint from user identifiers.

4. Recommended naming conventions: `PascalCase` for types (`struct`, `box`, `enum`, `interface`); `camelCase` for functions, methods, fields, parameters, and local variables; `UPPER_SNAKE_CASE` for `enum` members and `const` bindings.

### 5.3 Keywords

The following tokens are reserved keywords:

* **Control flow**: `if`, `else`, `for`, `range`, `loop`, `switch`, `case`, `default`, `break`, `continue`, `defer`, `with`, `try`, `return`, `require`, `ensure`

* **Modifiers**: `const`, `immut`, `secret`, `tiled`, `cold`, `pub`, `service`

* **Declarations**: `fn`, `struct`, `enum`, `interface`, `box`, `type`

* **Fundamental and built-in types**: `bool`, `char`, `i8`, `i16`, `i32`, `i64`, `u8`, `u16`, `u32`, `u64`, `usize`, `f32`, `f64`, `void`, `bitset`, `view`, `stream`, `vec`, `slot`

* **Special values, queries, and directives**: `nil`, `true`, `false`, `this`, `sizeof`, `alignof`, `declassify`, `package`, `import`, `as`

### 5.4 Literals and ranges

1. **Numeric literals**: Integer, floating-point, and boolean literals follow ISO/IEC 9899:2024 lexical rules, subject to the following modifications:

   * A `.` following decimal digits begins a fractional part only when immediately followed by a decimal digit (so `1..10` lexes as `int_lit`, `..`, `int_lit`).

   * Integer, bit-precise, decimal floating-point, and encoding suffixes or prefixes (`u`, `U`, `l`, `L`, `ll`, `LL`, `wb`, `WB`, `df`, `dd`, `dl`, `DF`, `DD`, `DL`, `u8`) are prohibited; `f` and `F` on `f32` literals are permitted.

   * Leading-zero octal integer literals (e.g., `010`, `00`) are ill-formed. Octal literals shall use the `0o` or `0O` prefix. `0`, `0x`/`0X`, and `0b`/`0B` retain their standard meanings.

   * Unsuffixed numeric literals and pure-literal constant subexpressions (e.g., `-9223372036854775807 - 1`) are evaluated at arbitrary precision before range checking and adopt their target or sibling-operand numeric type via bidirectional propagation (Clause 6.6.1). When unconstrained, unsuffixed integer literals default to `i32` (ill-formed if out of `i32` range) and unsuffixed floating-point literals default to `f64`.

2. **Character literals**: Character literals (e.g., `'a'`, `'\n'`, `'\0'`) have canonical type `char` (unsigned 8-bit byte, Clause 6.1).

3. **String literals**: Compile-time string literals shall contain valid UTF-8 byte sequences. Their canonical expression type is `[L]char`, where `L` is the byte length including the terminating `'\0'`. They implicitly convert to `[N]char` (`N >= L`), `immut view[char]` (`.len == L - 1`), or `immut view[u8]` (`.len == L - 1`) per Clause 6.6.1.

4. **Range literals (`a..b`)**: Produce the inclusive integer sequence from `a` to `b`, stepping by `+1` if `a <= b` and by `-1` if `a > b`.

### 5.5 Punctuators and automatic semicolon insertion

1. **Automatic Semicolon Insertion (ASI)**: When tokenizing, a `;` is automatically inserted immediately after a line's final token if that token is an identifier, literal, `nil`, `this`, `immut`, `break`, `continue`, `return`, `++`, `--`, `)`, `]`, or `}`, provided the token is not enclosed within `(...)`. Consequently, an opening `{` on declarations or control-flow headers and a continuing `else` after `}` shall appear on the same line as the preceding token.

2. **Separators**: Inside `require { ... }`, `ensure { ... }`, `const require { ... }`, and `enum { ... }` blocks, both `,` and `;` (including ASI-inserted `;`) act as separators.

3. **Punctuator roles**:

   * `:` is reserved for loop labels (`outer: for ...`, `outer: loop ...`), slice bounds (`arr[lo:hi]`), and package-private field invariants (`i32 x: ...`).

   * `:=` denotes short variable declaration with type inference.

   * `_` denotes the blank identifier used to discard values.

   * `[]` delimits compile-time arguments (Clause 7.6), array type prefixes (`[N]T`), indexing (`arr[i]`), and slicing (`arr[lo:hi]`).

   * `<-` denotes the stream send operation (Clause 13.1).

## 6 Types

### 6.1 Fundamental types

| Type | Category | Semantics | 
| ----- | ----- | ----- | 
| `i8`, `i16`, `i32`, `i64` | Signed integer | Exact-width two's-complement signed integers. | 
| `u8`, `u16`, `u32`, `u64` | Unsigned integer | Exact-width unsigned integers. | 
| `usize` | Unsigned integer | Target size and index type (at least 32 bits). | 
| `f32`, `f64` | Floating-point | Single- and double-precision IEEE 754-2019 floating-point types. | 
| `bool` | Boolean | Logical truth value (`true` or `false`). | 
| `char` | Byte | Raw unsigned 8-bit byte with VRA domain `[0, 255]` on all targets (not a Unicode code point). Supports `<`, `<=`, `>`, `>=`, `==`, `!=`, and VRA-checked explicit conversions to and from integer types; no implicit numeric conversion. | 
| `void` | Empty | Absence of a return value. | 

Every integer fundamental type (`i8`..`i64`, `u8`..`u64`) and `usize` exposes compile-time `const` bounds `T.min` and `T.max`.

Standalone empty composite literals `T{}` yield the default zero value for any default-initializable first-class type: fundamental types yield `0`, `+0.0`, `false`, or `'\0'`; `T?{}` yields `nil`; `bitset[N]{}` yields all zero bits; `enum` types with a `0` enumerator yield `0`; eligible constructorless `struct` types and `[N]T` arrays zero-initialize recursively (Clauses 6.2 and 6.4.1); `box` types containing `slot[T]` run `slot[T]{}` initialization allocating a fresh `instanceId >= 1` rather than raw zero-fill (Clause 6.4.4).

### 6.2 Compound types

#### 6.2.1 Fixed-size arrays (`[N]T`)

* `T` shall be a first-class type, except that inline `[N]BoxType` is permitted solely as a `box` field (Clause 6.4.4; non-copyable, initialized in-place, prohibited in `struct` types, locals, parameters, and returns).

* `N` shall be a `const usize` expression with `N > 0`. Zero-length arrays and variable-length arrays are ill-formed.

* Array literals take the forms `[N]T{e1, e2, ...}`, zero-initialized `[N]T{}`, or range-expanded `[N]T{a..b}` (compile-time constant integers `a`, `b` with inclusive length `N`). `[N]T{}` is valid when `T` is recursively default-initializable (fundamental types, `T?`, `bitset[N]`, `enum` types with a `0` enumerator, and constructorless `struct` types with all-`pub` fields — or package-internal when zero satisfies all package-private invariants). `[N]T{}` is ill-formed for `struct` types with constructors, inaccessible package-private fields, non-default-initializable fields, or invariants violated by zero.

* `.len` is an immutable `usize` equal to `N`.

* Dimensions associate left-to-right: `[N][M]T` is `N` elements of `[M]T` (`.len == N`); `[N](T?)` is an array of nullable elements; `([N]T)?` is a nullable array.

#### 6.2.2 Views (`view[T]`)

`view[T]` is a second-class (Clause 6.3), non-owning, bounded slice over contiguous elements of type `T` with an immutable `usize` property `.len`.

* **Element requirements**: `T` shall be first-class and non-nullable. Views over second-class types, `T?`, or `slot[T]` are ill-formed.

* **Sub-slicing**: A sub-slice of a named lvalue array, `view[T]`, or `vec[T]` (Clause 14.1) is `arr[lo:hi]` (half-open `[lo, hi)`, `0 <= lo <= hi <= len`). Omitted bounds default as `arr[:hi]` = `arr[0:hi]`, `arr[lo:]` = `arr[lo:arr.len]`, and `arr[:]` = `arr[0:arr.len]`. Bounds shall be statically proved by VRA for arrays and views (runtime-checked for `vec[T]`), with optional hardened checks under `--hardened-checks` (Clause 11.4).

* **Rvalue slicing**: Slicing a temporary rvalue array is ill-formed except for an immediate `expr[lo:hi]` passed directly as an `immut view[T]` call argument (or wrapped in zero-copy `view[u8](expr[lo:hi])`, `view[char](expr[lo:hi])`, or `secret(expr[lo:hi])` in that argument position, Clause 6.6.2). The temporary resides in a call-scoped caller slot and cannot escape. Backends should elide the `[N]T` copy on immediate `b.raw()[:b.len()]` or `chunk.raw()[:chunk.len()]` call-argument slices when the backing buffer is neither mutated nor mutably aliased during the call (Clause 8.1).

* **Mutability**: `view[T]` permits element mutation; `immut view[T]` (or a `const`/`immut` `view[T]` binding) is read-only. Slicing a package-private array field with an invariant yields `immut view[T]` (Clause 11.2).

#### 6.2.3 Bitsets (`bitset[N]`)

`bitset[N]` is a fixed-width sequence of `N` bits (`const usize N > 0`), ordered little-endian with `b[0]` as LSB (`2^0`).

* **Operators**: Bitwise operators (`&`, `|`, `^`, `~`, `<<`, `>>`) apply exclusively to `bitset[N]` (plus non-short-circuiting `&`, `|`, `^` on `secret bool`, Clause 7.5). `~` and `<<` always zero padding bits at indices `>= N`, preserving canonical `==`/`!=` and `TargetUint(b) < 2^N`.

* **Construction and conversion**: `bitset[N]{}` initializes all bits to `0`. `bitset[N](u)` constructs from unsigned `u` when `N <= bitwidth(u)` and VRA proves `u < 2^N` (`N == bitwidth(u)` is always valid). For `N < bitwidth(u)`, `secret bitset[N](u)` requires non-`secret` `u` (use `ct.maskToBitset[N, T](u)` for `secret` inputs, Clause 16.7). `TargetUint(b)` converts to an unsigned integer when `N <= bitwidth(TargetUint)`.

* **Bit access and shifts**: `b[idx]` (`0 <= idx < N`, VRA-proved) reads or writes `bool` (or `secret bool` on `secret bitset[N]`) and is non-addressable (`&b[idx]` is ill-formed). Shifts (`<<`, `>>`) require an unsigned, non-`secret` shift count statically proved `< N` by VRA and zero-fill vacated bits. `secret bitset[N]` requires `N <= 64` (Clause 7.5).

#### 6.2.4 Nullable types (`T?`)

`T?` holds either a value of `T` or `nil`. `T` shall be first-class and non-nullable (`T*?`, `view[T]?`, `box?`, `stream[T, N]?`, `vec[T]?`, `slot[T]?`, and `T??` are ill-formed).

* `nil` denotes the absence of a value, not a memory address.

* An unnarrowed `T?` supports only `== nil`, `!= nil`, assignment, and `nil` initialization.

* **Flow-sensitive narrowing**: Applies exclusively to local variables and parameters (never `struct` or `box` fields). Where VRA proves `x != nil` (e.g., `if x != nil { ... }`, RHS of `x != nil && ...` or `x == nil || ...`), `x` narrows to `T` for all `T` operations except `&x` (reads, copies, `T` arguments, field writes, indexing, arithmetic, and mutable or `immut` method calls). Assigning `nil` or a `T?` not proved `!= nil` ends narrowing and clears any guarded-`nil` payload predicate `P(x)` (Clause 11.1). Copying an invariant-bearing scalar, 1D `[N]T`, or `T?` field to a local transfers its invariant onto that local.

* **Unwrapping**: Explicit `T(x)` unwraps when VRA proves `x != nil`, except for `struct` types declaring a 1-argument `T(T?)` constructor (use narrowed access directly).

* **Addressability**: `&x` on any `T?` is ill-formed.

#### 6.2.5 Variadic parameters (`T... name`)

A function may declare at most one variadic parameter, placed last in its parameter list. Inside the body, `name` has type `immut view[T]`, where `T` shall be a non-`secret` valid `view[T]` element type (Clause 6.2.2; `secret T...` is ill-formed). Call sites pass zero or more `T` arguments or forward an array or `immut view[T]` via `slice...`.

### 6.3 Second-class types

No local variable of a second-class type (`view[T]`, `box`, `vec[T]`, `slot[T]`, `stream[T, N]`), nor any second-class `box` member (`T*`, `view[T]`, `vec[T]`, `slot[T]`, nested `box`, or inline `[N]BoxType`), shall be reassigned as a whole after initialization.

1. **Pointers (`T*`)**: `T` shall be a first-class non-nullable type or an `interface` (`Iface*`, Clause 6.4.3). `T**`, `view[T]*`, `box*`, `stream[T, N]*`, `vec[T]*`, `slot[T]*`, and `T?*` are ill-formed. Pointers are non-nullable, indivisible, and non-copyable; they are permitted solely as function parameters or `box` fields. Pointer arithmetic, explicit dereference `*`, and pointer-to-integer casts are prohibited.

2. **Views (`view[T]`)**: Non-owning, non-copyable slice handles bound to their source's lifetime. Permitted solely as parameters, single-binding locals, or `box` fields.

3. **Streams (`stream[T, N]`)**: Non-copyable, indivisible concurrent channels transferring `[N]T` packets (Clause 13.1).

4. **Boxes (`box`)**: Second-class aggregates permitted to hold second-class members (Clause 6.4.4). Passed by type name (`BoxName` or deeply read-only `immut BoxName`, lowered by non-aliasing reference without `*`); cannot be copied or returned.

5. **Karex containers (`vec[T]`, `slot[T]`)**: Scope-bound dynamic containers exclusive to Karex mode (Clause 14). Element pointers (`&v[i]`, `&s[h]`) are ill-formed. Permitted solely as locals, `box` fields, or parameters by type name (`vec[T]`, `slot[T]`, `immut vec[T]`, `immut slot[T]`).

### 6.4 User-defined types

#### 6.4.1 Structures (`struct`)

* A `struct` may declare compile-time parameters `[...]` on its header, forming part of the type's identity.

* A `struct` contains data members, at most one constructor, and methods. Members and methods are package-private by default; prefixing a declaration with `pub` marks it publicly accessible (bounded by the visibility of the enclosing `struct`). Constructors are automatically `pub` within the visibility of the enclosing `struct`.

* Inheritance is prohibited. Methods shall be defined inline within the `struct` body using `fn`.

* Package-private data members may declare invariants using `:` syntax; `pub` data members shall not declare invariants.

* A `struct` shall not contain second-class types. Both the uninstantiated and instantiated `struct` containment graphs (including `[N]T` and `T?` members) shall be directed acyclic graphs (DAGs; Clause 10.3). A `struct` or `box` with zero data members is permitted.

* A `struct` with no constructor and only `pub` fields may be instantiated anywhere via `TypeName{arg1, arg2, ...}` (or `TypeName[...]{...}`) or empty `TypeName{}` (under the default-initializability rules of Clause 6.2.1). Across package boundaries, struct literals shall use named fields.

* A `struct` with package-private fields and no constructor, or a `box` with package-private fields, shall not be instantiated via aggregate literal outside its defining package.

#### 6.4.2 Enumerations (`enum`)

* Enumerations are scoped: enumerators are accessed as `EnumName.Member`.

* An `enum` shall contain at least one enumerator, separated by `,` or `;` (including ASI-inserted `;`), with an optional trailing separator.

* Enumerator values default to sequential numbering from `0`, may specify explicit compile-time constant integer values fitting in `i32` (`-2147483648` to `2147483647`), and shall be distinct within the same `enum`.

* Every `enum` has canonical underlying representation `i32` and supports only `==`, `!=`, and `switch` (no relational ordering or integer casts).

* Standard library error enums (`io.Err`, `conv.Err`, `metal.Err`) are **open**: any `switch` over an open enum shall include an explicit `default` branch (Clause 9.1).

#### 6.4.3 Interfaces (`interface`)

* An `interface` declares method signatures with optional `require` and `ensure` contracts:

```
interface Iface {
    fn funcA(i32 x, i32 y, i32 z) (i32 res) {
        require { 0 < x < 200, 0 < y < 100 }
        ensure  { 10 < res < 100 }
    }
}

```

* Satisfaction is structural: any concrete `struct` implementing the required method signatures as `pub` methods satisfies the interface without explicit declaration. Package-private methods and `box` types shall not satisfy an interface. Signature matching compares canonical types (`type` aliases are transparent). Concrete methods satisfying an interface shall not declare method-level `[...]` parameters beyond those of their enclosing `struct`.

* `interface` types are permitted exclusively as function or method parameters (`Iface`, `immut Iface`, `Iface*`, `immut Iface*`). They are ill-formed as return types, `struct`/`box` fields, local variables, or type arguments (`[N]Iface`, `Iface?`, `view[Iface]`, `vec[Iface]`, `slot[Iface]`, `stream[Iface, N]`).

* Within a function body, only methods declared in the interface may be invoked on an interface parameter. An `Iface*`/`immut Iface*` parameter may be forwarded to a matching `Iface*`/`immut Iface*` parameter (Clause 8.1); taking `&x` of a by-value `Iface`/`immut Iface` parameter yields `Iface*`/`immut Iface*`. Value reassignment of an `Iface` parameter is ill-formed. Each interface parameter in a signature resolves independently per call site.

* Dynamic dispatch via virtual tables is prohibited; implementations shall lower interface calls statically (e.g., monomorphization).

* Implementing method contracts shall obey Liskov substitution relative to the interface contracts (Clause 11.3).

#### 6.4.4 Boxes (`box`)

* A `box` is a second-class aggregate that may contain second-class members (`T*`, `view[T]`, `vec[T]`, `slot[T]`, nested `box`, inline `[N]BoxType`) and methods. A `box` shall not declare user constructors or contain `stream[T, N]` members.

* Both uninstantiated and instantiated `box` containment graphs (excluding borrowed `T*` and `view[T]`) shall be DAGs (Clause 10.3).

* `T*` and `view[T]` members are initialized once in `BoxName{...}` (from `&lvalue`, forwarded `p`/`b.p`, sub-slice, `immut` string literal, or global `const`/`immut`) and cannot be rebound. Passing `b.p` to a pointer-shaped parameter forwards it (Clause 8.1); assigning `b.p = rhs` auto-dereferences `b.p` (and `rhs` if `T*`) to write the underlying `T`. `BoxName{}` is ill-formed if `BoxName` directly or transitively contains any `T*`/`view[T]`, any non-default-initializable `struct` field, or any package-private field whose invariant is violated by zero.

* `vec[T]`, `slot[T]`, nested `box`, and inline `[N]BoxType` members are owned inline (auto-released on scope exit) and initialized exclusively in-place in `BoxName{...}` (or `BoxName{}` when recursively default-initializable, where `slot[T]` runs `slot[T]{}` allocating `instanceId >= 1`). They shall not be copied, moved, aliased from an existing binding, or reassigned as a whole.

#### 6.4.5 Type aliases (`type`)

Type aliases are declared with `type <alias_name> = <existing_type>;` (top-level declarations may be prefixed with `pub`, Annex B.1). An alias is visible within its defining scope and nested scopes. All qualifier and placement restrictions are checked after full alias expansion. Redundant `immut` applied to an already-`immut` alias is idempotent. Direct or mutual cyclic type aliases are ill-formed.

### 6.5 Compile-time type parameters (`type`)

Inside `[...]` parameter lists, `type T` declares a compile-time generic type parameter resolved by monomorphization. `T` may instantiate to any concrete non-`void` first-class type (including `secret`-qualified scalars and `bitset[N]` where permitted by the generic body, but never as the element type of `vec[secret T]`, `slot[secret T]`, or `stream[secret T, N]`). `T` shall not instantiate to `type`, `void`, `interface`, or second-class types. Using `type` outside `[...]` parameter lists or type alias declarations is ill-formed.

### 6.6 Type conversions

#### 6.6.1 Implicit conversions

Implicit conversions are restricted exclusively to the following rules:

1. **Lossless widening (same numeric category and signedness)**:

   * Signed: `i8`/`i16` → `i32`; `i32` → `i64`.

   * Unsigned: widening among `u8`, `u16`, `u32`, `u64` (including when both sides are `secret`-qualified), plus `u8`/`u16`/`u32` → `usize`. `u64` → `usize` and `usize` → fixed-width unsigned require explicit VRA-checked casts.

   * Floating-point: `f32` → `f64`.

2. **Array to view**: Named lvalue `[N]T` (or `arr[lo:hi]`) → `view[T]`; named lvalue `immut [N]T`/`const [N]T` (or sub-slice) → `immut view[T]`; immediate rvalue sub-slice `expr[lo:hi]` in an `immut view[T]` call-argument position → `immut view[T]` (Clause 6.2.2).

3. **String literal**: Length `L` (including `'\0'`) → `[N]char` (`const N >= L`, zero-padded), `immut view[char]` (`.len == L - 1`), or `immut view[u8]` (`.len == L - 1`).

4. **Compile-time constant literals**: Unsuffixed integer literals (and pure-literal integer constant subexpressions) adopt a target or sibling integer type if exact value fits, or `f32`/`f64` if within finite IEEE 754 range (round-to-nearest-even). Unsuffixed floating-point literals adopt only `f32`/`f64` within finite range.

5. **Mutability qualification**: `T*`, `view[T]`, `BoxName`, `vec[T]`, `slot[T]` → `immut T*`, `immut view[T]`, `immut BoxName`, `immut vec[T]`, `immut slot[T]`.

6. **Nullable lifting**: First-class non-nullable `T` or `nil` → `T?`.

7. **Secret literal promotion**: Untyped compile-time literals fitting the target `secret`-eligible type and `bitset[N]{}` (`N <= 64`) → `secret T` / `secret bitset[N]`. Non-literal values, arrays, and views shall not implicitly promote (use `secret(expr)`, Clause 6.6.2). Mutable `view[T]`/`[N]T` shall not convert to mutable `view[secret T]`, and `T*`/`immut T*` shall not convert to `secret T*`/`immut secret T*`. Implicit `secret` → non-`secret` is prohibited (use `declassify(expr)`, Clause 7.5).

Rules 1–7 may compose sequentially provided every step satisfies Rules 1–7. Narrowing conversions, signed-to-unsigned or unsigned-to-signed conversions, and integer-to-floating or floating-to-integer conversions are never implicit for non-literal expressions.

#### 6.6.2 Explicit conversions

Explicit conversions use functional syntax `TargetType(expression)`:

1. **Integer conversions**: For narrowing, signed/unsigned, or `usize`/fixed-width integer casts, VRA shall statically prove the source value lies within `TargetType`'s representable range; otherwise the cast is ill-formed. For `usize`, the provable upper bound is `SIZE_MAX` on the selected `--target` (at least `u32.max`). Wrapping or silent truncation is prohibited.

2. **Floating-point conversions**: `f32(f64Expr)` and `f32(i)`/`f64(i)` are always well-formed (IEEE 754 round-to-nearest-even; overflow to `±Inf`, `NaN` preserved). Direct floating-point-to-integer casts `IntType(fp)` are ill-formed; use `math.tryToI64(x)` (Clause 16.5.2).

3. **`secret` preservation**: Explicit casts never strip `secret`. Casting a `secret` operand yields a `secret`-qualified target type and is ill-formed if the target type is ineligible for `secret`. Stripping `secret` requires `declassify(expr)` (Clause 7.5); truncating `secret` unsigned integers uses `ct.trunc` (Clause 16.7).

4. **Zero-copy `u8`/`char` view conversions**: `view[char](expr)` (from `view[u8]`/`immut view[u8]`) and `view[u8](expr)` (from `view[char]`/`immut view[char]`) are zero-copy conversions preserving `.len`, mutability, and alias provenance (Clause 8.1).

5. **Explicit `secret` promotion (`secret(expr)`)**: Promotes (a) any non-`secret` scalar `T` or `bitset[N]` (`N <= 64`) eligible for `secret` (Clause 7.5) to `secret T`, and (b) any `[N]T`, `immut [N]T`, `view[T]`, or `immut view[T]` (where `T` is `secret`-eligible) to `immut view[secret T]` (preserving `.len`, alias provenance, and call-scoped rvalue sub-slice lifetime per Clause 6.2.2). Mutable `view[T]`/`[N]T` shall not convert to mutable `view[secret T]`, and `T*`/`immut T*` shall not convert to `secret T*`/`immut secret T*`. Passing an already-`secret` value or an ineligible type to `secret(expr)` is ill-formed.

## 7 Declarations, initialization, and scope

### 7.1 Mandatory initialization and short declarations

* Every variable shall be initialized at declaration; uninitialized declarations are ill-formed.

* Short declaration uses `:=` (e.g., `x := 10`, `immut a, b := expr`). Every non-`_` LHS identifier shall be newly declared in the current lexical block; redeclaring an existing variable with `:=` is ill-formed. A `:=` with only `_` on the LHS declares no bindings and discards values.

* A leading `const` or `immut` qualifier on `:=` applies to all declared LHS bindings. For `immut v := arr[lo:hi]`, `v` has type `immut view[T]`; for `immut b := BoxName{&x}`, `b` has type `immut BoxName` (deeply read-only), and borrows stored in `b` freeze their roots as immutable borrows (Clause 8.1).

### 7.2 Prohibition of variable shadowing

Declaring an identifier in an inner scope that matches an identifier visible in an enclosing scope is ill-formed. Because `struct` and `box` data members are accessed exclusively via `this.<member>`, constructor or method parameters sharing a member name do not shadow that member.

### 7.3 Unused values

Every declared variable and every non-`void` function return value shall be used; unused bindings or ignored non-`void` return values are ill-formed. Values may be discarded explicitly by assigning to `_`.

### 7.4 Global immutability

Mutable global variables are prohibited. Global bindings shall not satisfy `containsSecret(T)` (Clause 7.5). All global bindings shall be `const` or `immut`. Global `immut` bindings shall be initialized exclusively with compile-time constant expressions, constant-initialized `std/metal` hardware cells (`metal.Atomic`, `metal.SpinLock`, `metal.PerCpu`, `metal.ThreadPool`, `metal.mmioWindow[BASE, LEN]()`), or constant-initialized `box` values whose fields are exclusively compile-time constants or constant-initialized `metal.Atomic`/`metal.SpinLock`/`metal.MmioWindow[LEN]` values (`metal.PerCpu` and `metal.ThreadPool` remain prohibited as `box` fields per Clauses 16.8.5 and 16.8.6).

### 7.5 Modifiers

* **`const`**: Compile-time constant expression evaluated at compile time. Permitted constituents are literals, `nil`, `enum` members, `const` bindings, `[...]` compile-time value parameters, `sizeof`/`alignof`, `bitset[N]{}`/`bitset[N](const_uint)`, constant composite literals, and built-in arithmetic, logical, comparison, and cast operators. User-defined function and method calls are excluded.

* **`immut`**: Runtime-immutable binding. On pointers or views (`immut T*`, `immut view[T]`), specifies read-only element access. Placed after a method parameter list (`fn sumReturn() f32 immut`), marks `this` as read-only (`immut`). On fields, `immut` is permitted exclusively on borrowed `box` members (`immut T*`, `immut view[T]`) and is ill-formed on `struct` fields, owned inline `box` members, and return types.

* **`pub`**: Exports a top-level declaration or `struct`/`box` member outside its defining package (Clause 15.1). Unannotated declarations are package-private.

* **`service`**: Marks a long-running top-level free function permitted to use unbounded `loop` and `for pkt := range str` (Clause 10.4). Prohibited on methods, stream producers, and in `--metal` builds.

* **`tiled` / `cold`**: Data-oriented container layout and cold-field splitting modifiers (Clause 12.4).

* **`secret`**: Non-interference qualifier (`secret T`; duplicate `secret secret T` is ill-formed).

  * *Eligible types*: unsigned fixed-width integers (`u8`..`u64`), `bool`, `bitset[N]` with `N <= 64`, local arrays `[N](secret T)` (prefix `secret [N]T` is ill-formed), views `view[secret T]`/`immut view[secret T]` (`secret view[T]` is ill-formed; mutable `view[secret T]` shall refer only to caller-owned `secret` storage), and pointers `secret T*`/`immut secret T*`. Prohibited with `const`, and on signed integers, `char`, `f32`, `f64`, `usize`, `enum`, `bitset[N]` with `N > 64`, `T?`, `struct`, `box`, and `secret T...`.

  * *`containsSecret(T)` predicate*: `true` iff `T` is `secret`-qualified, or is `[N]U`, `view[U]`, `U*`, `struct`, or `box` transitively containing `U` with `containsSecret(U)` (`vec[U]`, `slot[U]`, `stream[U, N]` evaluated on `U`). Types satisfying `containsSecret(T)` are prohibited in `vec[T]`, `slot[T]`, `stream[T, N]` (and producer parameters), `struct` fields, global bindings, `metal.SpinLock[T]`, `metal.PerCpu[T]`, `service` parameters/returns, by-value `[N]T` parameters/returns, and exported `--lib` ABI signatures — exempting only borrowed `secret T*`/`immut secret T*`/`view[secret T]`/`immut view[secret T]` members inside local `box` values. Any local binding or temporary with `containsSecret(T)` directly inside `main` (including inner blocks) is ill-formed when `main` invokes any `service`.

  * *Taint propagation*: Operations, `secretArr[i]`, `secretBits[i]`, and compound shifts (`<<=`, `>>=`) with a `secret` operand propagate `secret`. Non-short-circuiting `&`, `|`, `^` are permitted on `secret bool`. Signatures check `secret` nominally.

  * *Non-interference prohibitions*: `secret` values are ill-formed in: (a) control-flow conditions (`if`, `switch`, `for`, `for ... range a..b` bounds, `&&`, `||`, chained comparisons, element-wise array comparisons); (b) `require`, `ensure`, `const require`, and field invariants (where `declassify` is also prohibited); (c) indices and sub-slice bounds; (d) bitset shift counts; and (e) raw integer arithmetic (`+`, `-`, `*`, `/`, `%`, compound assignments, `++`, `--`, unary `-`). Runtime checks shall never emit secret-dependent branches. Constant-time `secret` arithmetic is provided in `std/ct` (Clause 16.7).

  * *Declassification*: `declassify(expr)` is the sole expression boundary converting a `secret` scalar, `secret bitset[N]` (`N <= 64`), or `[N](secret T)` to non-`secret`; prohibited inside contracts and invariants. Both `declassify(expr)` and `ct.declassifySlice[T](dst, src)` (non-`secret` input ill-formed) lower as non-hoistable boundaries in exact left-to-right order (inside RHS branch for `&&`/`||`; re-evaluated each iteration in `for` conditions) and emit a speculation barrier at exit on Level 3 targets.

  * *Zeroization*: Every stack-allocated `[N](secret T)`, `secret` out-parameter slot, and `secret` scalar shall be zeroed on scope or full-expression exit (normal exit, `return`, `os.exit()`, producer cancellation, and Clause 11.4 trap). Level 1 enforces source-level non-interference and object zeroization; Level 3 additionally enforces hardware-level constant-time execution and register/stack scrubbing.

### 7.6 Compile-time arguments and deduction (`[]`)

Square brackets `[...]` delimit compile-time arguments. Compile-time parameters may be `type` or `const` value parameters of integer (`i8`..`i64`, `u8`..`u64`, `usize`), `bool`, or `enum` type (floating-point and aggregate value parameters are ill-formed; standard library intrinsics may accept compile-time function identifiers). Because Karsis has no function pointers, `ident[...](...)` in expression position parses unambiguously as a generic call or type conversion.

1. **Deduction**: `[...]` may be omitted at call sites when every compile-time parameter is uniquely deduced by structural matching against value arguments, including `[N]T`→`view[T]` decay, string literal→`immut view[char]`/`immut view[u8]`, `mut`→`immut`, `secret` pattern matching, and direct `T`→`T?` unwrapping for explicitly `U?` parameters. A leading prefix of `[...]` arguments may be supplied, leaving trailing parameters deduced (e.g., `ct.trunc[u8](x)`, `ct.maskToBitset[12](u)`, `io.parseStream[T]`, `binary.toBytes[Order]`, `ct.toBytes[Order]`). `const` value unification requires exact type match and value equality.

2. **Order-independent mixed calls**: When some arguments are concrete and siblings require implicit conversion, the compiler collects candidate instantiations from all concrete typed arguments (excluding Clause 6.6.1(1) numeric widening and Clause 6.6.1(6) nullable lifting from candidate collection) and succeeds iff a unique candidate accepts every sibling via literal propagation, literal-only `secret` promotion, array-to-view decay, string-literal conversion, `T`→`T?` lifting (once `U` is fixed), or `mut`→`immut`. When no argument has a concrete type, unconstrained unsuffixed literals adopt their Clause 5.4 defaults (`i32` or `f64`).

3. **Canonicalization**: `const` value arguments normalize to canonical typed compile-time values before instantiation identity and mangling (`S[1 + 1]` is identical to `S[2]`). Non-deducible positions (e.g., `binary.fromBytes[T, Order]`, `ct.fromBytes[T, Order]`) require explicit `[...]` arguments.

4. **Package-wide type-name pre-scan**: Implementations shall pre-scan all files in the current package and `pub` type declarations of directly imported packages before parsing bodies to collect type names (`struct`, `box`, `enum`, `interface`, top-level `type` aliases, imported package qualifiers), enabling single-pass disambiguation of `T(x)`, `T{...}`, and `[N]T`. Local `type` aliases extend the active scope's type-name set for subsequent statements.

## 8 Expressions and operators

### 8.1 Pointer operations, aliasing, and borrow-freeze

1. **Automatic dereference**: Reads, assignments, arithmetic, and `.` member access through `p` of type `T*` automatically dereference `p` to the underlying `T` (including primitives). Unary `*` and `->` do not exist. On `([N]T)*`, indexing `p[i]`, sub-slicing `p[lo:hi]`, and `.len` operate on the dereferenced `[N]T` with VRA bounds checking.

2. **Address-of (`&`)**: Only named lvalues (local variables, array elements `arr[i]`, and `struct` fields) are addressable. Taking `&` of rvalues, pointers (`&p`), `T?`, `bitset[N]` bits, or `vec[T]`/`slot[T]` elements is ill-formed. Taking `&` of an invariant-bearing package-private field or its element yields `immut T*` (Clause 11.2).

3. **Pointer forwarding**: Passing `p` of type `T*` forwards the pointer only when the expected parameter is pointer-shaped (`T*`, `immut T*`, `Iface*`, `immut Iface*`, or generic `U*`/`immut U*`) or in a `box` literal initializing a `T*` field. In all other value, assignment, and inference contexts, `p` auto-dereferences to `T`.

4. **No-aliasing rule**: Passing pointers, `view[T]`, `box`, or `vec[T]`/`slot[T]` referencing the same object or overlapping subobjects/ranges to two or more parameters in one call — or fields in one `BoxName{...}` literal — where at least one target is mutable is ill-formed (exempting identical-aliasing on `ct.selectSlice` and `ct.xorSlice`, Clause 16.7). Half-open ranges `[lo1, hi1)` and `[lo2, hi2)` overlap iff `lo1 < hi2 && lo2 < hi1` (empty ranges are disjoint). Method `this` and all pointer/`view[T]`/`vec[T]`/`slot[T]`/nested-`box` members inside a `box` participate recursively. If VRA cannot prove disjointness, the call or initializer is ill-formed. Local `v := base[lo:hi]` snapshots `lo`/`hi` into immutable creation-time SSA bounds, with re-slicing chains composing relative to the root's snapshot; zero-copy `view[char]`/`view[u8]` preserves alias provenance, range, and mutability.

5. **Lexical borrow-freeze rule**: Borrows freeze the entire borrow root `r` (local, array, `T*`/`view[T]` param or local, `box`/`b.p`, or `with`-bound `T*`):

   * Multiple `immut` borrows of `r` may coexist; while any `immut` borrow is live, reading `r` is permitted, while mutating `r` or creating a mutable borrow of `r` is ill-formed.

   * While a mutable borrow of `r` is live, reading, mutating, or creating any new borrow of `r` is ill-formed (use an inner block to end the borrow early, or `slice.splitAt` for two simultaneous mutable halves).

   * On exit of a mutable borrow's scope and immediately after any call taking a mutable borrow of `r`, VRA widens `r` to its type/invariant domain and clears any guarded-`nil` payload predicate `P(r)` (Clause 11.1).

### 8.2 Evaluation order, arithmetic, and restrictions

1. **Evaluation order and sibling conflict**: Function arguments, binary operands, and assignments (LHS address/index, then RHS, then LHS write) evaluate strictly left-to-right. `&&` and `||` establish sequence boundaries. Within any non-short-circuiting full-expression, a mutable borrow or write conflicting with a sibling read, write, or borrow of the same or overlapping object is ill-formed. Plain assignment reading its own target (`x = x + 1`, `arr[i] = arr[i] + 1`) is valid because the store follows RHS evaluation. For `vec[T]`/`slot[T]`, receiver-mutating calls or desugared element writes that read the same container (`v.set(i, v.get(j))`, `v.push(v[0])`, `v[i] += v[j]`, `v[i] = v[i] + 1`, `v[i].field = v[j].field`) violate aliasing and sibling-conflict rules (bind the read value to a temporary first).

2. **Equality restrictions**: `==` and `!=` are ill-formed on `f32`, `f64`, `struct`, and `[N]T` (except comparing nullable `T?` against `nil`). `==` and `!=` are permitted on `bitset[N]`. Backends shall enforce strict IEEE 754-2019 semantics without fast-math optimizations.

3. **Bitwise restrictions**: Bitwise operators are ill-formed on all arithmetic types; they are permitted on `bitset[N]` and (for `&`, `|`, `^`) on `secret bool`.

4. **Increment/decrement**: `++` and `--` are statements only, not expressions.

5. **Integer typing and mandatory static VRA proofs**: There is no C-style promotion to `i32`. `T op T` yields `T`; mixed-width same-signedness widens the narrower operand (Clause 6.6.1). Unary `+x` preserves `x`'s type; unary `-x` on unsigned types is ill-formed; raw arithmetic on `secret` integers is ill-formed. The following shall be statically proved by VRA (ill-formed if unproved):

   * `[N]T` and `view[T]` indexing and sub-slice bounds (`0 <= idx < len`, `0 <= lo <= hi <= len`);

   * non-zero integer divisors for `/` and `%`;

   * non-`secret` integer overflow/underflow freedom for `+`, `-`, `*`, `++`, `--`, unary `-`, and signed `T.min / -1` and `T.min % -1` (including inside contracts and invariants);

   * `require`, `ensure`, package-private field invariants, and `T?` non-`nil` checks.
     When overflow cannot be statically disproved, callers shall add bounds guards or use `math.checkedAdd`/`checkedSub`/`checkedMul` (Clause 16.5.3).

6. **Compile-time size and alignment (`sizeof(T)`, `alignof(T)`)**: Evaluate to `const usize` (`sizeof(i32) == 4`, `sizeof(E) == 4`). Permitted for all non-`void` first-class types; ill-formed for `void`, `box`, and second-class types.

### 8.3 Chained and element-wise comparisons

* **Chained comparisons**: Monotonic ascending (`<`, `<=`) or descending (`>`, `>=`) chains (e.g., `a < b <= c`; mixing directions unparenthesized is ill-formed) evaluate as `(a < b) && (b <= c)` in both contracts and expressions, evaluating intermediate operands once.

* **Element-wise array comparisons**: Scalar-vs-1D-array chains (e.g., `0 < arr < 100`) test every element. The array shall be a 1D `[N]T` of integer or `char` elements (`[N][M]T`, `view[T]`, `f32`/`f64`, `struct`, `enum`, `bool`, `T?` are ill-formed), with at most one array operand per chain. Untyped compile-time integer literals compare in mathematical $\mathbb{Z}$ without truncation; typed `const` integers compare in their declared type. Permitted in `require`, `ensure`, field invariants, `const require` (on `const` 1D integer/`char` arrays), and `if` conditions (lowered to an $O(N)$ loop; $O(1)$ per element write `this.arr[i] = val` on invariant fields; $O(N)$ on whole-array assignment and hardened runtime checks).

## 9 Statements and control flow

### 9.1 Selection statements

* **`if` / `else`**: Unparenthesized top-level `composite_lit` operands in `if`, `switch`, and `for` headers are prohibited (Annex B.5). When an `if` condition is a compile-time `const bool` expression (Clause 7.5), the compiler evaluates it at compile time and skips semantic, capability, and VRA checking of the untaken branch (requiring only syntactic validity).

* **`switch`**: Operates on integer, `char`, `bool`, and `enum` operands with compile-time constant `case` expressions, with no implicit fallthrough. Each `case` and `default` clause uses a braced block introducing a lexical scope for locals and `defer`.

  * For user-defined (closed) `enum` types, `switch` shall cover every enumerator or include `default`; without an explicit `default`, `--hardened-checks` emits a defensive trap on invalid discriminants.

  * For open standard library `enum` types (`io.Err`, `conv.Err`, `metal.Err`), integer tags, and `char` tags, `switch` shall include an explicit `default` branch.

### 9.2 Iteration statements

1. **Bounded loops (`for`)**: Supports 3-clause, condition-only, and `range` forms (`for k := range c`, `for _, x := range c`, `for k, x := range c` over `[N]T`, `view[T]`, `vec[T]`, and `slot[T]`, skipping vacant slots; on inline `[N]BoxType` `box` fields, only index-only `for k := range boxArr` is permitted). `x` is a value copy (for `[N](secret T)`/`view[secret T]`, a `secret` local zeroed each iteration). `k` is `usize` for arrays/views/vecs and `slot[T].Handle` for `slot[T]`. Single-variable `for i := range a..b` (two-variable form is ill-formed) evaluates `a` and `b` once, infers `i32` for untyped literals or the common widened type (Clause 6.6.1), and steps `+1` (`a <= b`) or `-1` (`a > b`). Range induction variables `i`/`k` are implicitly `immut`.
   Non-`range` `for` loops shall have VRA-proved termination (ill-formed otherwise). Conforming implementations shall accept an integer loop variant over locals, `.len`, and constants advancing strictly monotonically along every back-edge (including `continue`) toward a VRA-proved bound under: (a) single-variable monotonic step (`++`/`--`/`+= k`/`-= k`, constant `k > 0`, unmodified bound, no contradicting write), or (b) midpoint binary-search narrowing (`lo = m + 1` or `hi = m`, `m = lo + (hi - lo) / k` or `lo + diff / k`, Clause 11.1).

2. **Unbounded loops (`loop`), stream range, and `service` calls**: `loop` and `for pkt := range str` are permitted solely in `main`, `service` functions, and `stream[T, N]` producer functions. `service` calls are permitted exclusively directly from `main` (nested `service`-to-`service` calls and `service` in `--metal` builds are ill-formed).

3. **Iteration lock**: During `for ... range c`, structural mutators (`.push`, `.pop`, `.reserve`, `.insert`, `.remove`, `.clear`) on `c` and passing `c` (or any `box` containing `c`, including mutable `this`) as a mutable argument are ill-formed. In-place element writes (`arr[k] = val`, `v[k] = val`, `v.set(k, val)`, `s[k] = val`, `s.set(k, val)`) are permitted.

### 9.3 Jump, error-propagation, and deferral statements

* **`break` and `continue`**: `break` exits the innermost enclosing `for`, `loop`, or `switch`; `continue` advances the innermost enclosing `for` or `loop`. Loops may be labeled (`label: for ...`, `label: loop ...`); `break label` and `continue label` target the named enclosing loop, executing all intermediate scope-exit actions in reverse declaration order. Duplicate active labels, unknown labels, and jumps crossing a `defer` boundary are ill-formed.

* **`try expr`**: Error-propagation shorthand for calls returning an error enum `E` (containing an `OK` enumerator) as their sole or final return value. The enclosing function or method shall have the exact same enum `E` as its final return type. If the returned error differs from `E.OK`, active scope-exit actions (`defer`, `ensure`, `secret` wipes) execute and the enclosing function returns `err` (with zero values for preceding return slots); otherwise `try expr` yields the non-error value(s) (or `void`). Using `try` inside `defer`, contracts, field invariants, RHS of `&&`/`||`, `else if` conditions, or `for` conditions is ill-formed.

* **`defer`**: Schedules a call/expression, assignment, `++`/`--`, or `{ ... }` block on normal exit of its enclosing lexical block (including `switch` case blocks). All block-scoped cleanups (`defer`, borrow ends, Karex frees, `stream[T, N]` close+joins, `secret` wipes, `std/metal` `.with` guards) share a single LIFO scope-exit stack in exact reverse declaration order with zero runtime flags. A `defer` sees only bindings declared before it and is verified (narrowing, VRA, bounds, borrow-freeze, iteration lock) against every normal exit edge of its enclosing block. `return`, outward `break`/`continue`, and stream send (`str <- ...`) inside `defer` are ill-formed; `defer` inside a `struct` constructor is ill-formed. On `return`, return expressions evaluate first, then active cleanups run innermost-outward, then `ensure`/invariants verify. Non-`void` deferred calls shall discard their return (`defer _ = f.close()`). `defer` inside a loop runs on every loop-body exit.

* **`return`**: Returns a single expression (`return expr`), multiple values via braced list (`return {A, B}`, at least two expressions), or named return variables via bare `return`. In a named-return function, `return expr` or `return {A, B}` binds the expression(s) to the named return variable(s) for `ensure` checking and Clause 7.3 usage tracking.

## 10 Functions, methods, and recursion

### 10.1 Function declarations and multiple returns

* Function overloading is prohibited; every function in a scope shall have a unique name.

* Multi-value return lists are parenthesized and shall be either all-named or all-unnamed:

```
fn sumAndDiff[usize N](immut Arbitrary[N]* arb) (f32 sum, f32 difference)

```

* Multi-return calls are permitted exclusively as the RHS of a multi-target short declaration (`a, b := f()`), a multi-target assignment (`a, b = f()`), or a directly matching `return f()`.

* If a function declares an `ensure` contract, its return values shall be named.

* Named return variables are not implicitly zero-initialized; the compiler shall statically verify definite assignment before reading and along every normal exit path before a bare `return`, except for a stream producer's named `stream[T, N]` return variable (pre-initialized on entry and implicitly closed on normal exit, Clause 13.1). Invoking a `noreturn` terminator (`os.exit`, `metal.halt`) satisfies definite-return and definite-assignment requirements.

### 10.2 Methods and constructors

* A `struct` may declare at most one constructor, bearing the type's name (`box` types do not declare user constructors). Compile-time parameters `[...]` declared on the `struct`/`box` header are in scope in the constructor and methods without redeclaration.

* Constructors specify no return type and require no `return` statement. A constructor shall statically verify definite assignment of every data member of `this` along every normal exit path. Reads, `&`, sub-slicing, method calls, or partial subobject writes on `this.<field>` prior to whole-field definite assignment of `this.<field>` are ill-formed; any whole-`this` use prior to definite assignment of all fields is ill-formed.

* Methods access the receiver via non-reassignable lvalue `this` (`Self` by default, or `immut Self` when `immut` follows the parameter list). In `struct` methods, `&this` yields `Self*`/`immut Self*` and value-position `this` copies `Self`. In `box` methods, `&this` is ill-formed and `this` may be passed directly to `BoxName`/`immut BoxName` parameters subject to Clause 8.1. Methods may declare method-level `[...]` parameters unless satisfying an `interface` method (Clause 6.4.3).

### 10.3 Prohibition of recursion

Direct and mutual recursion are prohibited on both:

1. the uninstantiated symbol/generic call graph (direct, mutual, generic `[...]`, and `defer`-body edges; skips statically untaken `if const_bool` branches while retaining generic-dependent branches); and

2. the monomorphized call graph (adding resolved `interface`-dispatch edges `I.m -> S.m` and `defer`-body edges for concrete instantiated types).

Both call graphs and both uninstantiated and instantiated `struct`/`box` containment graphs (excluding borrowed `T*`/`view[T]` inside `box` types) shall be DAGs.

### 10.4 Entry point and service functions

* `main` is the executable entry point with signature `fn main() i32` or `fn main() void` (the latter returns exit code `0`; arguments are accessed via `os.argc()` and `os.argv()`). Before `main` exits normally, all active streams are closed and spawned producers are joined.

* `service` marks a long-running top-level free function permitted to use `loop` and `for pkt := range str`. `service` is ill-formed on methods, stream producers, and in `--metal` builds. Calling a `service` is permitted exclusively from `main`. Inbound `stream[T, N]` arguments remain owned by `main` and close+join at `main`'s scope exit.

### 10.5 Error handling

Karsis has no built-in `error` type. Recoverable errors are represented by scoped `enum` types returned alongside results via multiple return values. Contract violations are handled by the fail-fast trap protocol (Clause 11.4).

## 11 Contracts and Value Range Analysis (VRA)

### 11.1 Value Range Analysis model

Conforming implementations shall implement a deterministic built-in VRA verifier (zero external solver dependencies) combining **Interval + Congruence (Strided Interval) Analysis** with **integer-only Difference-Bound Constraints** (`x - y <= c`, weights in $\mathbb{Z}$ over locals, `.len`, and constants; `f32`/`f64` excluded), exact transitive closure for small DBMs ($\ge 32$ distinct nodes), symmetric branch refinement across `&&`, `||` (joining branch states), `!` (De Morgan), and `==`/`!=` (`[0, hi]` with `x != 0` $\to$ `[1, hi]`), explicit lossless cast checks (including untyped literals), and a **midpoint transfer rule**: when DBM proves `lo < hi`, constant `k >= 2` (including `const k`, mixed-width widened operands, and local `diff := hi - lo`), and `hi - lo` cannot overflow (automatic for unsigned; for signed, `lo >= 0` or `hi.max - lo.min <= T.max` in $\mathbb{Z}$), fused `m = lo + (hi - lo) / k` (with `lo`/`hi` unmodified in SSA) discharges outer `+` overflow and emits `lo - m <= 0` and `m - hi <= -1`.

Implementations shall additionally support:

* **(a) Additive DBM and arithmetic rules**: single-step edges for `y = x + c` / `y = x - c` (constant `c`); additive-offset refinement and queries on both sides of `<`, `<=`, `>`, `>=`, `==` (`x + c op y + d`); closure-preserving DBM shifts on overflow-free `i++`/`i--`/`i += c`/`i -= c`; division monotonicity (`y = x / k` emits `y - x <= 0` for `x >= 0`, constant `k >= 1`); unary `-` congruence (`-(r mod m) \equiv -r \pmod m`); and negated chained comparisons (`!(a op1 b op2 c)` joining negated pairs).

* **(b) Intra-procedural `this.<field>` tracking**: scalar/integer/`bool` fields tracked like locals across branches and assignments; widened on whole-`this` write or non-`immut` call.

* **(c) Integer `std/math` symbolic transfers**: `math.clamp(x, lo, hi)` $\to$ `[lo.min, hi.max]` and `lo <= res <= hi`; `math.min(a, b)` $\to$ `[min(a.min, b.min), min(a.max, b.max)]`, `res <= a`, `res <= b`; `math.max(a, b)` $\to$ `[max(a.min, b.min), max(a.max, b.max)]`, `a <= res`, `b <= res`.

* **(d) Constructor `require` narrowing**: identical to functions and methods.

* **(e) Element-range envelopes**: tight `[min, max]` over leaf elements for `const` and literal arrays (including nested `[M][N]T`).

* **(f) Inline `ensure` bounds on call arguments**: single named scalar `ensure` postconditions evaluated in a temporary state seeded with argument intervals.

* **(g) Package-private inferred return summaries**: bottom-up scalar return intervals for package-private functions/methods omitting `ensure` (`pub` functions and `interface` methods never expose inferred summaries; explicit `ensure` supersedes inference).

* **(h) `switch` arm refinement**: non-`secret` `case c1, c2, ...` joins `tag == ci`; `default` refines `tag != ci` for seen constant cases.

* **(i) Sub-slice and view-copy `.len` DBM edges**: `v.len == target.len` (`target[:]`), `v.len == hi` and `v.len <= target.len` (`target[:hi]`/`target[0:hi]`), `v.len <= target.len` (`lo >= 0`), and `v.len == other.len` (view copies).

* **(j) `for i := range lo..hi` DBM edges**: `lo <= i` and `i <= hi` when `lo <= hi` is proved.

**Remainder (`%`) rules**: For truncated-toward-zero remainder, VRA proves `x % m == r` from congruence only when constant `m != 0`, $x \equiv r \pmod{|m|}$ (with $|m|$ in $\mathbb{Z}$), and either `0 < r < |m|` with `x >= 0`, `-|m| < r < 0` with `x <= 0`, or `r == 0`. Assuming `x % m == r` (constant `m > 0`) refines to $\bot$ if `r < 0` or `r >= m`; otherwise refines `x >= r` (if `r > 0`) and $x \equiv r \pmod m$. In the `else` branch of `if x % m == 0` (`m > 0`), VRA refines `x >= 1` when `x >= 0`.

**Compound domains**: Arrays use sound element-summary (array-smashing) joined with declared element-wise invariants, with widening after 2 loop iterations (cap 8 passes, up to 2 narrowing passes; unconverged entries widen to $\top$). `bool` models as `[0, 1]`; `bitset[N]` as `[0, 2^N - 1]` for `N <= 64` (opaque for `N > 64` except `==`/`!=` against `bitset[N]{}`); `enum` as its discriminant integers; `T?` as `maybe_nil` paired with payload Interval + Congruence + DBM state.

**Guarded `nil` disjunctions**: Canonical order `x == nil || P(x)` only (flipped `nil == x || P(x)` is not matched). `P(x)` shall contain no nested `||` and reference only `{x, constants, .len, snapshotted scalar params}` (snapshotted params are first-class scalar value params passed as plain identifiers or `.len`, otherwise dropped from `ensure` propagation while `require` evaluates against caller expressions directly). `&&` inside `P(x)` shall be parenthesized (`x == nil || (0 <= x && x < arr.len)`). For `([N]T)?`, only `.len` or Clause 8.3 element-wise comparisons are permitted. `P(x)` is recovered whenever `x != nil` is proved and copy-propagates on `y := x`; the `else` of `if x == nil || P(x)` proves `x != nil && !P(x)`. Reassigning `x` (or mutating a referenced mutable scalar param in a callee) clears `P(x)` unless re-proved. Discharging `x == nil || P(x)` case-splits on `x == nil` vs. `x != nil`.

Top-level `const require` assertions run as a package-wide DAG phase in $\mathbb{Z}$ prior to body verification. `f32` and `f64` are excluded from VRA and contracts.

VRA is used to verify: (1) `require` preconditions at call sites; (2) `ensure` postconditions and field invariants; (3) termination of `for` loops; (4) `[N]T`/`view[T]` bounds, non-zero integer divisors, and `T?` non-`nil` status; and (5) non-`secret` integer overflow/underflow freedom.

### 11.2 Contract syntax

Contracts may use single-line comma-separated form or block form:

```
require -200 < x < 200, x % 4 == 0

require {
    -200 < x < 200
    x % 4 == 0
}

```

* **Purity and restrictions**: Predicates in `require`, `ensure`, and field invariants shall be pure expressions (no user function/method calls or `declassify`). Integer arithmetic inside predicates shall be proved overflow-free left-to-right under preceding predicates (all prolog `require` clauses are assumed during `ensure` well-definedness checks). `f32`/`f64`, `this.<field>`, and dereferencing `T*`/`view[T]` contents are prohibited in `require`/`ensure`. General `||` is prohibited except top-level guarded `nil` (`x == nil || P(x)`). Element-wise array comparisons (Clause 8.3) are permitted; array congruences (`arr % 4 == 0`) are ill-formed. `,`, `;`, and `&&` are equivalent conjunctions, except `,` and `;` always separate top-level clauses and never bind inside `||`.

* **Placement**: `require` and `ensure` appear exclusively in the prolog of a function, method, or constructor body, or an `interface` method signature.

* **`require`**: References value parameters, `const` bindings, by-value `struct` `pub` fields, and immutable properties (`.len`, `T.min`, `T.max`).

* **`ensure`**: References named returns, value parameters, `const` bindings, by-value `struct` `pub` fields, and immutable properties. `void` functions and constructors vacuously satisfy Clause 10.1's named-return rule. Referenced first-class value parameters are implicitly `immut` inside the body; referencing `.len` on a `view[T]` or `box` does not make viewed elements `immut`.

* **`const require`**: Permitted at top level, inside `struct`/`box` bodies (checked eagerly at instantiation), in contract prologs, and inside bodies (including `if const_bool`; lazy per-method on generic types). Evaluated at compile time in arbitrary-precision $\mathbb{Z}$ with truncated-toward-zero `/` and `%` over any pure `const bool` expression (including `||`, excluding `declassify`). Generic assertions check post-monomorphization.

* **Field invariants**: Declared with `:` on package-private owned scalar fields (integer, `char`, `bool`, `enum`, `bitset[N]`, or `T?` over them) or 1D integer/`char` `[N]T` fields of a `struct` or `box`. Prohibited on `pub` fields, fields of `struct` type, and borrowed `T*`/`view[T]` `box` members. Predicates shall reference only the field itself, constants, and enclosing `[...]` parameters; 1D `[N]T` invariants shall be element-wise relational (explicit indexing `arr[k]` is prohibited). Established by the constructor (or package-internal literal for constructorless types) and verified by VRA (and runtime-checked under `--hardened-checks`, $O(1)$ per element write) at every mutation. Taking `&` or slicing an invariant-bearing field yields `immut T*` or `immut view[T]`.

### 11.3 Interface contracts and Liskov substitution

When a concrete `struct` implements an `interface`:

1. `Iface.require => Concrete.require` (under positional parameter alpha-renaming); an omitted `require` or `ensure` is treated as `true`.

2. `(Iface.require && Concrete.ensure) => Iface.ensure` (generic concrete methods are checked upon monomorphization against each instantiated interface method).

3. Parameter mutability (`immut` vs. mutable on `T*`, `view[T]`, `box`, `vec[T]`, `slot[T]`; top-level `immut` on pass-by-value parameters is ignored) and variadic status (`T...`) shall match identically. If the interface method has an `immut` receiver, the concrete method shall have an `immut` receiver; if the interface method has a mutable receiver, the concrete method may have either a mutable or `immut` receiver.

4. If VRA cannot statically prove these relationships, the program is ill-formed.

### 11.4 Runtime verification and fail-fast trap protocol

When `--hardened-checks` is enabled (Clause 15.5, default off), conforming implementations shall emit optimizer-resistant runtime contract and exhaustive-`switch` checks in addition to static VRA. External `--lib` boundary checks and `vec[T]`/`slot[T]` runtime bounds/generation checks are always enabled regardless of `--hardened-checks`.

Karsis does not perform in-process fault recovery or `service` restart on runtime contract failure. Runtime contract failure follows a **fail-fast scrub-and-trap** protocol:

1. Unexecuted `defer` statements shall not execute during a runtime contract failure.

2. On a hosted task, the runtime wipes all active `secret` wipe nodes, scrubs the active stack frame and registers (on Level 3 targets), and terminates the process immediately via trap/abort.

3. On freestanding `--metal` builds, runtime contract faults wipe the core's `secret` nodes and frames and halt immediately via trap or `metal.halt()`.

## 12 Memory model and representation

### 12.1 Absence of heap allocation

In Standard mode (`.krs`), no heap allocation occurs. All objects reside in static storage or on the call stack (or equivalent non-heap frames on managed targets).

### 12.2 Nullable (`T?`) representation

For every `T?`, validity (`nil` vs. present) is encoded explicitly and separately from the payload value (no niche encoding and no implicit bitsets). Constructing `nil` zeroes both the payload and validity flag (and padding bytes on ABI or `secret` boundaries).

### 12.3 Deterministic struct and array layout

All `struct` fields are laid out in exact declaration order; implementations shall not reorder `struct` fields. Fixed-size arrays `[N]S` remain contiguous AoS.

### 12.4 Tiled containers (`tiled`) and cold fields (`cold`)

The `tiled` modifier may prefix `[N]S`, `vec[S]`, or `slot[S]` (e.g., `tiled [1024]Particle`, `tiled vec[Entity]`, `tiled slot[Entity]`), and individual `struct` fields may be marked `cold` (e.g., `cold i32 debugId`).

* **Element restrictions**: `S` shall be a flat `struct` with no `secret` fields and no `tiled`, `vec`, `slot`, `stream`, `view`, pointer, `box`, or `interface` fields.

* **Access restrictions**: Taking `&items[i]` or `&items[i].x`, implicit `[N]S` $\to$ `view[S]` coercion, and exporting raw `tiled` containers across `--lib` ABI boundaries are ill-formed.

* **Lowering semantics**: Systems backends may lower `tiled` containers to AoSoA chunks (e.g., width $W = 8$, `hot[idx >> 3].field[idx & 7]`) while splitting `cold` fields into a separate parallel array. High-level backends may ignore `tiled` and `cold` with identical observable semantics.

## 13 Concurrency and streams

### 13.1 `stream[T, N]` semantics

`stream[T, N]` is a second-class, indivisible, non-copyable concurrent channel transmitting fixed-size packets `[N]T` (`N > 0`, first-class `T`, `!containsSecret(T)`). `stream[T, N]` is ill-formed in `--metal` builds. OS descriptor handles (`fs.File`, `fs.Dir`, `net.TcpConn`, `net.TcpListener`, `net.UdpSocket`) shall not be used as `stream[T, N]` element types or user-defined producer parameters (the standard library adapters `fs.readStream` and `net.readStream` transfer handle ownership internally).

`stream` and `service` define concurrent execution semantics; parallelism is not required. Backends may implement producers with OS threads, green threads, or cooperative state machines provided synchronization, structured concurrency, and cancellation contracts are upheld.

1. **Directional roles and split ownership**:

   * A free function returning `stream[T, N]` is a **producer**; its return list shall be a single named `stream[T, N]` (multi-return producers, `service` producers, and methods returning `stream[T, N]` are ill-formed).

   * A function accepting `stream[T, N]` is a **consumer**.

   * A stream splits into unique write (producer) and read (caller/consumer) endpoints. Neither may be copied, stored in a `box`, or reassigned. Passing a read endpoint `s` consumes it via affine move (subsequent use or moving an outer-scope `s` inside a loop is ill-formed). Except for `service` calls (where `main` retains close+join ownership while `s` becomes statically unusable after the call), affine move transfers sole close+join ownership to the callee after the callee's `require` checks pass synchronously in the caller. Unmoved streams close+join LIFO on scope exit.

2. **Execution, buffering, and static bounds**:

   * Calling a producer checks `require` synchronously in the caller, copies by-value arguments and staged inbound streams into channel-owned state, spawns a concurrent unit, and returns the read endpoint. On spawn failure, the caller closes+joins staged inbound streams (and for `fs.readStream`/`net.readStream`, closes the descriptor, advances its generation, and clears `BUSY`) before trapping.

   * Producers shall not be directly or mutually recursive.

   * Producer parameters shall be non-`secret` first-class values or inbound `stream[T, N]` read endpoints (`T*`, `view[T]`, `box`, `containsSecret(T)`, and OS handles are prohibited).

   * Buffer capacity is fixed at **1 packet** (`[N]T`). `str <- arr` blocks when full; `for ... range` blocks when empty until a packet arrives or the stream closes.

   * **Concurrency cap (`--max-streams`)**: Statically verified against worst-case simultaneously live producers over the monomorphized call graph (producer calls inside `loop` reclaim per iteration).

   * Packet send synchronizes-with receive; close transitions use release-acquire synchronization.

   * **Structured concurrency**: On read-endpoint scope exit (normal, `return`, or `break`), the runtime closes the read endpoint (triggering producer cancellation) and joins the producer before releasing channel state (both operations are idempotent). The joining caller releases the concurrency slot after join completes.

3. **Producer operations, cancellation, and faults**:

   * Send uses `str <- arr` (`arr` of type `[N]T`). Normal exit implicitly calls `str.close()` if not already closed.

   * Closing or dropping the read endpoint marks the write endpoint closed. Blocked or subsequent `str <- arr`, inbound `for pkt := range s`, `time.sleep`, and pollable I/O (`std/net`, `fs.readStream`, `net.readStream`, `io.readStream`, TTY/pipe `std/io`) observe cancellation promptly (non-pollable regular-file syscalls are OS-bounded). On cancellation, the producer wipes `secret` state, closes+joins owned inbound streams, closes its write endpoint and OS descriptors, frees Karex memory, and exits cleanly without cross-frame `defer` execution. Cooperative polling via `str.isClosed()` is permitted.

   * On a runtime contract fault inside a producer, the producer executes the Clause 11.4 fail-fast scrub-and-trap protocol.

4. **Consumer operations**:

   * Consumers iterate via `for pkt := range str` or `for _ := range str` (permitted in `main`, `service`, and producer functions). Pending packets in the 1-packet slot drain before loop exit after `str.close()`.

   * `continue` advances to the next packet; `break` exits and immediately closes the read endpoint.

   * Passing a `service`'s inbound `stream[T, N]` parameter into any callee inside that `service` is ill-formed.

```
fn tx() (stream[u8, 64] str) {
    [64]u8 arr = [64]u8{}
    str <- arr
    str.close()
    return
}

service fn rx(stream[u8, 64] str) {
    for pkt := range str {
        _ = pkt
    }
}

```

## 14 Karex mode (`.krx`)

Karex mode enables scope-bound dynamic heap storage exclusively via `vec[T]` and `slot[T]`. Both are second-class types whose heap storage is released automatically on lexical scope exit.

### 14.1 `vec[T]`

* **Construction**: `v := vec[T]{}` or `v := vec[T]{e1, e2, ...}` (desugars to `reserve(N)` followed by `.push`; range-expanded `vec[T]{a..b}` is ill-formed). `T` shall be first-class (nullable `U?` permitted) with `!containsSecret(T)`.

* **Contiguous storage and slicing**: Contiguous AoS layout. `v[lo:hi]` yields `view[T]`/`immut view[T]`, runtime-checked for `0 <= lo <= hi <= v.len()` (Clause 11.4 trap on failure), subject to Clause 8.1 borrow-freeze.

* **Operations**:

  * `.push(val)` $\to$ `usize` (index of pushed element);

  * `.pop()` $\to$ `T?` (no nested nullable if `T` is `U?`; `nil` if empty);

  * `.reserve(usize n)` $\to$ `void` (ensures capacity `>= n` without changing `.len()`);

  * `.get(idx)` / `.set(idx, val)` / `v[idx]`: bounds-checked non-addressable value read/write (single-hop `v[i].field = val`, `v[i] += val`, `v[i]++`/`v[i]--` lower as get-modify-set; invariant-bearing package-private fields remain package-internal with Clause 11.2 checks; mutating methods and sub-slices on `v[idx]` are ill-formed; `immut` methods execute on a copy; self-reading mutations such as `v.set(i, v.get(j))` or `v[i] += v[j]` violate Clause 8.2);

  * `.tryGet(idx)` $\to$ `T?` (`nil` if OOB or `nil`, no trap);

  * `.len()` $\to$ `usize`; `.capacity()` $\to$ `usize`; `.isEmpty()` $\to$ `bool`; `.clear()` $\to$ `void` (resets `.len()` to `0`, retains capacity).

* **OOM and overflow**: Implementations shall check `newCap * sizeof(T)` for `usize` overflow prior to allocation; overflow or OOM triggers the Clause 11.4 trap. Element pointers (`&v[i]`) are ill-formed.

### 14.2 `slot[T]`

* **Opaque `slot[T].Handle`**: First-class handle returned by `.insert(val)` and yielded by `for h, x := range s`, encoding generation and instance identity to prevent ABA reuse and cross-instance confusion. `slot.Handle{}` is the always-invalid sentinel; supports `==` and `!=`.

* **Construction**: `s := slot[T]{}` (non-empty literals are ill-formed; `T` shall be first-class, non-nullable, `!containsSecret(T)`). Each instance receives a unique `instanceId >= 1` (ID or index exhaustion triggers the Clause 11.4 trap).

* **Operations**:

  * `.insert(val)` $\to$ `slot.Handle` (reuses vacant slots with incremented generation; saturating slots retire);

  * `s.with(h, elem) { ... }` (also `T* elem` or `immut T* elem`; shorthand binds `immut T*` on `immut slot[T]`, `T*` on mutable `slot[T]`): checks bounds, generation, and instance (traps if invalid), binds a non-escaping pointer for the block, freezing `s` per Clause 8.1;

  * `.get(h)` / `.set(h, val)` / `s[h]`: checked non-addressable value-copy read/write (same single-hop, invariant, method, and Clause 8.2 sibling-conflict rules as `vec[T]`; traps on invalid handle);

  * `.tryGet(h)` $\to$ `T?` (`nil` if stale, vacant, OOB, or mismatched; no trap);

  * `.contains(h)` $\to$ `bool`; `.liveCount()` $\to$ `usize`; `.isEmpty()` $\to$ `bool`; `.capacity()` $\to$ `usize` (high-water); `.remove(h)` $\to$ `bool` (no trap on invalid); `.clear()` $\to$ `void` (marks active slots vacant, increments generations, retires saturating slots, resets `.liveCount()` to `0`, retains capacity).

* Accessing a stale or vacant handle via `.get`, `.set`, `s[h]`, or `.with` triggers the Clause 11.4 trap. Element pointers (`&s[h]`) are ill-formed.

## 15 Packages, modules, and compilation

### 15.1 Packages and imports

1. **Packages**: Every source directory is one package. All `.krs` (or `.krx`) files in a directory share one namespace (no duplicate top-level symbols) and access each other's package-private declarations without `import`. An optional leading `package <ident>` defaults to `main` for a single file or the directory name in a project; all files in a directory shall agree on package name.

2. **Imports**: `import <path> [as <alias>]` imports from `std/`, project-local subpackages relative to `project_root/`, or vendored packages under `deps/`. Standard library modules use the `std/` prefix (`import std/io`, `import std/math`, etc.) and bind to their trailing segment unless aliased via `as`.

3. **Import rules**:

   * Imported symbols are always accessed via package qualifier (`io.print(...)`).

   * Imports are non-transitive and expose only directly declared `pub` items.

   * The package import graph shall be a DAG.

   * A directory shall not mix `.krs` and `.krx` files. `.krs` packages shall not import `.krx` packages; `.krx` packages may import both.

   * In `--metal` builds, `.krx` packages and hosted symbols (`fs.*`, `net.*`, `os.*`, hosted `std/io`, hosted `std/time`, `conv.fmtFloat`, and hosted `std/math` transcendentals unless target-provided) are ill-formed. Capability gating is enforced per symbol so freestanding types and functions in `std/io` and `std/time` remain usable in `--metal` builds.

### 15.2 Project layout and dependency verification

```
project_root/
├── karsis.mod   # Optional package manifest
├── karsis.lock  # Cryptographic lockfile (required when deps/ is non-empty)
├── main.krs     # Executable entry (omit for a library)
├── net/
│   └── http.krs # Subpackage imported via `import "net/http"`
└── deps/        # Optional vendored external packages

```

`karsis.mod` uses UTF-8 line-oriented directives: `name = "<pkg>"`, `karsis = "<version>"`, and `require <pkg> <version>` (`<pkg>` shall be a valid Karsis identifier per Clause 5.2). `karsis.lock` records each vendored package in `deps/<pkg>/` as `<pkg> <version> sha256:<hex>`, computed over the byte-wise UTF-8 lexicographically sorted `/`-separated relative paths and raw byte contents of all `.krs`/`.krx` files under `deps/<pkg>/` in the format `"<relpath>\0<len>\0<bytes>"` (`<len>` in decimal ASCII; symlinks at or inside `deps/<pkg>` are rejected). Toolchains shall verify all packages in `deps/` against `karsis.lock` before compilation and reject any mismatch, symlink, or unverified dependency. When `deps/` is absent or empty, `karsis.lock` is omitted.

### 15.3 Entry points and library export

1. **Executable**: Compiling a file or directory defining `main` produces an executable.

2. **Exported library (no `main`, or `--lib`)**: Exports non-generic, non-`service`, single-return, non-variadic `pub` items compatible with the target ABI. The symbol prefix derives from `karsis.mod`'s `name` (or the directory/file stem). Exported entry points shall emit dynamic boundary validation (pointers/views, disjointness, scalar/`bool`/`enum` validity, `struct` invariants, and `require` preconditions), trapping on violation.

### 15.4 One-way interoperability

Karsis supports one-way export only: projects may export target-compatible interfaces, but Karsis source code shall not import or call external FFI symbols.

### 15.5 Standard toolchain flags

Conforming toolchains should support the following flags:

| Flag | Default | Description | 
| ----- | ----- | ----- | 
| `--target=<triple>` | Host target | Selects target architecture, endianness, pointer/`usize` width, and ABI. | 
| `--metal` | Off | Enables Level 3 bare-metal mode: permits `import std/metal`, prohibits `.krx` files, `stream[T, N]`, `service`, and Level 2 hosted symbols (enforced per symbol). Required when importing `std/metal`. | 
| `--lib` | Off | Forces exported-library output even if `main` is defined. | 
| `--out-dir=<path>` | `build/` | Output directory for generated artifacts. | 
| `--max-streams=<N>` | `64` | Static simultaneously live producer cap (`N >= 1`) verified on the monomorphized call graph. | 
| `--max-cpus=<N>` | Target-defined | Static per-CPU array dimension (`1 <= N < u32.max`, reserving `u32.max` as `metal.SpinLock` unlocked sentinel) for `metal.PerCpu[T]`. | 
| `--max-fds=<N>` | Target-defined | Static descriptor table capacity (`N >= 1`) for `std/fs` and `std/net` handles. | 
| `--hardened-checks` | Off | Emits optimizer-resistant runtime contract and exhaustive-`switch` checks (Clause 11.4). | 
| `--self-test=on|off` | `off` | Emits compile-time ABI assertions and a runtime power-on self-test at `main` entry. | 

## 16 Standard library

### 16.0 General provisions

1. **Zero-heap guarantee**: All `std/` modules shall be Standard mode (`.krs`) with zero heap allocation; variable-length I/O and formatting use caller-supplied `view[T]` or `[N]T` buffers. Hosted `stream[T, N]` channel state is the sole runtime-managed exception, freed deterministically on join.

2. **Import and qualification**: Standard library modules are imported as `import std/<name>` and accessed via `<name>` (Clause 15.1).

3. **Implementation bridge and per-symbol `hosted` gating**: Standard library modules may bridge internally to OS syscalls, math routines, or hardware primitives. Bridges shall validate OS-returned counts (e.g., `n <= buf.len`), retry `EINTR` transparently, and guard empty views (`len == 0`). Hosted gating applies per symbol (Clause 15.1).

4. **Error reporting**: Every standard library error enum is named `Err` with `OK = 0` and is **open** (`switch` shall include `default`, Clause 9.1):

   * Hosted modules (`std/io`, `std/fs`, `std/os`, `std/net`) share `io.Err`. Invalid paths (empty, embedded NUL, `path.len >= fs.MAX_PATH`) return `io.Err.INVALID_ARG`; operations on stream-exclusive handles return `io.Err.BUSY`.

   * Freestanding modules define independent `conv.Err` (Level 1) and `metal.Err` (Level 3).

5. **Parameter and return conventions**: `dst` precedes `src`; input key/value/path precedes output `buf`; `err`/`ok` is always the final return element. Return shapes: `T?` for absence; `(T?, Err)` for fallible handles/structs; `(T, Err)` for fallible scalars/counts (`n` for counts); `(T, bool)` for binary arithmetic/range outcomes.

6. **Locale independence and UTF-8**: All operations are strictly UTF-8 and locale-independent (`'.'` decimal point, `"true"`/`"false"` booleans).

### 16.1 `std/io` — Input and output *(Freestanding types: Level 1; Console/streams: Level 2)*

#### 16.1.1 Types and interfaces

```
pub enum Err {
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
    BUSY,
    TABLE_FULL,
    LIMIT_EXCEEDED,
    BUFFER_TOO_SMALL,
    INVALID_ARG,
    IO_FAIL
}

pub struct Chunk[usize N] {
    const require N > 0

    [N]u8 buf
    usize count: count <= N
    Err code

    pub Chunk([N]u8 buf, usize count, Err code) {
        require count <= N
        this.buf = buf
        this.count = count
        this.code = code
    }

    pub fn raw() [N]u8 immut { return this.buf }

    pub fn len() (usize res) immut {
        ensure res <= N
        res = this.count
        return
    }

    pub fn err() Err immut { return this.code }
}

pub interface Reader {
    fn read(view[u8] buf) (usize n, Err err) {
        ensure { n <= buf.len }
    }
}

pub interface Writer {
    fn write(immut view[u8] data) (usize n, Err err) {
        ensure { n <= data.len }
    }
}

pub struct TermInfo {
    pub usize cols
    pub usize rows
    pub bool isTty
    pub bool supportsUtf8
}

```

**Hosted error mapping**: `IS_DIR` (directory target for file write/read/remove/incompatible rename); `NOT_DIR` (non-directory path component in `openDir`, `open`, `stat`, `remove`, `mkdir`, `rename`, `os.chdir`); `NOT_EMPTY` (`fs.remove` on non-empty directory); `NO_SPACE` (storage/quota exhaustion); `ADDR_IN_USE` (`tcpListen`, `udpBind`); `CONN_REFUSED` (`tcpConnect`); `CONN_RESET` (peer reset on socket I/O or accept); `BROKEN_PIPE` (closed write peer on console/pipe/socket writes); `TIMED_OUT` (explicit timeout expiry); `END_OF_DIR` (`fs.Dir.next` exhaustion); `LIMIT_EXCEEDED` (`io.copyN` exceeding `maxBytes` or `fs.Dir.next` entry exceeding `fs.MAX_NAME`).

#### 16.1.2 Console output *(Level 2)*

`stderr` functions (`eprint`, `eprintln`, `ewrite`) shall be unbuffered. `stdout` buffering is bridge-managed, thread-safe, and flushed by `io.flush()`. `print`, `println`, `eprint`, and `eprintln` loop until all bytes are written, returning `Err.IO_FAIL` on zero forward progress or `Err.BROKEN_PIPE` if the peer closes.

| Signature | Description | 
| ----- | ----- | 
| `pub fn io.print(immut view[char] s) Err` | Writes all bytes of `s` to `stdout`. | 
| `pub fn io.println(immut view[char] s) Err` | Writes `s` followed by `'\n'` to `stdout`. | 
| `pub fn io.eprint(immut view[char] s) Err` | Writes all bytes of `s` to `stderr` (unbuffered). | 
| `pub fn io.eprintln(immut view[char] s) Err` | Writes `s` followed by `'\n'` to `stderr` (unbuffered). | 
| `pub fn io.write(immut view[u8] data) (usize n, Err err)` | Writes raw bytes to `stdout`; `ensure n <= data.len`. | 
| `pub fn io.ewrite(immut view[u8] data) (usize n, Err err)` | Writes raw bytes to `stderr` (unbuffered); `ensure n <= data.len`. | 
| `pub fn io.flush() Err` | Flushes buffered `stdout`. | 

#### 16.1.3 Console input *(Level 2)*

| Signature | Description | 
| ----- | ----- | 
| `pub fn io.read[type T](view[T] buf) (usize n, Err err)` | Reads up to `buf.len` bytes from `stdin` (`T` in `{u8, secret u8}`; `ensure n <= buf.len`). If `buf.len == 0`, returns `(0, Err.OK)` immediately. Returns `Err.END_OF_FILE` at EOF or `Err.IO_FAIL` on error. Drains prior `io.readLine` pushback bytes first. For `secret u8`, reads via unbuffered OS syscalls directly into `secret` storage, zeroes drained pushback bytes, wipes `buf` on partial-read error, disables TTY echo during the read, and restores terminal attributes on return or Clause 11.4 trap. | 
| `pub fn io.readLine(view[char] buf) (usize n, Err err)` | Reads a line from `stdin` (stripping trailing `'\n'` and an immediately preceding `'\r'`); `ensure n <= buf.len`. If `buf.len == 0`, returns `(0, Err.END_OF_FILE)` at EOF or `(0, Err.BUFFER_TOO_SMALL)` on non-EOF without consuming bytes (preserving peeked byte in pushback). Empty lines return `(0, Err.OK)` and consume the terminator. A line of exactly `buf.len` bytes followed by `'\n'` or `"\r\n"` returns `(buf.len, Err.OK)` and consumes the terminator. At EOF with bytes read, returns `(n, Err.OK)` and `(0, Err.END_OF_FILE)` on the next call. Overlong lines return `(buf.len, Err.BUFFER_TOO_SMALL)` leaving unread bytes in `stdin`. | 

#### 16.1.4 Stream adapters *(Level 2)*

Stream producers (`io.readStream[N]`, `fs.readStream[N]`, `net.readStream[N]`) read chunks of up to `N` bytes using polled/bounded-timeout reads. On short chunks (`count < N`), the producer shall zero `buf[count:N]` before sending.

Passing a handle to `fs.readStream[N](f)` or `net.readStream[N](conn)` atomically sets the stream-exclusive mark (`BUSY` for `fs.readStream`; `read-busy` for `net.readStream`, keeping `conn.write`/`conn.shutdownWrite` usable for full-duplex I/O) before starting the producer. On spawn failure, the caller closes the handle and clears the mark before trapping. Concurrent direct operations on any handle copy return `io.Err.BUSY` (except `conn.write`/`conn.shutdownWrite`). `fs.readStream` unconditionally closes `f` on EOF, cancellation, or error. `net.readStream` clears `read-busy` and closes only `s` on clean peer EOF or consumer `break` (leaving `conn` open); on I/O error it closes both `conn` and `s`. If the handle is already closed or busy, the adapter leaves the slot unchanged, emits one terminal `Chunk[N]` with `Err.CLOSED` or `Err.BUSY`, and closes `s`.

| Signature | Description | 
| ----- | ----- | 
| `pub fn io.readStream[usize N]() (stream[Chunk[N], 1] s)` | Reads chunks of up to `N` bytes from `stdin` (draining `readLine` pushback first, zeroing `buf[count:N]` on short chunks). Sends `Chunk[N]` with `Err.OK` for data or a final chunk with `err != Err.OK` on failure before closing `s`. `const require N > 0`. | 

#### 16.1.5 Utilities *(Level 2, except `copyN`/`writeAll`/`readFull` are pure over `Reader`/`Writer`)*

| Signature | Description | 
| ----- | ----- | 
| `pub fn io.copyN(Writer* dst, Reader* src, view[u8] scratch, usize maxBytes) (usize n, Err err)` | Copies up to `maxBytes` bytes using `scratch` (`require scratch.len > 0`; `ensure n <= maxBytes`), looping on partial writes. When `n == maxBytes` (including `maxBytes == 0`), performs a 1-byte EOF probe into `scratch[0:1]`: returns `(n, Err.OK)` on `END_OF_FILE`, discards the probed byte and returns `(n, Err.LIMIT_EXCEEDED)` if 1 byte is read, or returns `(n, err)` on other errors. Returns `(n, Err.IO_FAIL)` immediately if `src.read` or `dst.write` returns `(0, Err.OK)`. | 
| `pub fn io.writeAll(Writer* dst, immut view[u8] data) Err` | Loops on partial `dst.write` calls until all `data.len` bytes are written; returns `Err.IO_FAIL` on `(0, Err.OK)`. | 
| `pub fn io.readFull(Reader* src, view[u8] buf) Err` | Loops on partial `src.read` calls until `buf.len` bytes are read; returns `Err.IO_FAIL` on `(0, Err.OK)` or `Err.END_OF_FILE` on premature EOF. | 
| `pub fn io.termInfo() (TermInfo info, Err err)` | *(Level 2)* Queries `stdout` terminal properties (`cols`/`rows` default to `80`/`24` if unavailable or non-TTY; `supportsUtf8` from `LC_ALL`/`LANG`). | 

#### 16.1.6 Stream parsers *(Struct: Level 1; Producer: Level 2)*

`pub const usize io.MAX_TOKEN_LEN = 128`. Tokens exceeding `MAX_TOKEN_LEN` emit `conv.Err.BUFFER_TOO_SMALL` and discard remaining bytes up to the next `delim` or EOF. Tokens split across `Chunk[N]` boundaries are reassembled.

```
pub struct Parsed[type T] {
    pub T value
    pub conv.Err err
    pub Err ioErr
}

```

| Signature | Description | 
| ----- | ----- | 
| `pub fn io.parseStream[type T, usize N](stream[Chunk[N], 1] in, char delim) (stream[Parsed[T], 1] out)` | Parses `delim`-separated values (`T` in `{i8..i64, u8..u64, usize, f32, f64, bool}`) via `conv.parse[T]`; `const require N > 0`. Strictly byte-delimited (does not strip `'\r'`). Empty tokens emit `Parsed[T]{T{}, conv.Err.EMPTY, Err.OK}` (zero bytes before EOF emit nothing). Partial trailing tokens at EOF are parsed. Upstream `chunk.err() != Err.OK` emits `Parsed[T]{T{}, conv.Err.OK, chunk.err()}` before closing `out`. | 

### 16.2 `std/fs` — File system *(Level 2 — Hosted)*

#### 16.2.1 Types and path safety

* `pub const usize fs.MAX_PATH = 4096` and `pub const usize fs.MAX_NAME = 255`.

* Paths with `path.len == 0`, `path.len >= fs.MAX_PATH`, or an embedded `'\0'` shall be rejected with `io.Err.INVALID_ARG` before OS syscalls.

```
pub enum OpenMode {
    READ,
    WRITE_TRUNC,
    WRITE_NEW,
    WRITE_APPEND,
    READ_WRITE
}

pub enum SeekOrigin {
    START,
    CURRENT,
    END
}

pub struct FileInfo {
    pub u64 size
    pub bool isDir
    pub bool readOnly
}

```

* **`pub struct File`**: Opaque generational handle backed by a thread-safe static descriptor table sized by `--max-fds=<N>` (returns `(nil, io.Err.TABLE_FULL)` when full). Calling `f.close()` invalidates the slot's generation so subsequent operations or duplicate closes return `io.Err.CLOSED` (no double-close UB). Writing to a `READ`-only file returns `io.Err.PERMISSION_DENIED`. `File` implements `io.Reader` and `io.Writer`.

* **`pub struct Dir`**: Opaque generational directory-iterator handle backed by the same static descriptor table.

#### 16.2.2 File and directory operations

| Signature | Description | 
| ----- | ----- | 
| `pub fn fs.open(immut view[char] path, OpenMode mode) (File? file, io.Err err)` | Validates `path` and opens/creates the file. | 
| `pub fn f.read(view[u8] buf) (usize n, io.Err err)` | Implements `io.Reader`; `ensure n <= buf.len`. Returns `END_OF_FILE`, `CLOSED`, `BUSY`, or `IO_FAIL`. | 
| `pub fn f.readSecret(view[secret u8] buf) (usize n, io.Err err)` | Reads directly into `secret` storage via unbuffered OS syscalls (`ensure n <= buf.len`), wiping `buf` on partial-read error. | 
| `pub fn f.write(immut view[u8] data) (usize n, io.Err err)` | Implements `io.Writer`; `ensure n <= data.len`. Returns `PERMISSION_DENIED` on `READ`-only files, `BUSY`, or `CLOSED`. | 
| `pub fn f.seek(i64 offset, SeekOrigin origin) (u64 pos, io.Err err)` | Repositions file offset and returns new 64-bit position from start. | 
| `pub fn f.flush() io.Err` | Flushes OS buffers to storage. | 
| `pub fn f.stat() (FileInfo? info, io.Err err) immut` | Queries metadata for open descriptor `f` (avoids TOCTOU). | 
| `pub fn f.close() io.Err` | Closes descriptor and advances generation (`CLOSED` on double-close; `BUSY` if owned by `fs.readStream`). | 
| `pub fn fs.readStream[usize N](File f) (stream[io.Chunk[N], 1] s)` | Stream producer for `File` (`const require N > 0`, Clause 16.1.4). Unconditionally closes `f` and `s` on completion. | 
| `pub fn fs.openDir(immut view[char] path) (Dir? dir, io.Err err)` | Validates `path` and opens directory for iteration. | 
| `pub fn d.next(view[char] nameBuf) (usize n, bool isDir, io.Err err)` | Reads next entry name (excluding `.` and `..`) into `nameBuf` (`ensure n <= nameBuf.len`). Returns `END_OF_DIR` when exhausted, `LIMIT_EXCEEDED` if entry exceeds `fs.MAX_NAME`, or `(0, false, BUFFER_TOO_SMALL)` without skipping the entry. | 
| `pub fn d.close() io.Err` | Closes directory iterator and advances generation (`CLOSED` on double-close). | 

#### 16.2.3 Whole-file and directory utilities

| Signature | Description | 
| ----- | ----- | 
| `pub fn fs.readFile[type T](immut view[char] path, view[T] buf) (usize n, io.Err err)` | Reads entire file into `buf` (`T` in `{u8, secret u8}`; `ensure n <= buf.len`). Returns `BUFFER_TOO_SMALL` if file exceeds `buf.len`. For `secret u8`, uses unbuffered OS syscalls and wipes `buf` on partial-read error. | 
| `pub fn fs.writeFile(immut view[char] path, immut view[u8] data) io.Err` | Creates or truncates `path` and writes all bytes of `data`. | 
| `pub fn fs.stat(immut view[char] path) (FileInfo? info, io.Err err)` | Queries metadata for `path`. | 
| `pub fn fs.remove(immut view[char] path) io.Err` | Removes a file or empty directory. | 
| `pub fn fs.mkdir(immut view[char] path) io.Err` | Creates a directory. | 
| `pub fn fs.rename(immut view[char] oldPath, immut view[char] newPath) io.Err` | Renames or moves `oldPath` to `newPath` (atomic where OS-supported). | 

### 16.3 `std/time` — Clocks, durations, and sleep *(Pure: Level 1; Clocks/sleep: Level 2)*

#### 16.3.1 Constants and types

```
pub const u64 time.NS  = 1
pub const u64 time.US  = 1000
pub const u64 time.MS  = 1000000
pub const u64 time.SEC = 1000000000

pub struct Duration {
    u64 nanos

    pub fn to[u64 Unit]() u64 immut {
        const require Unit > 0
        return this.nanos / Unit
    }

    pub fn isZero() bool immut {
        return this.nanos == 0
    }
}

pub struct Instant {
    u64 monoNs

    pub fn elapsed() Duration immut { /* Clamps to 0 on clock regression */ }
}

pub struct Deadline {
    u64 deadlineNs // 0 denotes no deadline

    pub fn expired() bool immut { /* Level 2: deadlineNs != 0 && now >= deadlineNs */ }
    pub fn remaining() (Duration rem, bool hasRem) immut { /* Level 2 */ }
}

pub struct Cancel { /* Opaque zero-heap cancellation token */ }

pub struct SystemTime {
    i64 secs
    u32 nanos: 0 <= nanos < 1000000000

    pub fn asSecs() i64 immut { return this.secs }
    pub fn subsecNanos() (u32 ns) immut {
        ensure ns < 1000000000
        return this.nanos
    }
    pub fn toUTC() DateTime immut { /* Level 1: proleptic Gregorian UTC */ }
}

pub struct DateTime {
    pub i32 year   // Proleptic Gregorian year (0 = 1 BCE)
    pub u8 month   // 1..12
    pub u8 day     // 1..31
    pub u8 hour    // 0..23
    pub u8 min     // 0..59
    pub u8 sec     // 0..60 (60 for leap seconds)
    pub u32 nanos  // 0..999999999

    pub fn toSystemTime() SystemTime immut { /* Level 1: proleptic Gregorian UTC */ }
}

```

#### 16.3.2 Functions and methods

| Signature | Level | Description | 
| ----- | ----- | ----- | 
| `pub fn time.ns(u64 val) Duration` / `us` / `ms` / `sec` | Level 1 | Constructs a `Duration` (`require val <= u64.max / Unit`). | 
| `pub fn time.from[u64 Unit](u64 val) Duration` | Level 1 | Constructs `val * Unit` ns (`const require Unit > 0`; `require val <= u64.max / Unit`). | 
| `pub fn time.noDeadline() Deadline` | Level 1 | Returns a `Deadline` with no expiry. | 
| `pub fn time.after(Duration d) Deadline` | Level 2 | Returns a monotonic `Deadline` expiring after `d`. | 
| `pub fn time.now() Instant` | Level 2 | Returns current monotonic `Instant`. | 
| `pub fn time.diff(Instant end, Instant start) (Duration delta, bool underflow)` | Level 2 | Returns `end - start`, or `(time.ns(0), true)` if `end < start`. | 
| `pub fn time.unixNow() SystemTime` | Level 2 | Returns current wall-clock UTC time since Unix epoch. | 
| `pub fn time.utcNow() DateTime` | Level 2 | Returns `time.unixNow().toUTC()`. | 
| `pub fn time.sleep(Duration d)` | Level 2 | Suspends calling task for at least `d` (cancellable on producers, Clause 13.1). | 
| `pub fn time.cancelNone() Cancel` | Level 1 | Zero-heap cancellation token with no deadline and no flag. | 
| `pub fn time.cancelWithDeadline(Deadline dl) Cancel` | Level 1 | Cancellation token governed by `dl`. | 
| `pub fn time.cancelWithFlag(Deadline dl, immut atomic.Bool* flag) Cancel` | Level 1 | Cancellation token combining `dl` and an external `atomic.Bool` flag. | 
| `pub fn Cancel.cancelled() bool immut` | Level 1 | `true` iff the attached `atomic.Bool` flag is present and `true`. | 
| `pub fn Cancel.expired() bool immut` | Level 2 | `true` iff the attached `Deadline` has expired. | 
| `pub fn Cancel.done() bool immut` | Level 2 | `true` iff `cancelled()` or `expired()`. | 
| `pub fn Cancel.remaining() (Duration rem, bool active) immut` | Level 2 | `(time.ns(0), false)` if cancelled, no deadline, or expired; else `deadline.remaining()`. | 

### 16.4 `std/conv` — Parsing and formatting *(Level 1 — Core; `fmtFloat`: Level 2)*

Formatting functions write into caller-supplied `view[char]` buffers without appending `'\0'`, returning the byte count written (and `0` whenever `err != conv.Err.OK`).

#### 16.4.1 Types

```
pub enum Err {
    OK = 0,
    EMPTY,
    INVALID_SYNTAX,
    OVERFLOW,
    BUFFER_TOO_SMALL
}

```

#### 16.4.2 Parsing functions

| Signature | Description | 
| ----- | ----- | 
| `pub fn conv.parse[type T](immut view[char] s) (T val, Err err)` | Parses `T` in `{i8..i64, u8..u64, usize, f32, f64, bool}`. Signed integers: strict base-10 (no whitespace, optional `-`, no `+`). Unsigned integers: strict base-10 (no whitespace or sign). `f32`/`f64`: strict finite decimal with optional `-`, `.digits`, and `e`/`E`\[±\]`digits` (rejects `NaN`/`Inf` with `INVALID_SYNTAX`). `bool`: exact `"true"` or `"false"`. | 
| `pub fn conv.parseRadix(immut view[char] s, u8 base) (u64 val, Err err)` | Strict unsigned 64-bit integer in `base` (`require 2 <= base <= 36`; no whitespace or sign; ASCII digits `0`–`9`, `a`–`z`, `A`–`Z`). Returns `EMPTY`, `INVALID_SYNTAX`, or `OVERFLOW`. | 

#### 16.4.3 Formatting functions

| Signature | Description | 
| ----- | ----- | 
| `pub fn conv.fmt[type T](T v, view[char] buf) (usize n, Err err)` | Formats `v` (`T` in `{i8..i64, u8..u64, usize, bool}`; `ensure n <= buf.len`). Base-10 for integers; `"true"`/`"false"` for `bool`. Returns `(0, BUFFER_TOO_SMALL)` if insufficient. | 
| `pub fn conv.fmtRadix(u64 v, u8 base, view[char] buf) (usize n, Err err)` | Formats `v` in lowercase base `base` (`require 2 <= base <= 36`; `ensure n <= buf.len`). | 
| `pub fn conv.fmtFloat[type T](T v, u8 precision, view[char] buf) (usize n, Err err)` | *(Level 2 — Hosted)* Formats finite `v` (`T` in `{f32, f64}`; `require precision <= 9` for `f32`, `<= 17` for `f64`; `ensure n <= buf.len`) in fixed decimal notation (IEEE 754 round-to-nearest-even; `-0.0` preserves `-`). Returns `(0, INVALID_SYNTAX)` on `NaN`/`±Inf`, or `(0, BUFFER_TOO_SMALL)` if insufficient. | 

#### 16.4.4 Fixed-capacity string builder (`StrBuf[usize N]`)

`StrBuf[usize N]` is a freestanding, zero-heap builder with a sticky error flag: once any append fails, the first error is preserved and subsequent appends are no-ops until `reset()`.

```
pub struct StrBuf[usize N] {
    const require N > 0

    [N]char data
    usize count: count <= N
    Err code

    pub StrBuf() {
        this.data = [N]char{}
        this.count = 0
        this.code = Err.OK
    }

    pub fn len() (usize res) immut {
        ensure res <= N
        res = this.count
        return
    }

    pub fn err() Err immut { return this.code }
    pub fn raw() [N]char immut { return this.data }
    pub fn reset() { this.count = 0; this.code = Err.OK }
    pub fn str(immut view[char] s) { /* Appends s; sets BUFFER_TOO_SMALL if count + s.len > N */ }
    pub fn ch(char c) { /* Appends c; sets BUFFER_TOO_SMALL if count == N */ }
    pub fn fmt[type T](T v) { /* Appends via conv.fmt[T] */ }
    pub fn fmtRadix(u64 v, u8 base) { /* require 2 <= base <= 36; appends via conv.fmtRadix */ }
    pub fn fmtFloat[type T](T v, u8 precision) { /* Level 2; appends via conv.fmtFloat[T] */ }
}

```

`StrBuf[N]` is constructed via `conv.StrBuf[N]()`. On failure, `this.data[0:this.count]` is unchanged. `reset()` does not clear stale bytes at indices `>= this.count`; callers shall always slice to `b.len()`. Formatting `secret` values into `StrBuf[N]` without `declassify` is ill-formed.

### 16.5 `std/math` — Contracted mathematics *(Level 1 — Core; transcendentals: Level 2)*

`math.abs`, `math.min`, `math.max`, and `math.clamp` are unified generic intrinsics over both floating-point (`f32`, `f64`) and non-`secret` integer (`i8`..`i64`, `u8`..`u64`, `usize`) types.

Basic IEEE 754 operations (`sqrt`, `abs`, `floor`, `ceil`, `round`, `isNan`, `isInf`, `isFinite`, `min`, `max`, `clamp`, `tryToI64`), all integer operations, and all checked operations are Level 1 (`--metal`-safe). Transcendentals (`sin`, `cos`, `tan`, `atan2`, `log`, `exp`, `pow`) are Level 2 unless supplied by the target's freestanding math runtime.

#### 16.5.1 Constants

```
pub const f64 math.PI    = 3.14159265358979323846
pub const f64 math.TAU   = 6.28318530717958647692
pub const f64 math.E     = 2.71828182845904523536
pub const f64 math.SQRT2 = 1.41421356237309504880

```

#### 16.5.2 Floating-point operations (`T` in `{f32, f64}`)

| Signature | Behavior | 
| ----- | ----- | 
| `pub fn math.sqrt[type T](T x) T` | Square root (`NaN` for `x < 0.0`). | 
| `pub fn math.abs[type T](T x) T` | Absolute value (`NaN` propagates `NaN`). | 
| `pub fn math.sin[type T](T x) T` | *(Level 2)* Sine in radians (`NaN` for `±Inf`/`NaN`). | 
| `pub fn math.cos[type T](T x) T` | *(Level 2)* Cosine in radians (`NaN` for `±Inf`/`NaN`). | 
| `pub fn math.tan[type T](T x) T` | *(Level 2)* Tangent in radians. | 
| `pub fn math.atan2[type T](T y, T x) T` | *(Level 2)* Two-argument arctangent in radians. | 
| `pub fn math.log[type T](T x) T` | *(Level 2)* Natural logarithm (`-Inf` for `0.0`, `NaN` for `x < 0.0`). | 
| `pub fn math.exp[type T](T x) T` | *(Level 2)* Exponential $e^x$. | 
| `pub fn math.pow[type T](T base, T exp) T` | *(Level 2)* Power `base^exp` (`pow(0.0, 0.0) == 1.0`). | 
| `pub fn math.floor[type T](T x) T` | Largest integer value `<= x`. | 
| `pub fn math.ceil[type T](T x) T` | Smallest integer value `>= x`. | 
| `pub fn math.round[type T](T x) T` | Nearest integer value (ties away from zero). | 
| `pub fn math.isNan[type T](T x) bool` | `true` iff `x` is `NaN`. | 
| `pub fn math.isInf[type T](T x) bool` | `true` iff `x` is `±Inf`. | 
| `pub fn math.isFinite[type T](T x) bool` | `true` iff neither `NaN` nor `±Inf`. | 
| `pub fn math.min[type T](T a, T b) T` | IEEE 754 `fmin` (`-0.0 < +0.0`; non-`NaN` preferred over `NaN`). | 
| `pub fn math.max[type T](T a, T b) T` | IEEE 754 `fmax` (`+0.0 > -0.0`; non-`NaN` preferred over `NaN`). | 
| `pub fn math.clamp[type T](T val, T lo, T hi) T` | Clamps `val` to `[lo, hi]` (`NaN` if any operand is `NaN` or `lo > hi`). | 
| `pub fn math.tryToI64[type T](T x) (i64 val, bool ok)` | Truncation toward zero to `i64`; returns `(0, false)` if `NaN`, `±Inf`, `< -9223372036854775808.0`, or `>= 9223372036854775808.0`. | 

#### 16.5.3 Integer and checked arithmetic operations

| Signature | Contract and behavior | 
| ----- | ----- | 
| `pub fn math.abs[type T](T x) (T res)` | Non-`secret` signed integer `T` (`i8`..`i64`); `require x > T.min`; `ensure res >= 0`. | 
| `pub fn math.min[type T](T a, T b) (T res)` | Non-`secret` integer `T` (`i8`..`i64`, `u8`..`u64`, `usize`); `ensure res <= a, res <= b`. | 
| `pub fn math.max[type T](T a, T b) (T res)` | Non-`secret` integer `T`; `ensure res >= a, res >= b`. | 
| `pub fn math.clamp[type T](T val, T lo, T hi) (T res)` | Non-`secret` integer `T`; `require lo <= hi`; `ensure lo <= res <= hi`. | 
| `pub fn math.checkedAdd[type T](T a, T b) (T res, bool overflow)` | Non-`secret` integer `T`; returns `(a + b, false)` or `(0, true)` on overflow without trapping. | 
| `pub fn math.checkedSub[type T](T a, T b) (T res, bool overflow)` | Non-`secret` integer `T`; returns `(a - b, false)` or `(0, true)` on overflow/underflow. | 
| `pub fn math.checkedMul[type T](T a, T b) (T res, bool overflow)` | Non-`secret` integer `T`; returns `(a * b, false)` or `(0, true)` on overflow. | 

### 16.6 `std/slice` — Generic slice and pointer utilities *(Level 1 — Core)*

When `swap`, `fill`, `copy`, or `shiftLeft` are instantiated with a `secret`-qualified `T`, Level 3 backends shall execute the operation through barriered constant-time code and wipe temporaries.

| Signature | Contract and behavior | 
| ----- | ----- | 
| `pub fn slice.swap[type T](T* a, T* b)` | Exchanges `*a` and `*b` (non-aliasing enforced by Clause 8.1). | 
| `pub fn slice.fill[type T](view[T] dst, T val)` | Sets every element of `dst` to `val`. | 
| `pub fn slice.copy[type T](view[T] dst, immut view[T] src)` | Copies `src` into `dst[0:src.len]`; `require dst.len >= src.len`. | 
| `pub fn slice.shiftLeft[type T](view[T] buf, usize offset)` | Shifts `buf[offset:buf.len]` left to `buf[0:buf.len - offset]` in place (`require offset <= buf.len`); for `secret T`, zeroes vacated tail `buf[buf.len - offset:buf.len]`. | 
| `pub fn slice.splitAt[type T](view[T] buf, usize mid) (view[T] left, view[T] right)` | Intrinsic (exempt from single-root borrow-freeze for the returned pair): splits `buf` into disjoint `buf[0:mid]` and `buf[mid:buf.len]` (`require mid <= buf.len`). Both inherit `buf`'s borrow root so `buf` remains frozen until both exit scope; for `immut view[T]`, yields two `immut view[T]`. | 
| `pub fn slice.find[type T](immut view[T] haystack, T needle) (usize? idx)` | Index of first occurrence of `needle`, or `nil` (non-`secret` `==`-comparable `T`); `ensure idx == nil || idx < haystack.len`. | 
| `pub fn slice.eq[type T](immut view[T] a, immut view[T] b) bool` | `true` iff `a.len == b.len` and all elements are equal (non-`secret` `==`-comparable `T`). | 
| `pub fn slice.startsWith[type T](immut view[T] haystack, immut view[T] prefix) bool` | `true` iff `haystack.len >= prefix.len` and `haystack[:prefix.len]` equals `prefix`. | 
| `pub fn slice.endsWith[type T](immut view[T] haystack, immut view[T] suffix) bool` | `true` iff `haystack.len >= suffix.len` and `haystack[haystack.len - suffix.len:]` equals `suffix`. | 
| `pub fn slice.findSub[type T](immut view[T] haystack, immut view[T] needle) (usize? idx)` | Starting index of first contiguous occurrence of `needle`, or `nil` (`0` if `needle.len == 0`); `ensure idx == nil || idx <= haystack.len`. | 
| `pub fn slice.cstrLen(immut view[char] buf) (usize n)` | Index of first `'\0'` in `buf`, or `buf.len` if absent; `ensure n <= buf.len`. | 

### 16.7 `std/ct` — Constant-time primitives *(Level 1: abstract; Level 3: hardware-level)*

In `std/ct`, `[type T]` denotes the unqualified base type (e.g., `ct.select[u64]` operates on `secret u64`). Passing a `secret`-qualified type argument to a `std/ct` function is ill-formed.

| Signature | Contract and behavior | 
| ----- | ----- | 
| `pub fn ct.eq[type T](immut view[secret T] a, immut view[secret T] b) secret bool` | Constant-time equality (`T` in `u8`..`u64`, `bool`, `bitset[N]` with `N <= 64`). Returns `false` if `a.len != b.len`; otherwise compares all elements branchlessly. | 
| `pub fn ct.isZero[type T](immut view[secret T] a) secret bool` | Constant-time all-zero test (vacuously `true` if `a.len == 0`). | 
| `pub fn ct.select[type T](secret bool cond, secret T a, secret T b) secret T` | Branchless selection (`a` if `cond`, else `b`; `T` is `secret`-eligible scalar or `bitset[N]`, `N <= 64`). | 
| `pub fn ct.selectSlice[type T](secret bool cond, view[secret T] dst, immut view[secret T] a, immut view[secret T] b)` | Element-wise branchless selection (`require dst.len >= a.len, a.len == b.len`). Exempt from Clause 8.1 for identical aliasing (`dst` identical to `a` and/or `b`; partial overlap remains ill-formed). | 
| `pub fn ct.wipe[type T](view[secret T] dst)` | Zeroizes all elements of `dst`. | 
| `pub fn ct.xorSlice[type T](view[secret T] dst, immut view[secret T] a, immut view[secret T] b)` | Element-wise constant-time XOR (`require dst.len >= a.len, a.len == b.len`). Exempt from Clause 8.1 for identical aliasing. | 
| `pub fn ct.cswap[type T](secret bool cond, secret T* a, secret T* b)` | Branchless conditional swap of `*a` and `*b` when `cond` is `true`. | 
| `pub fn ct.and[type T](secret T a, secret T b) secret T` | Constant-time bitwise AND (`T` in `u8`..`u64`). | 
| `pub fn ct.or[type T](secret T a, secret T b) secret T` | Constant-time bitwise OR (`T` in `u8`..`u64`). | 
| `pub fn ct.xor[type T](secret T a, secret T b) secret T` | Constant-time bitwise XOR (`T` in `u8`..`u64`). | 
| `pub fn ct.not[type T](secret T a) secret T` | Constant-time bitwise NOT (`T` in `u8`..`u64`). | 
| `pub fn ct.shl[type T](secret T x, u8 k) secret T` | Constant-time logical shift-left (`T` in `u8`..`u64`; `require k < u8(sizeof(T) * 8)`). | 
| `pub fn ct.shr[type T](secret T x, u8 k) secret T` | Constant-time logical shift-right (`T` in `u8`..`u64`; `require k < u8(sizeof(T) * 8)`). | 
| `pub fn ct.declassifySlice[type T](view[T] dst, immut view[secret T] src)` | Intrinsic: copies and declassifies `src` into `dst[0:src.len]` (`require dst.len >= src.len`; non-`secret` `src` is ill-formed), wiping temporaries and emitting a Level 3 speculation barrier. | 
| `pub fn ct.wrapAdd[type T](secret T a, secret T b) secret T` | Modular addition $(a + b) \bmod 2^B$ (`T` in `u8`..`u64`). | 
| `pub fn ct.wrapSub[type T](secret T a, secret T b) secret T` | Modular subtraction $(a - b) \bmod 2^B$ (`T` in `u8`..`u64`). | 
| `pub fn ct.wrapMul[type T](secret T a, secret T b) secret T` | Modular multiplication $(a \cdot b) \bmod 2^B$ (`T` in `u8`..`u64`). | 
| `pub fn ct.addCarry[type T](secret T a, secret T b, secret bool carryIn) (secret T sum, secret bool carry)` | Constant-time add with carry-in and carry-out (`T` in `u32`, `u64`). | 
| `pub fn ct.subBorrow[type T](secret T a, secret T b, secret bool borrowIn) (secret T diff, secret bool borrow)` | Constant-time subtract with borrow-in and borrow-out (`T` in `u32`, `u64`). | 
| `pub fn ct.wideningMul[type T](secret T a, secret T b) (secret T lo, secret T hi)` | Full-width $B \times B \to 2B$ multiplication (`T` in `u32`, `u64`). | 
| `pub fn ct.trunc[type Dst, type Src](secret Src x) secret Dst` | Low-bit truncation (`Dst`, `Src` in `u8`..`u64`; `const require sizeof(Dst) <= sizeof(Src)`). | 
| `pub fn ct.maskToBitset[usize N, type T](secret T u) secret bitset[N]` | Branchlessly masks `u` (`T` in `u8`..`u64`; `const require 0 < N <= 64, N <= sizeof(T) * 8`) to low `N` bits. | 
| `pub fn ct.rotl[type T](secret T x, u8 k) secret T` | Constant-time rotate-left (`T` in `u8`..`u64`; `require k < u8(sizeof(T) * 8)`). | 
| `pub fn ct.rotr[type T](secret T x, u8 k) secret T` | Constant-time rotate-right (`T` in `u8`..`u64`; `require k < u8(sizeof(T) * 8)`). | 
| `pub fn ct.toBytes[binary.Endian Order, type T](view[secret u8] dst, secret T x)` | Constant-time serialization (`T` in `u16`/`u32`/`u64`; `require dst.len >= sizeof(T)`). | 
| `pub fn ct.fromBytes[type T, binary.Endian Order](immut view[secret u8] src) secret T` | Constant-time deserialization (`T` in `u16`/`u32`/`u64`; `require src.len >= sizeof(T)`). | 

### 16.8 `std/metal` — Bare-metal and kernel primitives *(Level 3 — Low-level)*

`import std/metal` is permitted exclusively under `--metal` (Clause 15.5).

#### 16.8.1 Target constants and error codes

```
pub const usize metal.PAGE_SIZE       // Power of two, > 0
pub const usize metal.MIN_STACK_SIZE  // Minimum kernel thread stack size in bytes
pub const u64   metal.MAX_VIRT_ADDR   // Maximum addressable virtual address
pub const u32   metal.MAX_CPUS        // Configured by --max-cpus=<N>
pub const bool  metal.HAS_ATOMIC_64   // True iff native 64-bit lock-free atomics supported
pub const bool  metal.HAS_MMIO_64     // True iff native single-access 64-bit MMIO supported
pub const bool  metal.HAS_MMU         // True iff hardware MMU is present

pub enum Err {
    OK = 0,
    UNALIGNED,
    ALREADY_MAPPED,
    NOT_MAPPED,
    SLOT_BUSY,
    OUT_OF_MEMORY,
    UNSUPPORTED,
    FAULT
}

```

#### 16.8.2 Address and page-frame types

```
pub struct PhysAddr {
    u64 raw
    pub PhysAddr(u64 raw) { this.raw = raw }
    pub fn value() u64 immut { return this.raw }
    pub fn toPageFrame() PageFrame? immut {
        if this.raw % u64(metal.PAGE_SIZE) == 0 {
            return PageFrame(this.raw)
        }
        return nil
    }
}

pub struct VirtAddr {
    u64 raw
    pub VirtAddr(u64 raw) { this.raw = raw }
    pub fn value() u64 immut { return this.raw }
    pub fn isPageAligned() bool immut { return this.raw % u64(metal.PAGE_SIZE) == 0 }
}

pub struct PageFrame {
    u64 raw: raw % u64(metal.PAGE_SIZE) == 0
    pub PageFrame(u64 raw) {
        require raw % u64(metal.PAGE_SIZE) == 0
        this.raw = raw
    }
    pub fn value() u64 immut { return this.raw }
    pub fn toPhysAddr() PhysAddr immut { return PhysAddr(this.raw) }
}

```

#### 16.8.3 Memory-mapped device windows and registers

```
pub enum RegAccess { RO, WO, RW }

```

* **`pub struct MmioWindow[usize LEN]`**: Opaque fixed-address MMIO region constructed exclusively via `pub fn metal.mmioWindow[u64 BASE, usize LEN]() MmioWindow[LEN]` (`const require LEN > 0, BASE % 8 == 0, u64(LEN) <= metal.MAX_VIRT_ADDR, BASE <= metal.MAX_VIRT_ADDR - u64(LEN) + 1`). Exposes `pub fn win.reg[usize BITS, RegAccess ACCESS](usize offset) Reg[BITS, ACCESS] immut` (`const require BITS == 8 || BITS == 16 || BITS == 32 || BITS == 64, LEN >= usize(BITS / 8)`; `require offset <= LEN - usize(BITS / 8), offset % usize(BITS / 8) == 0`).

* **`pub struct Reg[usize BITS, RegAccess ACCESS]`**: Opaque aligned register (`BITS == 64` is ill-formed when `!metal.HAS_MMIO_64`). Exposes `pub fn read() bitset[BITS] immut` (ill-formed on `WO`) and `pub fn write(bitset[BITS] val) immut` (ill-formed on `RO`).

#### 16.8.4 Paging, physical memory, and barriers

Invoking `pageRootGet`, `pageRootSet`, `pageRootSetAsid`, `mapPage`, `unmapPage`, `tlbFlushPage`, `tlbFlushAsid`, or `tlbFlushAll` when `!metal.HAS_MMU` is ill-formed. `physMapSet`, `physZeroPage`, and `fence` are available on all `--metal` targets.

```
pub struct PageFlags {
    pub bool read
    pub bool write
    pub bool exec
    pub bool user
    pub bool cacheable // Ignored when device == true
    pub bool device
}

pub enum PageSize { BASE, HUGE_2M, HUGE_1G }
pub enum BarrierKind { ACQUIRE, RELEASE, FULL, DEVICE_IO, INSTRUCTION }

```

| Signature | Description | 
| ----- | ----- | 
| `pub fn metal.physMapSet(VirtAddr directMapBase, PageFrame physBase, u64 pageCount)` | Sets physical-to-virtual direct-map window of `pageCount` pages (default: identity map from `0`). Traps if `pageCount == 0`, `!directMapBase.isPageAligned()`, `(pageCount - 1) > metal.MAX_VIRT_ADDR / u64(metal.PAGE_SIZE)`, or address range overflows `u64.max` / `metal.MAX_VIRT_ADDR`. Stored globally with `SEQ_CST` (or plain store + `FULL` fence on `!HAS_ATOMIC_64`). | 
| `pub fn metal.pageRootGet() PageFrame` | Reads active address-space root. | 
| `pub fn metal.pageRootSet(PageFrame root)` | Activates `root` with required architecture synchronization. | 
| `pub fn metal.pageRootSetAsid(PageFrame root, u16 asid)` | Activates `root` with ASID/PCID `asid` (falls back to `pageRootSet` + `tlbFlushAll` if unsupported). | 
| `pub fn metal.mapPage(PageFrame root, VirtAddr va, PageFrame pa, PageSize size, PageFlags flags, immut view[PageFrame] scratchTables) (usize used, Err err)` | Maps `va` to `pa` at granularity `size` (`UNSUPPORTED`, `UNALIGNED`, `ALREADY_MAPPED`, `OUT_OF_MEMORY`), zeroing and consuming `scratchTables[0:used]` (`ensure used <= scratchTables.len`). | 
| `pub fn metal.unmapPage(PageFrame root, VirtAddr va) Err` | Unmaps `va` from `root` (`UNALIGNED`, `NOT_MAPPED`). | 
| `pub fn metal.tlbFlushPage(VirtAddr va)` | Invalidates TLB entries for `va`. | 
| `pub fn metal.tlbFlushAsid(u16 asid)` | Invalidates non-global TLB entries for `asid` (falls back to `tlbFlushAll` if unsupported). | 
| `pub fn metal.tlbFlushAll()` | Invalidates all non-global TLB entries. | 
| `pub fn metal.physZeroPage(PageFrame page)` | Non-eliminable zeroization of all `metal.PAGE_SIZE` bytes of `page`. | 
| `pub fn metal.fence(BarrierKind kind)` | Emits target memory or instruction barrier. | 

#### 16.8.5 Interrupts, traps, and context switching

```
pub enum TrapKind { IRQ, PAGE_FAULT, SYSCALL, TIMER, ILLEGAL_INST, OTHER }

pub struct TrapInfo {
    pub TrapKind kind
    pub VirtAddr faultAddr
    pub u32 vector
}

```

Kernel programs receive traps by defining `pub fn metalTrap(TrapInfo info, TrapHandle th)`, where `pub box TrapHandle` is an opaque compiler-provided second-class handle. `metal.switchContext` is prohibited inside `metalTrap` and while `lock_depth > 0`. Calling `th.requestResched()` requests deferred preemption: after restoring trap state, the exit stub invokes user-defined `pub fn metalSchedule()` (required whenever `th.requestResched()` is called) on the interrupted thread's stack with local IRQs masked. A runtime fault or `metal.halt()` inside `metalTrap` wipes both trap and interrupted-thread `secret` state before halting.

| Signature | Description | 
| ----- | ----- | 
| `pub fn metal.irqDisable()` | Masks local CPU interrupts. | 
| `pub fn metal.irqEnable()` | Unmasks local interrupts; traps if `lock_depth > 0 || (in_trap && !orig_can_preempt)`. | 
| `pub fn metal.irqSave() bool` | Atomically reads local IRQ state and masks interrupts; returns previous enabled state. | 
| `pub fn metal.irqRestore(bool prev)` | Restores local IRQ state; traps if `prev == true` while `lock_depth > 0 || (in_trap && !orig_can_preempt)`. | 
| `pub fn metal.irqEnabled() bool` | Returns `true` iff local interrupts are enabled. | 
| `pub fn metal.waitForInterrupt()` | Suspends core until next interrupt. Ill-formed lexically inside `SpinLock.with`, `SpinLock.try with`, and `PerCpu.with`; traps dynamically if `lock_depth > 0 || (in_trap && !orig_can_preempt)`. | 
| `pub fn metal.pause()` | Spin-wait pipeline hint. | 
| `pub fn metal.cpuId() (u32 id)` | Dense logical CPU index (`ensure id < metal.MAX_CPUS`). | 
| `pub fn metal.hwCpuId() u64` | Raw hardware core identifier. | 
| `pub fn metal.halt()` | Masks IRQs, wipes active `secret` nodes (and interrupted thread's nodes if in `metalTrap`), scrubs registers/stack on Level 3, and halts (`noreturn`). | 
| `pub fn th.requestResched()` | Sets core's deferred-preemption flag inside `metalTrap`; requires `pub fn metalSchedule()`. | 
| `pub box Context` | Opaque, non-copyable, default-initializable (`metal.Context{}`) execution-context cell. | 
| `pub fn metal.initContext[entryFn](Context ctx, view[u8] stack, u64 arg)` | Initializes `ctx` with an initial stack frame calling `fn entryFn(u64 arg)` (traps if `stack` is misaligned or too small). | 
| `pub fn metal.switchContext(Context save, immut Context restore)` | Saves into `save` and restores `restore` (non-aliasing). Requires local IRQs masked on entry and exit; prohibited in `metalTrap` and while `lock_depth > 0`. Any function transitively calling `switchContext` or `ThreadPool.switchTo` is tainted `may_switch`; keeping live `secret` scalars across a `may_switch` call is ill-formed. | 
| `pub box ThreadPool[usize MAX_THREADS, usize STACK_BYTES]` | Global-only intrinsic (`const require MAX_THREADS > 0, STACK_BYTES >= 4096`), initialized via `metal.ThreadPool[MAX_THREADS, STACK_BYTES]()`. Exposes `markRunning(usize idx) immut`, `initSlot[entryFn](usize idx, u64 arg) immut`, and `switchTo(usize saveIdx, usize restoreIdx) immut` (`require saveIdx < MAX_THREADS, restoreIdx < MAX_THREADS, saveIdx != restoreIdx`; inherits all `switchContext` rules). | 

Optional local thread-table types:

```
pub enum ThreadState { EMPTY, READY, RUNNING, BLOCKED, EXITED }

pub box Thread[usize STACK_BYTES] {
    pub ThreadState state
    pub u8 priority
    pub u64 wakeTick
    pub Context ctx
    pub [STACK_BYTES]u8 stack
}

pub box ThreadTable[usize MAX_THREADS, usize STACK_BYTES] {
    const require MAX_THREADS > 0, STACK_BYTES >= 4096
    pub [MAX_THREADS]Thread[STACK_BYTES] slots
    pub usize current
}

```

#### 16.8.6 SMP atomics, spinlocks, and per-CPU storage

Memory orderings use `atomic.AtomicOrder` (Clause 16.11).

* **`pub box Atomic[type T]`**: Non-copyable lock-free cell (`T` in `{bool, u32, u64}`; `Atomic[u64]` is ill-formed when `!metal.HAS_ATOMIC_64`), declarable as an `immut` global via `metal.Atomic[T](init)`:

  * `pub fn load[atomic.AtomicOrder ORDER]() T immut` (`ORDER` in `RELAXED`, `ACQUIRE`, `SEQ_CST`);

  * `pub fn store[atomic.AtomicOrder ORDER](T val) immut` (`ORDER` in `RELAXED`, `RELEASE`, `SEQ_CST`);

  * `pub fn compareExchange[atomic.AtomicOrder ORDER](T expected, T desired) (T prev, bool ok) immut` (strong CAS; failure order derived: `RELEASE` $\to$ `RELAXED`, `ACQ_REL` $\to$ `ACQUIRE`, others unchanged);

  * `pub fn fetchAdd[atomic.AtomicOrder ORDER](T delta) T immut` (`T` in `u32`, `u64`; wrapping).

* **`pub box SpinLock[type T]`**: Non-copyable, non-fair IRQ-safe spinlock cell (first-class, non-nullable `T` with `!containsSecret(T)`), declarable as an `immut` global via `metal.SpinLock[T](init)`:

  * `LOCK.with(T* data) { ... }` / `LOCK.with(immut T* data) { ... }` / `LOCK.with(data) { ... }`: masks local IRQs, increments `lock_depth`, acquires lock (re-entrant acquisition on the owning core traps), binds non-escaping pointer, and restores state on every exit path. Prohibits `irqEnable`, `waitForInterrupt`, and `switchContext` while held.

  * `LOCK.try with(...) { ... } [else { ... }]`: single non-blocking CAS attempt; executes `else` if locked or re-entrant. `break`, `continue`, and `return` target the enclosing loop/function and release the lock before transferring control.

* **`pub box PerCpu[type T]`**: Non-copyable per-core cell (first-class, non-nullable `T` with `!containsSecret(T)`), declarable exclusively as an `immut` global via `metal.PerCpu[T](init)`:

  * `PERCPU.with(T* data) { ... }` / `PERCPU.with(immut T* data) { ... }` / `PERCPU.with(data) { ... }`: masks local IRQs, increments `lock_depth`, sets per-core `in_use` guard (re-entrant `.with` traps), binds non-escaping pointer, and restores state on exit. Prohibits `irqEnable`, `waitForInterrupt`, and `switchContext`.

  * For `sizeof(T) <= 64`, additionally provides `pub fn read() T immut` and `pub fn write(T val) immut`.

### 16.9 `std/os` — Process and environment *(Level 2 — Hosted)*

All recoverable errors use `io.Err`.

| Signature | Description | 
| ----- | ----- | 
| `pub fn os.argc() usize` | Number of command-line arguments. | 
| `pub fn os.argv(usize idx, view[char] buf) (usize n, io.Err err)` | Copies argument `idx` into `buf` (`ensure n <= buf.len`). Returns `INVALID_ARG` if `idx >= os.argc()`, or `BUFFER_TOO_SMALL`. | 
| `pub fn os.getenv[type T](immut view[char] key, view[T] buf) (usize n, io.Err err)` | Copies environment variable `key` into `buf` (`T` in `{char, secret u8}`; `ensure n <= buf.len`). Rejects empty keys or embedded `'\0'` with `INVALID_ARG`; returns `NOT_FOUND` or `BUFFER_TOO_SMALL`. For `secret u8`, copies directly into `secret` storage and wipes `buf` on error. | 
| `pub fn os.cwd(view[char] buf) (usize n, io.Err err)` | Copies current working directory into `buf` (`ensure n <= buf.len`). | 
| `pub fn os.chdir(immut view[char] path) io.Err` | Changes current working directory (validates `path` per Clause 16.2.1). | 
| `pub fn os.randomBytes[type T](view[T] buf) io.Err` | Fills `buf` (`T` in `{u8, secret u8}`) from host OS CSPRNG. For `secret u8`, writes directly into `secret` storage and wipes `buf` on partial-read error. | 
| `pub fn os.exit(i32 code)` | Wipes active `secret` storage on the calling task only, performs Level 3 scrubbing, and exits with `code` (`noreturn`; does not run `defer` or join streams). Prohibited inside stream producers. | 

### 16.10 `std/net` — TCP and UDP networking *(Level 2 — Hosted)*

All socket handles (`TcpListener`, `TcpConn`, `UdpSocket`) are opaque generational handles backed by the `--max-fds=<N>` static descriptor table (returning `(nil, io.Err.TABLE_FULL)` when full and `io.Err.CLOSED` on double-close). All recoverable errors use `io.Err`. Host DNS resolution (`getaddrinfo`) is excluded to preserve the zero-heap guarantee.

#### 16.10.1 Types

```
pub struct IpAddr {
    pub [16]u8 octets
    pub bool v6
}

pub struct SocketAddr {
    pub IpAddr ip
    pub u16 port
}

```

* `pub fn net.ipv4(u8 a, u8 b, u8 c, u8 d) IpAddr` (`octets[0..3]` set, `octets[4..15] == 0`, `v6 == false`; bridge ignores `octets[4..15]` when `!v6`) and `pub fn net.ipv6([16]u8 octets) IpAddr` (`v6 == true`).

* `pub struct TcpListener`, `pub struct TcpConn` (implements `io.Reader` and `io.Writer`), `pub struct UdpSocket`.

#### 16.10.2 TCP and UDP operations

| Signature | Description | 
| ----- | ----- | 
| `pub fn net.tcpListen(SocketAddr addr) (TcpListener? ln, io.Err err)` | Binds (with `SO_REUSEADDR`) and listens on TCP `addr`. | 
| `pub fn ln.localAddr() (SocketAddr addr, io.Err err) immut` | Bound local address (`(SocketAddr{}, CLOSED)` if closed). | 
| `pub fn ln.accept() (TcpConn? conn, SocketAddr peer, io.Err err)` | Accepts incoming TCP connection (polled/cancellable in producers). | 
| `pub fn ln.close() io.Err` | Closes listener and advances generation (`CLOSED` on double-close). | 
| `pub fn net.tcpConnect(SocketAddr addr, time.Duration timeout) (TcpConn? conn, io.Err err)` | Connects to `addr` within `timeout` (`time.ns(0)` waits indefinitely, cancellable in producers). | 
| `pub fn conn.peerAddr() (SocketAddr addr, io.Err err) immut` | Remote peer address (`(SocketAddr{}, CLOSED)` if closed). | 
| `pub fn conn.read(view[u8] buf) (usize n, io.Err err)` | Implements `io.Reader` (`ensure n <= buf.len`); returns `BUSY` if `read-busy`, or `CLOSED`. | 
| `pub fn conn.readSecret(view[secret u8] buf) (usize n, io.Err err)` | Unbuffered read directly into `secret u8` (`ensure n <= buf.len`); wipes `buf` on partial-read error. | 
| `pub fn conn.write(immut view[u8] data) (usize n, io.Err err)` | Implements `io.Writer` (`ensure n <= data.len`); full-duplex safe alongside `net.readStream`. | 
| `pub fn conn.shutdownWrite() io.Err` | Half-closes write direction. | 
| `pub fn conn.setTimeout(time.Duration timeout) io.Err` | Sets read/write timeout (`time.ns(0)` clears timeout); returns `BUSY` if `read-busy`. | 
| `pub fn net.readStream[usize N](TcpConn conn) (stream[io.Chunk[N], 1] s)` | Stream producer (`const require N > 0`, Clause 16.1.4). Sets `read-busy` only; clears `read-busy` and closes only `s` on clean EOF or consumer `break`; closes both `conn` and `s` on I/O error. | 
| `pub fn conn.close() io.Err` | Closes `conn` and advances generation (`BUSY` if `read-busy`; `CLOSED` on double-close). | 
| `pub fn net.udpBind(SocketAddr addr) (UdpSocket? sock, io.Err err)` | Binds a UDP socket to `addr`. | 
| `pub fn sock.recvFrom(view[u8] buf) (usize n, SocketAddr peer, io.Err err)` | Receives a datagram (`ensure n <= buf.len`). Excess bytes are discarded with `(buf.len, peer, BUFFER_TOO_SMALL)`. | 
| `pub fn sock.sendTo(immut view[u8] data, SocketAddr dst) (usize n, io.Err err)` | Sends `data` to `dst` (`ensure n <= data.len`; `INVALID_ARG` on address-family mismatch). | 
| `pub fn sock.close() io.Err` | Closes socket and advances generation. | 

### 16.11 `std/atomic` — Freestanding atomics *(Level 1 — Core)*

| Declaration | Semantics | 
| ----- | ----- | 
| `pub enum atomic.AtomicOrder` | Memory orderings: `RELAXED`, `ACQUIRE`, `RELEASE`, `ACQ_REL`, `SEQ_CST`. | 
| `pub struct atomic.Bool` | Sequentially consistent (`SEQ_CST`) atomic `bool`, constructible via `atomic.Bool(bool)` or `atomic.Bool{}`. | 
| `pub fn b.load() bool immut` | Atomically loads current value. | 
| `pub fn b.store(bool v)` | Atomically stores `v` (mutable receiver). | 
| `pub fn b.swap(bool v) bool` | Atomically replaces value with `v` and returns previous value (mutable receiver). | 

### 16.12 `std/binary` — Endianness and byte serialization *(Level 1 — Core)*

```
pub enum Endian { LE, BE }

```

| Signature | Contract and behavior | 
| ----- | ----- | 
| `pub fn binary.toBytes[Endian Order, type T](view[u8] dst, T x)` | Serializes non-`secret` unsigned `T` (`u16`/`u32`/`u64`) into `dst` (`require dst.len >= sizeof(T)`). | 
| `pub fn binary.fromBytes[type T, Endian Order](immut view[u8] src) T` | Deserializes non-`secret` unsigned `T` (`u16`/`u32`/`u64`) from `src` (`require src.len >= sizeof(T)`). | 

## Annex A (informative) — Complete example

```karsis
pub struct Arbitrary[usize Z] {
    const require 0 < Z < 100

    i32 x: -200 < x < 200, x % 4 == 0
    f32 y
    [Z]i32 array: 0 < array < 100

    pub [60]char name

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
    sum = arb.sumReturn()
    difference = arb.diffReturn()
    return
}

fn main() i32 {
    a := Arbitrary[10](12, 20.0f, [10]i32{1..10}, "Lol")
    x, y := sumAndDiff(&a)
    _ = x
    _ = y
    return 0
}

```

## Annex B (normative) — Formal grammar (EBNF)

This annex specifies the concrete syntax of Karsis in ISO/IEC 14977 EBNF (`[ ... ]` optional, `{ ... }` zero or more repetitions, `|` alternation, `"..."` terminals). Semicolons `;` may be omitted where inserted by ASI (Clause 5.5).

### B.1 Translation unit and top-level declarations

```ebnf
translation_unit = [ package_decl ] { import_dir } { top_level_decl } ;

package_decl     = "package" ident ";" ;
import_dir       = "import" import_path [ "as" ident ] ";" ;
import_path      = ident { "/" ident } | string_lit ;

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

global_decl      = [ vis_mod ] ( "const" | "immut" ) unqual_type ident "=" expr ";"
                 | [ vis_mod ] ( "const" | "immut" ) ident ":=" expr ";" ;

```

### B.2 User-defined types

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
                 | [ vis_mod ] method_decl ;

field_decl       = [ "cold" ] type ident [ ":" contract_list ] ";" ;

ctor_decl        = ident "(" [ param_list ] ")" fn_block [ ";" ] ;

method_decl      = "fn" ident [ type_params ] "(" [ param_list ] ")" [ return_spec ] [ "immut" ] fn_block [ ";" ] ;

enum_decl        = [ vis_mod ] "enum" ident
                   "{" enum_member { ( "," | ";" ) enum_member } [ "," | ";" ] "}" [ ";" ] ;
enum_member      = ident [ "=" expr ] ;

interface_decl   = [ vis_mod ] "interface" ident "{" { iface_method } "}" [ ";" ] ;
iface_method     = "fn" ident "(" [ param_list ] ")" [ return_spec ] [ "immut" ]
                   ( ";" | "{" { require_clause | ensure_clause } "}" [ ";" ] ) ;

```

### B.3 Functions, parameters, and contracts

```ebnf
func_decl        = [ vis_mod ] [ "service" ] "fn" ident
                   [ type_params ] "(" [ param_list ] ")" [ return_spec ] fn_block [ ";" ] ;

fn_block         = "{" { require_clause | ensure_clause | const_require } { stmt } "}" ;

return_spec      = unqual_type
                 | "(" unqual_type ident { "," unqual_type ident } [ "," ] ")"
                 | "(" unqual_type "," unqual_type { "," unqual_type } [ "," ] ")" ;

type_params      = "[" type_param { "," type_param } [ "," ] "]" ;
type_param       = "type" ident
                 | unqual_type ident ;

type_args        = "[" type_arg { "," type_arg } [ "," ] "]" ;
type_arg         = unqual_type | const_arg_expr ;
const_arg_expr   = expr ;

param_list       = variadic_param [ "," ]
                 | param { "," param } [ "," variadic_param ] [ "," ] ;
param            = type ident ;
variadic_param   = type "..." ident ;

require_clause   = "require" contract_body ;
ensure_clause    = "ensure" contract_body ;
contract_body    = contract_list ";"
                 | "{" [ expr { ( "," | ";" ) expr } [ "," | ";" ] ] "}" [ ";" ] ;
contract_list    = expr { "," expr } ;

```

### B.4 Types

```ebnf
type             = [ "immut" ] unqual_type ;
unqual_type      = [ "tiled" ] array_prefix { array_prefix } unqual_core
                 | [ "tiled" ] ( "vec" | "slot" ) "[" unqual_type "]"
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

### B.5 Statements

```ebnf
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
with_stmt        = postfix_expr "." "with" "(" [ expr "," ] [ type ] ident ")" block [ ";" ] ;
try_with_stmt    = postfix_expr "." "try" "with" "(" [ type ] ident ")" block [ "else" block ] [ ";" ] ;

defer_stmt       = "defer" ( assign_stmt | inc_dec_stmt | expr_stmt | block [ ";" ] ) ;
return_stmt      = "return" [ expr | "{" expr ( "," | ";" ) expr { ( "," | ";" ) expr } [ "," | ";" ] "}" ] ";" ;
break_stmt       = "break" [ ident ] ";" ;
continue_stmt    = "continue" [ ident ] ";" ;
expr_stmt        = expr ";" ;

```

### B.6 Expressions

```ebnf
expr             = logic_or ;
logic_or         = logic_and { "||" logic_and } ;
logic_and        = bit_or { "&&" bit_or } ;
bit_or           = bit_xor { "|" bit_xor } ;
bit_xor          = bit_and { "^" bit_and } ;
bit_and          = equality { "&" equality } ;
equality         = relational { ( "==" | "!=" ) relational } ;

relational       = shift
                   [ ( ( "<" | "<=" ) shift { ( "<" | "<=" ) shift } )
                   | ( ( ">" | ">=" ) shift { ( ">" | ">=" ) shift } ) ] ;

shift            = additive { ( "<<" | ">>" ) additive } ;
additive         = multiplicative { ( "+" | "-" ) multiplicative } ;
multiplicative   = unary { ( "*" | "/" | "%" ) unary } ;

unary            = ( "+" | "-" | "&" | "!" | "~" | "try" ) unary
                 | postfix_expr ;

postfix_expr     = primary { postfix_op } ;
postfix_op       = [ type_args ] "(" [ arg_list ] ")"
                 | "[" [ expr ] ":" [ expr ] "]"
                 | "[" expr "]"
                 | "." ident ;

arg_list         = arg { "," arg } [ "," ] ;
arg              = expr [ "..." ] ;

primary          = ident
                 | fundamental_type "." ( "min" | "max" )
                 | "this"
                 | "nil" | "true" | "false"
                 | int_lit | float_lit | char_lit | string_lit
                 | ( "sizeof" | "alignof" ) "(" unqual_type ")"
                 | "declassify" "(" expr ")"
                 | conversion_expr
                 | composite_lit
                 | "(" expr ")" ;

conversion_expr  = [ "secret" ] base_type "(" expr ")"
                 | "secret" "(" expr ")" ;

composite_lit    = "secret" base_type
                   "{" [ expr { "," expr } [ "," ] ] "}"
                 | { array_prefix } base_type
                   "{" [ range_expr | expr { "," expr } [ "," ] ] "}"
                 | base_type "?" "{" "}"
                 | array_prefix { array_prefix } "(" [ "secret" ] { array_prefix } base_type [ "?" ] ")"
                   "{" [ range_expr | expr { "," expr } [ "," ] ] "}" ;

range_expr       = additive ".." additive ;

```

### B.7 Lexical terminals

The lexical tokens `ident`, `int_lit`, `float_lit`, `char_lit`, and `string_lit` follow ISO/IEC 9899:2024 lexical rules subject to Clauses 5.2 through 5.4.