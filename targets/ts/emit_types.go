package ts

import (
	"fmt"
	"math"
	"math/big"
	"strconv"
	"strings"

	"karsis/sema"
	"karsis/syntax"
)

var currentPkg string

func tsIdent(name string) string {
	if name == "_" {
		return "_"
	}
	if reservedTS[name] {
		return "k_" + name
	}
	return name
}

var tsStdTypeNames = map[string]string{
	"conv.StrBuf":     "rt.KarsisStrBuf",
	"conv.Err":        "number",
	"io.Err":          "number",
	"io.Chunk":        "{ data: number[]; count: number; code: number }",
	"io.TermInfo":     "{ cols: number; rows: number; isTty: boolean; supportsUtf8: boolean }",
	"time.Instant":    "rt.KarsisTimeInstant",
	"time.Duration":   "rt.KarsisTimeDuration",
	"time.Deadline":   "rt.KarsisTimeDeadline",
	"time.Cancel":     "rt.KarsisTimeCancel",
	"time.SystemTime": "rt.KarsisTimeSystemTime",
	"time.DateTime":   "rt.KarsisTimeDateTime",
	"atomic.Bool":     "rt.KarsisAtomicBool",
}

var tsStdZeroExprs = map[string]string{
	"time.Instant":    "{ monoNs: 0n }",
	"time.Duration":   "{ nanos: 0n }",
	"time.Deadline":   "{ deadlineNs: 0n }",
	"time.Cancel":     "{ deadline: { deadlineNs: 0n }, flag: null }",
	"time.SystemTime": "{ secs: 0n, nanos: 0 }",
	"time.DateTime":   "{ year: 1970, month: 1, day: 1, hour: 0, min: 0, sec: 0, nanos: 0 }",
	"atomic.Bool":     "{ v: false }",
}

func tsTypeName(t *sema.Type) string {
	if t == nil {
		return "void"
	}
	switch t.Kind {
	case sema.Void:
		return "void"
	case sema.Bool:
		return "boolean"
	case sema.Char, sema.I8, sema.I16, sema.I32, sema.UI8, sema.UI16, sema.UI32,
		sema.SizeT, sema.Float, sema.Double, sema.UntypedInt, sema.UntypedFloat:
		return "number"
	case sema.I64, sema.UI64:
		return "bigint"
	case sema.UntypedNil:
		return "null"
	case sema.UntypedString:
		return "rt.KarsisView<number>"
	case sema.Array:
		return tsTypeName(t.Elem) + "[]"
	case sema.View:
		return "rt.KarsisView<" + tsTypeName(t.Elem) + ">"
	case sema.Bitset:
		if t.Len > 32 {
			return "bigint"
		}
		return "number"
	case sema.Nullable:
		return "rt.KarsisOpt<" + tsTypeName(t.Elem) + ">"
	case sema.Pointer:
		return "rt.KarsisRef<" + tsTypeName(t.Elem) + ">"
	case sema.Vec:
		return "rt.KarsisVec<" + tsTypeName(t.Elem) + ">"
	case sema.Slot:
		return "rt.KarsisSlot<" + tsTypeName(t.Elem) + ">"
	case sema.SlotHandle:
		return "rt.KarsisSlotHandle"
	case sema.Stream:
		return "AsyncGenerator<" + tsTypeName(t.Elem) + ">"
	case sema.Enum, sema.Struct, sema.Box, sema.Interface:
		if mapped, ok := tsStdTypeNames[t.PkgName+"."+t.Name]; ok {
			return mapped
		}
		if t.PkgName != "" && t.PkgName != "main" && t.PkgName != currentPkg {
			return tsIdent(t.PkgName) + "." + tsIdent(t.Name)
		}
		return tsIdent(t.Name)
	default:
		return "any"
	}
}

func tsZeroExpr(t *sema.Type) string {
	if t == nil {
		return "undefined"
	}
	switch t.Kind {
	case sema.Bool:
		return "false"
	case sema.Bitset:
		if t.Len > 32 {
			return "0n"
		}
		return "0"
	case sema.Char, sema.I8, sema.I16, sema.I32, sema.UI8, sema.UI16, sema.UI32, sema.SizeT, sema.Float, sema.Double, sema.Enum:
		return "0"
	case sema.I64, sema.UI64:
		return "0n"
	case sema.Array:
		return fmt.Sprintf("Array.from({ length: %d }, () => %s)", t.Len, tsZeroExpr(t.Elem))
	case sema.Nullable:
		return fmt.Sprintf("rt.karsisNone(%s)", tsZeroExpr(t.Elem))
	case sema.Vec:
		return "new rt.KarsisVec()"
	case sema.Slot:
		return "new rt.KarsisSlot()"
	case sema.SlotHandle:
		return "{ idx: 0, gen: 0, instanceId: 0 }"
	case sema.Struct, sema.Box:
		key := t.PkgName + "." + t.Name
		if key == "conv.StrBuf" {
			return fmt.Sprintf("new rt.KarsisStrBuf(%d)", t.Len)
		}
		if key == "io.Chunk" {
			return fmt.Sprintf("{ data: Array.from({ length: %d }, () => 0), count: 0, code: 0 }", t.Len)
		}
		if zero, ok := tsStdZeroExprs[key]; ok {
			return zero
		}
		return fmt.Sprintf("new %s()", tsTypeName(t))
	default:
		return "undefined as any"
	}
}

func (e *emitter) constVal(cv *sema.ConstVal) string {
	if cv == nil {
		return "undefined"
	}
	if cv.EnumMem != "" && cv.Type != nil {
		return tsTypeName(cv.Type) + "." + tsIdent(cv.EnumMem)
	}
	if cv.IntVal != nil {
		if isBigIntType(cv.Type) {
			return cv.IntVal.String() + "n"
		}
		return cv.IntVal.String()
	}
	if cv.Type != nil && cv.Type.Kind == sema.Bool {
		if cv.BoolVal {
			return "true"
		}
		return "false"
	}
	if cv.Type != nil && cv.Type.IsFloat() {
		switch {
		case math.IsInf(cv.FloatVal, 1):
			return "Infinity"
		case math.IsInf(cv.FloatVal, -1):
			return "-Infinity"
		case math.IsNaN(cv.FloatVal):
			return "NaN"
		default:
			fs := strconv.FormatFloat(cv.FloatVal, 'g', -1, 64)
			if cv.Type.Kind == sema.Float {
				return fmt.Sprintf("Math.fround(%s)", fs)
			}
			return fs
		}
	}
	if (cv.Type != nil && cv.Type.Kind == sema.UntypedString) || cv.StrVal != "" {
		return fmt.Sprintf("rt.karsisViewFromString(%q)", cv.StrVal)
	}
	if cv.IsComp {
		elems := make([]string, len(cv.Elems))
		for i, el := range cv.Elems {
			elems[i] = e.constVal(el)
		}
		if cv.Type != nil {
			switch cv.Type.Kind {
			case sema.Struct:
				return fmt.Sprintf("new %s(%s)", tsTypeName(cv.Type), strings.Join(elems, ", "))
			case sema.Bitset:
				var bits big.Int
				for i, el := range cv.Elems {
					if el != nil && (el.BoolVal || (el.IntVal != nil && el.IntVal.Sign() != 0)) {
						bits.SetBit(&bits, i, 1)
					}
				}
				if cv.Type.Len > 32 {
					return bits.String() + "n"
				}
				return bits.String()
			}
		}
		return "[" + strings.Join(elems, ", ") + "]"
	}
	return "0"
}

func tsIntBounds(t *sema.Type) (lo, hi string) {
	if t != nil {
		if min, max, ok := t.IntBounds(); ok {
			if t.Kind == sema.I64 || t.Kind == sema.UI64 {
				return min.String() + "n", max.String() + "n"
			}
			return min.String(), max.String()
		}
	}
	return "-2147483648", "2147483647"
}

var kindToSemaType = map[syntax.Kind]*sema.Type{
	syntax.KW_I8: sema.TI8, syntax.KW_I16: sema.TI16, syntax.KW_INT: sema.TI32,
	syntax.KW_I32: sema.TI32, syntax.KW_I64: sema.TI64, syntax.KW_UI8: sema.TUI8,
	syntax.KW_CHAR: sema.TChar, syntax.KW_UI16: sema.TUI16, syntax.KW_UI32: sema.TUI32,
	syntax.KW_SIZE_T: sema.TSizeT, syntax.KW_UI64: sema.TUI64,
}

func tsTypeBound(k syntax.Kind, bound string) string {
	t, ok := kindToSemaType[k]
	if !ok {
		return "0"
	}
	lo, hi := tsIntBounds(t)
	if bound == "min" {
		return lo
	}
	return hi
}
