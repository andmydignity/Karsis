package sema

import (
	"math"
	"math/big"
	"strconv"
	"strings"

	"karsis/syntax"
)

func (c *Checker) checkExpr(e syntax.Expr, sc *scope, hint *Type, typeEnv map[string]GenArg) *Type {
	ts := c.checkExprMulti(e, sc, hint, typeEnv)
	if len(ts) == 0 {
		return TInvalid
	}
	if len(ts) > 1 {
		c.err(e.GetPos(), "multi-value expression returning %d values cannot be used in a single-value context", len(ts))
	}
	return ts[0]
}

func (c *Checker) checkExprMulti(e syntax.Expr, sc *scope, hint *Type, typeEnv map[string]GenArg) []*Type {
	if e == nil {
		return []*Type{TInvalid}
	}
	var res []*Type
	switch ex := e.(type) {
	case *syntax.IntLitExpr:
		res = c.checkIntLit(ex, hint)
	case *syntax.FloatLitExpr:
		res = c.checkFloatLit(ex, hint)
	case *syntax.CharLitExpr:
		res = []*Type{TChar}
	case *syntax.StringLitExpr:
		n := uint64(len(unquoteString(ex.Lexeme))) + 1
		res = []*Type{{Kind: UntypedString, StrLen: n}}
	case *syntax.BoolLitExpr:
		if hint != nil && hint.IsSecret && hint.Kind == Bool {
			res = []*Type{hint}
		} else {
			res = []*Type{TBool}
		}
	case *syntax.NilExpr:
		if hint != nil && hint.Kind == Nullable {
			res = []*Type{hint}
		} else {
			res = []*Type{TNil}
		}
	case *syntax.ThisExpr:
		if b := sc.lookup("this"); b != nil {
			b.Used = true
			res = []*Type{b.Type}
		} else {
			c.err(ex.Pos, "'this' used outside method or constructor")
			res = []*Type{TInvalid}
		}
	case *syntax.IdentExpr:
		res = c.checkIdentExpr(ex, sc, typeEnv)
	case *syntax.TypeBoundExpr:
		if ex.Bound != "min" && ex.Bound != "max" {
			c.err(ex.Pos, "type bound must be 'min' or 'max', got %q", ex.Bound)
		}
		t := fundamentalKindToType(ex.Kind)
		if t.Kind != Invalid && !t.IsInteger() {
			c.err(ex.Pos, "type bound .%s is only defined for integer types, got %s", ex.Bound, t)
		}
		res = []*Type{t}
	case *syntax.SizeAlignExpr:
		st := c.resolveType(ex.Type, sc, typeEnv)
		switch st.Kind {
		case Void, Box, Pointer, View, Vec, Slot, Stream, Interface:
			c.err(ex.Pos, "%s cannot be applied to %s type", ex.Op, st)
		}
		res = []*Type{TSizeT}
	case *syntax.DeclassifyExpr:
		t := c.checkExpr(ex.Expr, sc, nil, typeEnv)
		if !t.IsSecret && !(t.Kind == Array && t.Elem.IsSecret) {
			c.err(ex.Pos, "declassify expects a secret expression, got %s", t)
		}
		if t.Kind == Array {
			res = []*Type{MakeArray(StripSecret(t.Elem), t.Len)}
		} else {
			res = []*Type{StripSecret(t)}
		}
	case *syntax.TryExpr:
		res = c.checkTryExpr(ex, sc, typeEnv)
	case *syntax.ConversionExpr:
		res = c.checkConversionExpr(ex, sc, typeEnv)
	case *syntax.CompositeLitExpr:
		res = c.checkCompositeLit(ex, sc, typeEnv)
	case *syntax.UnaryExpr:
		res = c.checkUnaryExpr(ex, sc, hint, typeEnv)
	case *syntax.BinaryExpr:
		res = c.checkBinaryExpr(ex, sc, hint, typeEnv)
	case *syntax.ChainedCmpExpr:
		res = c.checkChainedCmpExpr(ex, sc, typeEnv)
	case *syntax.IndexExpr:
		res = c.checkIndexExpr(ex, sc, typeEnv)
	case *syntax.SliceExpr:
		res = c.checkSliceExpr(ex, sc, typeEnv)
	case *syntax.MemberExpr:
		res = c.checkMember(ex, sc, typeEnv)
	case *syntax.CallExpr:
		res = c.checkCall(ex, sc, typeEnv)
	default:
		res = []*Type{TInvalid}
	}

	if len(res) > 0 {
		c.prog.ExprTypes[e] = res[0]
	}
	return res
}

func (c *Checker) checkIntLit(ex *syntax.IntLitExpr, hint *Type) []*Type {
	effHint := hint
	if effHint != nil && effHint.Kind == Nullable && effHint.Elem != nil {
		effHint = effHint.Elem
	}
	if effHint != nil && (effHint.IsInteger() || effHint.IsFloat()) {
		if effHint.IsInteger() {
			if v := parseIntLiteral(ex.Lexeme); v != nil && !effHint.FitsInt(v) {
				c.err(ex.Pos, "integer literal %s overflows type %s", ex.Lexeme, effHint)
			}
		}
		return []*Type{effHint}
	}
	return []*Type{{Kind: UntypedInt}}
}

func (c *Checker) checkFloatLit(ex *syntax.FloatLitExpr, hint *Type) []*Type {
	s := strings.TrimRight(ex.Lexeme, "fF")
	fv, parseErr := strconv.ParseFloat(s, 64)
	if ex.IsFloat {
		if parseErr != nil || math.IsNaN(fv) || math.IsInf(fv, 0) || math.Abs(fv) > math.MaxFloat32 {
			c.err(ex.Pos, "float literal %s overflows finite IEEE 754 float range", ex.Lexeme)
		}
		return []*Type{TFloat}
	}
	if hint != nil && hint.IsFloat() {
		if parseErr != nil || math.IsNaN(fv) || math.IsInf(fv, 0) || (hint.Kind == Float && math.Abs(fv) > math.MaxFloat32) {
			c.err(ex.Pos, "float literal %s overflows finite IEEE 754 %s range", ex.Lexeme, hint)
		}
		return []*Type{hint}
	}
	return []*Type{{Kind: UntypedFloat}}
}

func (c *Checker) checkIdentExpr(ex *syntax.IdentExpr, sc *scope, typeEnv map[string]GenArg) []*Type {
	if ex.Name == "_" {
		return []*Type{TVoid}
	}
	if b := sc.lookup(ex.Name); b != nil {
		b.Used = true
		if b.Type != nil && b.Type.Kind == Stream && b.Moved {
			c.err(ex.Pos, "use of moved stream %q", ex.Name)
		}
		return []*Type{b.Type}
	}
	if gi, ok := c.globalCache[ex.Name]; ok {
		return []*Type{gi.Type}
	}
	if ga, ok := typeEnv[ex.Name]; ok && !ga.IsType {
		if ga.HasInt {
			return []*Type{TSizeT}
		}
		if ga.HasB {
			return []*Type{TBool}
		}
		return []*Type{ga.EnumT}
	}
	c.err(ex.Pos, "undefined identifier %q", ex.Name)
	return []*Type{TInvalid}
}

func (c *Checker) checkTryExpr(ex *syntax.TryExpr, sc *scope, typeEnv map[string]GenArg) []*Type {
	if sc.isDefer {
		c.err(ex.Pos, "'try' is prohibited inside defer")
		return []*Type{TInvalid}
	}
	if c.inContract || c.inConstRequire {
		c.err(ex.Pos, "'try' is prohibited inside contracts and invariants")
		return []*Type{TInvalid}
	}
	if c.noTryReason != "" {
		c.err(ex.Pos, "'try' is prohibited inside %s", c.noTryReason)
		return []*Type{TInvalid}
	}
	ts := c.checkExprMulti(ex.Expr, sc, nil, typeEnv)
	if len(ts) == 0 {
		return []*Type{TInvalid}
	}
	errT := ts[len(ts)-1]
	if errT == nil || errT.Kind == Invalid {
		return []*Type{TInvalid}
	}
	hasOK := false
	if errT.Kind == Enum && errT.EnumInfo != nil {
		for _, m := range errT.EnumInfo.Members {
			if m.Name == "OK" {
				hasOK = true
				break
			}
		}
	}
	if !hasOK {
		c.err(ex.Pos, "'try' requires expression whose last return type is an error enum with an OK enumerator, got %s", errT)
		return []*Type{TInvalid}
	}
	var fnRets []ReturnInfo
	if sc.fn != nil {
		fnRets = sc.fn.Returns
	} else if sc.method != nil {
		fnRets = sc.method.Returns
	}
	if len(fnRets) == 0 || !Equal(StripImmut(errT), StripImmut(fnRets[len(fnRets)-1].Type)) {
		var got string
		if len(fnRets) == 0 {
			got = "void"
		} else {
			got = fnRets[len(fnRets)-1].Type.String()
		}
		c.err(ex.Pos, "'try' error type %s does not match enclosing function return error type %s", errT, got)
		return []*Type{TInvalid}
	}
	if c.vraState != nil && !c.vraState.Bot {
		saved := c.vraState.Clone()
		c.checkScopeDefers(sc, nil, fnRets, typeEnv, false, false, true, true)
		var contracts []syntax.ContractClause
		if sc.fn != nil && sc.fn.Decl != nil {
			contracts = sc.fn.Decl.Body.Contracts
		} else if sc.method != nil && sc.method.Decl != nil {
			contracts = sc.method.Decl.Body.Contracts
		}
		for _, cc := range contracts {
			if cc.Kind == syntax.ENSURE {
				for _, cl := range cc.Clauses {
					c.vraCheckContract(ex.Pos, cl, "ensure postcondition on try error return")
				}
			}
		}
		c.vraState = saved
	}
	if len(ts) == 1 {
		return []*Type{TVoid}
	}
	return ts[:len(ts)-1]
}

func (c *Checker) checkConversionExpr(ex *syntax.ConversionExpr, sc *scope, typeEnv map[string]GenArg) []*Type {
	if ex.IsSecret && ex.Type == nil {
		// secret(expr)
		src := c.checkExpr(ex.Expr, sc, nil, typeEnv)
		if src.IsSecret {
			c.err(ex.Pos, "secret(...) cannot wrap already-secret expression %s", src)
			return []*Type{src}
		}
		if src.IsSecretEligible() {
			return []*Type{MakeSecret(src)}
		}
		if (src.Kind == Array || src.Kind == View) && src.Elem.IsSecretEligible() {
			if src.Kind == Array && !isLvalueExpr(ex.Expr) {
				c.err(ex.Pos, "secret(...) cannot wrap rvalue array %s outside call argument", src)
				return []*Type{TInvalid}
			}
			return []*Type{MakeView(MakeSecret(src.Elem), true)}
		}
		c.err(ex.Pos, "type %s is not eligible for secret(...)", src)
		return []*Type{TInvalid}
	}
	dst := c.resolveType(ex.Type, sc, typeEnv)
	if ex.IsSecret {
		if !dst.IsSecretEligible() {
			c.err(ex.Pos, "type %s is not eligible for secret conversion", dst)
			return []*Type{TInvalid}
		}
		dst = MakeSecret(dst)
	}
	// Check if this is actually a 1-arg struct constructor call
	if dst.Kind == Struct && dst.StructInfo != nil && dst.StructInfo.HasCtor {
		var ctorParams []ParamInfo
		var ctorContracts []syntax.ContractClause
		var ctorEnv map[string]GenArg
		if si, ok := c.structCache[dst.Canonical()]; ok && si != nil {
			ctorEnv = si.TypeEnv
			c.addCallEdge(si.CName + "_ctor")
			ctorParams, ctorContracts = c.ctorSig(si)
		}
		var hint *Type
		if len(ctorParams) == 1 {
			hint = ctorParams[0].Type
		}
		src := c.checkExpr(ex.Expr, sc, hint, typeEnv)
		if len(ctorParams) != 1 {
			c.err(ex.Pos, "%s constructor expects %d argument(s), got 1", dst, len(ctorParams))
		} else {
			if !c.assignableExpr(ex.Expr, src, ctorParams[0].Type) {
				c.err(ex.Expr.GetPos(), "cannot pass %s as constructor parameter %q (%s) of %s", src, ctorParams[0].Name, ctorParams[0].Type, dst)
			}
			c.checkNoAliasing(ex.Pos, dst.Name, []syntax.CallArg{{Expr: ex.Expr}}, ctorParams, nil, false, sc)
			c.checkArgMoveAndIterLock(ex.Expr, ctorParams[0].Type, sc)
			c.widenMutableBorrows(ctorParams, []syntax.CallArg{{Expr: ex.Expr}}, sc)
		}
		if len(ctorContracts) > 0 {
			c.checkCallRequires(ex.Pos, ctorContracts, ctorParams, []syntax.CallArg{{Expr: ex.Expr}}, ctorEnv)
		}
		return []*Type{dst}
	}
	src := c.checkExpr(ex.Expr, sc, nil, typeEnv)
	if src.Kind != Invalid && dst.Kind != Invalid && ((src.Kind == Enum && dst.Kind != Enum) || (dst.Kind == Enum && src.Kind != Enum)) {
		c.err(ex.Pos, "cannot cast between enum and non-enum types: %s to %s", src, dst)
	}
	if dst.IsInteger() && (src.IsFloat() || src.Kind == UntypedFloat) {
		c.err(ex.Pos, "direct cast from floating-point type %s to integer type %s is prohibited", src, dst)
	}
	if src.IsSecret && !dst.IsSecret {
		if dst.IsSecretEligible() {
			dst = MakeSecret(dst)
		} else {
			c.err(ex.Pos, "cannot propagate secret qualifier to non-secret-eligible type %s", dst)
		}
	}
	if src.Kind == Nullable && dst.Kind != Nullable {
		if src.Elem != nil && !Equal(StripImmut(StripSecret(dst)), StripImmut(StripSecret(src.Elem))) {
			c.err(ex.Pos, "nullable unwrap cast from %s must target inner type %s, got %s", src, src.Elem, dst)
		} else if src.Elem != nil && src.Elem.IsImmut && !dst.IsImmut && (dst.Kind == View || dst.Kind == Pointer) {
			c.err(ex.Pos, "nullable unwrap cast cannot strip immut from %s to %s", src, dst)
		}
		if c.prog.Opts.VRACheck && c.vraState != nil && !c.vraState.Bot {
			if id, ok := ex.Expr.(*syntax.IdentExpr); ok {
				if vs, ok := c.vraState.Vars[id.Name]; !ok || !vs.NotNil {
					c.err(ex.Pos, "VRA: explicit unwrap of nullable %s to %s requires proving %s != NIL)", src, dst, id.Name)
				}
			} else {
				c.err(ex.Pos, "VRA: explicit unwrap of nullable %s to %s requires proving expression != NIL)", src, dst)
			}
		}
	}
	// Zero-copy view[char]/view[ui8] preserves immut; reject other view[A] -> view[B] casts
	if dst.Kind == View && src.Kind == View {
		se := StripImmut(src.Elem)
		de := StripImmut(dst.Elem)
		sameElem := Equal(se, de)
		charByte := se.IsSecret == de.IsSecret && ((se.Kind == Char && de.Kind == UI8) || (se.Kind == UI8 && de.Kind == Char))
		if se.IsSecret && !de.IsSecret {
			c.err(ex.Pos, "cannot strip secret qualifier in view cast from %s to %s", src, dst)
		} else if !sameElem && !charByte {
			c.err(ex.Pos, "cannot cast %s to %s; view casts are only permitted between char and u8", src, dst)
		}
		dst = WithImmut(dst, src.IsImmut)
	} else {
		c.vraCheckCast(ex.Pos, ex.Expr, dst)
	}
	return []*Type{dst}
}

func (c *Checker) checkCompositeLit(ex *syntax.CompositeLitExpr, sc *scope, typeEnv map[string]GenArg) []*Type {
	t := c.resolveType(ex.Type, sc, typeEnv)
	switch t.Kind {
	case Array:
		c.checkArrayCompositeLit(ex, t, sc, typeEnv)
	case Bitset:
		if len(ex.Elems) > 0 {
			c.err(ex.Pos, "non-empty bitset composite literal %s is prohibited", t)
		}
	case Nullable:
		if len(ex.Elems) > 0 {
			c.err(ex.Pos, "non-empty nullable composite literal %s is prohibited)", t)
		}
	case Vec:
		if !c.prog.Opts.IsKarex {
			c.err(ex.Pos, "vec[T] is only allowed in .krx Karex mode")
		}
		for _, el := range ex.Elems {
			if _, isRange := el.(*syntax.RangeExpr); isRange {
				c.err(el.GetPos(), "range initializer is not permitted in vec[T] composite literal")
				continue
			}
			et := c.checkExpr(el, sc, t.Elem, typeEnv)
			if t.Elem != nil && !c.assignableExpr(el, et, t.Elem) {
				c.err(el.GetPos(), "cannot use %s as vec element type %s", et, t.Elem)
			}
		}
	case Slot:
		if !c.prog.Opts.IsKarex {
			c.err(ex.Pos, "slot[T] is only allowed in .krx Karex mode")
		}
		if len(ex.Elems) > 0 {
			c.err(ex.Pos, "slot[T]{} literal must be empty")
		}
	case Enum:
		if t.EnumInfo != nil && len(ex.Elems) == 0 && !enumHasZero(t.EnumInfo) {
			c.err(ex.Pos, "cannot zero-initialize enum %s with composite literal; it has no enumerator with value 0", t)
		}
	case Struct, Box:
		if t.StructInfo != nil {
			c.checkStructOrBoxCompositeLit(ex, t, sc, typeEnv)
		}
	}
	return []*Type{t}
}

func (c *Checker) checkArrayCompositeLit(ex *syntax.CompositeLitExpr, t *Type, sc *scope, typeEnv map[string]GenArg) {
	if len(ex.Elems) == 0 && t.Elem != nil && t.Elem.Kind == Enum && t.Elem.EnumInfo != nil {
		if !enumHasZero(t.Elem.EnumInfo) {
			c.err(ex.Pos, "cannot zero-initialize enum array element %s with composite literal; it has no enumerator with value 0", t.Elem)
		}
	}
	if len(ex.Elems) == 0 && t.Elem != nil && (t.Elem.Kind == Struct || t.Elem.Kind == Box) && t.Elem.StructInfo != nil {
		if t.Elem.StructInfo.HasCtor {
			c.err(ex.Pos, "cannot default-construct array element %s with composite literal; it declares a constructor", t.Elem)
		} else {
			if t.Elem.PkgPath != c.prog.PkgPath {
				for _, f := range t.Elem.StructInfo.Fields {
					if f.IsPrivate {
						c.err(ex.Pos, "cannot default-construct array element %s outside its defining package; it has private field %q", t.Elem, f.Name)
						break
					}
				}
			}
			zeroVS := VarState{Iv: ConstInterval(big.NewInt(0))}
			for _, f := range t.Elem.StructInfo.Fields {
				if f.HasInv {
					c.checkFieldInvariantVS(ex.Pos, t.Elem.StructInfo, f.Name, zeroVS)
				}
			}
		}
	}
	if len(ex.Elems) == 1 {
		if r, ok := ex.Elems[0].(*syntax.RangeExpr); ok {
			loT := c.checkExpr(r.Low, sc, t.Elem, typeEnv)
			hiT := c.checkExpr(r.High, sc, t.Elem, typeEnv)
			if t.Elem != nil && !c.assignableExpr(r.Low, loT, t.Elem) {
				c.err(r.Low.GetPos(), "cannot use %s as array element type %s", loT, t.Elem)
			}
			if t.Elem != nil && !c.assignableExpr(r.High, hiT, t.Elem) {
				c.err(r.High.GetPos(), "cannot use %s as array element type %s", hiT, t.Elem)
			}
			loCV := c.evalConst(r.Low, sc, typeEnv)
			hiCV := c.evalConst(r.High, sc, typeEnv)
			if loCV == nil || hiCV == nil {
				c.err(r.Pos, "array range initializer bounds must be compile-time constants")
			} else if loCV.IntVal != nil && hiCV.IntVal != nil {
				diff := new(big.Int).Sub(hiCV.IntVal, loCV.IntVal)
				if diff.Sign() < 0 {
					diff.Neg(diff)
				}
				span := new(big.Int).Add(diff, big.NewInt(1))
				if !span.IsUint64() || span.Uint64() != t.Len {
					c.err(r.Pos, "array range initializer produces %s element(s), expected %d", span.String(), t.Len)
				}
			}
		} else {
			et := c.checkExpr(ex.Elems[0], sc, t.Elem, typeEnv)
			if t.Elem != nil && !c.assignableExpr(ex.Elems[0], et, t.Elem) {
				c.err(ex.Elems[0].GetPos(), "cannot use %s as array element type %s", et, t.Elem)
			}
			if t.Len != 1 {
				c.err(ex.Pos, "array literal for %s has 1 element, expected %d", t, t.Len)
			}
		}
		return
	}
	for _, el := range ex.Elems {
		if _, isRange := el.(*syntax.RangeExpr); isRange {
			c.err(el.GetPos(), "range initializer cannot be combined with additional elements in array composite literal")
		}
		et := c.checkExpr(el, sc, t.Elem, typeEnv)
		if t.Elem != nil && !c.assignableExpr(el, et, t.Elem) {
			c.err(el.GetPos(), "cannot use %s as array element type %s", et, t.Elem)
		}
	}
	if len(ex.Elems) > 0 && uint64(len(ex.Elems)) != t.Len {
		c.err(ex.Pos, "array literal for %s has %d element(s), expected %d", t, len(ex.Elems), t.Len)
	}
}

func (c *Checker) checkStructOrBoxCompositeLit(ex *syntax.CompositeLitExpr, t *Type, sc *scope, typeEnv map[string]GenArg) {
	if t.StructInfo.HasCtor {
		c.err(ex.Pos, "cannot construct %s with composite literal; it declares a constructor", t)
	} else {
		if t.PkgPath != c.prog.PkgPath {
			for _, f := range t.StructInfo.Fields {
				if f.IsPrivate {
					c.err(ex.Pos, "cannot construct %s with composite literal outside its defining package; it has private field %q", t, f.Name)
					break
				}
			}
		}
		if len(ex.Elems) == 0 {
			zeroVS := VarState{Iv: ConstInterval(big.NewInt(0))}
			for _, f := range t.StructInfo.Fields {
				if f.HasInv {
					c.checkFieldInvariantVS(ex.Pos, t.StructInfo, f.Name, zeroVS)
				}
			}
		}
	}
	if len(ex.Elems) == 0 && t.Kind == Box {
		for _, f := range t.StructInfo.Fields {
			if ft, fname, has := findUninitBoxRef(f.Type, f.Name); has {
				c.err(ex.Pos, "cannot default-construct box %s with uninitialized %s field %q", t, ft, fname)
			}
		}
	}
	if len(ex.Elems) > len(t.StructInfo.Fields) {
		c.err(ex.Pos, "too many elements in composite literal for %s (expected at most %d, got %d)", t, len(t.StructInfo.Fields), len(ex.Elems))
	} else if len(ex.Elems) > 0 && len(ex.Elems) < len(t.StructInfo.Fields) {
		c.err(ex.Pos, "too few elements in composite literal for %s (expected %d, got %d)", t, len(t.StructInfo.Fields), len(ex.Elems))
	}
	var boxRefs []borrowRef
	for i, el := range ex.Elems {
		var ft *Type
		var sf *StructField
		if i < len(t.StructInfo.Fields) {
			sf = &t.StructInfo.Fields[i]
			ft = sf.Type
		}
		prevInBox := c.inBoxField
		if t.Kind == Box {
			c.inBoxField = true
		}
		et := c.checkExpr(el, sc, ft, typeEnv)
		c.inBoxField = prevInBox
		if ft != nil && !c.assignableExpr(el, et, ft) {
			c.err(el.GetPos(), "cannot use %s as field type %s in %s literal", et, ft, t)
		}
		if sf != nil && sf.HasInv {
			c.vraCheckFieldInvariantWrite(el.GetPos(), t.StructInfo, sf.Name, el)
		}
		if t.Kind == Box && ft != nil {
			isBoxArr := ft.Kind == Array && ft.Elem != nil && ft.Elem.Kind == Box
			if ft.Kind == Box || ft.Kind == Vec || ft.Kind == Slot || isBoxArr {
				if id, isIdent := el.(*syntax.IdentExpr); isIdent {
					c.err(el.GetPos(), "cannot copy existing variable %q into box field %q of type %s", id.Name, sf.Name, ft)
				} else if me, isMem := el.(*syntax.MemberExpr); isMem {
					c.err(el.GetPos(), "cannot copy existing field %q into box field %q of type %s", me.Name, sf.Name, ft)
				}
			}
			if isBoxBorrowField(ft) {
				walkBoxLitBorrows(el, ft, t.IsImmut, func(expr syntax.Expr, _ *Type, isMut bool) {
					if ref, ok := c.extractBorrowRef(expr, sc); ok {
						ref.isMut = isMut
						ref.pos = expr.GetPos()
						boxRefs = append(boxRefs, ref)
					}
				})
			}
		}
	}
	if t.Kind == Box && len(boxRefs) > 1 {
		for i := 0; i < len(boxRefs); i++ {
			for j := i + 1; j < len(boxRefs); j++ {
				if (boxRefs[i].isMut || boxRefs[j].isMut) && c.borrowsOverlap(boxRefs[i], boxRefs[j]) {
					c.err(ex.Pos, "aliasing violation in box %s literal: fields %d and %d overlap on %q", t, i, j, boxRefs[i].root)
				}
			}
		}
	}
}

func (c *Checker) checkUnaryExpr(ex *syntax.UnaryExpr, sc *scope, hint *Type, typeEnv map[string]GenArg) []*Type {
	if ex.Op == syntax.MINUS {
		if lit, ok := ex.Operand.(*syntax.IntLitExpr); ok && hint != nil && hint.IsInteger() {
			if isSecretOrPtrSecret(hint) {
				c.err(ex.Pos, "unary '-' on secret type is prohibited")
			}
			if hint.IsUnsignedInt() {
				c.err(ex.Pos, "unary '-' on unsigned integer type %s is prohibited", hint)
			} else if v := parseIntLiteral(lit.Lexeme); v != nil {
				neg := new(big.Int).Neg(v)
				if !hint.FitsInt(neg) {
					c.err(ex.Pos, "integer literal -%s overflows type %s", lit.Lexeme, hint)
				}
			}
			c.prog.ExprTypes[lit] = hint
			return []*Type{hint}
		}
	}
	opT := c.checkExpr(ex.Operand, sc, hint, typeEnv)
	if ex.Op != syntax.AMP {
		opT = c.narrowNotNil(ex.Operand, opT)
	}
	switch ex.Op {
	case syntax.AMP:
		return c.checkAddressOf(ex, opT, sc)
	case syntax.BANG:
		if opT.Kind != Invalid && opT.Kind != Bool {
			c.err(ex.Pos, "logical '!' requires a bool operand, got %s", opT)
		}
		return []*Type{boolResultType(opT.IsSecret)}
	case syntax.MINUS:
		if isSecretOrPtrSecret(opT) {
			c.err(ex.Pos, "unary '-' on secret type is prohibited")
		}
		if opT.IsUnsignedInt() {
			c.err(ex.Pos, "unary '-' on unsigned integer type %s is prohibited", opT)
		}
		c.vraCheckUnary(ex, opT)
		return []*Type{opT}
	case syntax.PLUS:
		if opT.Kind != Invalid && opT.Kind != UntypedInt && opT.Kind != UntypedFloat && !opT.IsNumeric() {
			c.err(ex.Pos, "unary '+' requires a numeric operand, got %s", opT)
		}
		return []*Type{opT}
	case syntax.TILDE:
		if opT.Kind != Invalid && opT.Kind != Bitset {
			c.err(ex.Pos, "bitwise complement '~' is prohibited on type %s; permitted only on bitset[N]", opT)
		}
		return []*Type{opT}
	default:
		return []*Type{opT}
	}
}

func (c *Checker) checkAddressOf(ex *syntax.UnaryExpr, opT *Type, sc *scope) []*Type {
	isImmutPtr := opT.IsImmut
	switch op := ex.Operand.(type) {
	case *syntax.IdentExpr:
		if b := sc.lookup(op.Name); b != nil && (b.IsConst || b.IsImmut) {
			isImmutPtr = true
		} else if _, ok := c.globalCache[op.Name]; ok {
			isImmutPtr = true
		}
	case *syntax.MemberExpr:
		if c.isVecOrSlotElem(op.Target) {
			c.err(ex.Pos, "cannot take address of field of vec/slot element")
		} else if c.isTiledElem(op.Target) {
			c.err(ex.Pos, "cannot take address of field of tiled element")
		}
		if c.rootIsConstOrImmut(op.Target, sc) {
			isImmutPtr = true
		}
		if tt := c.prog.ExprTypes[op.Target]; tt != nil {
			base := derefPtr(tt)
			if base.IsImmut {
				isImmutPtr = true
			}
			if (base.Kind == Struct || base.Kind == Box) && base.StructInfo != nil {
				for _, f := range base.StructInfo.Fields {
					if f.Name == op.Name && f.IsPrivate && f.HasInv {
						isImmutPtr = true
						break
					}
				}
			}
		}
	case *syntax.IndexExpr:
		if c.rootIsConstOrImmut(op.Target, sc) {
			isImmutPtr = true
		}
		if tt := c.prog.ExprTypes[op.Target]; tt != nil {
			if tt.IsImmut {
				isImmutPtr = true
			}
			if tt.Kind == Bitset || tt.Kind == Vec || tt.Kind == Slot || tt.Tiled {
				c.err(ex.Pos, "cannot take address of element of %s", tt)
			}
		}
		if c.isTiledElem(op.Target) {
			c.err(ex.Pos, "cannot take address of element or field of tiled element")
		}
		if c.isVecOrSlotElem(op.Target) {
			c.err(ex.Pos, "cannot take address of element or field of vec/slot element")
		}
		if c.isPrivateInvField(op.Target) {
			isImmutPtr = true
		}
	case *syntax.ThisExpr:
		if sc.method != nil && sc.method.Owner != nil && sc.method.Owner.Type.Kind == Box {
			c.err(ex.Pos, "cannot take address of 'this' inside box method")
		}
		if sc.method != nil && sc.method.IsImmut {
			isImmutPtr = true
		}
	default:
		c.err(ex.Pos, "cannot take address of non-lvalue expression")
	}
	if opT.Kind == Nullable {
		c.err(ex.Pos, "taking the address of nullable type %s is ill-formed)", opT)
	} else if opT.Kind == Pointer {
		c.err(ex.Pos, "taking the address of pointer type %s is ill-formed", opT)
	} else if opT.Kind == View || opT.Kind == Box || opT.Kind == Vec || opT.Kind == Slot || opT.Kind == Stream {
		c.err(ex.Pos, "taking the address of second-class type %s is ill-formed", opT)
	}
	return []*Type{MakePointer(opT, isImmutPtr)}
}

func (c *Checker) checkBinaryExpr(ex *syntax.BinaryExpr, sc *scope, hint *Type, typeEnv map[string]GenArg) []*Type {
	lt := c.checkExpr(ex.Left, sc, hint, typeEnv)
	var rt *Type
	if ex.Op == syntax.LAND || ex.Op == syntax.LOR {
		prevNoTry := c.noTryReason
		c.noTryReason = "right-hand side of " + ex.Op.String()
		if c.vraState != nil && !c.vraState.Bot {
			saved := c.vraState
			refined := saved.Clone()
			c.vraRefineCond(refined, ex.Left, ex.Op == syntax.LOR)
			c.vraState = refined
			rt = c.checkExpr(ex.Right, sc, lt, typeEnv)
			c.vraState = saved.Join(c.vraState)
		} else {
			rt = c.checkExpr(ex.Right, sc, lt, typeEnv)
		}
		c.noTryReason = prevNoTry
	} else {
		rt = c.checkExpr(ex.Right, sc, lt, typeEnv)
		c.checkSiblingConflict(ex.Pos, ex.Left, ex.Right, sc)
	}
	// If left was untyped and right is typed, re-hint left after verifying range
	lRaw, rRaw := lt, rt
	_, lIsNil := ex.Left.(*syntax.NilExpr)
	_, rIsNil := ex.Right.(*syntax.NilExpr)
	isNilCmp := (ex.Op == syntax.EQ || ex.Op == syntax.NE) &&
		((derefPtr(lRaw).Kind == Nullable && rIsNil) ||
			(lIsNil && derefPtr(rRaw).Kind == Nullable) ||
			(lIsNil && rIsNil))
	if !isNilCmp {
		if ex.Op == syntax.EQ || ex.Op == syntax.NE {
			if lRaw.Kind == Nullable && rRaw.Kind != Nullable {
				lt = c.narrowNotNil(ex.Left, lt)
			} else if rRaw.Kind == Nullable && lRaw.Kind != Nullable {
				rt = c.narrowNotNil(ex.Right, rt)
			}
		} else {
			lt = c.narrowNotNil(ex.Left, lt)
			rt = c.narrowNotNil(ex.Right, rt)
		}
	}
	if lt.Kind == UntypedInt && rt.IsInteger() {
		if !c.assignableExpr(ex.Left, lt, rt) {
			c.err(ex.Left.GetPos(), "integer literal overflows type %s", rt)
		} else {
			lt = rt
			c.prog.ExprTypes[ex.Left] = rt
		}
	}
	if lt.Kind == UntypedFloat && rt.IsFloat() {
		if !c.assignableExpr(ex.Left, lt, rt) {
			c.err(ex.Left.GetPos(), "float literal overflows finite IEEE 754 %s range", rt)
		} else {
			lt = rt
			c.prog.ExprTypes[ex.Left] = rt
		}
	}
	switch ex.Op {
	case syntax.LAND, syntax.LOR:
		if lt.IsSecret || rt.IsSecret {
			c.err(ex.Pos, "short-circuit %s on secret operand is prohibited", ex.Op)
		}
		if lt.Kind != Invalid && lt.Kind != Bool {
			c.err(ex.Pos, "operator %s requires bool operands, got %s", ex.Op, lt)
		}
		if rt.Kind != Invalid && rt.Kind != Bool {
			c.err(ex.Pos, "operator %s requires bool operands, got %s", ex.Op, rt)
		}
		return []*Type{TBool}
	case syntax.EQ, syntax.NE:
		lcmp := derefPtr(lt)
		rcmp := derefPtr(rt)
		lOk := lcmp.Kind == Invalid || lcmp.Kind == UntypedInt || lcmp.IsComparableEq()
		rOk := rcmp.Kind == Invalid || rcmp.Kind == UntypedInt || rcmp.IsComparableEq()
		if !isNilCmp && (!lOk || !rOk) {
			c.err(ex.Pos, "operator %s is not defined for operands of type %s and %s", ex.Op, lt, rt)
		} else if !isNilCmp && lcmp.Kind != Invalid && rcmp.Kind != Invalid {
			c.checkEqCompatible(ex.Pos, ex.Op, lcmp, rcmp)
		}
		return []*Type{boolResultType(!isNilCmp && (lt.ContainsSecret() || rt.ContainsSecret()))}
	case syntax.LT, syntax.LE, syntax.GT, syntax.GE:
		c.checkOrderedOperands(ex.Pos, ex.Op, lt, rt)
		return []*Type{boolResultType(lt.ContainsSecret() || rt.ContainsSecret())}
	case syntax.PLUS, syntax.MINUS, syntax.STAR, syntax.SLASH, syntax.PERCENT:
		if isSecretOrPtrSecret(lt) || isSecretOrPtrSecret(rt) {
			c.err(ex.Pos, "raw arithmetic operator %s on secret type is prohibited", ex.Op)
		}
		lt = defaultLiteralType(lt)
		rt = defaultLiteralType(rt)
		var res *Type
		if common, ok := CommonNumericType(lt, rt); ok {
			res = common
		} else if lt.Kind == Invalid || rt.Kind == Invalid {
			res = TInvalid
		} else {
			c.err(ex.Pos, "incompatible operand types %s and %s for operator %s", lt, rt, ex.Op)
			res = TInvalid
		}
		c.vraCheckBinary(ex, res)
		return []*Type{res}
	case syntax.AMP, syntax.PIPE, syntax.CARET, syntax.SHL, syntax.SHR:
		if ex.Op == syntax.SHL || ex.Op == syntax.SHR {
			c.checkShiftOp(ex.Pos, ex.Op, lt, rt, ex.Right)
			return []*Type{lt}
		}
		isBitset := lt.Kind == Bitset && rt.Kind == Bitset
		isSecretBoolLogic := lt.Kind == Bool && rt.Kind == Bool && (lt.IsSecret || rt.IsSecret)
		if lt.Kind != Invalid && rt.Kind != Invalid && !isBitset && !isSecretBoolLogic {
			c.err(ex.Pos, "bitwise operator %s is prohibited on operands %s and %s", ex.Op, lt, rt)
		} else if isBitset && lt.Len != rt.Len {
			c.err(ex.Pos, "bitwise operator %s bitset width mismatch: %s vs %s", ex.Op, lt, rt)
		} else if isSecretBoolLogic {
			_, leftLit := ex.Left.(*syntax.BoolLitExpr)
			_, rightLit := ex.Right.(*syntax.BoolLitExpr)
			if (!lt.IsSecret && !leftLit) || (!rt.IsSecret && !rightLit) {
				c.err(ex.Pos, "logical operator %s on secret bool requires secret bool or bool literal on both sides, got %s and %s", ex.Op, lt, rt)
			}
		}
		out := lt
		if isSecretBoolLogic {
			out = MakeSecret(TBool)
		} else if rt.IsSecret && !out.IsSecret && out.IsSecretEligible() {
			out = MakeSecret(out)
		}
		return []*Type{out}
	default:
		return []*Type{lt}
	}
}

func (c *Checker) checkChainedCmpExpr(ex *syntax.ChainedCmpExpr, sc *scope, typeEnv map[string]GenArg) []*Type {
	opTypes := make([]*Type, len(ex.Operands))
	for i, op := range ex.Operands {
		ot := c.narrowNotNil(op, c.checkExpr(op, sc, nil, typeEnv))
		if isSecretOrPtrSecret(ot) {
			c.err(op.GetPos(), "secret operand prohibited in chained comparison")
		}
		opTypes[i] = ot
	}
	var asc bool
	for i, cmpOp := range ex.Ops {
		isAsc := cmpOp == syntax.LT || cmpOp == syntax.LE
		isDesc := cmpOp == syntax.GT || cmpOp == syntax.GE
		if i == 0 {
			asc = isAsc
		} else if (asc && !isAsc) || (!asc && !isDesc) {
			c.err(ex.Pos, "cannot mix ascending and descending operators in chained comparison")
		}
		if i+1 < len(opTypes) {
			c.checkOrderedOperands(ex.Pos, cmpOp, opTypes[i], opTypes[i+1])
		}
	}
	return []*Type{TBool}
}

func (c *Checker) checkIndexExpr(ex *syntax.IndexExpr, sc *scope, typeEnv map[string]GenArg) []*Type {
	tt := c.narrowNotNil(ex.Target, c.checkExpr(ex.Target, sc, nil, typeEnv))
	it := c.checkExpr(ex.Index, sc, TSizeT, typeEnv)
	if isSecretOrPtrSecret(it) {
		c.err(ex.Index.GetPos(), "secret index expression is prohibited")
	} else if it.Kind != Invalid {
		if tt.Kind == Slot {
			if it.Kind != SlotHandle {
				c.err(ex.Index.GetPos(), "slot index must be slotHandle, got %s", it)
			}
		} else if !it.IsInteger() {
			c.err(ex.Index.GetPos(), "index expression must be an integer type, got %s", it)
		}
	}
	c.vraCheckIndex(ex, tt)
	switch tt.Kind {
	case Array, View, Vec, Slot:
		et := tt.Elem
		if tt.IsImmut && et != nil && !et.IsImmut {
			et = WithImmut(et, true)
		}
		return []*Type{et}
	case Pointer:
		if tt.Elem.Kind == Array {
			et := tt.Elem.Elem
			if tt.IsImmut && et != nil && !et.IsImmut {
				et = WithImmut(et, true)
			}
			return []*Type{et}
		}
		c.err(ex.Pos, "cannot index pointer type %s", tt)
		return []*Type{TInvalid}
	case Bitset:
		return []*Type{boolResultType(tt.IsSecret)}
	default:
		c.err(ex.Pos, "cannot index type %s", tt)
		return []*Type{TInvalid}
	}
}

func (c *Checker) checkSliceExpr(ex *syntax.SliceExpr, sc *scope, typeEnv map[string]GenArg) []*Type {
	tt := c.narrowNotNil(ex.Target, c.checkExpr(ex.Target, sc, nil, typeEnv))
	if ex.Low != nil {
		lt := c.checkExpr(ex.Low, sc, TSizeT, typeEnv)
		if isSecretOrPtrSecret(lt) {
			c.err(ex.Low.GetPos(), "secret slice bound is prohibited")
		} else if lt.Kind != Invalid && !lt.IsInteger() {
			c.err(ex.Low.GetPos(), "slice lower bound must be an integer type, got %s", lt)
		}
	}
	if ex.High != nil {
		ht := c.checkExpr(ex.High, sc, TSizeT, typeEnv)
		if isSecretOrPtrSecret(ht) {
			c.err(ex.High.GetPos(), "secret slice bound is prohibited")
		} else if ht.Kind != Invalid && !ht.IsInteger() {
			c.err(ex.High.GetPos(), "slice upper bound must be an integer type, got %s", ht)
		}
	}
	c.vraCheckSlice(ex, tt)
	if c.isVecOrSlotElem(ex.Target) {
		c.err(ex.Pos, "cannot slice element or field of vec/slot element")
	}
	if c.isTiledElem(ex.Target) {
		c.err(ex.Pos, "cannot slice element or field of tiled element")
	}
	if tt.Tiled || (tt.Kind == Pointer && tt.Elem != nil && tt.Elem.Tiled) {
		c.err(ex.Pos, "cannot slice tiled container %s", tt)
		return []*Type{TInvalid}
	}
	immut := tt.IsImmut || c.isPrivateInvField(ex.Target) || c.rootIsConstOrImmut(ex.Target, sc)
	if tt.Kind == Array && !isLvalueExpr(ex.Target) && c.allowRvalueSlice != ex {
		c.err(ex.Pos, "cannot slice rvalue array outside direct immut view call argument")
	}
	if tt.Kind == Array || tt.Kind == View || tt.Kind == Vec {
		return []*Type{MakeView(tt.Elem, immut)}
	}
	if tt.Kind == Pointer && tt.Elem.Kind == Array {
		return []*Type{MakeView(tt.Elem.Elem, tt.IsImmut)}
	}
	c.err(ex.Pos, "cannot slice type %s", tt)
	return []*Type{TInvalid}
}

func (c *Checker) checkEnumMember(pos syntax.Pos, et *Type, label, name string) []*Type {
	for _, m := range et.EnumInfo.Members {
		if m.Name == name {
			return []*Type{et}
		}
	}
	c.err(pos, "enum %s has no member %q", label, name)
	return []*Type{TInvalid}
}

func (c *Checker) checkMember(ex *syntax.MemberExpr, sc *scope, typeEnv map[string]GenArg) []*Type {
	// Check if target is an imported package or local enum name
	if id, ok := ex.Target.(*syntax.IdentExpr); ok && sc.lookup(id.Name) == nil {
		if modPath, ok := c.imports[id.Name]; ok {
			if mod := GetStdModule(modPath); mod != nil {
				if scnst, ok := mod.Consts[ex.Name]; ok {
					return []*Type{scnst.Type}
				}
				if et, ok := mod.Enums[ex.Name]; ok {
					return []*Type{et}
				}
				return []*Type{TInvalid}
			}
			if dep := c.prog.ImportedPkgs[modPath]; dep != nil {
				if gi := dep.GlobalsByName[ex.Name]; gi != nil {
					if gi.Decl != nil && gi.Decl.Vis != syntax.VisPublic {
						c.err(ex.Pos, "global %s.%s is private", modPath, ex.Name)
						return []*Type{TInvalid}
					}
					return []*Type{gi.Type}
				}
				if ei := dep.EnumsByName[ex.Name]; ei != nil {
					if ei.Decl != nil && ei.Decl.Vis != syntax.VisPublic {
						c.err(ex.Pos, "enum %s.%s is private", modPath, ex.Name)
						return []*Type{TInvalid}
					}
					return []*Type{ei.Type}
				}
				c.err(ex.Pos, "package %q has no exported member %q", modPath, ex.Name)
				return []*Type{TInvalid}
			}
		}
		if ei, ok := c.enumCache[id.Name]; ok {
			return c.checkEnumMember(ex.Pos, ei.Type, id.Name, ex.Name)
		}
	}
	// Check if target is `pkg.Enum` (e.g. `conv.Err.OK`)
	if me, ok := ex.Target.(*syntax.MemberExpr); ok {
		if id, ok := me.Target.(*syntax.IdentExpr); ok && sc.lookup(id.Name) == nil {
			if modPath, ok := c.imports[id.Name]; ok {
				if mod := GetStdModule(modPath); mod != nil {
					if et, ok := mod.Enums[me.Name]; ok {
						return c.checkEnumMember(ex.Pos, et, id.Name+"."+me.Name, ex.Name)
					}
				}
				if dep := c.prog.ImportedPkgs[modPath]; dep != nil {
					if ei := dep.EnumsByName[me.Name]; ei != nil {
						if ei.Decl != nil && ei.Decl.Vis != syntax.VisPublic {
							c.err(ex.Pos, "enum %s.%s is private", modPath, me.Name)
							return []*Type{TInvalid}
						}
						return c.checkEnumMember(ex.Pos, ei.Type, id.Name+"."+me.Name, ex.Name)
					}
				}
			}
		}
	}

	tt := c.checkExpr(ex.Target, sc, nil, typeEnv)
	// Auto-dereference pointer and flow-sensitive narrow local T? proved non-NIL)
	base := c.narrowNotNil(ex.Target, derefPtr(tt))
	if ex.Name == "len" && (base.Kind == Array || base.Kind == View) {
		return []*Type{TSizeT}
	}
	if (base.Kind == Struct || base.Kind == Box) && base.StructInfo != nil {
		for _, f := range base.StructInfo.Fields {
			if f.Name == ex.Name {
				if f.IsPrivate && base.PkgPath != c.prog.PkgPath {
					c.err(ex.Pos, "field %q of %s is private", ex.Name, base)
				}
				ft := f.Type
				if (base.Kind == Box || base.Kind == Struct) && (base.IsImmut || (tt.Kind == Pointer && tt.IsImmut)) && ft != nil {
					switch ft.Kind {
					case Pointer, View, Vec, Slot, Box:
						ft = WithImmut(ft, true)
					case Array:
						if ft.Elem != nil && ft.Elem.Kind == Box {
							ft = WithImmut(ft, true)
						}
					}
				}
				return []*Type{ft}
			}
		}
	}
	c.err(ex.Pos, "type %s has no field %q", tt, ex.Name)
	return []*Type{TInvalid}
}

type builtinMethodDesc struct {
	params     []*Type
	returns    []*Type
	mutRecv    bool
	checkAlias bool
}

func (c *Checker) checkBuiltinMethodCall(ex *syntax.CallExpr, fullName string, recvExpr syntax.Expr, recvImmut bool, desc builtinMethodDesc, sc *scope, typeEnv map[string]GenArg) []*Type {
	c.prog.CallTargets[ex] = &CallTarget{Kind: CallBuiltinMethod, MethodName: fullName}
	if desc.mutRecv && recvImmut {
		c.err(ex.Pos, "cannot call mutating method %s on immut value", fullName)
	}
	if len(ex.Args) != len(desc.params) {
		if len(desc.params) == 1 {
			c.err(ex.Pos, "%s expects 1 argument, got %d", fullName, len(ex.Args))
		} else {
			c.err(ex.Pos, "%s expects %d arguments, got %d", fullName, len(desc.params), len(ex.Args))
		}
		return desc.returns
	}
	if len(desc.params) > 0 {
		var ps []ParamInfo
		if desc.checkAlias {
			ps = make([]ParamInfo, len(desc.params))
		}
		for i, dst := range desc.params {
			at := c.checkExpr(ex.Args[i].Expr, sc, dst, typeEnv)
			if !c.assignableExpr(ex.Args[i].Expr, at, dst) {
				c.err(ex.Args[i].Expr.GetPos(), "cannot pass %s as %s to %s", at, dst, fullName)
			}
			if desc.checkAlias {
				ps[i] = ParamInfo{Type: dst}
				c.checkArgMoveAndIterLock(ex.Args[i].Expr, dst, sc)
			}
		}
		if desc.checkAlias {
			c.checkNoAliasing(ex.Pos, fullName, ex.Args, ps, recvExpr, true, sc)
			c.widenMutableBorrows(ps, ex.Args, sc)
		}
	}
	return desc.returns
}

func (c *Checker) checkCallArgsWithHints(args []syntax.CallArg, sc *scope, typeEnv map[string]GenArg, hintAt func(i int) (*Type, bool)) []*Type {
	argTypes := make([]*Type, len(args))
	for i, a := range args {
		hint, allowSlice := hintAt(i)
		prevAllow := c.allowRvalueSlice
		if allowSlice {
			if sl := unwrapSliceArg(a.Expr); sl != nil {
				c.allowRvalueSlice = sl
			}
		}
		argTypes[i] = c.checkExpr(a.Expr, sc, hint, typeEnv)
		c.allowRvalueSlice = prevAllow
	}
	return argTypes
}

func (c *Checker) narrowNotNil(e syntax.Expr, t *Type) *Type {
	if t != nil && t.Kind == Nullable && t.Elem != nil {
		if id, ok := e.(*syntax.IdentExpr); ok && c.vraState != nil {
			if vs, ok := c.vraState.Vars[id.Name]; ok && vs.NotNil {
				return t.Elem
			}
		}
	}
	return t
}

func (c *Checker) collectCallReturns(rets []ReturnInfo, sc *scope) []*Type {
	out := make([]*Type, 0, len(rets))
	for _, r := range rets {
		out = append(out, r.Type)
		c.markHasSecret(sc, r.Type)
	}
	return out
}

func (c *Checker) finalizeUserCall(ex *syntax.CallExpr, target *CallTarget, name string, params []ParamInfo, rets []ReturnInfo, contracts []syntax.ContractClause, calleeEnv map[string]GenArg, argTypes []*Type, recvExpr syntax.Expr, recvMut bool, callEdge string, sc *scope) []*Type {
	c.checkCallArgs(ex.Pos, name, params, ex.Args, argTypes, sc)
	if recvExpr != nil {
		c.checkNoAliasing(ex.Pos, name, ex.Args, params, recvExpr, recvMut, sc)
	}
	if len(contracts) > 0 {
		c.checkCallRequires(ex.Pos, contracts, params, ex.Args, calleeEnv)
	}
	c.widenMutableBorrows(params, ex.Args, sc)
	if recvExpr != nil && recvMut {
		c.widenExprRoot(recvExpr, sc)
	}
	c.addCallEdge(callEdge)
	c.prog.CallTargets[ex] = target
	return c.collectCallReturns(rets, sc)
}

func (c *Checker) checkCall(ex *syntax.CallExpr, sc *scope, typeEnv map[string]GenArg) []*Type {
	// Case 1: Method call or stdlib/package qualified call: `target.name[targs](args)`
	if me, ok := ex.Callee.(*syntax.MemberExpr); ok {
		if id, ok := me.Target.(*syntax.IdentExpr); ok && sc.lookup(id.Name) == nil {
			if modPath, mod, dep := c.resolveQualified(id.Name); mod != nil {
				return c.checkStdQualifiedCall(ex, me, modPath, mod, sc, typeEnv)
			} else if dep != nil {
				return c.checkPkgQualifiedCall(ex, me, modPath, dep, sc, typeEnv)
			}
		}
		return c.checkMethodCall(ex, me, sc, typeEnv)
	}

	// Case 2: Ident call `name[targs](args)` (user func or struct constructor)
	if id, ok := ex.Callee.(*syntax.IdentExpr); ok {
		if sd, ok := c.structs[id.Name]; ok {
			return c.checkCtorCall(ex, id, sd, sc, typeEnv)
		}
		if fd, ok := c.funcs[id.Name]; ok {
			return c.checkUserFuncCall(ex, id, fd, sc, typeEnv)
		}
		c.err(ex.Pos, "undefined function %q", id.Name)
		return []*Type{TInvalid}
	}

	c.err(ex.Pos, "invalid call target")
	return []*Type{TInvalid}
}

func (c *Checker) checkStdQualifiedCall(ex *syntax.CallExpr, me *syntax.MemberExpr, modPath string, mod *StdModule, sc *scope, typeEnv map[string]GenArg) []*Type {
	if sf, ok := mod.Funcs[me.Name]; ok {
		return c.checkStdCall(ex, sf, sc, typeEnv)
	}
	// Explicit constructor / unwrap for stdlib struct type (e.g. `conv.StrBuf[64]()`, `net.TcpConn(opt)`, `metal.PhysAddr(x)`)
	if st, ok := mod.Structs[me.Name]; ok {
		if modPath == "conv" && me.Name == "StrBuf" && len(ex.Args) == 0 {
			gargs := c.resolveTypeArgs(ex.TypeArgs, sc, typeEnv)
			n := uint64(0)
			if len(gargs) > 0 && !gargs[0].IsType && gargs[0].HasInt && gargs[0].IntVal != nil && gargs[0].IntVal.Sign() > 0 {
				n = gargs[0].IntVal.Uint64()
			}
			if n == 0 {
				c.err(ex.Pos, "conv.StrBuf[N] requires const N > 0")
				return []*Type{TInvalid}
			}
			inst := makeStrBufType(n)
			c.prog.CallTargets[ex] = &CallTarget{Kind: CallConv, ConvType: inst}
			return []*Type{inst}
		}
		if len(ex.Args) == 1 {
			argT := c.checkExpr(ex.Args[0].Expr, sc, nil, typeEnv)
			valid := argT.Kind == Invalid || c.assignableExpr(ex.Args[0].Expr, argT, st)
			if !valid && argT.Kind == Nullable && argT.Elem != nil && Equal(StripImmut(StripSecret(argT.Elem)), StripImmut(StripSecret(st))) {
				if argT.Elem.IsImmut && !st.IsImmut && (st.Kind == View || st.Kind == Pointer) {
					c.err(ex.Args[0].Expr.GetPos(), "nullable unwrap cast cannot strip immut from %s to %s", argT, st)
				} else if c.prog.Opts.VRACheck && c.vraState != nil && !c.vraState.Bot {
					if id, ok := ex.Args[0].Expr.(*syntax.IdentExpr); ok {
						if vs, ok := c.vraState.Vars[id.Name]; !ok || !vs.NotNil {
							c.err(ex.Pos, "VRA: explicit unwrap of nullable %s to %s requires proving %s != NIL)", argT, st, id.Name)
						}
					} else {
						c.err(ex.Pos, "VRA: explicit unwrap of nullable %s to %s requires proving expression != NIL)", argT, st)
					}
				}
				valid = true
			}
			if !valid && st.StructInfo != nil && len(st.StructInfo.Fields) == 1 {
				if c.assignableExpr(ex.Args[0].Expr, argT, st.StructInfo.Fields[0].Type) {
					valid = true
				}
			}
			if !valid {
				c.err(ex.Args[0].Expr.GetPos(), "cannot construct %s from %s", st, argT)
			}
			c.prog.CallTargets[ex] = &CallTarget{Kind: CallConv, ConvType: st}
			return []*Type{st}
		}
	}
	c.err(ex.Pos, "stdlib module <%s> has no function %q", modPath, me.Name)
	return []*Type{TInvalid}
}

func (c *Checker) checkPkgQualifiedCall(ex *syntax.CallExpr, me *syntax.MemberExpr, modPath string, dep *CheckedProgram, sc *scope, typeEnv map[string]GenArg) []*Type {
	if fi := dep.FuncsByName[me.Name]; fi != nil {
		if fi.Decl != nil && fi.Decl.Vis != syntax.VisPublic {
			c.err(ex.Pos, "function %s.%s is private", modPath, me.Name)
			return []*Type{TInvalid}
		}
		c.checkServiceCallAccess(ex.Pos, fi, sc)
		argTypes := c.checkCallArgsWithHints(ex.Args, sc, typeEnv, func(i int) (*Type, bool) {
			return paramHintAt(fi.Params, i)
		})
		var contracts []syntax.ContractClause
		if fi.Decl != nil {
			contracts = fi.Decl.Body.Contracts
		}
		return c.finalizeUserCall(ex, &CallTarget{Kind: CallUserFunc, FuncInst: fi}, modPath+"."+me.Name, fi.Params, fi.Returns, contracts, fi.TypeEnv, argTypes, nil, false, fi.CName, sc)
	}
	if si := dep.StructsByName[me.Name]; si != nil {
		if si.Decl != nil && si.Decl.Vis != syntax.VisPublic {
			c.err(ex.Pos, "struct %s.%s is private", modPath, me.Name)
			return []*Type{TInvalid}
		}
		ctorParams, contracts := c.ctorSig(si)
		argTypes := c.checkCallArgsWithHints(ex.Args, sc, typeEnv, func(i int) (*Type, bool) {
			return paramHintAt(ctorParams, i)
		})
		return c.finalizeUserCall(ex, &CallTarget{Kind: CallCtor, StructInst: si}, modPath+"."+me.Name, ctorParams, []ReturnInfo{{Type: si.Type}}, contracts, si.TypeEnv, argTypes, nil, false, si.CName+"_ctor", sc)
	}
	c.err(ex.Pos, "package %q has no exported function or type %q", modPath, me.Name)
	return []*Type{TInvalid}
}

func (c *Checker) checkMethodCall(ex *syntax.CallExpr, me *syntax.MemberExpr, sc *scope, typeEnv map[string]GenArg) []*Type {
	recvT := c.checkExpr(me.Target, sc, nil, typeEnv)
	recvImmut := recvT.IsImmut
	if !recvImmut {
		if isImm, _ := c.isImmutLValue(me.Target, sc); isImm {
			recvImmut = true
		}
	}
	base := c.narrowNotNil(me.Target, derefPtr(recvT))
	// Built-in stream/vec/slot methods
	if base.Kind == Stream {
		return c.checkStreamMethod(ex, me.Name, sc, typeEnv)
	}
	if base.Kind == Vec {
		return c.checkVecMethod(ex, base, recvImmut, me.Name, sc, typeEnv)
	}
	if base.Kind == Slot {
		return c.checkSlotMethod(ex, base, recvImmut, me.Name, sc, typeEnv)
	}
	// Built-in stdlib methods declared in StdModule.Methods (<net>, <fs>, <time>, <atomic>)
	if base.Kind == Struct && (base.PkgName == "net" || base.PkgName == "fs" || base.PkgName == "time" || base.PkgName == "atomic") &&
		base.PkgPath == EncodePkgPath("std/"+base.PkgName) {
		if mod := GetStdModule(base.PkgName); mod != nil {
			key := base.Name + "." + me.Name
			if sf, ok := mod.Methods[key]; ok {
				if sf.HostedOnly && c.prog.Opts.Metal {
					c.err(ex.Pos, "stdlib method %s.%s is not available under --metal", base.PkgName, key)
				}
				if base.PkgName == "time" && key == "Duration.to" {
					gargs := c.resolveTypeArgs(ex.TypeArgs, sc, typeEnv)
					if len(gargs) != 1 || !gargs[0].HasInt || gargs[0].IntVal == nil || gargs[0].IntVal.Sign() <= 0 {
						c.err(ex.Pos, "time.Duration.to[Unit] requires const Unit > 0")
					}
				}
				desc := builtinMethodDesc{
					params:     sf.Params,
					returns:    sf.Returns,
					mutRecv:    !sf.IsImmut,
					checkAlias: (base.PkgName == "net" || base.PkgName == "fs") && len(sf.Params) > 0,
				}
				return c.checkBuiltinMethodCall(ex, base.PkgName+"."+key, me.Target, recvImmut, desc, sc, typeEnv)
			}
		}
	}
	// Built-in <conv> StrBuf[N] methods
	if base.Kind == Struct && base.PkgPath == EncodePkgPath("std/conv") && base.Name == "StrBuf" {
		if rets, ok := c.checkStrBufMethod(ex, me, base, recvImmut, sc, typeEnv); ok {
			return rets
		}
	}
	// Built-in <io> Chunk[N] methods
	if base.Kind == Struct && base.PkgPath == EncodePkgPath("std/io") && base.Name == "Chunk" {
		ioErr := GetStdModule("io").Enums["Err"]
		c.prog.CallTargets[ex] = &CallTarget{Kind: CallBuiltinMethod, MethodName: "io.Chunk." + me.Name}
		switch me.Name {
		case "len":
			return []*Type{TSizeT}
		case "err":
			return []*Type{ioErr}
		case "raw":
			return []*Type{MakeArray(TUI8, base.Len)}
		}
	}
	// Built-in <metal> address and ThreadPool methods
	if (base.Kind == Struct || base.Kind == Box) && base.PkgPath == EncodePkgPath("std/metal") {
		if rets, ok := c.checkMetalMethod(ex, me, base, recvImmut, sc, typeEnv); ok {
			return rets
		}
	}
	// User struct/box method
	if base.Kind == Struct || base.Kind == Box {
		if rets, ok := c.checkStructMethodCall(ex, me, base, recvT, sc, typeEnv); ok {
			return rets
		}
	}
	c.err(ex.Pos, "type %s has no method %q", recvT, me.Name)
	return []*Type{TInvalid}
}

func (c *Checker) checkStrBufMethod(ex *syntax.CallExpr, me *syntax.MemberExpr, base *Type, recvImmut bool, sc *scope, typeEnv map[string]GenArg) ([]*Type, bool) {
	convErr := GetStdModule("conv").Enums["Err"]
	fullName := "conv.StrBuf." + me.Name
	c.prog.CallTargets[ex] = &CallTarget{Kind: CallBuiltinMethod, MethodName: fullName}
	switch me.Name {
	case "len":
		return []*Type{TSizeT}, true
	case "err":
		return []*Type{convErr}, true
	case "raw":
		return []*Type{MakeArray(TChar, base.Len)}, true
	case "reset":
		if recvImmut {
			c.err(ex.Pos, "cannot call mutating method conv.StrBuf.reset on immut value")
		}
		return []*Type{TVoid}, true
	case "str":
		return c.checkBuiltinMethodCall(ex, fullName, me.Target, recvImmut, builtinMethodDesc{params: []*Type{MakeView(TChar, true)}, returns: []*Type{TVoid}, mutRecv: true, checkAlias: true}, sc, typeEnv), true
	case "ch":
		return c.checkBuiltinMethodCall(ex, fullName, me.Target, recvImmut, builtinMethodDesc{params: []*Type{TChar}, returns: []*Type{TVoid}, mutRecv: true, checkAlias: true}, sc, typeEnv), true
	case "fmt":
		if recvImmut {
			c.err(ex.Pos, "cannot call mutating method conv.StrBuf.fmt on immut value")
		}
		if len(ex.Args) != 1 {
			c.err(ex.Pos, "conv.StrBuf.fmt expects 1 argument, got %d", len(ex.Args))
		} else {
			at := defaultLiteralType(c.checkExpr(ex.Args[0].Expr, sc, nil, typeEnv))
			if at.ContainsSecret() {
				c.err(ex.Args[0].Expr.GetPos(), "cannot format secret value into StrBuf without declassify")
			} else if at.Kind != Invalid && !at.IsInteger() && at.Kind != Bool {
				c.err(ex.Args[0].Expr.GetPos(), "conv.StrBuf.fmt does not support type %s", at)
			}
			ps := []ParamInfo{{Type: at}}
			c.checkArgMoveAndIterLock(ex.Args[0].Expr, at, sc)
			c.checkNoAliasing(ex.Pos, fullName, ex.Args, ps, me.Target, true, sc)
			c.widenMutableBorrows(ps, ex.Args, sc)
			c.prog.CallTargets[ex].TypeArgs = []GenArg{{IsType: true, Type: at}}
		}
		return []*Type{TVoid}, true
	case "fmtRadix":
		rets := c.checkBuiltinMethodCall(ex, fullName, me.Target, recvImmut, builtinMethodDesc{params: []*Type{TUI64, TUI8}, returns: []*Type{TVoid}, mutRecv: true, checkAlias: true}, sc, typeEnv)
		if len(ex.Args) == 2 {
			c.checkBase2to36(ex.Pos, ex.Args[1].Expr, "conv.StrBuf.fmtRadix")
		}
		return rets, true
	case "fmtFloat":
		if recvImmut {
			c.err(ex.Pos, "cannot call mutating method conv.StrBuf.fmtFloat on immut value")
		}
		if len(ex.Args) != 2 {
			c.err(ex.Pos, "conv.StrBuf.fmtFloat expects 2 arguments, got %d", len(ex.Args))
		} else {
			at := defaultLiteralType(c.checkExpr(ex.Args[0].Expr, sc, nil, typeEnv))
			if at.Kind != Invalid && !at.IsFloat() {
				c.err(ex.Args[0].Expr.GetPos(), "conv.StrBuf.fmtFloat requires float or double, got %s", at)
			}
			at1 := c.checkExpr(ex.Args[1].Expr, sc, TUI8, typeEnv)
			if !c.assignableExpr(ex.Args[1].Expr, at1, TUI8) {
				c.err(ex.Args[1].Expr.GetPos(), "cannot pass %s as u8 to conv.StrBuf.fmtFloat", at1)
			}
			ps := []ParamInfo{{Type: at}, {Type: TUI8}}
			c.checkArgMoveAndIterLock(ex.Args[0].Expr, at, sc)
			c.checkArgMoveAndIterLock(ex.Args[1].Expr, TUI8, sc)
			c.checkNoAliasing(ex.Pos, fullName, ex.Args, ps, me.Target, true, sc)
			c.widenMutableBorrows(ps, ex.Args, sc)
			c.checkFloatPrec(ex.Pos, at, ex.Args[1].Expr, "conv.StrBuf.fmtFloat")
			c.prog.CallTargets[ex].TypeArgs = []GenArg{{IsType: true, Type: at}}
		}
		return []*Type{TVoid}, true
	}
	return nil, false
}

func (c *Checker) checkMetalMethod(ex *syntax.CallExpr, me *syntax.MemberExpr, base *Type, recvImmut bool, sc *scope, typeEnv map[string]GenArg) ([]*Type, bool) {
	metalMod := GetStdModule("metal")
	c.prog.CallTargets[ex] = &CallTarget{Kind: CallBuiltinMethod, MethodName: "metal." + base.Name + "." + me.Name}
	switch base.Name {
	case "ThreadPool":
		switch me.Name {
		case "switchTo":
			if sc.isInWith() {
				c.err(ex.Pos, "metal.ThreadPool.switchTo is prohibited inside .with/.try with block")
			}
			return c.checkBuiltinMethodCall(ex, "metal.ThreadPool.switchTo", me.Target, recvImmut, builtinMethodDesc{params: []*Type{TSizeT, TSizeT}, returns: []*Type{TVoid}}, sc, typeEnv), true
		case "markRunning":
			return c.checkBuiltinMethodCall(ex, "metal.ThreadPool.markRunning", me.Target, recvImmut, builtinMethodDesc{params: []*Type{TSizeT}, returns: []*Type{TVoid}}, sc, typeEnv), true
		case "initSlot":
			if len(ex.TypeArgs) != 1 {
				c.err(ex.Pos, "metal.ThreadPool.initSlot[entryFn] requires 1 type argument (entryFn), got %d", len(ex.TypeArgs))
			}
			return c.checkBuiltinMethodCall(ex, "metal.ThreadPool.initSlot", me.Target, recvImmut, builtinMethodDesc{params: []*Type{TSizeT, TUI64}, returns: []*Type{TVoid}}, sc, typeEnv), true
		}
	case "PhysAddr":
		switch me.Name {
		case "value":
			return []*Type{TUI64}, true
		case "toPageFrame":
			return []*Type{MakeNullable(metalMod.Structs["PageFrame"])}, true
		}
	case "VirtAddr":
		switch me.Name {
		case "value":
			return []*Type{TUI64}, true
		case "isPageAligned":
			return []*Type{TBool}, true
		}
	case "PageFrame":
		switch me.Name {
		case "value":
			return []*Type{TUI64}, true
		case "toPhysAddr":
			return []*Type{metalMod.Structs["PhysAddr"]}, true
		}
	}
	return nil, false
}

func (c *Checker) checkStructMethodCall(ex *syntax.CallExpr, me *syntax.MemberExpr, base, recvT *Type, sc *scope, typeEnv map[string]GenArg) ([]*Type, bool) {
	si, ok := c.findStructInst(base.Canonical())
	if !ok {
		return nil, false
	}
	checkAccess := func(name string, isPub, isImmut bool) {
		if !isPub && base.PkgPath != c.prog.PkgPath {
			c.err(ex.Pos, "method %q of %s is private", name, base)
		}
		if !isImmut && (recvT.IsImmut || func() bool { imm, _ := c.isImmutLValue(me.Target, sc); return imm }()) {
			c.err(ex.Pos, "cannot call mutating method %q on immut receiver of type %s", name, recvT)
		}
		if !isImmut && c.isVecOrSlotElem(me.Target) {
			c.err(ex.Pos, "cannot call mutating method %q on vec/slot element", name)
		} else if !isImmut && c.isTiledElem(me.Target) {
			c.err(ex.Pos, "cannot call mutating method %q on tiled element", name)
		}
	}
	var mi *MethodInstance
	var argTypes []*Type
	for _, cand := range si.Methods {
		if cand.Name == me.Name && (cand.Decl == nil || len(cand.Decl.TypeParams) == 0) {
			mi = cand
			isPub := mi.Decl == nil || mi.Decl.Vis == syntax.VisPublic
			checkAccess(me.Name, isPub, mi.IsImmut)
			argTypes = c.checkCallArgsWithHints(ex.Args, sc, typeEnv, func(i int) (*Type, bool) {
				return paramHintAt(mi.Params, i)
			})
			break
		}
	}
	// Instantiate method-level generic method on demand
	if mi == nil && si.Decl != nil {
		for i := range si.Decl.Methods {
			md := &si.Decl.Methods[i]
			if md.Name == me.Name && len(md.TypeParams) > 0 {
				checkAccess(me.Name, md.Vis == syntax.VisPublic, md.IsImmut)
				argTypes = c.checkCallArgsWithHints(ex.Args, sc, typeEnv, func(j int) (*Type, bool) {
					return nil, j < len(md.Params) && isImmutViewSyntaxType(md.Params[j].Type)
				})
				mi = c.instantiateGenericMethod(si, md, base.Name, ex, argTypes, sc, typeEnv)
				break
			}
		}
	}
	if mi == nil {
		return nil, false
	}
	var contracts []syntax.ContractClause
	if mi.Decl != nil {
		contracts = mi.Decl.Body.Contracts
	}
	return c.finalizeUserCall(ex, &CallTarget{Kind: CallMethod, MethodInst: mi}, mi.Name, mi.Params, mi.Returns, contracts, mi.TypeEnv, argTypes, me.Target, !mi.IsImmut, mi.CName, sc), true
}

func (c *Checker) checkCtorCall(ex *syntax.CallExpr, id *syntax.IdentExpr, sd *syntax.StructDecl, sc *scope, typeEnv map[string]GenArg) []*Type {
	gargs := c.resolveTypeArgs(ex.TypeArgs, sc, typeEnv)
	si := c.getOrInstantiateStruct(sd, gargs, ex.Pos)
	if si == nil {
		return []*Type{TInvalid}
	}
	if sd.Ctor == nil && len(ex.Args) > 0 {
		c.err(ex.Pos, "type %s has no constructor; cannot call with %d argument(s)", id.Name, len(ex.Args))
	}
	ctorParams, contracts := c.ctorSig(si)
	argTypes := c.checkCallArgsWithHints(ex.Args, sc, typeEnv, func(i int) (*Type, bool) {
		return paramHintAt(ctorParams, i)
	})
	return c.finalizeUserCall(ex, &CallTarget{Kind: CallCtor, StructInst: si}, id.Name, ctorParams, []ReturnInfo{{Type: si.Type}}, contracts, si.TypeEnv, argTypes, nil, false, si.CName+"_ctor", sc)
}

func (c *Checker) checkUserFuncCall(ex *syntax.CallExpr, id *syntax.IdentExpr, fd *syntax.FuncDecl, sc *scope, typeEnv map[string]GenArg) []*Type {
	argTypes := c.checkCallArgsWithHints(ex.Args, sc, typeEnv, func(i int) (*Type, bool) {
		return nil, i < len(fd.Params) && isImmutViewSyntaxType(fd.Params[i].Type)
	})
	gargs := c.resolveTypeArgs(ex.TypeArgs, sc, typeEnv)
	if len(gargs) < len(fd.TypeParams) {
		gargs = c.deduceFuncTypeArgs(fd, gargs, argTypes, ex.Pos)
	}
	var overrides map[int]*Type
	if c.funcHasInterfaceParam(fd) {
		overrides = c.resolveInterfaceParamOverrides(fd, gargs, ex, argTypes)
	}
	fi := c.getOrInstantiateFuncWithOverrides(fd, gargs, overrides, ex.Pos)
	if fi == nil {
		return []*Type{TInvalid}
	}
	c.checkServiceCallAccess(ex.Pos, fi, sc)
	var contracts []syntax.ContractClause
	if fi.Decl != nil {
		contracts = fi.Decl.Body.Contracts
	}
	return c.finalizeUserCall(ex, &CallTarget{Kind: CallUserFunc, FuncInst: fi, TypeArgs: gargs}, fi.Name, fi.Params, fi.Returns, contracts, fi.TypeEnv, argTypes, nil, false, fi.CName, sc)
}

func (c *Checker) resolveInterfaceParamOverrides(fd *syntax.FuncDecl, gargs []GenArg, ex *syntax.CallExpr, argTypes []*Type) map[int]*Type {
	overrides := make(map[int]*Type)
	tmpEnv := make(map[string]GenArg)
	for i, tp := range fd.TypeParams {
		if i < len(gargs) {
			tmpEnv[tp.Name] = gargs[i]
		}
	}
	for i, p := range fd.Params {
		if i >= len(argTypes) {
			break
		}
		pt := c.resolveType(p.Type, nil, tmpEnv)
		at := argTypes[i]
		if pt.Kind == Pointer && pt.Elem != nil && pt.Elem.Kind == Interface {
			conc := derefPtr(at)
			if c.checkStructImplementsInterface(conc, pt.Elem.Name, ex.Args[i].Expr.GetPos()) {
				overrides[i] = MakePointer(conc, pt.IsImmut)
			}
		} else if pt.Kind == Interface {
			if c.checkStructImplementsInterface(at, pt.Name, ex.Args[i].Expr.GetPos()) {
				overrides[i] = WithImmut(at, pt.IsImmut)
			}
		}
	}
	return overrides
}

func (c *Checker) checkStdCall(ex *syntax.CallExpr, sf *StdFunc, sc *scope, typeEnv map[string]GenArg) []*Type {
	argTypes := c.checkCallArgsWithHints(ex.Args, sc, typeEnv, func(i int) (*Type, bool) {
		if i < len(sf.Params) && sf.Params[i].Kind != GenericParam {
			h := sf.Params[i]
			return h, h != nil && h.Kind == View && h.IsImmut
		}
		return nil, false
	})
	gargs := c.resolveTypeArgs(ex.TypeArgs, sc, typeEnv)
	env := make(map[string]*Type)
	for i, tp := range sf.TypeParams {
		if i < len(gargs) && gargs[i].IsType {
			if sf.Pkg == "ct" && gargs[i].Type != nil && gargs[i].Type.IsSecret {
				base := StripSecret(gargs[i].Type)
				c.err(ex.Pos, "ct.%s type argument must not be secret-qualified (%s); did you mean ct.%s[%s]?", sf.Name, gargs[i].Type, sf.Name, base)
			}
			env[tp] = gargs[i].Type
		}
	}
	// Deduce missing type params from concrete argument types
	for i, p := range sf.Params {
		if i >= len(argTypes) {
			break
		}
		deduceFromPair(p, argTypes[i], env, func(name string, prev, cur *Type) {
			c.err(ex.Pos, "conflicting deduced types for type parameter %s in call to %s: %s vs %s", name, sf.Name, prev, cur)
		})
	}
	// Default unconstrained literals
	for _, tp := range sf.TypeParams {
		if _, ok := env[tp]; !ok {
			for i, p := range sf.Params {
				if i >= len(argTypes) {
					break
				}
				if p.Kind == GenericParam && p.Name == tp {
					if argTypes[i].Kind == UntypedInt {
						env[tp] = TI32
					} else if argTypes[i].Kind == UntypedFloat {
						env[tp] = TDouble
					}
				}
			}
		}
	}
	finalGArgs := make([]GenArg, len(sf.TypeParams))
	for i, tp := range sf.TypeParams {
		if i < len(gargs) {
			finalGArgs[i] = gargs[i]
		} else if t, ok := env[tp]; ok {
			finalGArgs[i] = GenArg{IsType: true, Type: t}
		}
	}

	if len(ex.Args) != len(sf.Params) {
		c.err(ex.Pos, "%s.%s expects %d argument(s), got %d", sf.Pkg, sf.Name, len(sf.Params), len(ex.Args))
	} else {
		for i, p := range sf.Params {
			pt := substType(p, env)
			c.checkSubstTiled(ex.Pos, pt)
			if sf.Pkg == "io" && sf.Name == "parseStream" && i == 0 {
				var n uint64
				if len(gargs) > 1 && !gargs[1].IsType && gargs[1].HasInt && gargs[1].IntVal != nil && gargs[1].IntVal.Sign() > 0 {
					n = gargs[1].IntVal.Uint64()
				} else if argTypes[0].Kind == Stream && argTypes[0].Elem != nil && argTypes[0].Elem.Name == "Chunk" {
					n = argTypes[0].Elem.Len
				}
				if n > 0 {
					pt = MakeStream(makeIOChunkType(n), 1)
				}
			}
			if pt.Kind != GenericParam && !c.assignableCallArg(ex.Args[i].Expr, argTypes[i], pt) {
				c.err(ex.Args[i].Expr.GetPos(), "cannot pass %s as parameter %d (%s) of %s.%s", argTypes[i], i, pt, sf.Pkg, sf.Name)
			}
			if sc != nil {
				c.checkArgMoveAndIterLock(ex.Args[i].Expr, pt, sc)
			}
		}
	}
	var stdParams []ParamInfo
	for _, p := range sf.Params {
		pt := substType(p, env)
		c.checkSubstTiled(ex.Pos, pt)
		stdParams = append(stdParams, ParamInfo{Type: pt})
	}
	c.checkNoAliasing(ex.Pos, sf.Pkg+"."+sf.Name, ex.Args, stdParams, nil, false, sc)
	c.checkStdCallRequires(ex, sf, stdParams, argTypes, sc)
	c.widenMutableBorrows(stdParams, ex.Args, sc)

	if sf.Pkg == "metal" && (sf.Name == "irqEnable" || sf.Name == "waitForInterrupt" || sf.Name == "switchContext") && sc.isInWith() {
		c.err(ex.Pos, "metal.%s is prohibited inside .with/.try with block", sf.Name)
	}
	if sf.Pkg == "metal" && (sf.Name == "tlbFlushPage" || sf.Name == "tlbFlushAsid" || sf.Name == "tlbFlushAll" || sf.Name == "pageRootGet" || sf.Name == "pageRootSet" || sf.Name == "pageRootSetAsid" || sf.Name == "mapPage" || sf.Name == "unmapPage") {
		if mod := GetStdModule("metal"); mod != nil {
			if hasMMU, ok := mod.Consts["HAS_MMU"]; ok && hasMMU.IntVal == 0 {
				c.err(ex.Pos, "metal.%s requires metal.HAS_MMU == true", sf.Name)
			}
		}
	}
	c.prog.CallTargets[ex] = &CallTarget{Kind: CallStdFunc, StdFunc: sf, TypeArgs: finalGArgs}
	// Specialize stream adapter return types
	if (sf.Pkg == "io" || sf.Pkg == "fs" || sf.Pkg == "net") && sf.Name == "readStream" {
		n := uint64(0)
		if len(gargs) > 0 && !gargs[0].IsType && gargs[0].HasInt && gargs[0].IntVal != nil && gargs[0].IntVal.Sign() > 0 {
			n = gargs[0].IntVal.Uint64()
		}
		if n == 0 {
			c.err(ex.Pos, "%s.readStream[N] requires const N > 0", sf.Pkg)
			return []*Type{TInvalid}
		}
		c.prog.CallTargets[ex].TypeArgs = []GenArg{{IsType: false, HasInt: true, IntVal: new(big.Int).SetUint64(n)}}
		return []*Type{MakeStream(makeIOChunkType(n), 1)}
	}
	if sf.Pkg == "io" && sf.Name == "parseStream" {
		valT := TI32
		if len(gargs) > 0 && gargs[0].IsType {
			valT = gargs[0].Type
		}
		switch valT.Kind {
		case I8, I16, I32, I64, UI8, UI16, UI32, UI64, SizeT, Float, Double, Bool:
		default:
			c.err(ex.Pos, "io.parseStream[T, N] requires T to be a scalar type (i8..i64, u8..u64, usize, f32, f64, bool), got %s", valT)
			return []*Type{TInvalid}
		}
		n := uint64(0)
		if len(gargs) > 1 && !gargs[1].IsType && gargs[1].HasInt && gargs[1].IntVal != nil {
			if gargs[1].IntVal.Sign() > 0 {
				n = gargs[1].IntVal.Uint64()
			}
		} else if len(argTypes) > 0 && argTypes[0].Kind == Stream && argTypes[0].Elem != nil && argTypes[0].Elem.Name == "Chunk" {
			n = argTypes[0].Elem.Len
		}
		if n == 0 {
			c.err(ex.Pos, "io.parseStream[T, N] requires const N > 0")
			return []*Type{TInvalid}
		}
		c.prog.CallTargets[ex].TypeArgs = []GenArg{{IsType: true, Type: valT}, {IsType: false, HasInt: true, IntVal: new(big.Int).SetUint64(n)}}
		return []*Type{MakeStream(makeIOParsedType(valT), 1)}
	}
	rets := make([]*Type, len(sf.Returns))
	for i, r := range sf.Returns {
		rets[i] = substType(r, env)
		c.checkSubstTiled(ex.Pos, rets[i])
		if sf.Pkg == "ct" && sf.Name == "maskToBitset" && rets[i].Kind == Bitset && len(gargs) > 0 && !gargs[0].IsType && gargs[0].HasInt && gargs[0].IntVal != nil && gargs[0].IntVal.Sign() > 0 {
			rets[i] = MakeBitset(gargs[0].IntVal.Uint64(), rets[i].IsSecret)
		}
		c.markHasSecret(sc, rets[i])
	}
	return rets
}

func constAsFloat(cv *ConstVal) (float64, bool) {
	if cv == nil || cv.Type == nil {
		return 0, false
	}
	if cv.Type.Kind == Float || cv.Type.Kind == Double || cv.Type.Kind == UntypedFloat {
		return cv.FloatVal, true
	}
	if cv.IntVal != nil {
		f, _ := new(big.Float).SetInt(cv.IntVal).Float64()
		return f, true
	}
	return 0, false
}

func (c *Checker) instantiateGenericMethod(si *StructInstance, md *syntax.MethodDecl, baseName string, ex *syntax.CallExpr, argTypes []*Type, sc *scope, typeEnv map[string]GenArg) *MethodInstance {
	gargs := c.resolveTypeArgs(ex.TypeArgs, sc, typeEnv)
	if len(gargs) < len(md.TypeParams) {
		gargs = c.deduceGenericTypeArgs(md.Name, md.TypeParams, md.Params, gargs, argTypes, ex.Pos)
	} else if len(gargs) > len(md.TypeParams) {
		c.err(ex.Pos, "method %s.%s expects %d type argument(s), got %d", baseName, md.Name, len(md.TypeParams), len(gargs))
		gargs = gargs[:len(md.TypeParams)]
	}
	mEnv := make(map[string]GenArg, len(si.TypeEnv)+len(md.TypeParams))
	for k, v := range si.TypeEnv {
		mEnv[k] = v
	}
	for j, tp := range md.TypeParams {
		if j < len(gargs) {
			mEnv[tp.Name] = gargs[j]
		}
	}
	keyParts := make([]string, len(gargs))
	for j, ga := range gargs {
		keyParts[j] = ga.Key()
	}
	mCName := si.CName + "_" + md.Name + "__" + strings.Join(keyParts, "_")
	for _, existing := range si.Methods {
		if existing.CName == mCName {
			return existing
		}
	}
	mi := c.buildMethodInst(si, md, mEnv)
	mi.CName = mCName
	si.Methods = append(si.Methods, mi)
	c.checkMethodBody(mi, mEnv)
	return mi
}

type stdReqCheck func(c *Checker, ex *syntax.CallExpr, sf *StdFunc, argTypes []*Type, sc *scope)

var stdReqTable map[string]stdReqCheck

func init() {
	stdReqTable = map[string]stdReqCheck{
		"math.abs": func(c *Checker, ex *syntax.CallExpr, sf *StdFunc, argTypes []*Type, _ *scope) {
			if len(ex.Args) == 1 && len(argTypes) > 0 && argTypes[0] != nil && argTypes[0].IsSignedInt() {
				t := argTypes[0]
				xIv, tIv := c.vraEval(ex.Args[0].Expr).Iv, TypeInterval(t)
				if tIv.Lo != nil && (xIv.Lo == nil || xIv.Lo.Cmp(tIv.Lo) <= 0) {
					c.err(ex.Pos, "VRA: math.abs precondition not proved: x > %s.min (x=%s)", t, xIv)
				}
			}
		},
		"math.clamp":       checkStdClampReq,
		"math.clampToI32":  checkStdClampReq,
		"io.copyN": func(c *Checker, ex *syntax.CallExpr, _ *StdFunc, _ []*Type, _ *scope) {
			if len(ex.Args) >= 3 {
				if sIv := c.vraEvalSliceLen(ex.Args[2].Expr); sIv.Lo == nil || sIv.Lo.Sign() <= 0 {
					c.err(ex.Pos, "VRA: io.copyN precondition not proved: scratch.len > 0 (scratch.len=%s)", sIv)
				}
			}
		},
		"binary.toBytes": func(c *Checker, ex *syntax.CallExpr, _ *StdFunc, argTypes []*Type, sc *scope) {
			if len(ex.Args) >= 2 && len(argTypes) >= 2 {
				valT := StripSecret(argTypes[1])
				if valT.Kind == UntypedInt || valT.Kind == UntypedFloat {
					if gargs := c.resolveTypeArgs(ex.TypeArgs, sc, nil); len(gargs) > 1 && gargs[1].IsType {
						valT = StripSecret(gargs[1].Type)
					}
				}
				c.checkBufMinBytes(ex.Pos, ex.Args[0].Expr, valT, "binary.toBytes", "dst", "")
			}
		},
		"binary.fromBytes": checkStdFromBytesReq("binary.fromBytes", ""),
		"ct.fromBytes":     checkStdFromBytesReq("ct.fromBytes", ""),
		"slice.copy":      checkStdSliceRelReq(0, 1, false, "slice.copy", "dst", "src", ""),
		"slice.shiftLeft": func(c *Checker, ex *syntax.CallExpr, _ *StdFunc, _ []*Type, _ *scope) {
			if len(ex.Args) == 2 {
				bIv, oIv := c.vraEvalSliceLen(ex.Args[0].Expr), c.vraEval(ex.Args[1].Expr).Iv
				if oIv.Hi == nil || bIv.Lo == nil || oIv.Hi.Cmp(bIv.Lo) > 0 {
					c.err(ex.Pos, "VRA: slice.shiftLeft precondition not proved: offset <= buf.len (offset=%s, buf.len=%s)", oIv, bIv)
				}
			}
		},
		"slice.splitAt": func(c *Checker, ex *syntax.CallExpr, _ *StdFunc, _ []*Type, _ *scope) {
			if len(ex.Args) == 2 {
				bIv, mIv := c.vraEvalSliceLen(ex.Args[0].Expr), c.vraEval(ex.Args[1].Expr).Iv
				if mIv.Hi == nil || bIv.Lo == nil || mIv.Hi.Cmp(bIv.Lo) > 0 {
					c.err(ex.Pos, "VRA: slice.splitAt precondition not proved: mid <= buf.len (mid=%s, buf.len=%s)", mIv, bIv)
				}
			}
		},
		"ct.declassifySlice": checkStdSliceRelReq(0, 1, false, "ct.declassifySlice", "dst", "src", ""),
		"ct.xorSlice": func(c *Checker, ex *syntax.CallExpr, _ *StdFunc, _ []*Type, _ *scope) {
			if len(ex.Args) >= 2 {
				c.checkSliceLenRel(ex.Pos, ex.Args[0].Expr, ex.Args[1].Expr, false, "ct.xorSlice", "dst", "a", "")
				if len(ex.Args) >= 3 {
					c.checkSliceLenRel(ex.Pos, ex.Args[1].Expr, ex.Args[2].Expr, true, "ct.xorSlice", "a", "b", "")
				}
			}
		},
		"ct.selectSlice": func(c *Checker, ex *syntax.CallExpr, _ *StdFunc, _ []*Type, _ *scope) {
			if len(ex.Args) >= 4 {
				c.checkSliceLenRel(ex.Pos, ex.Args[1].Expr, ex.Args[2].Expr, true, "ct.selectSlice", "a", "b", "")
				c.checkSliceLenRel(ex.Pos, ex.Args[3].Expr, ex.Args[1].Expr, false, "ct.selectSlice", "dst", "a", "")
			}
		},
		"ct.toBytes": func(c *Checker, ex *syntax.CallExpr, _ *StdFunc, argTypes []*Type, _ *scope) {
			if len(ex.Args) >= 2 && len(argTypes) >= 2 {
				c.checkBufMinBytes(ex.Pos, ex.Args[0].Expr, argTypes[1], "ct.toBytes", "dst", "")
			}
		},
		"ct.trunc": func(c *Checker, ex *syntax.CallExpr, _ *StdFunc, argTypes []*Type, sc *scope) {
			gargs := c.resolveTypeArgs(ex.TypeArgs, sc, nil)
			if len(gargs) == 0 || !gargs[0].IsType {
				return
			}
			dstT := StripSecret(gargs[0].Type)
			var srcT *Type
			if len(argTypes) > 0 {
				srcT = StripSecret(argTypes[0])
			} else if len(gargs) > 1 && gargs[1].IsType {
				srcT = StripSecret(gargs[1].Type)
			}
			if srcT != nil {
				dstSz, _, ok1 := typeSizeAlign(dstT)
				srcSz, _, ok2 := typeSizeAlign(srcT)
				if ok1 && ok2 && dstSz > srcSz {
					c.err(ex.Pos, "VRA: ct.trunc precondition violated: sizeof(%s)=%d > sizeof(%s)=%d", dstT, dstSz, srcT, srcSz)
				}
			}
		},
		"ct.maskToBitset": func(c *Checker, ex *syntax.CallExpr, _ *StdFunc, argTypes []*Type, sc *scope) {
			gargs := c.resolveTypeArgs(ex.TypeArgs, sc, nil)
			if len(gargs) > 0 && !gargs[0].IsType && gargs[0].HasInt && gargs[0].IntVal != nil {
				n := gargs[0].IntVal
				if n.Sign() <= 0 || n.Cmp(big.NewInt(64)) > 0 {
					c.err(ex.Pos, "VRA: ct.maskToBitset[N, T] requires 0 < N <= 64, got %s", n)
				} else if len(argTypes) > 0 {
					if sz, _, ok := typeSizeAlign(StripSecret(argTypes[0])); ok && n.Cmp(big.NewInt(sz*8)) > 0 {
						c.err(ex.Pos, "VRA: ct.maskToBitset[N, T] requires N <= sizeof(T)*8 (%s > %d)", n, sz*8)
					}
				}
			}
		},
		"ct.shl":  checkStdShiftReq,
		"ct.shr":  checkStdShiftReq,
		"ct.rotl": checkStdShiftReq,
		"ct.rotr": checkStdShiftReq,
		"conv.parseRadix": func(c *Checker, ex *syntax.CallExpr, sf *StdFunc, _ []*Type, _ *scope) {
			if len(ex.Args) >= 2 {
				c.checkBase2to36(ex.Pos, ex.Args[1].Expr, "conv."+sf.Name)
			}
		},
		"conv.fmtRadix": func(c *Checker, ex *syntax.CallExpr, sf *StdFunc, _ []*Type, _ *scope) {
			if len(ex.Args) >= 2 {
				c.checkBase2to36(ex.Pos, ex.Args[1].Expr, "conv."+sf.Name)
			}
		},
		"conv.fmtFloat": func(c *Checker, ex *syntax.CallExpr, _ *StdFunc, argTypes []*Type, _ *scope) {
			if len(ex.Args) >= 2 && len(argTypes) > 0 {
				if ft := StripSecret(argTypes[0]); ft.IsFloat() {
					c.checkFloatPrec(ex.Pos, ft, ex.Args[1].Expr, "conv.fmtFloat")
				}
			}
		},
		"time.from": func(c *Checker, ex *syntax.CallExpr, _ *StdFunc, _ []*Type, sc *scope) {
			gargs := c.resolveTypeArgs(ex.TypeArgs, sc, nil)
			if len(gargs) == 0 || gargs[0].IsType || !gargs[0].HasInt || gargs[0].IntVal == nil {
				return
			}
			unit := gargs[0].IntVal
			if unit.Sign() <= 0 {
				c.err(ex.Pos, "VRA: time.from[Unit] requires Unit > 0, got %s", unit)
				return
			}
			if len(ex.Args) < 1 {
				return
			}
			maxVal := new(big.Int).Quo(new(big.Int).SetUint64(^uint64(0)), unit)
			if cv := c.evalConst(ex.Args[0].Expr, sc, nil); cv != nil && cv.IntVal != nil {
				if cv.IntVal.Cmp(maxVal) > 0 {
					c.err(ex.Pos, "VRA: time.from[%s] value %s overflows u64 duration (max %s)", unit, cv.IntVal, maxVal)
				}
			} else if vIv := c.vraEval(ex.Args[0].Expr).Iv; vIv.Hi == nil || vIv.Hi.Cmp(maxVal) > 0 {
				c.err(ex.Pos, "VRA: time.from[%s] precondition not proved: value <= %s (value=%s)", unit, maxVal, vIv)
			}
		},
	}
}

func checkStdClampReq(c *Checker, ex *syntax.CallExpr, sf *StdFunc, argTypes []*Type, sc *scope) {
	if len(ex.Args) != 3 {
		return
	}
	if sf.Name == "clamp" {
		if lc, hc := c.evalConst(ex.Args[1].Expr, sc, nil), c.evalConst(ex.Args[2].Expr, sc, nil); lc != nil && hc != nil {
			if lf, ok1 := constAsFloat(lc); ok1 {
				if hf, ok2 := constAsFloat(hc); ok2 {
					if lf > hf {
						c.err(ex.Pos, "VRA: math.clamp precondition violated: lo <= hi (%g > %g)", lf, hf)
					}
					return
				}
			}
		}
		if len(argTypes) > 0 && argTypes[0] != nil && argTypes[0].IsFloat() {
			return
		}
	}
	if sf.Name == "clampToI32" {
		if len(argTypes) > 0 && argTypes[0] != nil && !argTypes[0].IsFloat() && argTypes[0].Kind != UntypedFloat && argTypes[0].Kind != UntypedInt {
			c.err(ex.Pos, "math.clampToI32 requires floating-point argument, got %s", argTypes[0])
		}
	}
	loIv, hiIv := c.vraEval(ex.Args[1].Expr).Iv, c.vraEval(ex.Args[2].Expr).Iv
	if loIv.Hi == nil || hiIv.Lo == nil || loIv.Hi.Cmp(hiIv.Lo) > 0 {
		c.err(ex.Pos, "VRA: math.%s precondition not proved: lo <= hi (lo=%s, hi=%s)", sf.Name, loIv, hiIv)
	}
}

func checkStdFromBytesReq(name, clause string) stdReqCheck {
	return func(c *Checker, ex *syntax.CallExpr, _ *StdFunc, _ []*Type, sc *scope) {
		if gargs := c.resolveTypeArgs(ex.TypeArgs, sc, nil); len(ex.Args) >= 1 && len(gargs) > 0 && gargs[0].IsType {
			c.checkBufMinBytes(ex.Pos, ex.Args[0].Expr, gargs[0].Type, name, "src", clause)
		}
	}
}

func checkStdSliceRelReq(aIdx, bIdx int, eq bool, name, aLbl, bLbl, clause string) stdReqCheck {
	return func(c *Checker, ex *syntax.CallExpr, _ *StdFunc, _ []*Type, _ *scope) {
		if len(ex.Args) > aIdx && len(ex.Args) > bIdx {
			c.checkSliceLenRel(ex.Pos, ex.Args[aIdx].Expr, ex.Args[bIdx].Expr, eq, name, aLbl, bLbl, clause)
		}
	}
}

func checkStdShiftReq(c *Checker, ex *syntax.CallExpr, sf *StdFunc, argTypes []*Type, _ *scope) {
	if len(ex.Args) >= 2 && len(argTypes) > 0 {
		inner := StripSecret(argTypes[0])
		if sz, _, ok := typeSizeAlign(inner); ok {
			if kIv := c.vraEval(ex.Args[1].Expr).Iv; kIv.Lo == nil || kIv.Lo.Sign() < 0 || kIv.Hi == nil || kIv.Hi.Cmp(big.NewInt(sz*8)) >= 0 {
				c.err(ex.Pos, "VRA: ct.%s precondition not proved: 0 <= shift count k < %d for %s (k=%s)", sf.Name, sz*8, inner, kIv)
			}
		}
	}
}

func (c *Checker) checkStdCallRequires(ex *syntax.CallExpr, sf *StdFunc, _ []ParamInfo, argTypes []*Type, sc *scope) {
	if !c.prog.Opts.VRACheck || c.vraState == nil || c.vraState.Bot || sf == nil {
		return
	}
	if check := stdReqTable[sf.Pkg+"."+sf.Name]; check != nil {
		check(c, ex, sf, argTypes, sc)
	}
}

func enumHasZero(ei *EnumType) bool {
	if ei == nil {
		return false
	}
	for _, m := range ei.Members {
		if m.Value == 0 {
			return true
		}
	}
	return false
}

func boolResultType(isSecret bool) *Type {
	if isSecret {
		return MakeSecret(TBool)
	}
	return TBool
}

func paramHintAt(params []ParamInfo, i int) (*Type, bool) {
	if i < len(params) {
		h := params[i].Type
		return h, h != nil && h.Kind == View && h.IsImmut
	}
	return nil, false
}

func (c *Checker) ctorSig(si *StructInstance) ([]ParamInfo, []syntax.ContractClause) {
	if si == nil || si.Decl == nil || si.Decl.Ctor == nil {
		return nil, nil
	}
	if len(si.CtorParams) == len(si.Decl.Ctor.Params) {
		return si.CtorParams, si.Decl.Ctor.Body.Contracts
	}
	var ctorParams []ParamInfo
	for _, p := range si.Decl.Ctor.Params {
		ctorParams = append(ctorParams, ParamInfo{Name: p.Name, Type: c.resolveType(p.Type, nil, si.TypeEnv)})
	}
	return ctorParams, si.Decl.Ctor.Body.Contracts
}

func (c *Checker) checkBase2to36(pos syntax.Pos, baseExpr syntax.Expr, name string) {
	if !c.prog.Opts.VRACheck || c.vraState == nil || c.vraState.Bot {
		return
	}
	bIv := c.vraEval(baseExpr).Iv
	if bIv.Lo == nil || bIv.Hi == nil || bIv.Lo.Cmp(big.NewInt(2)) < 0 || bIv.Hi.Cmp(big.NewInt(36)) > 0 {
		c.err(pos, "VRA: %s precondition not proved: 2 <= base <= 36 (base=%s)", name, bIv)
	}
}

func (c *Checker) checkFloatPrec(pos syntax.Pos, ft *Type, precExpr syntax.Expr, name string) {
	if !c.prog.Opts.VRACheck || c.vraState == nil || c.vraState.Bot {
		return
	}
	maxPrec := int64(17)
	if ft.Kind == Float {
		maxPrec = 9
	}
	pIv := c.vraEval(precExpr).Iv
	if pIv.Hi == nil || pIv.Hi.Cmp(big.NewInt(maxPrec)) > 0 {
		c.err(pos, "VRA: %s precondition not proved: precision <= %d for %s (precision=%s)", name, maxPrec, ft, pIv)
	}
}

func (c *Checker) checkBufMinBytes(pos syntax.Pos, bufExpr syntax.Expr, rawValT *Type, name, bufLabel, clause string) {
	valT := StripSecret(rawValT)
	if sz, _, ok := typeSizeAlign(valT); ok {
		bIv := c.vraEvalSliceLen(bufExpr)
		if bIv.Lo == nil || bIv.Lo.Cmp(big.NewInt(sz)) < 0 {
			c.err(pos, "VRA: %s precondition not proved: %s.len >= %d for %s (%s.len=%s, %s)", name, bufLabel, sz, valT, bufLabel, bIv, clause)
		}
	}
}

func (c *Checker) checkSliceLenRel(pos syntax.Pos, aExpr, bExpr syntax.Expr, eq bool, name, aLabel, bLabel, clause string) {
	aIv := c.vraEvalSliceLen(aExpr)
	bIv := c.vraEvalSliceLen(bExpr)
	if eq {
		same := aIv.Lo != nil && aIv.Hi != nil && bIv.Lo != nil && bIv.Hi != nil &&
			aIv.Lo.Cmp(aIv.Hi) == 0 && bIv.Lo.Cmp(bIv.Hi) == 0 && aIv.Lo.Cmp(bIv.Lo) == 0
		if !same {
			c.err(pos, "VRA: %s precondition not proved: %s.len == %s.len (%s=%s, %s=%s, %s)", name, aLabel, bLabel, aLabel, aIv, bLabel, bIv, clause)
		}
		return
	}
	if aIv.Lo == nil || bIv.Hi == nil || aIv.Lo.Cmp(bIv.Hi) < 0 {
		c.err(pos, "VRA: %s precondition not proved: %s.len >= %s.len (%s=%s, %s=%s, %s)", name, aLabel, bLabel, aLabel, aIv, bLabel, bIv, clause)
	}
}

func (c *Checker) vraEvalSliceLen(e syntax.Expr) Interval {
	if e == nil || c.vraState == nil || c.vraState.Bot {
		return TopInterval()
	}
	e = unwrapConv(e)
	if lk := lenKey(e); lk != "" {
		if vs, ok := c.vraState.Vars[lk]; ok && !vs.Iv.Empty {
			return vs.Iv
		}
	}
	if sl, ok := e.(*syntax.SliceExpr); ok {
		if sl.Low != nil && sl.High != nil {
			loBase, loOff := c.exprBaseAndOffset(sl.Low)
			hiBase, hiOff := c.exprBaseAndOffset(sl.High)
			if loBase != nil && hiBase != nil && exprsStructurallyEqual(loBase, hiBase) {
				diff := new(big.Int).Sub(hiOff, loOff)
				if diff.Sign() >= 0 {
					return ConstInterval(diff)
				}
			}
		}
		loIv := ConstInterval(Zero)
		if sl.Low != nil {
			loIv = c.vraEval(sl.Low).Iv
		}
		hiIv := TopInterval()
		if sl.High != nil {
			hiIv = c.vraEval(sl.High).Iv
		} else if tt := c.prog.ExprTypes[sl.Target]; tt != nil && tt.Kind == Array {
			hiIv = ConstInterval(new(big.Int).SetUint64(tt.Len))
		}
		span := hiIv.Sub(loIv)
		if span.Lo == nil || span.Lo.Sign() < 0 {
			span.Lo = big.NewInt(0)
		}
		return span
	}
	if at := c.prog.ExprTypes[e]; at != nil {
		if at.Kind == Array {
			return ConstInterval(new(big.Int).SetUint64(at.Len))
		}
		if at.Kind == UntypedString && at.StrLen > 0 {
			return ConstInterval(new(big.Int).SetUint64(at.StrLen - 1))
		}
	}
	return TopInterval()
}

func (c *Checker) checkStreamMethod(ex *syntax.CallExpr, name string, sc *scope, typeEnv map[string]GenArg) []*Type {
	c.prog.CallTargets[ex] = &CallTarget{Kind: CallBuiltinMethod, MethodName: "stream." + name}
	switch name {
	case "close":
		if len(ex.Args) != 0 {
			c.err(ex.Pos, "stream.close expects 0 argument(s), got %d", len(ex.Args))
		}
		return []*Type{TVoid}
	case "isClosed":
		if len(ex.Args) != 0 {
			c.err(ex.Pos, "stream.isClosed expects 0 argument(s), got %d", len(ex.Args))
		}
		return []*Type{TBool}
	default:
		c.err(ex.Pos, "stream has no method %q", name)
		return []*Type{TInvalid}
	}
}

type containerMethodDesc struct {
	arity        int
	mut          bool
	structMut    bool
	checkSibling bool
	elemArgIdx   int // -1 if none
	indexArgT    *Type
	ret          func(elem *Type) *Type
}

func (c *Checker) checkContainerMethod(ex *syntax.CallExpr, kind string, containerT *Type, isImmut bool, name string, sc *scope, typeEnv map[string]GenArg, table map[string]containerMethodDesc) []*Type {
	desc, ok := table[name]
	argTypes := c.checkCallArgsWithHints(ex.Args, sc, typeEnv, func(i int) (*Type, bool) {
		if !ok {
			return nil, false
		}
		var hint *Type
		if i == desc.elemArgIdx && len(ex.Args) == desc.arity {
			hint = containerT.Elem
		} else if i == 0 && desc.indexArgT != nil {
			hint = desc.indexArgT
		}
		return hint, hint != nil && hint.Kind == View && hint.IsImmut
	})
	c.prog.CallTargets[ex] = &CallTarget{Kind: CallBuiltinMethod, MethodName: kind + "." + name}
	if !ok {
		c.err(ex.Pos, "%s has no method %q", kind, name)
		return []*Type{TInvalid}
	}
	if desc.structMut {
		if me, ok := ex.Callee.(*syntax.MemberExpr); ok {
			if root := iterLockRoot(me.Target); root != "" && sc.isIterLocked(root) {
				c.err(ex.Pos, "cannot call structural mutator %q on %q while iterating over it)", name, root)
			}
		}
	}
	if desc.checkSibling {
		if me, ok := ex.Callee.(*syntax.MemberExpr); ok {
			for _, a := range ex.Args {
				c.checkContainerSiblingConflict(ex.Pos, me.Target, a.Expr, sc)
			}
		}
	}
	if len(ex.Args) != desc.arity {
		c.err(ex.Pos, "%s.%s expects %d argument(s), got %d", kind, name, desc.arity, len(ex.Args))
	}
	if desc.mut && isImmut {
		c.err(ex.Pos, "cannot call mutating %s method %q on immut receiver", kind, name)
	}
	if desc.elemArgIdx >= 0 && len(argTypes) == desc.arity && containerT.Elem != nil && !c.assignableExpr(ex.Args[desc.elemArgIdx].Expr, argTypes[desc.elemArgIdx], containerT.Elem) {
		c.err(ex.Args[desc.elemArgIdx].Expr.GetPos(), "cannot pass %s as %s.%s element type %s", argTypes[desc.elemArgIdx], kind, name, containerT.Elem)
	}
	return []*Type{desc.ret(containerT.Elem)}
}

func flattenNullable(e *Type) *Type {
	if e != nil && e.Kind == Nullable {
		return e
	}
	return MakeNullable(e)
}

var vecMethodTable = map[string]containerMethodDesc{
	"push":     {arity: 1, mut: true, structMut: true, checkSibling: true, elemArgIdx: 0, ret: func(*Type) *Type { return TSizeT }},
	"pop":      {arity: 0, mut: true, structMut: true, elemArgIdx: -1, ret: flattenNullable},
	"tryGet":   {arity: 1, elemArgIdx: -1, indexArgT: TSizeT, ret: flattenNullable},
	"get":      {arity: 1, elemArgIdx: -1, indexArgT: TSizeT, ret: func(e *Type) *Type { return e }},
	"set":      {arity: 2, mut: true, checkSibling: true, elemArgIdx: 1, indexArgT: TSizeT, ret: func(*Type) *Type { return TVoid }},
	"reserve":  {arity: 1, mut: true, structMut: true, checkSibling: true, elemArgIdx: -1, indexArgT: TSizeT, ret: func(*Type) *Type { return TVoid }},
	"clear":    {arity: 0, mut: true, structMut: true, elemArgIdx: -1, ret: func(*Type) *Type { return TVoid }},
	"len":      {arity: 0, elemArgIdx: -1, ret: func(*Type) *Type { return TSizeT }},
	"capacity": {arity: 0, elemArgIdx: -1, ret: func(*Type) *Type { return TSizeT }},
	"isEmpty":  {arity: 0, elemArgIdx: -1, ret: func(*Type) *Type { return TBool }},
}

var slotMethodTable = map[string]containerMethodDesc{
	"insert":    {arity: 1, mut: true, structMut: true, checkSibling: true, elemArgIdx: 0, ret: func(*Type) *Type { return TSlotHandle }},
	"get":       {arity: 1, elemArgIdx: -1, indexArgT: TSlotHandle, ret: func(e *Type) *Type { return e }},
	"tryGet":    {arity: 1, elemArgIdx: -1, indexArgT: TSlotHandle, ret: func(e *Type) *Type { return MakeNullable(e) }},
	"set":       {arity: 2, mut: true, checkSibling: true, elemArgIdx: 1, indexArgT: TSlotHandle, ret: func(*Type) *Type { return TVoid }},
	"clear":     {arity: 0, mut: true, structMut: true, elemArgIdx: -1, ret: func(*Type) *Type { return TVoid }},
	"remove":    {arity: 1, mut: true, structMut: true, checkSibling: true, elemArgIdx: -1, indexArgT: TSlotHandle, ret: func(*Type) *Type { return TBool }},
	"contains":  {arity: 1, elemArgIdx: -1, indexArgT: TSlotHandle, ret: func(*Type) *Type { return TBool }},
	"isEmpty":   {arity: 0, elemArgIdx: -1, ret: func(*Type) *Type { return TBool }},
	"liveCount": {arity: 0, elemArgIdx: -1, ret: func(*Type) *Type { return TSizeT }},
	"capacity":  {arity: 0, elemArgIdx: -1, ret: func(*Type) *Type { return TSizeT }},
}

func (c *Checker) checkVecMethod(ex *syntax.CallExpr, v *Type, isImmut bool, name string, sc *scope, typeEnv map[string]GenArg) []*Type {
	return c.checkContainerMethod(ex, "vec", v, isImmut, name, sc, typeEnv, vecMethodTable)
}

func (c *Checker) checkSlotMethod(ex *syntax.CallExpr, s *Type, isImmut bool, name string, sc *scope, typeEnv map[string]GenArg) []*Type {
	return c.checkContainerMethod(ex, "slot", s, isImmut, name, sc, typeEnv, slotMethodTable)
}

func (c *Checker) resolveTypeArgs(targs []syntax.TypeArg, sc *scope, typeEnv map[string]GenArg) []GenArg {
	var out []GenArg
	for _, ta := range targs {
		if ta.Type != nil {
			if nt, ok := ta.Type.(*syntax.NamedType); ok && nt.Pkg != "" && len(nt.TypeArgs) == 0 {
				if modPath, ok := c.imports[nt.Pkg]; ok {
					if mod := GetStdModule(modPath); mod != nil {
						if scnst, ok := mod.Consts[nt.Name]; ok && !scnst.IsFloat {
							out = append(out, GenArg{HasInt: true, IntVal: big.NewInt(scnst.IntVal)})
							continue
						}
					}
					if dep, ok := c.prog.ImportedPkgs[modPath]; ok && dep != nil {
						foundConst := false
						for _, gi := range dep.Globals {
							if gi.IsConst && gi.Name == nt.Name && gi.Val != nil && gi.Val.IntVal != nil {
								if gi.Decl != nil && gi.Decl.Vis == syntax.VisPublic {
									out = append(out, GenArg{HasInt: true, IntVal: new(big.Int).Set(gi.Val.IntVal)})
									foundConst = true
									break
								}
							}
						}
						if foundConst {
							continue
						}
					}
				}
			}
			rt := c.resolveType(ta.Type, sc, typeEnv)
			c.rejectInterfaceOutsideParam(ta.Type.GetPos(), rt, "generic type argument")
			out = append(out, GenArg{IsType: true, Type: rt})
		} else {
			cv := c.evalConst(ta.Expr, sc, typeEnv)
			if cv != nil && cv.IntVal != nil {
				out = append(out, GenArg{HasInt: true, IntVal: cv.IntVal})
			} else if cv != nil && cv.Type != nil && cv.Type.Kind == Bool {
				out = append(out, GenArg{HasB: true, BoolV: cv.BoolVal})
			} else if cv != nil && cv.EnumMem != "" {
				out = append(out, GenArg{EnumT: cv.Type, EnumM: cv.EnumMem})
			} else {
				c.err(ta.Expr.GetPos(), "generic value argument must be a compile-time constant")
				out = append(out, GenArg{IsType: true, Type: TInvalid})
			}
		}
	}
	return out
}

func (c *Checker) deduceFuncTypeArgs(fd *syntax.FuncDecl, prefix []GenArg, argTypes []*Type, pos syntax.Pos) []GenArg {
	return c.deduceGenericTypeArgs(fd.Name, fd.TypeParams, fd.Params, prefix, argTypes, pos)
}

func (c *Checker) deduceGenericTypeArgs(name string, typeParams []syntax.TypeParam, params []syntax.Param, prefix []GenArg, argTypes []*Type, pos syntax.Pos) []GenArg {
	envT := make(map[string]*Type)
	envI := make(map[string]*big.Int)
	envB := make(map[string]bool)
	envE := make(map[string]GenArg)
	for i, g := range prefix {
		if i < len(typeParams) {
			if g.IsType {
				envT[typeParams[i].Name] = g.Type
			} else if g.HasInt {
				envI[typeParams[i].Name] = g.IntVal
			} else if g.HasB {
				envB[typeParams[i].Name] = g.BoolV
			} else if g.EnumT != nil {
				envE[typeParams[i].Name] = g
			}
		}
	}
	for i, p := range params {
		if i >= len(argTypes) {
			break
		}
		c.unifyTypeExpr(p.Type, argTypes[i], envT, envI, envB, envE, pos, name)
	}
	out := make([]GenArg, len(typeParams))
	for i, tp := range typeParams {
		if i < len(prefix) {
			out[i] = prefix[i]
		} else if tp.IsType {
			if t, ok := envT[tp.Name]; ok {
				out[i] = GenArg{IsType: true, Type: defaultLiteralType(t)}
			} else {
				c.err(pos, "cannot deduce type parameter %s for %s", tp.Name, name)
				out[i] = GenArg{IsType: true, Type: TInvalid}
			}
		} else {
			if v, ok := envI[tp.Name]; ok {
				out[i] = GenArg{HasInt: true, IntVal: v}
			} else if bv, ok := envB[tp.Name]; ok {
				out[i] = GenArg{HasB: true, BoolV: bv}
			} else if ev, ok := envE[tp.Name]; ok {
				out[i] = ev
			} else {
				c.err(pos, "cannot deduce const parameter %s for %s", tp.Name, name)
				out[i] = GenArg{HasInt: true, IntVal: big.NewInt(0)}
			}
		}
	}
	return out
}

func (c *Checker) bindConstInt(envI map[string]*big.Int, name string, val *big.Int, pos syntax.Pos, fnName string) {
	if prev, exists := envI[name]; exists && prev.Cmp(val) != 0 {
		c.err(pos, "conflicting deduced values for const parameter %s in %s: %s vs %s", name, fnName, prev, val)
	} else {
		envI[name] = val
	}
}

func (c *Checker) unifyTypeExpr(te syntax.TypeExpr, concrete *Type, envT map[string]*Type, envI map[string]*big.Int, envB map[string]bool, envE map[string]GenArg, pos syntax.Pos, fnName string) {
	if te == nil || concrete == nil {
		return
	}
	sub := func(child syntax.TypeExpr, ct *Type) {
		c.unifyTypeExpr(child, ct, envT, envI, envB, envE, pos, fnName)
	}
	switch t := te.(type) {
	case *syntax.ImmutType:
		sub(t.Elem, concrete)
	case *syntax.PointerType:
		if concrete.Kind == Pointer {
			sub(t.Elem, concrete.Elem)
		}
	case *syntax.ViewType:
		if concrete.Kind == View || concrete.Kind == Array {
			sub(t.Elem, concrete.Elem)
		}
	case *syntax.ArrayType:
		if concrete.Kind == Array {
			sub(t.Elem, concrete.Elem)
			if id, ok := t.Len.(*syntax.IdentExpr); ok {
				c.bindConstInt(envI, id.Name, new(big.Int).SetUint64(concrete.Len), pos, fnName)
			}
		}
	case *syntax.SecretType:
		sub(t.Elem, StripSecret(concrete))
	case *syntax.NullableType:
		if concrete.Kind == Nullable {
			sub(t.Elem, concrete.Elem)
		}
	case *syntax.BitsetType:
		if concrete.Kind == Bitset {
			if id, ok := t.Len.(*syntax.IdentExpr); ok {
				c.bindConstInt(envI, id.Name, new(big.Int).SetUint64(concrete.Len), pos, fnName)
			}
		}
	case *syntax.NamedType:
		if t.Pkg == "" && len(t.TypeArgs) == 0 {
			_, isStruct := c.structs[t.Name]
			_, isEnum := c.enums[t.Name]
			_, isAlias := c.aliases[t.Name]
			_, isIface := c.ifaces[t.Name]
			if !isStruct && !isEnum && !isAlias && !isIface {
				if prev, exists := envT[t.Name]; exists {
					if (prev.Kind == UntypedInt && concrete.IsInteger()) || (prev.Kind == UntypedFloat && concrete.IsFloat()) {
						envT[t.Name] = concrete
					} else if (concrete.Kind == UntypedInt && prev.IsInteger()) || (concrete.Kind == UntypedFloat && prev.IsFloat()) {
						// keep prev
					} else if !Equal(prev, concrete) {
						c.err(pos, "conflicting deduced types for parameter %s in %s: %s vs %s", t.Name, fnName, prev, concrete)
					}
				} else {
					envT[t.Name] = concrete
				}
				return
			}
		}
		if (concrete.Kind == Struct || concrete.Kind == Box) && t.Name == concrete.Name && len(t.TypeArgs) == len(concrete.GenArgs) {
			for i, ta := range t.TypeArgs {
				ga := concrete.GenArgs[i]
				if id, ok := ta.Expr.(*syntax.IdentExpr); ok {
					switch {
					case ga.HasInt:
						c.bindConstInt(envI, id.Name, ga.IntVal, pos, fnName)
					case ga.HasB:
						if prev, exists := envB[id.Name]; exists && prev != ga.BoolV {
							c.err(pos, "conflicting deduced values for const bool parameter %s in %s: %v vs %v", id.Name, fnName, prev, ga.BoolV)
						} else {
							envB[id.Name] = ga.BoolV
						}
					case ga.EnumT != nil:
						if prev, exists := envE[id.Name]; exists && (!Equal(prev.EnumT, ga.EnumT) || prev.EnumM != ga.EnumM) {
							c.err(pos, "conflicting deduced values for const enum parameter %s in %s", id.Name, fnName)
						} else {
							envE[id.Name] = ga
						}
					}
				} else if ta.Type != nil && ga.IsType {
					sub(ta.Type, ga.Type)
				}
			}
		}
	}
}

func isImmutViewSyntaxType(te syntax.TypeExpr) bool {
	if im, ok := te.(*syntax.ImmutType); ok {
		_, isView := im.Elem.(*syntax.ViewType)
		return isView
	}
	return false
}

func deduceFromPair(param, arg *Type, env map[string]*Type, onConflict func(name string, prev, cur *Type)) {
	if param == nil || arg == nil {
		return
	}
	if param.Kind == GenericParam {
		if arg.Kind == UntypedInt || arg.Kind == UntypedFloat || arg.Kind == UntypedNil {
			return
		}
		var deduced *Type
		if param.IsSecret && arg.IsSecret {
			deduced = StripSecret(arg)
		} else if !param.IsSecret {
			deduced = arg
		} else {
			return
		}
		if prev, ok := env[param.Name]; ok && !Equal(StripImmut(prev), StripImmut(deduced)) {
			if onConflict != nil {
				onConflict(param.Name, prev, deduced)
			}
			return
		}
		env[param.Name] = deduced
		return
	}
	if param.Kind == View {
		if arg.Kind == View || arg.Kind == Array {
			deduceFromPair(param.Elem, arg.Elem, env, onConflict)
		} else if arg.Kind == UntypedString {
			// Do not force TChar here; let a sibling concrete view[ui8] or view[char] deduce T.
		}
		return
	}
	if param.Kind == Pointer && arg.Kind == Pointer {
		deduceFromPair(param.Elem, arg.Elem, env, onConflict)
	}
}

func substType(t *Type, env map[string]*Type) *Type {
	if t == nil {
		return nil
	}
	if t.Kind == GenericParam {
		if sub, ok := env[t.Name]; ok {
			if t.IsSecret {
				return MakeSecret(sub)
			}
			return sub
		}
		return t
	}
	switch t.Kind {
	case View:
		return MakeView(substType(t.Elem, env), t.IsImmut)
	case Pointer:
		return MakePointer(substType(t.Elem, env), t.IsImmut)
	case Nullable:
		return MakeNullable(substType(t.Elem, env))
	case Array:
		res := MakeArray(substType(t.Elem, env), t.Len)
		res.Tiled = t.Tiled
		return res
	case Stream:
		return MakeStream(substType(t.Elem, env), t.Len)
	case Vec:
		res := MakeVec(substType(t.Elem, env), t.IsImmut)
		res.Tiled = t.Tiled
		return res
	case Slot:
		res := MakeSlot(substType(t.Elem, env), t.IsImmut)
		res.Tiled = t.Tiled
		return res
	case Struct, Box:
		if len(t.GenArgs) == 0 {
			return t
		}
		newArgs := make([]GenArg, len(t.GenArgs))
		changed := false
		for i, g := range t.GenArgs {
			if g.IsType && g.Type != nil {
				st := substType(g.Type, env)
				if st != g.Type {
					changed = true
				}
				newArgs[i] = GenArg{IsType: true, Type: st}
			} else {
				newArgs[i] = g
			}
		}
		if !changed {
			return t
		}
		cp := *t
		cp.GenArgs = newArgs
		return &cp
	}
	return t
}
