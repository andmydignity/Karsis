package sema

import (
	"fmt"
	"math"
	"math/big"
	"strconv"
	"strings"
)

// Kind identifies the canonical category of a Karsis type.
type Kind int

const (
	Invalid Kind = iota
	Void
	Bool
	Char
	I8
	I16
	I32 // canonical for both `int` and `i32`
	I64
	UI8
	UI16
	UI32
	UI64
	SizeT
	Float
	Double
	UntypedInt
	UntypedFloat
	UntypedNil
	UntypedString // string literal [L]char before decay
	Array
	View
	Bitset
	Nullable
	Pointer
	Stream
	Vec
	Slot
	SlotHandle
	Enum
	Struct
	Box
	Interface
	GenericParam
)

// TargetMetrics describes word/pointer/alignment parameters for a target architecture.
type TargetMetrics struct {
	WordBits     int // 32 or 64
	PointerSize  int // bytes: 4 or 8
	MaxAlign     int // bytes
	LittleEndian bool
}

// DefaultAMD64Metrics returns the default 64-bit little-endian metrics.
var DefaultAMD64Metrics = TargetMetrics{
	WordBits:     64,
	PointerSize:  8,
	MaxAlign:     8,
	LittleEndian: true,
}

// Type represents a canonical, alias-erased Karsis type.
type Type struct {
	Kind     Kind
	IsSecret bool
	IsImmut  bool // qualifier on pointer/view/box/vec/slot/binding
	Tiled    bool // AoSoA layout modifier on Array, Vec, or Slot

	// Array / Bitset / Stream
	Len  uint64
	Elem *Type

	// Named user-defined types (Enum, Struct, Box, Interface)
	LibPrefix string // e.g. "5mylib" (empty in single-file mode)
	PkgPath   string // canonical package path, e.g. "1_4main" or "2_3net_4http"
	PkgName   string // logical package name, e.g. "main", "io", "conv"
	Name      string
	GenArgs   []GenArg // generic instantiation args

	// For UntypedString: byte length including terminating '\0'
	StrLen uint64

	// For Struct/Box/Enum/Interface metadata pointer (set by checker)
	StructInfo *StructType
	EnumInfo   *EnumType
	IfaceInfo  *IfaceType
}

// GenArg represents a canonical compile-time generic argument.
type GenArg struct {
	IsType bool
	Type   *Type
	IntVal *big.Int
	HasInt bool
	BoolV  bool
	HasB   bool
	EnumT  *Type
	EnumM  string
}

// StructField describes a field in a Struct or Box.
type StructField struct {
	Name       string
	Type       *Type
	IsPrivate  bool
	Cold       bool
	HasInv     bool
	Invariants []any // *ast.Expr
}

// StructType holds checked metadata for a struct or box.
type StructType struct {
	IsBox      bool
	HasCtor    bool
	Fields     []StructField
	TypeParams []string
}

// EnumType holds checked metadata for an enum.
type EnumType struct {
	Members []EnumMemberInfo
}

// EnumMemberInfo describes a single enum member.
type EnumMemberInfo struct {
	Name  string
	Value int32
}

// IfaceType holds checked metadata for an interface.
type IfaceType struct {
	Methods []IfaceMethodInfo
}

// IfaceMethodInfo describes an interface method signature.
type IfaceMethodInfo struct {
	Name    string
	Returns []*Type
	Params  []*Type
	IsImmut bool
}

// Fundamental singletons.
var (
	TVoid       = &Type{Kind: Void}
	TBool       = &Type{Kind: Bool}
	TChar       = &Type{Kind: Char}
	TI8         = &Type{Kind: I8}
	TI16        = &Type{Kind: I16}
	TI32        = &Type{Kind: I32}
	TI64        = &Type{Kind: I64}
	TUI8        = &Type{Kind: UI8}
	TUI16       = &Type{Kind: UI16}
	TUI32       = &Type{Kind: UI32}
	TUI64       = &Type{Kind: UI64}
	TSizeT      = &Type{Kind: SizeT}
	TFloat      = &Type{Kind: Float}
	TDouble     = &Type{Kind: Double}
	TInvalid    = &Type{Kind: Invalid}
	TNil        = &Type{Kind: UntypedNil}
	TSlotHandle = &Type{Kind: SlotHandle, Name: "Handle", PkgName: "slot"}
)

// Constructors for compound types.
func MakeArray(elem *Type, n uint64) *Type   { return &Type{Kind: Array, Elem: elem, Len: n} }
func MakeView(elem *Type, immut bool) *Type  { return &Type{Kind: View, Elem: elem, IsImmut: immut} }
func MakeBitset(n uint64, secret bool) *Type { return &Type{Kind: Bitset, Len: n, IsSecret: secret} }
func MakeNullable(elem *Type) *Type          { return &Type{Kind: Nullable, Elem: elem} }
func MakePointer(elem *Type, immut bool) *Type {
	return &Type{Kind: Pointer, Elem: elem, IsImmut: immut}
}
func MakeStream(elem *Type, n uint64) *Type { return &Type{Kind: Stream, Elem: elem, Len: n} }
func MakeVec(elem *Type, immut bool) *Type  { return &Type{Kind: Vec, Elem: elem, IsImmut: immut} }
func MakeSlot(elem *Type, immut bool) *Type { return &Type{Kind: Slot, Elem: elem, IsImmut: immut} }
func StripImmut(t *Type) *Type              { return WithImmut(t, false) }

func MakeSecret(base *Type) *Type {
	c := *base
	c.IsSecret = true
	return &c
}

func WithImmut(t *Type, immut bool) *Type {
	if t == nil || t.IsImmut == immut {
		return t
	}
	c := *t
	c.IsImmut = immut
	return &c
}

func StripSecret(t *Type) *Type {
	if t == nil || !t.IsSecret {
		return t
	}
	c := *t
	c.IsSecret = false
	return &c
}

// kindMeta holds table-driven properties for each canonical Type Kind.
type kindMeta struct {
	name         string
	canonical    string
	canonPrefix  string
	imCanonPfx   string
	bitWidth     int
	signedInt    bool
	unsignedInt  bool
	isFloat      bool
	firstClass   bool
	secondClass  bool
	comparableEq bool
	cCompat      bool
	hasIntBounds bool
	intMin       int64
	intMax       int64
	isUint64Max  bool
	immutQual    bool
	wrapElem     bool
}

var kindTable = [...]kindMeta{
	Invalid:       {name: "<invalid>", canonical: "invalid"},
	Void:          {name: "void", canonical: "void"},
	Bool:          {name: "bool", canonical: "bool", bitWidth: 8, firstClass: true, comparableEq: true, cCompat: true, hasIntBounds: true, intMin: 0, intMax: 1},
	Char:          {name: "char", canonical: "char", bitWidth: 8, firstClass: true, comparableEq: true, cCompat: true, hasIntBounds: true, intMin: 0, intMax: 255},
	I8:            {name: "i8", canonical: "i8", bitWidth: 8, signedInt: true, firstClass: true, comparableEq: true, cCompat: true, hasIntBounds: true, intMin: -128, intMax: 127},
	I16:           {name: "i16", canonical: "i16", bitWidth: 16, signedInt: true, firstClass: true, comparableEq: true, cCompat: true, hasIntBounds: true, intMin: -32768, intMax: 32767},
	I32:           {name: "int", canonical: "i32", bitWidth: 32, signedInt: true, firstClass: true, comparableEq: true, cCompat: true, hasIntBounds: true, intMin: -2147483648, intMax: 2147483647},
	I64:           {name: "i64", canonical: "i64", bitWidth: 64, signedInt: true, firstClass: true, comparableEq: true, cCompat: true, hasIntBounds: true, intMin: math.MinInt64, intMax: math.MaxInt64},
	UI8:           {name: "ui8", canonical: "ui8", bitWidth: 8, unsignedInt: true, firstClass: true, comparableEq: true, cCompat: true, hasIntBounds: true, intMin: 0, intMax: 255},
	UI16:          {name: "ui16", canonical: "ui16", bitWidth: 16, unsignedInt: true, firstClass: true, comparableEq: true, cCompat: true, hasIntBounds: true, intMin: 0, intMax: 65535},
	UI32:          {name: "ui32", canonical: "ui32", bitWidth: 32, unsignedInt: true, firstClass: true, comparableEq: true, cCompat: true, hasIntBounds: true, intMin: 0, intMax: 4294967295},
	UI64:          {name: "ui64", canonical: "ui64", bitWidth: 64, unsignedInt: true, firstClass: true, comparableEq: true, cCompat: true, hasIntBounds: true, isUint64Max: true},
	SizeT:         {name: "size_t", canonical: "size_t", bitWidth: 64, unsignedInt: true, firstClass: true, comparableEq: true, cCompat: true, hasIntBounds: true, isUint64Max: true},
	Float:         {name: "float", canonical: "float", bitWidth: 32, isFloat: true, firstClass: true, cCompat: true},
	Double:        {name: "double", canonical: "double", bitWidth: 64, isFloat: true, firstClass: true, cCompat: true},
	UntypedInt:    {name: "<untyped int>"},
	UntypedFloat:  {name: "<untyped float>"},
	UntypedNil:    {name: "NIL"},
	UntypedString: {},
	Array:         {wrapElem: true},
	View:          {canonPrefix: "VIEW_", imCanonPfx: "IMVIEW_", secondClass: true, immutQual: true, wrapElem: true},
	Bitset:        {firstClass: true, comparableEq: true},
	Nullable:      {canonPrefix: "OPT_", wrapElem: true},
	Pointer:       {canonPrefix: "PTR_", imCanonPfx: "IMPTR_", secondClass: true, immutQual: true, wrapElem: true},
	Stream:        {secondClass: true, wrapElem: true},
	Vec:           {canonPrefix: "VEC_", secondClass: true, immutQual: true, wrapElem: true},
	Slot:          {canonPrefix: "SLOT_", secondClass: true, immutQual: true, wrapElem: true},
	SlotHandle:    {name: "slot.Handle", canonical: "SLOT_HANDLE", firstClass: true, comparableEq: true},
	Enum:          {bitWidth: 32, firstClass: true, comparableEq: true, cCompat: true},
	Struct:        {firstClass: true},
	Box:           {secondClass: true, immutQual: true},
	Interface:     {},
	GenericParam:  {},
}

func (k Kind) meta() kindMeta {
	if int(k) >= 0 && int(k) < len(kindTable) {
		return kindTable[k]
	}
	return kindTable[Invalid]
}

// derefPtr unwraps a single pointer layer when t is a non-nil Pointer with a non-nil Elem.
func derefPtr(t *Type) *Type {
	if t != nil && t.Kind == Pointer && t.Elem != nil {
		return t.Elem
	}
	return t
}

func (t *Type) IsSignedInt() bool   { return t != nil && t.Kind.meta().signedInt }
func (t *Type) IsUnsignedInt() bool { return t != nil && t.Kind.meta().unsignedInt }
func (t *Type) IsInteger() bool     { return t.IsSignedInt() || t.IsUnsignedInt() }
func (t *Type) IsFloat() bool       { return t != nil && t.Kind.meta().isFloat }
func (t *Type) IsNumeric() bool     { return t.IsInteger() || t.IsFloat() }
func (t *Type) IsSecondClass() bool { return t != nil && t.Kind.meta().secondClass }
func (t *Type) IsComparableEq() bool {
	return t != nil && !t.IsSecret && t.Kind.meta().comparableEq
}

// BitWidth returns the bit width of integer/char/bool/float types on amd64.
func (t *Type) BitWidth() int {
	if t == nil {
		return 0
	}
	if t.Kind == Bitset {
		return int(t.Len)
	}
	return t.Kind.meta().bitWidth
}

// IntBounds returns the exact [min, max] bounds of an integer or char type on amd64.
func (t *Type) IntBounds() (min, max *big.Int, ok bool) {
	if t == nil {
		return nil, nil, false
	}
	if t.Kind == Enum {
		if t.EnumInfo != nil && len(t.EnumInfo.Members) > 0 {
			lo := int64(t.EnumInfo.Members[0].Value)
			hi := lo
			for _, m := range t.EnumInfo.Members[1:] {
				v := int64(m.Value)
				if v < lo {
					lo = v
				}
				if v > hi {
					hi = v
				}
			}
			return big.NewInt(lo), big.NewInt(hi), true
		}
		return big.NewInt(-2147483648), big.NewInt(2147483647), true
	}
	m := t.Kind.meta()
	if !m.hasIntBounds {
		return nil, nil, false
	}
	if m.isUint64Max {
		return big.NewInt(0), new(big.Int).SetUint64(math.MaxUint64), true
	}
	return big.NewInt(m.intMin), big.NewInt(m.intMax), true
}

// FitsInt reports whether v fits within integer/char type t.
func (t *Type) FitsInt(v *big.Int) bool {
	min, max, ok := t.IntBounds()
	if !ok {
		return false
	}
	return v.Cmp(min) >= 0 && v.Cmp(max) <= 0
}

// IsSecretEligible reports whether t may be qualified with `secret`.
func (t *Type) IsSecretEligible() bool {
	if t == nil || t.IsSecret {
		return false
	}
	switch t.Kind {
	case UI8, UI16, UI32, UI64, Bool:
		return true
	case Bitset:
		return t.Len > 0 && t.Len <= 64
	}
	return false
}

// IsFirstClass reports whether t is a first-class type.
func (t *Type) IsFirstClass() bool {
	if t == nil {
		return false
	}
	if t.Kind == Array {
		return t.Elem.IsFirstClass()
	}
	if t.Kind == Nullable {
		return t.Elem.IsFirstClass() && t.Elem.Kind != Nullable
	}
	return t.Kind.meta().firstClass
}

// ContainsSecret implements the recursive containsSecret(T) predicate.
func (t *Type) ContainsSecret() bool {
	return t.containsSecretVisited(nil)
}

func (t *Type) containsSecretVisited(visited map[*Type]bool) bool {
	if t == nil {
		return false
	}
	if t.IsSecret {
		return true
	}
	if t.Kind.meta().wrapElem {
		return t.Elem.containsSecretVisited(visited)
	}
	if (t.Kind == Struct || t.Kind == Box) && t.StructInfo != nil {
		if visited == nil {
			visited = make(map[*Type]bool)
		} else if visited[t] {
			return false
		}
		visited[t] = true
		for _, f := range t.StructInfo.Fields {
			if f.Type.containsSecretVisited(visited) {
				return true
			}
		}
	}
	return false
}

// Equal checks canonical type equality (ignoring immut on top-level value types).
func Equal(a, b *Type) bool {
	if a == nil || b == nil {
		return a == b
	}
	if a.Kind != b.Kind || a.IsSecret != b.IsSecret || a.Tiled != b.Tiled {
		return false
	}
	m := a.Kind.meta()
	if m.immutQual && a.IsImmut != b.IsImmut {
		return false
	}
	if a.Kind == Interface && a.IsImmut != b.IsImmut {
		return false
	}
	if m.wrapElem {
		if (a.Kind == Array || a.Kind == Stream) && a.Len != b.Len {
			return false
		}
		return Equal(a.Elem, b.Elem)
	}
	switch a.Kind {
	case Bitset:
		return a.Len == b.Len
	case Enum, Struct, Box, Interface:
		if a.LibPrefix != b.LibPrefix || a.PkgPath != b.PkgPath || a.Name != b.Name || len(a.GenArgs) != len(b.GenArgs) {
			return false
		}
		for i := range a.GenArgs {
			if !GenArgEqual(a.GenArgs[i], b.GenArgs[i]) {
				return false
			}
		}
		return true
	case GenericParam:
		return a.Name == b.Name
	}
	return true
}

func GenArgEqual(a, b GenArg) bool {
	switch {
	case a.IsType != b.IsType || a.HasInt != b.HasInt || a.HasB != b.HasB:
		return false
	case a.IsType:
		return Equal(a.Type, b.Type)
	case a.HasInt:
		return a.IntVal.Cmp(b.IntVal) == 0
	case a.HasB:
		return a.BoolV == b.BoolV
	default:
		return Equal(a.EnumT, b.EnumT) && a.EnumM == b.EnumM
	}
}

// Canonical returns the normative `<canonical>` mangled name.
func (t *Type) Canonical() string {
	if t == nil {
		return "void"
	}
	if t.IsSecret {
		return "SEC_" + StripSecret(t).Canonical()
	}
	if t.Tiled {
		cp := *t
		cp.Tiled = false
		return "TILED_" + cp.Canonical()
	}
	m := t.Kind.meta()
	if m.canonical != "" {
		return m.canonical
	}
	if m.canonPrefix != "" {
		pfx := m.canonPrefix
		if t.IsImmut && m.imCanonPfx != "" {
			pfx = m.imCanonPfx
		}
		return pfx + t.Elem.Canonical()
	}
	switch t.Kind {
	case Array:
		return fmt.Sprintf("ARR_%d_%s", t.Len, t.Elem.Canonical())
	case Bitset:
		return fmt.Sprintf("BIT_%d", t.Len)
	case Stream:
		return fmt.Sprintf("STR_%d_%s", t.Len, t.Elem.Canonical())
	case Enum, Struct, Box, Interface:
		var b strings.Builder
		if t.LibPrefix != "" {
			b.WriteString(t.LibPrefix)
			b.WriteByte('_')
		}
		pp := t.PkgPath
		if pp == "" {
			pp = EncodePkgPath(t.PkgName)
		}
		b.WriteString(pp)
		b.WriteByte('_')
		b.WriteString(LenPrefix(t.Name))
		if len(t.GenArgs) > 0 {
			b.WriteString("_G" + strconv.Itoa(len(t.GenArgs)))
			for _, g := range t.GenArgs {
				b.WriteByte('_')
				b.WriteString(LenPrefix(encodeGenArg(g, true)))
			}
		}
		return b.String()
	case GenericParam:
		return "TP_" + LenPrefix(t.Name)
	default:
		return "invalid"
	}
}

// EncodePkgPath encodes a slash-separated package path into an identifier-safe
// length-prefixed form (e.g. "std/io" -> "2_3std_2io").
func EncodePkgPath(pkgPath string) string {
	if pkgPath == "" {
		pkgPath = "main"
	}
	segs := strings.Split(pkgPath, "/")
	var b strings.Builder
	b.WriteString(strconv.Itoa(len(segs)))
	for _, s := range segs {
		b.WriteByte('_')
		b.WriteString(LenPrefix(sanitizePkgSeg(s)))
	}
	return b.String()
}

func sanitizePkgSeg(s string) string {
	needsEscape := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9')) {
			needsEscape = true
			break
		}
	}
	if !needsEscape {
		return s
	}
	var b strings.Builder
	b.Grow(len(s) + 8)
	const hexChars = "0123456789abcdef"
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') {
			b.WriteByte(c)
		} else if c == '_' {
			b.WriteString("__")
		} else {
			b.WriteString("_x")
			b.WriteByte(hexChars[c>>4])
			b.WriteByte(hexChars[c&0x0f])
		}
	}
	return b.String()
}

// LenPrefix encodes an identifier as "<len><name>".
func LenPrefix(name string) string {
	return strconv.Itoa(len(name)) + name
}

// Key returns the canonical encoded key for this generic argument.
func (g GenArg) Key() string { return encodeGenArg(g, false) }

func encodeGenArg(g GenArg, forCanonical bool) string {
	switch {
	case g.IsType && g.Type != nil:
		return g.Type.Canonical()
	case g.HasInt && g.IntVal != nil:
		if forCanonical {
			if g.IntVal.Sign() < 0 {
				return "n" + new(big.Int).Abs(g.IntVal).String()
			}
			return g.IntVal.String()
		}
		return "C" + strings.ReplaceAll(g.IntVal.String(), "-", "N")
	case g.HasB:
		if forCanonical {
			if g.BoolV {
				return "t"
			}
			return "f"
		}
		if g.BoolV {
			return "BT"
		}
		return "BF"
	case g.EnumT != nil:
		mem := g.EnumM
		if forCanonical {
			mem = LenPrefix(mem)
		}
		return "E" + g.EnumT.Canonical() + "_" + mem
	case g.EnumM != "":
		return g.EnumM
	default:
		return "X"
	}
}

// String returns a human-readable Karsis type name for diagnostics.
func (t *Type) String() string {
	if t == nil {
		return "<nil>"
	}
	var prefix string
	if t.IsSecret {
		prefix = "secret "
	}
	if t.IsImmut && t.Kind.meta().immutQual {
		prefix = "immut " + prefix
	}
	switch t.Kind {
	case Void, UntypedInt, UntypedFloat, UntypedNil, SlotHandle:
		return t.Kind.meta().name
	case Bool, Char, I8, I16, I32, I64, UI8, UI16, UI32, UI64, SizeT, Float, Double:
		return prefix + t.Kind.meta().name
	case UntypedString:
		return fmt.Sprintf("[%d]char", t.StrLen)
	case Array:
		if t.Tiled {
			return fmt.Sprintf("tiled [%d]%s", t.Len, t.Elem.String())
		}
		return fmt.Sprintf("[%d]%s", t.Len, t.Elem.String())
	case View:
		return fmt.Sprintf("%sview[%s]", prefix, t.Elem.String())
	case Bitset:
		return fmt.Sprintf("%sbitset[%d]", prefix, t.Len)
	case Nullable:
		return t.Elem.String() + "?"
	case Pointer:
		return fmt.Sprintf("%s%s*", prefix, t.Elem.String())
	case Stream:
		return fmt.Sprintf("stream[%s, %d]", t.Elem.String(), t.Len)
	case Vec:
		if t.Tiled {
			return fmt.Sprintf("%stiled vec[%s]", prefix, t.Elem.String())
		}
		return fmt.Sprintf("%svec[%s]", prefix, t.Elem.String())
	case Slot:
		if t.Tiled {
			return fmt.Sprintf("%stiled slot[%s]", prefix, t.Elem.String())
		}
		return fmt.Sprintf("%sslot[%s]", prefix, t.Elem.String())
	case Enum, Struct, Box, Interface:
		n := t.Name
		if t.PkgName != "" && t.PkgName != "main" {
			n = t.PkgName + "." + n
		}
		if len(t.GenArgs) > 0 {
			var parts []string
			for _, g := range t.GenArgs {
				if g.IsType {
					parts = append(parts, g.Type.String())
				} else if g.HasInt {
					parts = append(parts, g.IntVal.String())
				} else if g.HasB {
					parts = append(parts, strconv.FormatBool(g.BoolV))
				} else {
					parts = append(parts, g.EnumM)
				}
			}
			return fmt.Sprintf("%s%s[%s]", prefix, n, strings.Join(parts, ", "))
		}
		return prefix + n
	case GenericParam:
		return t.Name
	default:
		return "<invalid>"
	}
}

// CanImplicitlyConvert checks Rules 1-7 (excluding literal values handled by caller).
func CanImplicitlyConvert(src, dst *Type) bool {
	if src == nil || dst == nil {
		return false
	}
	if Equal(src, dst) {
		return true
	}
	// Rule 6: nullable lifting
	if dst.Kind == Nullable {
		if src.Kind == UntypedNil {
			return true
		}
		if src.Kind != Nullable && CanImplicitlyConvert(src, dst.Elem) {
			return true
		}
	}
	// Rule 5: mut -> immut qualification
	if dst.Kind.meta().immutQual && src.Kind == dst.Kind && dst.IsImmut && !src.IsImmut {
		return CanImplicitlyConvert(WithImmut(src, true), dst)
	}
	// Rule 2: array to view (disallowed for tiled AoSoA arrays)
	if src.Kind == Array && !src.Tiled && dst.Kind == View {
		if Equal(StripImmut(src.Elem), dst.Elem) {
			return dst.IsImmut || !src.IsImmut
		}
	}
	// Rule 3: string literal to [N]char or immut view[char]/immut view[ui8]
	if src.Kind == UntypedString {
		if dst.Kind == Array && dst.Elem.Kind == Char && !dst.Elem.IsSecret && dst.Len >= src.StrLen {
			return true
		}
		if dst.Kind == View && dst.IsImmut && !dst.Elem.IsSecret && (dst.Elem.Kind == Char || dst.Elem.Kind == UI8) {
			return true
		}
	}
	// Rule 1: numeric widening (same signedness)
	return src.IsSecret == dst.IsSecret && canWidenNumeric(src, dst)
}

// canWidenNumeric reports whether src can implicitly widen to dst (same signedness).
// Caller must ensure src != nil && dst != nil && src.IsSecret == dst.IsSecret.
func canWidenNumeric(src, dst *Type) bool {
	if src.IsSignedInt() && dst.IsSignedInt() {
		return src.BitWidth() <= dst.BitWidth()
	}
	if src.IsUnsignedInt() && dst.IsUnsignedInt() {
		if src.Kind == SizeT && dst.Kind == SizeT {
			return true
		}
		if src.Kind != SizeT && dst.Kind != SizeT {
			return src.BitWidth() <= dst.BitWidth()
		}
		// One-way widening from ui8/ui16/ui32 to size_t
		return dst.Kind == SizeT && (src.Kind == UI8 || src.Kind == UI16 || src.Kind == UI32)
	}
	return src.Kind == Float && dst.Kind == Double
}

// CommonNumericType returns the common widened numeric type for binary ops, 8.2).
func CommonNumericType(a, b *Type) (*Type, bool) {
	if a == nil || b == nil || a.IsSecret != b.IsSecret {
		return nil, false
	}
	if Equal(a, b) {
		return a, true
	}
	if a.IsFloat() && b.IsFloat() {
		return TDouble, true
	}
	if canWidenNumeric(a, b) {
		return b, true
	}
	if canWidenNumeric(b, a) {
		return a, true
	}
	return nil, false
}

// IsCCompatible reports whether t can cross a --mode=lib exported C ABI boundary).
// Note: types.Type does not store type-level `public` visibility (Vis), so callers must verify visibility separately.
func (t *Type) IsCCompatible() bool {
	if t == nil || t.Tiled || t.ContainsSecret() {
		return false
	}
	if t.Kind.meta().cCompat {
		return true
	}
	switch t.Kind {
	case Array, Nullable:
		return t.Elem.IsCCompatible()
	case Pointer:
		return t.Elem != nil && t.Elem.Kind != Interface && t.Elem.Kind != Pointer && t.Elem.Kind != Nullable && t.Elem.IsCCompatible()
	case View:
		return t.Elem.IsCCompatible()
	case Struct:
		if t.StructInfo == nil || len(t.GenArgs) > 0 {
			return false
		}
		for _, f := range t.StructInfo.Fields {
			if !f.Type.IsCCompatible() {
				return false
			}
		}
		return true
	}
	return false
}
