package ts

import (
	"fmt"
	"strings"

	"karsis/ir"
	"karsis/sema"
	"karsis/syntax"
)

func isArrayCmpOp(op syntax.Kind) bool {
	switch op {
	case syntax.EQ, syntax.NE, syntax.LT, syntax.LE, syntax.GT, syntax.GE:
		return true
	}
	return false
}

func emitArrayCmpTS(op syntax.Kind, lt, rt *sema.Type, lVal, rVal string) string {
	lIsArr := lt != nil && lt.Kind == sema.Array
	rIsArr := rt != nil && rt.Kind == sema.Array
	arrLen := uint64(0)
	lElemT, rElemT := lt, rt
	if lIsArr {
		arrLen = lt.Len
		lElemT = lt.Elem
	}
	if rIsArr {
		arrLen = rt.Len
		rElemT = rt.Elem
	}
	opStr := op.String()
	switch op {
	case syntax.EQ:
		opStr = "==="
	case syntax.NE:
		opStr = "!=="
	}
	lElem := "_l"
	if lIsArr {
		lElem = "_l[_i]"
	}
	rElem := "_r"
	if rIsArr {
		rElem = "_r[_i]"
	}
	lExpr, rExpr, _ := promoteBigInt(lElem, rElem, lElemT, rElemT)
	return fmt.Sprintf("(((_l, _r) => { for (let _i = 0; _i < %d; _i++) { if (!(%s %s %s)) return false; } return true; })(%s, %s))",
		arrLen, lExpr, opStr, rExpr, lVal, rVal)
}

func isBigIntType(t *sema.Type) bool {
	return t != nil && (t.Kind == sema.I64 || t.Kind == sema.UI64 || (t.Kind == sema.Bitset && t.Len > 32))
}

func isUnsigned32OrLess(t *sema.Type) bool {
	if t == nil {
		return false
	}
	switch t.Kind {
	case sema.UI8, sema.UI16, sema.UI32, sema.Char, sema.SizeT:
		return true
	case sema.Bitset:
		return t.Len <= 32
	}
	return false
}

func shiftRightOp(t *sema.Type) string {
	if isUnsigned32OrLess(t) {
		return ">>>"
	}
	return ">>"
}

func promoteBigInt(left, right string, lt, rt *sema.Type) (string, string, bool) {
	lBig, rBig := isBigIntType(lt), isBigIntType(rt)
	canBig := func(t *sema.Type) bool {
		return t == nil || t.Kind == sema.UntypedInt || t.IsInteger() || t.Kind == sema.Char
	}
	if lBig && !rBig && canBig(rt) {
		right = "BigInt(" + right + ")"
	} else if rBig && !lBig && canBig(lt) {
		left = "BigInt(" + left + ")"
	}
	return left, right, lBig || rBig
}

func maskInt(expr string, t *sema.Type, fromBig bool) string {
	if fromBig {
		return tsMaskIntFromBig(expr, t)
	}
	return tsMaskInt(expr, t)
}

func (e *emitter) emitExpr(ex ir.Expr) string {
	if ex == nil {
		return "undefined"
	}
	switch x := ex.(type) {
	case *ir.IdentExpr:
		if x.Name == "this" {
			return "this"
		}
		if tmp, ok := e.letRenames[x.Name]; ok {
			return tmp
		}
		return tsIdent(x.Name)
	case *ir.LitExpr:
		switch x.Kind {
		case ir.LitNil:
			if t := x.Type(); t != nil && t.Kind == sema.Nullable {
				return fmt.Sprintf("rt.karsisNone(%s)", tsZeroExpr(t.Elem))
			}
			return "{ value: undefined as any, valid: false }"
		case ir.LitBool:
			if x.BoolVal {
				return "true"
			}
			return "false"
		case ir.LitInt:
			lex := strings.ReplaceAll(x.Lexeme, "_", "")
			if isBigIntType(x.Type()) {
				return lex + "n"
			}
			return lex
		case ir.LitFloat:
			val := strings.TrimRight(x.Lexeme, "fF")
			if x.Type() != nil && x.Type().Kind == sema.Float {
				return "Math.fround(" + val + ")"
			}
			return val
		case ir.LitChar:
			return fmt.Sprintf("(%s).charCodeAt(0)", x.Lexeme)
		case ir.LitString:
			return fmt.Sprintf("rt.karsisViewFromString(%s)", x.Lexeme)
		}
	case *ir.TypeBoundExpr:
		return tsTypeBound(x.Kind, x.Bound)
	case *ir.TryExpr:
		return e.emitTryExpr(x)
	case *ir.DeclassifyExpr:
		return e.emitExpr(x.Operand)
	case *ir.ConvExpr:
		dstT := x.To
		if dstT == nil {
			dstT = x.Type()
		}
		if out, ok := emitBigIntLitConv(x.Operand, dstT); ok {
			return out
		}
		return emitConversion(e.emitExpr(x.Operand), x.Operand.Type(), dstT)
	case *ir.DerefExpr:
		return fmt.Sprintf("(%s.value)", e.emitExpr(x.Operand))
	case *ir.UnaryExpr:
		switch x.Op {
		case syntax.AMP:
			return fmt.Sprintf("rt.karsisRef(%s)", e.emitExpr(x.Operand))
		case syntax.PLUS:
			operand := e.emitExpr(x.Operand)
			ot := x.Operand.Type()
			if ot != nil && ot.Kind == sema.Nullable {
				operand, ot = "(("+operand+").value)", ot.Elem
			}
			if isBigIntType(ot) || isBigIntType(x.Type()) {
				return "(" + operand + ")"
			}
			return "(+ (" + operand + "))"
		}
		operand := e.emitExpr(x.Operand)
		ot := x.Operand.Type()
		if ot != nil && ot.Kind == sema.Nullable {
			operand, ot = "(("+operand+").value)", ot.Elem
		}
		inner := fmt.Sprintf("(%s(%s))", x.Op.String(), operand)
		if x.Op == syntax.TILDE || x.Op == syntax.MINUS {
			if t := x.Type(); t != nil && (t.IsInteger() || t.Kind == sema.Char || t.Kind == sema.Bitset) {
				return maskInt(inner, t, isBigIntType(ot))
			}
		}
		return inner
	case *ir.BinaryExpr:
		lt, rt := x.Left.Type(), x.Right.Type()
		if x.Op == syntax.EQ || x.Op == syntax.NE {
			isNil := func(ex ir.Expr, t *sema.Type) bool {
				lit, ok := ex.(*ir.LitExpr)
				return (ok && lit.Kind == ir.LitNil) || (t != nil && t.Kind == sema.UntypedNil)
			}
			var optExpr ir.Expr
			if lt != nil && lt.Kind == sema.Nullable && isNil(x.Right, rt) {
				optExpr = x.Left
			} else if rt != nil && rt.Kind == sema.Nullable && isNil(x.Left, lt) {
				optExpr = x.Right
			}
			if optExpr != nil {
				if x.Op == syntax.EQ {
					return fmt.Sprintf("(!(%s).valid)", e.emitExpr(optExpr))
				}
				return fmt.Sprintf("((%s).valid)", e.emitExpr(optExpr))
			}
		}
		lVal, rVal := e.emitExpr(x.Left), e.emitExpr(x.Right)
		isEqNe := x.Op == syntax.EQ || x.Op == syntax.NE
		lIsNull := lt != nil && lt.Kind == sema.Nullable
		rIsNull := rt != nil && rt.Kind == sema.Nullable
		if lIsNull && (!isEqNe || !rIsNull) {
			lVal, lt = "(("+lVal+").value)", lt.Elem
		}
		if rIsNull && (!isEqNe || !lIsNull) {
			rVal, rt = "(("+rVal+").value)", rt.Elem
		}
		if (x.Op == syntax.EQ || x.Op == syntax.NE) && lt != nil && lt.Kind == sema.SlotHandle && rt != nil && rt.Kind == sema.SlotHandle {
			eq := fmt.Sprintf("(((_l, _r) => _l.idx === _r.idx && _l.gen === _r.gen && _l.instanceId === _r.instanceId)(%s, %s))", lVal, rVal)
			if x.Op == syntax.NE {
				return fmt.Sprintf("(!%s)", eq)
			}
			return eq
		}
		if isArrayCmpOp(x.Op) && ((lt != nil && lt.Kind == sema.Array) || (rt != nil && rt.Kind == sema.Array)) {
			return emitArrayCmpTS(x.Op, lt, rt, lVal, rVal)
		}
		leftStr, rightStr, bigExpr := promoteBigInt(lVal, rVal, lt, rt)
		resT := x.Type()
		if (x.Op == syntax.SLASH || x.Op == syntax.PERCENT) && ((lt != nil && lt.IsInteger()) || (rt != nil && rt.IsInteger())) {
			fn := "rt.karsisDiv"
			if x.Op == syntax.PERCENT {
				fn = "rt.karsisMod"
			}
			suffix := "Int"
			if bigExpr {
				suffix = "Big"
			}
			callExpr := fmt.Sprintf("%s%s(%s, %s)", fn, suffix, leftStr, rightStr)
			if resT != nil && (resT.IsInteger() || resT.Kind == sema.Char || resT.Kind == sema.Bitset) {
				return maskInt(callExpr, resT, bigExpr)
			}
			return callExpr
		}
		opStr := x.Op.String()
		if x.Op == syntax.SHR {
			opStr = shiftRightOp(lt)
		}
		if bigExpr && (x.Op == syntax.SHL || x.Op == syntax.SHR) {
			if lt == nil || lt.Kind != sema.Bitset || lt.Len <= 64 {
				rightStr = "(" + rightStr + " & 63n)"
			}
			if x.Op == syntax.SHR && lt != nil && (lt.Kind == sema.UI64 || (lt.Kind == sema.Bitset && lt.Len > 32 && lt.Len <= 64)) {
				leftStr = "BigInt.asUintN(64, " + leftStr + ")"
			}
		}
		exprStr := fmt.Sprintf("(%s %s %s)", leftStr, opStr, rightStr)
		if x.Op == syntax.STAR && !bigExpr && resT != nil && (resT.IsInteger() || resT.Kind == sema.Char) {
			exprStr = fmt.Sprintf("Math.imul(%s, %s)", leftStr, rightStr)
		}
		if resT != nil && (resT.IsInteger() || resT.Kind == sema.Char || resT.Kind == sema.Bitset) {
			switch x.Op {
			case syntax.SHL, syntax.SHR, syntax.AMP, syntax.PIPE, syntax.CARET,
				syntax.PLUS, syntax.MINUS, syntax.STAR, syntax.SLASH, syntax.PERCENT:
				return maskInt(exprStr, resT, bigExpr)
			}
		}
		if resT != nil && resT.Kind == sema.Float {
			switch x.Op {
			case syntax.PLUS, syntax.MINUS, syntax.STAR, syntax.SLASH, syntax.PERCENT:
				return fmt.Sprintf("Math.fround(%s)", exprStr)
			}
		}
		return exprStr
	case *ir.LetExpr:
		return e.emitLetExpr(x)
	case *ir.IndexExpr:
		tgt, tt, idx := e.emitExpr(x.Target), x.Target.Type(), e.emitExpr(x.Index)
		if tt != nil && tt.Kind == sema.Pointer && tt.Elem != nil && (tt.Elem.Kind == sema.Array || tt.Elem.Kind == sema.View || tt.Elem.Kind == sema.Vec || tt.Elem.Kind == sema.Slot || tt.Elem.Kind == sema.Bitset) {
			tgt = tgt + ".value"
			tt = tt.Elem
		}
		if x.IsBitset {
			if tt != nil && tt.Len > 32 {
				return fmt.Sprintf("((((%s) >> BigInt(%s)) & 1n) !== 0n)", tgt, idx)
			}
			return fmt.Sprintf("((((%s) >>> (%s)) & 1) !== 0)", tgt, idx)
		}
		if tt != nil {
			switch tt.Kind {
			case sema.View:
				if _, ok := x.Target.(*ir.IdentExpr); !ok {
					tTmp := e.nextTmp("vt")
					return fmt.Sprintf("((%s) => %s.data[%s.offset + (%s)])(%s)", tTmp, tTmp, tTmp, idx, tgt)
				}
				return fmt.Sprintf("%s.data[%s.offset + (%s)]", tgt, tgt, idx)
			case sema.Vec, sema.Slot:
				return fmt.Sprintf("%s.get(%s)", tgt, idx)
			}
		}
		return fmt.Sprintf("%s[%s]", tgt, idx)
	case *ir.SliceExpr:
		tgt, tt, lo := e.emitExpr(x.Target), x.Target.Type(), "0"
		isPtrUnwrap := false
		if tt != nil && tt.Kind == sema.Pointer && tt.Elem != nil && (tt.Elem.Kind == sema.Array || tt.Elem.Kind == sema.View || tt.Elem.Kind == sema.Vec) {
			tgt = tgt + ".value"
			tt = tt.Elem
			isPtrUnwrap = true
		}
		if x.Low != nil {
			lo = e.emitExpr(x.Low)
		}
		_, tgtIsIdent := x.Target.(*ir.IdentExpr)
		if isPtrUnwrap {
			tgtIsIdent = false
		}
		loIsSimple := lo == "0"
		if x.Low != nil {
			if _, ok := x.Low.(*ir.IdentExpr); ok {
				loIsSimple = true
			} else if _, ok := x.Low.(*ir.LitExpr); ok {
				loIsSimple = true
			}
		}
		if tt != nil && tt.Kind == sema.View {
			if x.High == nil && !tgtIsIdent {
				tTmp := e.nextTmp("sv")
				return fmt.Sprintf("((%s) => rt.karsisSubView(%s, %s, %s.len))(%s)", tTmp, tTmp, lo, tTmp, tgt)
			}
			hi := tgt + ".len"
			if x.High != nil {
				hi = e.emitExpr(x.High)
			}
			return fmt.Sprintf("rt.karsisSubView(%s, %s, %s)", tgt, lo, hi)
		}
		if tt != nil && tt.Kind == sema.Vec {
			if x.High == nil && !tgtIsIdent {
				tTmp := e.nextTmp("sv")
				return fmt.Sprintf("((%s) => %s.slice(%s, %s.len()))(%s)", tTmp, tTmp, lo, tTmp, tgt)
			}
			hi := tgt + ".len()"
			if x.High != nil {
				hi = e.emitExpr(x.High)
			}
			return fmt.Sprintf("%s.slice(%s, %s)", tgt, lo, hi)
		}
		needTgtTmp := !tgtIsIdent
		needLoTmp := !loIsSimple
		if needTgtTmp || needLoTmp {
			var params, args []string
			tRef, loRef := tgt, lo
			if needTgtTmp {
				tRef = e.nextTmp("st")
				params = append(params, tRef)
				args = append(args, tgt)
			}
			if needLoTmp {
				loRef = e.nextTmp("slo")
				params = append(params, loRef)
				args = append(args, lo)
			}
			hi := tRef + ".length"
			if x.High != nil {
				hi = e.emitExpr(x.High)
			}
			lenExpr := fmt.Sprintf("(%s) - (%s)", hi, loRef)
			if lo == "0" {
				lenExpr = hi
			}
			return fmt.Sprintf("((%s) => ({ data: %s, offset: %s, len: %s }))(%s)", strings.Join(params, ", "), tRef, loRef, lenExpr, strings.Join(args, ", "))
		}
		hi := tgt + ".length"
		if x.High != nil {
			hi = e.emitExpr(x.High)
		}
		lenExpr := fmt.Sprintf("(%s) - (%s)", hi, lo)
		if lo == "0" {
			lenExpr = hi
		}
		return fmt.Sprintf("{ data: %s, offset: %s, len: %s }", tgt, lo, lenExpr)
	case *ir.MemberExpr:
		if inner, ok := x.Base.(*ir.MemberExpr); ok && inner.Name == "Err" {
			if pkgID, ok := inner.Base.(*ir.IdentExpr); ok {
				if pkgID.Name == "io" {
					return "rt.KarsisIOErr." + x.Name
				}
				if pkgID.Name == "conv" {
					return "rt.KarsisConvErr." + x.Name
				}
			}
		}
		tt := x.Base.Type()
		if x.Name == "len" && tt != nil {
			if tt.Kind == sema.Array {
				return e.emitExpr(x.Base) + ".length"
			}
			if tt.Kind == sema.Pointer && tt.Elem != nil && tt.Elem.Kind == sema.Array {
				return e.emitExpr(x.Base) + ".value.length"
			}
		}
		tgt := e.emitExpr(x.Base)
		if x.AutoDeref {
			tgt += ".value"
		} else if tt != nil && tt.Kind == sema.Nullable {
			tgt = "(" + tgt + ").value"
		}
		return tgt + "." + tsIdent(x.Name)
	case *ir.CompositeLitExpr:
		t := x.Type()
		if t != nil {
			switch t.Kind {
			case sema.Slot:
				return "new rt.KarsisSlot()"
			case sema.Nullable, sema.Bitset:
				return tsZeroExpr(t)
			case sema.Array:
				if len(x.Elems) == 0 {
					return tsZeroExpr(t)
				}
				if len(x.Elems) == 1 {
					if re, ok := x.Elems[0].(*ir.RangeExpr); ok {
						return fmt.Sprintf("rt.karsisRange(%s, %s)", e.emitExpr(re.Low), e.emitExpr(re.High))
					}
				}
			}
		}
		es := make([]string, len(x.Elems))
		for i, el := range x.Elems {
			var elemT *sema.Type
			if t != nil {
				switch t.Kind {
				case sema.Array, sema.Vec:
					elemT = t.Elem
				case sema.Struct, sema.Box:
					if t.StructInfo != nil && i < len(t.StructInfo.Fields) {
						elemT = t.StructInfo.Fields[i].Type
					}
				}
			}
			es[i] = e.emitExprAs(el, elemT)
		}
		joined := strings.Join(es, ", ")
		if t != nil && t.Kind == sema.Vec {
			return fmt.Sprintf("new rt.KarsisVec([%s])", joined)
		}
		if t != nil && (t.Kind == sema.Struct || t.Kind == sema.Box) {
			return fmt.Sprintf("new %s(%s)", tsTypeName(t), joined)
		}
		return "[" + joined + "]"
	case *ir.CallExpr:
		return e.emitCall(x)
	case *ir.SizeAlignExpr:
		if sz, al, ok := sema.TypeSizeAlign(x.TargetType); ok {
			if x.Query == "alignof" {
				return fmt.Sprintf("%d", al)
			}
			return fmt.Sprintf("%d", sz)
		}
		panic(fmt.Sprintf("ts: cannot compute %s for %s", x.Query, x.TargetType))
	case *ir.RawExpr:
		return e.emitSyntaxExpr(x.Raw)
	}
	panic(fmt.Sprintf("ts: unsupported ir.Expr in emitExpr: %T", ex))
}

func (e *emitter) emitLetExpr(x *ir.LetExpr) string {
	type savedEntry struct {
		name, prev string
		had        bool
	}
	var bindings []string
	var saved []savedEntry
	cur := x
	for {
		tmp := e.nextTmp("cmp")
		bindings = append(bindings, fmt.Sprintf("const %s = %s;", tmp, e.emitExpr(cur.Value)))
		if e.letRenames == nil {
			e.letRenames = make(map[string]string)
		}
		prev, had := e.letRenames[cur.Name]
		saved = append(saved, savedEntry{cur.Name, prev, had})
		e.letRenames[cur.Name] = tmp
		if bin, ok := cur.Body.(*ir.BinaryExpr); ok && bin.Op == syntax.LAND {
			if next, ok := bin.Right.(*ir.LetExpr); ok {
				bindings = append(bindings, fmt.Sprintf("if (!(%s)) return false;", e.emitExpr(bin.Left)))
				cur = next
				continue
			}
		}
		break
	}
	var bodyStr string
	if bin, ok := cur.Body.(*ir.BinaryExpr); ok && bin.Op == syntax.LAND {
		bodyStr = fmt.Sprintf("%s && %s", e.emitExpr(bin.Left), e.emitExpr(bin.Right))
	} else {
		bodyStr = e.emitExpr(cur.Body)
	}
	for i := len(saved) - 1; i >= 0; i-- {
		if saved[i].had {
			e.letRenames[saved[i].name] = saved[i].prev
		} else {
			delete(e.letRenames, saved[i].name)
		}
	}
	return fmt.Sprintf("(() => { %s return %s; })()", strings.Join(bindings, " "), bodyStr)
}

func (e *emitter) emitSyntaxExpr(ex syntax.Expr) string {
	if ex == nil {
		return "undefined"
	}
	switch x := ex.(type) {
	case *syntax.IdentExpr:
		return tsIdent(x.Name)
	case *syntax.ThisExpr:
		return "this"
	case *syntax.BoolLitExpr:
		if x.Value {
			return "true"
		}
		return "false"
	case *syntax.IntLitExpr:
		lex := strings.ReplaceAll(x.Lexeme, "_", "")
		if isBigIntType(e.prog.ExprTypes[ex]) {
			return lex + "n"
		}
		return lex
	case *syntax.FloatLitExpr:
		val := strings.TrimRight(x.Lexeme, "fF")
		if t := e.prog.ExprTypes[ex]; t != nil && t.Kind == sema.Float {
			return "Math.fround(" + val + ")"
		}
		return val
	case *syntax.CharLitExpr:
		return fmt.Sprintf("(%s).charCodeAt(0)", x.Lexeme)
	case *syntax.StringLitExpr:
		return x.Lexeme
	case *syntax.NilExpr:
		if t := e.prog.ExprTypes[ex]; t != nil && t.Kind == sema.Nullable {
			return fmt.Sprintf("rt.karsisNone(%s)", tsZeroExpr(t.Elem))
		}
		return "{ value: undefined as any, valid: false }"
	case *syntax.TypeBoundExpr:
		return tsTypeBound(x.Kind, x.Bound)
	case *syntax.SizeAlignExpr:
		if sz, al, ok := sema.TypeSizeAlign(e.prog.ExprTypes[ex]); ok {
			if x.Op == syntax.ALIGNOF {
				return fmt.Sprintf("%d", al)
			}
			return fmt.Sprintf("%d", sz)
		}
		panic(fmt.Sprintf("ts: cannot compute %s for %v", x.Op, x.Type))
	case *syntax.DeclassifyExpr:
		return e.emitSyntaxExpr(x.Expr)
	case *syntax.ChainedCmpExpr:
		if len(x.Operands) == 2 && len(x.Ops) == 1 {
			return fmt.Sprintf("(%s %s %s)", e.emitSyntaxExpr(x.Operands[0]), x.Ops[0].String(), e.emitSyntaxExpr(x.Operands[1]))
		}
		var bindings, checks []string
		prev := e.emitSyntaxExpr(x.Operands[0])
		for i := 1; i < len(x.Operands)-1; i++ {
			tmp := e.nextTmp("cmp")
			bindings = append(bindings, fmt.Sprintf("const %s = %s;", tmp, e.emitSyntaxExpr(x.Operands[i])))
			checks = append(checks, fmt.Sprintf("(%s %s %s)", prev, x.Ops[i-1].String(), tmp))
			prev = tmp
		}
		checks = append(checks, fmt.Sprintf("(%s %s %s)", prev, x.Ops[len(x.Ops)-1].String(), e.emitSyntaxExpr(x.Operands[len(x.Operands)-1])))
		return fmt.Sprintf("(() => { %s return %s; })()", strings.Join(bindings, " "), strings.Join(checks, " && "))
	case *syntax.BinaryExpr:
		return fmt.Sprintf("(%s %s %s)", e.emitSyntaxExpr(x.Left), x.Op.String(), e.emitSyntaxExpr(x.Right))
	case *syntax.MemberExpr:
		tgt := e.emitSyntaxExpr(x.Target)
		if tt := e.prog.ExprTypes[x.Target]; tt != nil && tt.Kind == sema.Pointer {
			tgt += ".value"
		}
		return tgt + "." + tsIdent(x.Name)
	case *syntax.UnaryExpr:
		return fmt.Sprintf("(%s(%s))", x.Op.String(), e.emitSyntaxExpr(x.Operand))
	case *syntax.IndexExpr:
		return fmt.Sprintf("%s[%s]", e.emitSyntaxExpr(x.Target), e.emitSyntaxExpr(x.Index))
	case *syntax.CallExpr:
		args := make([]string, len(x.Args))
		for i, a := range x.Args {
			args[i] = e.emitSyntaxExpr(a.Expr)
		}
		return fmt.Sprintf("%s(%s)", e.emitSyntaxExpr(x.Callee), strings.Join(args, ", "))
	}
	panic(fmt.Sprintf("ts: unsupported syntax.Expr in emitSyntaxExpr: %T", ex))
}

func tsArrayElemNeedsDeepClone(t *sema.Type) bool {
	if t == nil {
		return false
	}
	switch t.Kind {
	case sema.Struct, sema.Box, sema.Vec, sema.Slot, sema.Array:
		return true
	case sema.Bitset:
		return t.Len > 64
	default:
		return false
	}
}

func (e *emitter) emitExprAs(ex ir.Expr, dst *sema.Type) string {
	val := e.emitExpr(ex)
	if dst == nil || ex == nil {
		return val
	}
	src := ex.Type()
	if src == nil {
		return val
	}
	if src.Kind == sema.Pointer && dst.Kind != sema.Pointer && dst.Kind != sema.Void {
		val, src = "("+val+".value)", src.Elem
	}
	if src.Kind == sema.Nullable && dst.Kind != sema.Nullable && dst.Kind != sema.Void {
		val, src = "("+val+".value)", src.Elem
	}
	if (dst.Kind == sema.View && (src.Kind == sema.Array || src.Kind == sema.Vec)) ||
		(dst.Kind == sema.Nullable && src.Kind != sema.Nullable && src.Kind != sema.UntypedNil) {
		return emitConversion(val, src, dst)
	}
	if dst.Kind == sema.Array && src.Kind == sema.Array {
		if _, isLit := ex.(*ir.CompositeLitExpr); !isLit {
			if dst.Elem != nil && dst.Elem.Kind == sema.Struct && e.typedCloneForType(dst.Elem) {
				return fmt.Sprintf("(%s).map((x) => x.karsisClone())", val)
			}
			if tsArrayElemNeedsDeepClone(dst.Elem) {
				return fmt.Sprintf("rt.karsisCloneArray(%s)", val)
			}
			return fmt.Sprintf("[...%s]", val)
		}
	}
	if (dst.Kind == sema.Struct || dst.Kind == sema.Box) &&
		dst.PkgName != "time" && dst.PkgName != "atomic" &&
		(src.Kind == sema.Struct || src.Kind == sema.Box) {
		_, isLit := ex.(*ir.CompositeLitExpr)
		_, isCall := ex.(*ir.CallExpr)
		if !isLit && !isCall {
			if dst.Kind == sema.Struct && e.typedCloneForType(dst) {
				return fmt.Sprintf("(%s).karsisClone()", val)
			}
			return fmt.Sprintf("rt.karsisCloneValue(%s)", val)
		}
	}
	return val
}

var tsBuiltinMethods = map[string]string{
	"time.Duration.isZero":        "rt.karsisDurationIsZero",
	"time.Instant.elapsed":        "rt.karsisInstantElapsed",
	"time.Deadline.expired":       "rt.karsisDeadlineExpired",
	"time.Deadline.remaining":     "rt.karsisDeadlineRemaining",
	"time.Cancel.cancelled":       "rt.karsisCancelCancelled",
	"time.Cancel.expired":         "rt.karsisCancelExpired",
	"time.Cancel.done":            "rt.karsisCancelDone",
	"time.Cancel.remaining":       "rt.karsisCancelRemaining",
	"time.SystemTime.asSecs":      "rt.karsisSystemTimeAsSecs",
	"time.SystemTime.subsecNanos": "rt.karsisSystemTimeSubsecNanos",
	"time.SystemTime.toUTC":       "rt.karsisSystemTimeToUTC",
	"time.DateTime.toSystemTime":  "rt.karsisDateTimeToSystemTime",
	"atomic.Bool.load":            "rt.karsisAtomicBoolLoad",
	"atomic.Bool.store":           "rt.karsisAtomicBoolStore",
	"atomic.Bool.swap":            "rt.karsisAtomicBoolSwap",
}

func (e *emitter) emitCall(x *ir.CallExpr) string {
	var paramTypes []*sema.Type
	ct := x.Target
	if ct != nil {
		var params []sema.ParamInfo
		switch ct.Kind {
		case sema.CallStdFunc:
			if ct.StdFunc != nil {
				paramTypes = ct.StdFunc.Params
			}
		case sema.CallUserFunc:
			if ct.FuncInst != nil {
				params = ct.FuncInst.Params
			}
		case sema.CallMethod:
			if ct.MethodInst != nil {
				params = ct.MethodInst.Params
			}
		case sema.CallCtor:
			if si := ct.StructInst; si != nil && si.Ctor == nil && si.Type != nil && si.Type.StructInfo != nil {
				for _, f := range si.Type.StructInfo.Fields {
					paramTypes = append(paramTypes, f.Type)
				}
			}
		}
		for _, p := range params {
			paramTypes = append(paramTypes, p.Type)
		}
	}
	args := make([]string, len(x.Args))
	for i, a := range x.Args {
		var dst *sema.Type
		if i < len(paramTypes) {
			dst = paramTypes[i]
		}
		args[i] = e.emitExprAs(a, dst)
	}
	argStr := strings.Join(args, ", ")

	if ct != nil {
		switch ct.Kind {
		case sema.CallStdFunc:
			if x.StdPkg != "" {
				return e.emitStdCall(x, ct, x.StdPkg, x.StdName, args)
			}
		case sema.CallCtor:
			if ct.StructInst != nil {
				if ct.StructInst.Type != nil {
					return fmt.Sprintf("new %s(%s)", tsTypeName(ct.StructInst.Type), argStr)
				}
				return fmt.Sprintf("new %s(%s)", tsIdent(ct.StructInst.Decl.Name), argStr)
			}
		case sema.CallConv:
			var src *sema.Type
			if len(x.Args) > 0 {
				src = x.Args[0].Type()
			}
			dst := ct.ConvType
			if dst == nil {
				dst = x.Type()
			}
			if len(x.Args) == 0 {
				return tsZeroExpr(dst)
			}
			if dst != nil && dst.PkgName == "atomic" && dst.Name == "Bool" {
				return fmt.Sprintf("({ v: Boolean(%s) })", argStr)
			}
			if len(x.Args) == 1 {
				if out, ok := emitBigIntLitConv(x.Args[0], dst); ok {
					return out
				}
			}
			return emitConversion(argStr, src, dst)
		case sema.CallBuiltinMethod:
			if me, ok := x.Callee.(*ir.MemberExpr); ok {
				tgtExpr := e.emitExpr(me.Base)
				if rt := me.Base.Type(); rt != nil {
					if me.Name == "close" && rt.Kind == sema.Stream {
						return fmt.Sprintf("(void %s.return(undefined))", tgtExpr)
					}
					if rt.Kind == sema.Nullable && rt.Elem != nil {
						tgtExpr, rt = "("+tgtExpr+").value", rt.Elem
					} else if (me.AutoDeref || (rt.Kind == sema.Pointer && rt.Elem != nil && (rt.Elem.Kind == sema.Vec || rt.Elem.Kind == sema.Slot || rt.Elem.Kind == sema.Array || rt.Elem.Kind == sema.View))) && rt.Elem != nil {
						tgtExpr, rt = tgtExpr+".value", rt.Elem
					}
					key := rt.PkgName + "." + rt.Name + "." + me.Name
					if key == "time.Duration.to" {
						unit := "1"
						if x.HasTimeUnit {
							unit = fmt.Sprintf("%d", x.TimeUnitNanos)
						} else if len(ct.TypeArgs) > 0 && ct.TypeArgs[0].HasInt && ct.TypeArgs[0].IntVal != nil {
							unit = ct.TypeArgs[0].IntVal.String()
						}
						return fmt.Sprintf("rt.karsisDurationTo(%s, %sn)", tgtExpr, unit)
					}
					if fn, ok := tsBuiltinMethods[key]; ok {
						if argStr != "" {
							return fmt.Sprintf("%s(%s, %s)", fn, tgtExpr, argStr)
						}
						return fmt.Sprintf("%s(%s)", fn, tgtExpr)
					}
					if rt.Kind == sema.Vec || rt.Kind == sema.Slot {
						return fmt.Sprintf("%s.%s(%s)", tgtExpr, me.Name, argStr)
					}
				}
				return fmt.Sprintf("%s.%s(%s)", e.emitExpr(me.Base), tsIdent(me.Name), argStr)
			}
		case sema.CallUserFunc:
			if ct.FuncInst != nil && !ct.FuncInst.IsProducer && (e.asyncFuncs[ct.FuncInst.CName] || e.asyncFuncs[ct.FuncInst.Name]) {
				return fmt.Sprintf("(await %s(%s))", e.emitExpr(x.Callee), argStr)
			}
		case sema.CallMethod:
			if ct.MethodInst != nil && ct.MethodInst.Owner != nil && (e.asyncFuncs[ct.MethodInst.CName] || e.asyncFuncs[structInstName(ct.MethodInst.Owner)+"."+ct.MethodInst.Name]) {
				return fmt.Sprintf("(await %s(%s))", e.emitExpr(x.Callee), argStr)
			}
		}
	}
	return fmt.Sprintf("%s(%s)", e.emitExpr(x.Callee), argStr)
}

func emitBigIntLitConv(ex ir.Expr, dst *sema.Type) (string, bool) {
	if !isBigIntType(dst) || ex == nil {
		return "", false
	}
	sign, inner := "", ex
	if un, ok := ex.(*ir.UnaryExpr); ok && (un.Op == syntax.MINUS || un.Op == syntax.PLUS) {
		if un.Op == syntax.MINUS {
			sign = "-"
		}
		inner = un.Operand
	}
	lit, ok := inner.(*ir.LitExpr)
	if !ok || lit.Kind != ir.LitInt {
		return "", false
	}
	bigLit := sign + strings.ReplaceAll(lit.Lexeme, "_", "") + "n"
	if dst.Kind == sema.Bitset {
		return fmt.Sprintf("BigInt.asUintN(%d, %s)", dst.Len, bigLit), true
	}
	if dst.Kind == sema.UI64 {
		return fmt.Sprintf("BigInt.asUintN(64, %s)", bigLit), true
	}
	return fmt.Sprintf("BigInt.asIntN(64, %s)", bigLit), true
}

func emitConversion(expr string, src, dst *sema.Type) string {
	if dst == nil || src == nil {
		return expr
	}
	if src.Kind == sema.Pointer && dst.Kind != sema.Pointer && dst.Kind != sema.Void {
		expr, src = fmt.Sprintf("((%s).value)", expr), src.Elem
		if src == nil {
			return expr
		}
	}
	if dst.Kind == sema.Nullable && src.Kind != sema.Nullable {
		return fmt.Sprintf("rt.karsisSome(%s)", expr)
	}
	if src.Kind == sema.Nullable && dst.Kind != sema.Nullable {
		expr, src = fmt.Sprintf("((%s).value)", expr), src.Elem
		if src == nil || dst.Kind == src.Kind {
			return expr
		}
	}
	if dst.Kind == sema.View && src.Kind == sema.Array {
		return fmt.Sprintf("rt.karsisViewFromArray(%s)", expr)
	}
	if dst.Kind == sema.View && src.Kind == sema.Vec {
		return fmt.Sprintf("rt.karsisViewFromArray((%s).items)", expr)
	}
	if dst.Kind == src.Kind {
		return expr
	}
	dstBig, srcBig := isBigIntType(dst), isBigIntType(src)
	if dstBig && !srcBig {
		if src.IsFloat() {
			if dst.Kind == sema.Bitset {
				return fmt.Sprintf("BigInt.asUintN(%d, rt.karsisFloatToU64(%s))", dst.Len, expr)
			}
			if dst.Kind == sema.UI64 {
				return fmt.Sprintf("rt.karsisFloatToU64(%s)", expr)
			}
			return fmt.Sprintf("rt.karsisFloatToI64(%s)", expr)
		}
		if src.Kind == sema.Bool {
			return fmt.Sprintf("(%s ? 1n : 0n)", expr)
		}
		return tsMaskInt(fmt.Sprintf("BigInt(%s)", expr), dst)
	}
	if dstBig && srcBig {
		if dst.Kind == sema.Bitset && src.Kind == sema.I64 {
			return fmt.Sprintf("BigInt.asUintN(%d, %s)", dst.Len, expr)
		}
		if dst.Kind == sema.UI64 && src.Kind == sema.I64 {
			return fmt.Sprintf("BigInt.asUintN(64, %s)", expr)
		}
		if dst.Kind == sema.I64 && src.Kind == sema.UI64 {
			return fmt.Sprintf("BigInt.asIntN(64, %s)", expr)
		}
		return expr
	}
	if dst.Kind == sema.Bool {
		if srcBig {
			return fmt.Sprintf("((%s) !== 0n)", expr)
		}
		return fmt.Sprintf("Boolean(%s)", expr)
	}
	if dst.IsFloat() {
		if srcBig {
			expr = fmt.Sprintf("Number(%s)", expr)
		} else if src.Kind == sema.Bool {
			expr = fmt.Sprintf("(%s ? 1 : 0)", expr)
		}
		if dst.Kind == sema.Float {
			return fmt.Sprintf("Math.fround(%s)", expr)
		}
		return expr
	}
	isSmallInt := func(k sema.Kind) bool {
		switch k {
		case sema.I8, sema.UI8, sema.Char, sema.I16, sema.UI16, sema.I32, sema.UI32, sema.SizeT:
			return true
		}
		return false
	}
	if srcBig {
		if isSmallInt(dst.Kind) {
			return tsMaskIntFromBig(expr, dst)
		}
		expr = fmt.Sprintf("Number(%s)", expr)
	} else if src.Kind == sema.Bool {
		expr = fmt.Sprintf("(%s ? 1 : 0)", expr)
	} else if src.IsFloat() && (dst.IsInteger() || dst.Kind == sema.Char) {
		expr = fmt.Sprintf("Math.trunc(%s)", expr)
	}
	if isSmallInt(dst.Kind) {
		return tsMaskInt(expr, dst)
	}
	return expr
}

func (e *emitter) stdTypeArg(call *ir.CallExpr, ct *sema.CallTarget, argIdx int) *sema.Type {
	if ct != nil && len(ct.TypeArgs) > 0 && ct.TypeArgs[0].IsType && ct.TypeArgs[0].Type != nil {
		return ct.TypeArgs[0].Type
	}
	if call != nil && argIdx >= 0 && argIdx < len(call.Args) {
		return call.Args[argIdx].Type()
	}
	return nil
}

func (e *emitter) stdBitWidth(call *ir.CallExpr, ct *sema.CallTarget) int {
	if t := e.stdTypeArg(call, ct, 0); t != nil && t.BitWidth() > 0 {
		return t.BitWidth()
	}
	return 32
}

func (e *emitter) emitBytesConv(call *ir.CallExpr, ct *sema.CallTarget, name string, args []string) string {
	if name == "toBytes" {
		bw := 4
		if ct != nil && len(ct.TypeArgs) > 1 && ct.TypeArgs[1].Type != nil && ct.TypeArgs[1].Type.BitWidth() > 0 {
			bw = ct.TypeArgs[1].Type.BitWidth() / 8
		} else if len(call.Args) > 1 {
			if t := call.Args[1].Type(); t != nil && t.BitWidth() > 0 {
				bw = t.BitWidth() / 8
			}
		}
		return fmt.Sprintf("rt.karsisToBytes(%s, %s, %d, %t)", args[0], args[1], bw, call.IsBigEndian)
	}
	t, bw, signed := e.stdTypeArg(call, ct, -1), 4, false
	if t != nil {
		if t.BitWidth() > 0 {
			bw = t.BitWidth() / 8
		}
		signed = t.IsSignedInt()
	}
	if t != nil && (t.Kind == sema.I64 || t.Kind == sema.UI64) {
		return fmt.Sprintf("rt.karsisFromBytesBig(%s, %d, %t, %t)", args[0], bw, call.IsBigEndian, signed)
	}
	return fmt.Sprintf("rt.karsisFromBytes(%s, %d, %t, %t)", args[0], bw, call.IsBigEndian, signed)
}

type stdKind uint8

const (
	stdFwd stdKind = iota
	stdConst
	stdBigOrMath
	stdCheckedMath
	stdCTBitWidth
	stdCTBin
	stdCTShift
	stdBytesConv
	stdSwap
	stdSpecial
)

type stdSpec struct {
	kind  stdKind
	fn    string // runtime/JS target, op, or literal for stdConst
	alt   string // fallback JS function for stdBigOrMath / stdSwap
	arity int    // arg count prefix for stdCTBitWidth, or 1 for cond swap
}

// tsStdCalls is the single source of truth for both validation (isSupportedTSStdCall)
// and emission (emitStdCall).
var tsStdCalls = map[string]stdSpec{
	// io
	"io.read": {fn: "rt.karsisIORead"}, "io.readLine": {fn: "rt.karsisIOReadLine"},
	"io.termInfo": {fn: "rt.karsisIOTermInfo"}, "io.parseStream": {fn: "rt.karsisIOParseStream"},
	"io.copyN": {fn: "rt.karsisIOCopyN"}, "io.writeAll": {fn: "rt.karsisIOWriteAll"},
	"io.readFull": {fn: "rt.karsisIOReadFull"}, "io.readStream": {fn: "rt.karsisIOReadStream"},
	"io.flush": {kind: stdConst, fn: "0"},
	"io.print": {kind: stdSpecial}, "io.println": {kind: stdSpecial},
	"io.eprint": {kind: stdSpecial}, "io.eprintln": {kind: stdSpecial},
	"io.write": {kind: stdSpecial}, "io.ewrite": {kind: stdSpecial},
	// conv
	"conv.parseRadix": {fn: "rt.karsisConvParseRadix"}, "conv.fmt": {fn: "rt.karsisConvFmt"},
	"conv.fmtRadix": {fn: "rt.karsisConvFmtRadix"}, "conv.fmtFloat": {fn: "rt.karsisConvFmtFloat"},
	"conv.parse": {kind: stdSpecial},
	// os / net / time
	"os.argc": {fn: "rt.karsisOSArgc"}, "os.argv": {fn: "rt.karsisOSArgv"},
	"os.getenv": {fn: "rt.karsisOSGetenv"}, "os.randomBytes": {fn: "rt.karsisOSRandomBytes"},
	"os.exit":   {fn: "rt.karsisOSExit"},
	"net.ipv4":  {fn: "rt.karsisNetIpv4"},
	"time.diff": {fn: "rt.karsisTimeDiff"}, "time.sleep": {fn: "rt.karsisTimeSleep"},
	"time.now": {fn: "rt.karsisTimeNow"}, "time.unixNow": {fn: "rt.karsisTimeUnixNow"},
	"time.utcNow": {fn: "rt.karsisTimeUtcNow"},
	"time.noDeadline": {fn: "rt.karsisTimeNoDeadline"}, "time.after": {fn: "rt.karsisTimeAfter"},
	"time.cancelNone": {fn: "rt.karsisTimeCancelNone"}, "time.cancelWithDeadline": {fn: "rt.karsisTimeCancelWithDeadline"},
	"time.cancelWithFlag": {fn: "rt.karsisTimeCancelWithFlag"},
	"time.from": {kind: stdSpecial},
	"time.ns":   {kind: stdSpecial}, "time.us": {kind: stdSpecial},
	"time.ms": {kind: stdSpecial}, "time.sec": {kind: stdSpecial},
	// math
	"math.sqrt": {fn: "Math.sqrt"}, "math.abs": {kind: stdSpecial}, "math.sin": {fn: "Math.sin"},
	"math.cos": {fn: "Math.cos"}, "math.tan": {fn: "Math.tan"}, "math.atan2": {fn: "Math.atan2"},
	"math.log": {fn: "Math.log"}, "math.exp": {fn: "Math.exp"}, "math.pow": {fn: "Math.pow"},
	"math.floor": {fn: "Math.floor"}, "math.ceil": {fn: "Math.ceil"}, "math.round": {fn: "Math.round"},
	"math.isNan": {fn: "Number.isNaN"}, "math.isFinite": {fn: "Number.isFinite"},
	"math.tryToI64":   {fn: "rt.karsisMathTryToI64"},
	"math.clampToI32": {fn: "rt.karsisMathClampToI32"},
	"math.min":        {kind: stdBigOrMath, fn: "rt.karsisMinBig", alt: "Math.min"},
	"math.max":        {kind: stdBigOrMath, fn: "rt.karsisMaxBig", alt: "Math.max"},
	"math.checkedAdd": {kind: stdCheckedMath, fn: "rt.karsisMathCheckedAdd"},
	"math.checkedSub": {kind: stdCheckedMath, fn: "rt.karsisMathCheckedSub"},
	"math.checkedMul": {kind: stdCheckedMath, fn: "rt.karsisMathCheckedMul"},
	"math.isInf":      {kind: stdSpecial}, "math.clamp": {kind: stdSpecial},
	// binary
	"binary.toBytes": {kind: stdBytesConv, fn: "toBytes"}, "binary.fromBytes": {kind: stdBytesConv, fn: "fromBytes"},
	// slice
	"slice.copy": {fn: "rt.karsisSliceCopy"}, "slice.fill": {fn: "rt.karsisSliceFill"},
	"slice.splitAt": {fn: "rt.karsisSliceSplitAt"},
	"slice.eq": {fn: "rt.karsisSliceEq"}, "slice.shiftLeft": {fn: "rt.karsisSliceShiftLeft"},
	"slice.cstrLen": {fn: "rt.karsisSliceCStrLen"}, "slice.find": {fn: "rt.karsisSliceFind"},
	"slice.startsWith": {fn: "rt.karsisSliceStartsWith"}, "slice.endsWith": {fn: "rt.karsisSliceEndsWith"},
	"slice.findSub": {fn: "rt.karsisSliceFindSub"},
	"slice.swap":    {kind: stdSwap, alt: "rt.karsisSliceSwap"},
	// ct
	"ct.eq": {fn: "rt.karsisCTEq"}, "ct.isZero": {fn: "rt.karsisCTIsZero"},
	"ct.wipe": {fn: "rt.karsisCTWipe"}, "ct.selectSlice": {fn: "rt.karsisCTSelectSlice"},
	"ct.xorSlice": {fn: "rt.karsisCTXorSlice"}, "ct.declassifySlice": {fn: "rt.karsisCTDeclassifySlice"},
	"ct.cswap":       {kind: stdSwap, alt: "rt.karsisCTCSwap", arity: 1},
	"ct.rotl":        {kind: stdCTBitWidth, fn: "rt.karsisCTRotl", arity: 2},
	"ct.rotr":        {kind: stdCTBitWidth, fn: "rt.karsisCTRotr", arity: 2},
	"ct.addCarry":    {kind: stdCTBitWidth, fn: "rt.karsisCTAddCarry", arity: 3},
	"ct.subBorrow":   {kind: stdCTBitWidth, fn: "rt.karsisCTSubBorrow", arity: 3},
	"ct.wideningMul": {kind: stdCTBitWidth, fn: "rt.karsisCTWideningMul", arity: 2},
	"ct.and":         {kind: stdCTBin, fn: "&"}, "ct.or": {kind: stdCTBin, fn: "|"},
	"ct.xor": {kind: stdCTBin, fn: "^"}, "ct.wrapAdd": {kind: stdCTBin, fn: "+"},
	"ct.wrapSub": {kind: stdCTBin, fn: "-"},
	"ct.shl":     {kind: stdCTShift, fn: "shl"}, "ct.shr": {kind: stdCTShift, fn: "shr"},
	"ct.toBytes": {kind: stdBytesConv, fn: "toBytes"}, "ct.fromBytes": {kind: stdBytesConv, fn: "fromBytes"},
	"ct.select": {kind: stdSpecial}, "ct.not": {kind: stdSpecial}, "ct.wrapMul": {kind: stdSpecial},
	"ct.trunc": {kind: stdSpecial}, "ct.maskToBitset": {kind: stdSpecial},
}

func isSupportedTSStdCall(pkg, name string) bool {
	_, ok := tsStdCalls[pkg+"."+name]
	return ok
}

func (e *emitter) emitStdCall(call *ir.CallExpr, ct *sema.CallTarget, pkg, name string, args []string) string {
	key, argStr := pkg+"."+name, strings.Join(args, ", ")
	spec, ok := tsStdCalls[key]
	if !ok {
		return fmt.Sprintf("(() => { throw new Error(%q); })()", fmt.Sprintf("unimplemented stdlib function: %s", key))
	}
	switch spec.kind {
	case stdFwd:
		out := fmt.Sprintf("%s(%s)", spec.fn, argStr)
		if pkg == "math" && call.Type() != nil && call.Type().Kind == sema.Float {
			return fmt.Sprintf("Math.fround(%s)", out)
		}
		return out
	case stdConst:
		return spec.fn
	case stdBigOrMath:
		fn := spec.alt
		if isBigIntType(e.stdTypeArg(call, ct, 0)) {
			fn = spec.fn
		}
		return fmt.Sprintf("%s(%s)", fn, argStr)
	case stdCheckedMath:
		lo, hi := tsIntBounds(e.stdTypeArg(call, ct, 0))
		return fmt.Sprintf("%s(%s, %s, %s, %s)", spec.fn, args[0], args[1], lo, hi)
	case stdCTBitWidth:
		return fmt.Sprintf("%s(%s, %d)", spec.fn, strings.Join(args[:spec.arity], ", "), e.stdBitWidth(call, ct))
	case stdCTBin:
		return tsMaskInt(fmt.Sprintf("(%s) %s (%s)", args[0], spec.fn, args[1]), e.stdTypeArg(call, ct, 0))
	case stdCTShift:
		t, bw := e.stdTypeArg(call, ct, 0), uint64(64)
		if t != nil && t.BitWidth() > 0 {
			bw = uint64(t.BitWidth())
		}
		mask, op := bw-1, "<<"
		if isBigIntType(t) {
			lhs := args[0]
			if spec.fn == "shr" {
				op = ">>"
				if t.Kind == sema.UI64 || (t.Kind == sema.Bitset && t.Len <= 64) {
					lhs = fmt.Sprintf("BigInt.asUintN(64, %s)", lhs)
				}
			}
			return tsMaskIntFromBig(fmt.Sprintf("((%s) %s (BigInt(%s) & %dn))", lhs, op, args[1], mask), t)
		}
		if spec.fn == "shr" {
			op = ">>>"
		}
		return tsMaskInt(fmt.Sprintf("((%s) %s ((%s) & %d))", args[0], op, args[1], mask), t)
	case stdBytesConv:
		return e.emitBytesConv(call, ct, spec.fn, args)
	case stdSwap:
		i0, i1 := spec.arity, spec.arity+1
		if len(call.Args) == i1+1 {
			u0, ok0 := call.Args[i0].(*ir.UnaryExpr)
			u1, ok1 := call.Args[i1].(*ir.UnaryExpr)
			if ok0 && ok1 && u0.Op == syntax.AMP && u1.Op == syntax.AMP {
				var params, cargs []string
				bindLval := func(expr ir.Expr) string {
					switch ex := expr.(type) {
					case *ir.IndexExpr:
						tTmp, iTmp := e.nextTmp("swpT"), e.nextTmp("swpI")
						params = append(params, tTmp, iTmp)
						cargs = append(cargs, e.emitExpr(ex.Target), e.emitExpr(ex.Index))
						tt := ex.Target.Type()
						tgtRef := tTmp
						if tt != nil && tt.Kind == sema.Pointer && tt.Elem != nil && (tt.Elem.Kind == sema.Array || tt.Elem.Kind == sema.View) {
							tgtRef = tTmp + ".value"
							tt = tt.Elem
						}
						if tt != nil && tt.Kind == sema.View {
							return fmt.Sprintf("%s.data[%s.offset + (%s)]", tgtRef, tgtRef, iTmp)
						}
						return fmt.Sprintf("%s[%s]", tgtRef, iTmp)
					case *ir.MemberExpr:
						bTmp := e.nextTmp("swpB")
						params = append(params, bTmp)
						cargs = append(cargs, e.emitExpr(ex.Base))
						if ex.AutoDeref {
							return bTmp + ".value." + tsIdent(ex.Name)
						}
						return bTmp + "." + tsIdent(ex.Name)
					default:
						return e.emitExpr(expr)
					}
				}
				l0 := bindLval(u0.Operand)
				l1 := bindLval(u1.Operand)
				if spec.arity == 1 {
					cTmp := e.nextTmp("swpC")
					aTmp := e.nextTmp("swpA")
					bTmp := e.nextTmp("swpB")
					params = append([]string{cTmp}, params...)
					cargs = append([]string{args[0]}, cargs...)
					body := fmt.Sprintf("(() => { const %s = %s; const %s = %s; %s = %s ? %s : %s; %s = %s ? %s : %s; })()",
						aTmp, l0, bTmp, l1,
						l0, cTmp, bTmp, aTmp,
						l1, cTmp, aTmp, bTmp)
					return fmt.Sprintf("((%s) => %s)(%s)", strings.Join(params, ", "), body, strings.Join(cargs, ", "))
				}
				swap := fmt.Sprintf("([%s, %s] = [%s, %s])", l0, l1, l1, l0)
				if len(params) > 0 {
					swap = fmt.Sprintf("((%s) => %s)(%s)", strings.Join(params, ", "), swap, strings.Join(cargs, ", "))
				}
				return swap
			}
		}
		return fmt.Sprintf("%s(%s)", spec.alt, argStr)
	}
	switch key {
	case "io.print", "io.println", "io.eprint", "io.eprintln":
		return fmt.Sprintf("rt.karsisPrint(%s, %t, %t)", argStr, strings.HasSuffix(name, "ln"), name[0] == 'e')
	case "io.write", "io.ewrite":
		return fmt.Sprintf("rt.karsisIOWrite(%s, %t)", argStr, name[0] == 'e')
	case "conv.parse":
		t := e.stdTypeArg(call, ct, -1)
		isBool, isFloat, isBig := t != nil && t.Kind == sema.Bool, t != nil && t.IsFloat(), t != nil && (t.Kind == sema.I64 || t.Kind == sema.UI64)
		if t != nil && t.IsInteger() {
			lo, hi := tsIntBounds(t)
			return fmt.Sprintf("rt.karsisConvParse(%s, %t, %t, %t, %s, %s)", argStr, isBool, isFloat, isBig, lo, hi)
		}
		if t != nil && t.Kind == sema.Float {
			return fmt.Sprintf("rt.karsisConvParse(%s, %t, %t, %t, -3.4028234663852886e+38, 3.4028234663852886e+38)", argStr, isBool, isFloat, isBig)
		}
		return fmt.Sprintf("rt.karsisConvParse(%s, %t, %t, %t)", argStr, isBool, isFloat, isBig)
	case "time.from":
		unit := "1"
		if ct != nil && len(ct.TypeArgs) > 0 && ct.TypeArgs[0].HasInt && ct.TypeArgs[0].IntVal != nil {
			unit = ct.TypeArgs[0].IntVal.String()
		}
		return fmt.Sprintf("rt.karsisTimeFrom(%s, %sn)", argStr, unit)
	case "time.ns":
		return fmt.Sprintf("rt.karsisTimeFrom(%s, 1n)", argStr)
	case "time.us":
		return fmt.Sprintf("rt.karsisTimeFrom(%s, 1000n)", argStr)
	case "time.ms":
		return fmt.Sprintf("rt.karsisTimeFrom(%s, 1000000n)", argStr)
	case "time.sec":
		return fmt.Sprintf("rt.karsisTimeFrom(%s, 1000000000n)", argStr)
	case "math.isInf":
		return fmt.Sprintf("(!Number.isFinite(%s) && !Number.isNaN(%s))", args[0], args[0])
	case "math.abs":
		t := e.stdTypeArg(call, ct, 0)
		if isBigIntType(t) {
			return fmt.Sprintf("rt.karsisAbsBig(%s)", args[0])
		}
		if t != nil && t.IsSignedInt() {
			lo, _ := tsIntBounds(t)
			return fmt.Sprintf("rt.karsisAbsInt(%s, %s)", args[0], lo)
		}
		return fmt.Sprintf("Math.abs(%s)", args[0])
	case "math.clamp":
		t := e.stdTypeArg(call, ct, 0)
		if isBigIntType(t) {
			return fmt.Sprintf("rt.karsisClampBig(%s, %s, %s)", args[0], args[1], args[2])
		}
		if t != nil && t.IsFloat() {
			out := fmt.Sprintf("rt.karsisFClamp(%s, %s, %s)", args[0], args[1], args[2])
			if call.Type() != nil && call.Type().Kind == sema.Float {
				return fmt.Sprintf("Math.fround(%s)", out)
			}
			return out
		}
		out := fmt.Sprintf("Math.min(Math.max(%s, %s), %s)", args[0], args[1], args[2])
		return out
	case "ct.select":
		return fmt.Sprintf("(%s ? %s : %s)", args[0], args[1], args[2])
	case "ct.not":
		return tsMaskInt(fmt.Sprintf("~(%s)", args[0]), e.stdTypeArg(call, ct, 0))
	case "ct.wrapMul":
		t := e.stdTypeArg(call, ct, 0)
		if t != nil && (t.Kind == sema.I64 || t.Kind == sema.UI64) {
			return tsMaskInt(fmt.Sprintf("(%s) * (%s)", args[0], args[1]), t)
		}
		return tsMaskInt(fmt.Sprintf("Math.imul(%s, %s)", args[0], args[1]), t)
	case "ct.trunc":
		var srcT *sema.Type
		if len(call.Args) > 0 {
			srcT = call.Args[0].Type()
		}
		return emitConversion(args[0], srcT, e.stdTypeArg(call, ct, -1))
	case "ct.maskToBitset":
		n := int64(32)
		if ct != nil && len(ct.TypeArgs) > 0 && ct.TypeArgs[0].HasInt && ct.TypeArgs[0].IntVal != nil {
			n = ct.TypeArgs[0].IntVal.Int64()
		}
		if n > 64 {
			return fmt.Sprintf("(BigInt.asUintN(64, BigInt(%s)) & ((1n << %dn) - 1n))", args[0], n)
		}
		if n > 32 {
			return fmt.Sprintf("(BigInt(%s) & ((1n << %dn) - 1n))", args[0], n)
		}
		if n == 32 {
			return fmt.Sprintf("(Number(%s) >>> 0)", args[0])
		}
		return fmt.Sprintf("((Number(%s) & ((1 << %d) - 1)) >>> 0)", args[0], n)
	}
	return fmt.Sprintf("(() => { throw new Error(%q); })()", fmt.Sprintf("unimplemented stdlib function: %s", key))
}

func intMaskSpec(t *sema.Type) (bits int, signed, big bool) {
	if t == nil {
		return 32, false, false
	}
	switch t.Kind {
	case sema.I8:
		return 8, true, false
	case sema.UI8, sema.Char:
		return 8, false, false
	case sema.I16:
		return 16, true, false
	case sema.UI16:
		return 16, false, false
	case sema.I32:
		return 32, true, false
	case sema.I64:
		return 64, true, true
	case sema.UI64:
		return 64, false, true
	case sema.Bitset:
		return int(t.Len), false, t.Len > 32
	default:
		return 32, false, false
	}
}

func bigIntMask(bits int, signed bool, expr string) string {
	fn := "asUintN"
	if signed {
		fn = "asIntN"
	}
	return fmt.Sprintf("BigInt.%s(%d, %s)", fn, bits, expr)
}

func tsMaskIntFromBig(expr string, t *sema.Type) string {
	bits, signed, big := intMaskSpec(t)
	wrapped := bigIntMask(bits, signed, expr)
	if big {
		return wrapped
	}
	return "Number(" + wrapped + ")"
}

func stripOuterParens(s string) string {
	for len(s) >= 2 && s[0] == '(' && s[len(s)-1] == ')' {
		depth := 0
		ok := true
		for i := 0; i < len(s)-1; i++ {
			switch s[i] {
			case '(':
				depth++
			case ')':
				depth--
				if depth == 0 {
					ok = false
				}
			}
			if !ok {
				break
			}
		}
		if !ok {
			break
		}
		s = s[1 : len(s)-1]
	}
	return s
}

func tsMaskInt(expr string, t *sema.Type) string {
	bits, signed, big := intMaskSpec(t)
	if big {
		return bigIntMask(bits, signed, expr)
	}
	inner := stripOuterParens(expr)
	if signed {
		if bits == 32 {
			return fmt.Sprintf("((%s) | 0)", inner)
		}
		shift := 32 - bits
		return fmt.Sprintf("(((%s) << %d) >> %d)", inner, shift, shift)
	}
	if bits >= 32 {
		return fmt.Sprintf("((%s) >>> 0)", inner)
	}
	mask := (uint32(1) << bits) - 1
	if bits == 8 || bits == 16 {
		return fmt.Sprintf("((%s) & 0x%x)", inner, mask)
	}
	return fmt.Sprintf("(((%s) & 0x%x) >>> 0)", inner, mask)
}
