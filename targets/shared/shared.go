package shared

import (
	"fmt"
	"strconv"
	"strings"

	"karsis/sema"
	"karsis/syntax"
)

// Writer provides indented text emission and monotonic temporary-name generation
// for target code generators.
type Writer struct {
	strings.Builder
	Indent int
	Unit   string // indentation unit per level; defaults to 4 spaces when empty
	tmpID  int
}

// Line writes an indented formatted line followed by a newline.
func (w *Writer) Line(format string, args ...any) {
	unit := w.Unit
	if unit == "" {
		unit = "    "
	}
	for i := 0; i < w.Indent; i++ {
		w.WriteString(unit)
	}
	fmt.Fprintf(&w.Builder, format, args...)
	w.WriteByte('\n')
}

// NextTmp returns a unique temporary identifier using prefix and a monotonic counter.
func (w *Writer) NextTmp(prefix string) string {
	w.tmpID++
	return fmt.Sprintf("%s_%d", prefix, w.tmpID)
}

// IsBigEndianArg reports whether a generic endianness argument selects big-endian order.
func IsBigEndianArg(arg sema.GenArg) bool {
	return arg.EnumM == "BE" || (arg.HasInt && arg.IntVal != nil && arg.IntVal.Uint64() == 1)
}

// TimeUnitNanos returns the nanosecond multiplier for a time-unit type argument
// (NS, US, MS, SEC). If no recognized unit type argument is present, it returns (1, false).
func TimeUnitNanos(ex *syntax.CallExpr) (int64, bool) {
	if ex == nil || len(ex.TypeArgs) == 0 || ex.TypeArgs[0].Type == nil {
		return 1, false
	}
	nt, ok := ex.TypeArgs[0].Type.(*syntax.NamedType)
	if !ok {
		return 1, false
	}
	switch nt.Name {
	case "NS":
		return 1, true
	case "US":
		return 1000, true
	case "MS":
		return 1000000, true
	case "SEC":
		return 1000000000, true
	}
	return 1, false
}

// EnumOkValue returns the integer value of the "OK" member on an enum type.
func EnumOkValue(t *sema.Type) (int64, bool) {
	if t != nil && t.EnumInfo != nil {
		for _, m := range t.EnumInfo.Members {
			if m.Name == "OK" {
				return int64(m.Value), true
			}
		}
	}
	return 0, false
}

// DecodePkgRelPath decodes sema.EncodePkgPath output (e.g. "2_1a_4util") back
// into a slash-separated relative path ("a/util"), falling back to fallback if
// encoded is empty or malformed.
func DecodePkgRelPath(encoded, fallback string) string {
	if encoded == "" {
		return fallback
	}
	us := strings.IndexByte(encoded, '_')
	if us <= 0 {
		return fallback
	}
	n, err := strconv.Atoi(encoded[:us])
	if err != nil || n <= 0 {
		return fallback
	}
	rest := encoded[us+1:]
	segs := make([]string, 0, n)
	for i := 0; i < n; i++ {
		if i > 0 {
			if len(rest) == 0 || rest[0] != '_' {
				return fallback
			}
			rest = rest[1:]
		}
		j := 0
		for j < len(rest) && rest[j] >= '0' && rest[j] <= '9' {
			j++
		}
		if j == 0 {
			return fallback
		}
		segLen, err := strconv.Atoi(rest[:j])
		if err != nil || segLen <= 0 || j+segLen > len(rest) {
			return fallback
		}
		segs = append(segs, rest[j:j+segLen])
		rest = rest[j+segLen:]
	}
	if rest != "" {
		return fallback
	}
	return strings.Join(segs, "/")
}
