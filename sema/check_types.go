package sema

import (
	"fmt"
	"math"
	"math/big"
	"strconv"
	"strings"

	"karsis/syntax"
)

func (c *Checker) evalPositiveConstLen(pos syntax.Pos, expr syntax.Expr, sc *scope, typeEnv map[string]GenArg, what string) uint64 {
	cv := c.evalConst(expr, sc, typeEnv)
	if cv == nil || cv.IntVal == nil || cv.IntVal.Sign() <= 0 || !cv.IntVal.IsUint64() {
		c.err(pos, "%s must be a positive compile-time constant fitting in uint64", what)
		return 1
	}
	return cv.IntVal.Uint64()
}

func (c *Checker) validateContainerElem(pos syntax.Pos, elem *Type, name, voidClause string, forbidNullable, forbidSecret, forbidOSHandle bool) {
	if elem.Kind == Void {
		c.err(pos, "%s of void is prohibited (%s)", name, voidClause)
	}
	c.rejectInterfaceOutsideParam(pos, elem, name+" element type")
	if forbidNullable && elem.Kind == Nullable {
		c.err(pos, "%s of nullable type %s is prohibited)", name, elem)
	} else if elem.IsSecondClass() {
		c.err(pos, "%s of second-class type %s is prohibited", name, elem)
	}
	if forbidSecret && elem.ContainsSecret() {
		c.err(pos, "%s element type %s cannot contain secret data", name, elem)
	}
	if forbidOSHandle && isOSHandleType(elem) {
		c.err(pos, "%s element type %s cannot be an OS handle", name, elem)
	}
}

func (c *Checker) resolveType(te syntax.TypeExpr, sc *scope, typeEnv map[string]GenArg) *Type {
	if te == nil {
		return TInvalid
	}
	switch t := te.(type) {
	case *syntax.FundamentalType:
		return fundamentalKindToType(t.Kind)
	case *syntax.ImmutType:
		return WithImmut(c.resolveType(t.Elem, sc, typeEnv), true)
	case *syntax.SecretType:
		base := c.resolveType(t.Elem, sc, typeEnv)
		if !base.IsSecretEligible() {
			c.err(t.Pos, "type %s is not eligible for secret qualifier", base)
		}
		return MakeSecret(base)
	case *syntax.PointerType:
		elem := c.resolveType(t.Elem, sc, typeEnv)
		switch elem.Kind {
		case Void:
			c.err(t.Pos, "pointer to void is prohibited")
		case Pointer:
			c.err(t.Pos, "nested pointer type %s* is prohibited", elem)
		case Nullable:
			c.err(t.Pos, "pointer to nullable type %s* is prohibited)", elem)
		case View, Box, Vec, Slot, Stream:
			c.err(t.Pos, "pointer to second-class type %s* is prohibited", elem)
		}
		return MakePointer(elem, elem.IsImmut)
	case *syntax.NullableType:
		elem := c.resolveType(t.Elem, sc, typeEnv)
		if elem.Kind == Void {
			c.err(t.Pos, "nullable void? is prohibited)")
		} else if elem.Kind == Nullable {
			c.err(t.Pos, "nested nullable type %s? is prohibited)", elem)
		} else if elem.IsSecondClass() {
			c.err(t.Pos, "nullable second-class type %s? is prohibited, 6.3)", elem)
		}
		c.rejectInterfaceOutsideParam(t.Pos, elem, "nullable type element")
		return MakeNullable(elem)
	case *syntax.ArrayType:
		n := c.evalPositiveConstLen(t.Pos, t.Len, sc, typeEnv, "array length")
		elem := c.resolveType(t.Elem, sc, typeEnv)
		if elem.Kind == Void {
			c.err(t.Pos, "array of void is prohibited)")
		}
		c.rejectInterfaceOutsideParam(t.Pos, elem, "array element type")
		if elem.Kind == Box && !c.inBoxField {
			c.err(t.Pos, "array of box type [%d]%s is prohibited outside box declarations", n, elem)
		}
		if elem.Kind == Pointer {
			c.err(t.Pos, "array of pointer type [%d]%s is prohibited, 6.3)", n, elem)
		}
		if elem.Kind == View || elem.Kind == Stream || elem.Kind == Vec || elem.Kind == Slot {
			c.err(t.Pos, "array of second-class type [%d]%s is prohibited, 6.3)", n, elem)
		}
		res := MakeArray(elem, n)
		if t.Tiled {
			c.validateTiledElem(t.Pos, elem, "array")
			res.Tiled = true
		}
		return res
	case *syntax.BitsetType:
		n := c.evalPositiveConstLen(t.Pos, t.Len, sc, typeEnv, "bitset width")
		return MakeBitset(n, false)
	case *syntax.ViewType:
		elem := c.resolveType(t.Elem, sc, typeEnv)
		c.validateContainerElem(t.Pos, elem, "view", "", true, false, false)
		return MakeView(elem, false)
	case *syntax.StreamType:
		if c.prog.Opts.Metal {
			c.err(t.Pos, "stream[T, N] is not available in --metal mode")
		}
		n := c.evalPositiveConstLen(t.Pos, t.Len, sc, typeEnv, "stream packet size")
		elem := c.resolveType(t.Elem, sc, typeEnv)
		c.validateContainerElem(t.Pos, elem, "stream", "", true, true, true)
		return MakeStream(elem, n)
	case *syntax.VecType:
		if !c.prog.Opts.IsKarex {
			c.err(t.Pos, "vec[T] is only available in Karex (.krx) mode")
		}
		elem := c.resolveType(t.Elem, sc, typeEnv)
		c.validateContainerElem(t.Pos, elem, "vec", "", false, true, false)
		res := MakeVec(elem, false)
		if t.Tiled {
			c.validateTiledElem(t.Pos, elem, "vec")
			res.Tiled = true
		}
		return res
	case *syntax.SlotType:
		if !c.prog.Opts.IsKarex {
			c.err(t.Pos, "slot[T] is only available in Karex (.krx) mode")
		}
		elem := c.resolveType(t.Elem, sc, typeEnv)
		c.validateContainerElem(t.Pos, elem, "slot", "", true, true, false)
		res := MakeSlot(elem, false)
		if t.Tiled {
			c.validateTiledElem(t.Pos, elem, "slot")
			res.Tiled = true
		}
		return res
	case *syntax.SlotHandleType:
		return TSlotHandle
	case *syntax.NamedType:
		if t.Pkg != "" {
			modPath, mod, dep := c.resolveQualified(t.Pkg)
			if mod != nil {
				if et, ok := mod.Enums[t.Name]; ok {
					return et
				}
				if st, ok := mod.Structs[t.Name]; ok {
					if modPath == "conv" && t.Name == "StrBuf" && len(t.TypeArgs) > 0 {
						gargs := c.resolveTypeArgs(t.TypeArgs, sc, typeEnv)
						if !gargs[0].IsType && gargs[0].HasInt && gargs[0].IntVal != nil && gargs[0].IntVal.Sign() > 0 {
							return makeStrBufType(gargs[0].IntVal.Uint64())
						}
						c.err(t.Pos, "conv.StrBuf[N] requires a positive integer constant N")
						return TInvalid
					}
					if modPath == "io" && t.Name == "Chunk" && len(t.TypeArgs) > 0 {
						gargs := c.resolveTypeArgs(t.TypeArgs, sc, typeEnv)
						if !gargs[0].IsType && gargs[0].HasInt && gargs[0].IntVal != nil && gargs[0].IntVal.Sign() > 0 {
							return makeIOChunkType(gargs[0].IntVal.Uint64())
						}
						c.err(t.Pos, "io.Chunk[N] requires a positive integer constant N")
						return TInvalid
					}
					if modPath == "io" && t.Name == "Parsed" && len(t.TypeArgs) > 0 {
						gargs := c.resolveTypeArgs(t.TypeArgs, sc, typeEnv)
						if gargs[0].IsType {
							return makeIOParsedType(gargs[0].Type)
						}
					}
					if modPath == "metal" && (t.Name == "SpinLock" || t.Name == "PerCpu") && len(t.TypeArgs) > 0 {
						gargs := c.resolveTypeArgs(t.TypeArgs, sc, typeEnv)
						if gargs[0].IsType {
							cp := *st
							cp.Elem = gargs[0].Type
							return &cp
						}
					}
					return st
				}
			}
			if dep != nil {
				privErr := func(kind string) *Type {
					c.err(t.Pos, "%s %s.%s is private", kind, modPath, t.Name)
					return TInvalid
				}
				if ei := dep.EnumsByName[t.Name]; ei != nil && ei.Decl != nil {
					if ei.Decl.Vis != syntax.VisPublic {
						return privErr("enum")
					}
					return ei.Type
				}
				if si := dep.StructsByName[t.Name]; si != nil && si.Decl != nil {
					if si.Decl.Vis != syntax.VisPublic {
						return privErr("struct")
					}
					if len(t.TypeArgs) > 0 && len(si.Decl.TypeParams) > 0 {
						gargs := c.resolveTypeArgs(t.TypeArgs, sc, typeEnv)
						if inst := c.getOrInstantiateStructInPkg(si.Decl, gargs, t.Pos, dep.PkgPath, dep.PkgName, dep.LibPrefix); inst != nil {
							return inst.Type
						}
					}
					return si.Type
				}
				if id := dep.Ifaces[t.Name]; id != nil {
					if id.Vis != syntax.VisPublic {
						return privErr("interface")
					}
					return &Type{Kind: Interface, LibPrefix: dep.LibPrefix, PkgPath: dep.PkgPath, PkgName: dep.PkgName, Name: id.Name}
				}
				if ai, ok := dep.Aliases[t.Name]; ok && ai.Decl != nil {
					if ai.Decl.Vis != syntax.VisPublic {
						return privErr("type alias")
					}
					return ai.Type
				}
			}
			c.err(t.Pos, "unknown qualified type %s.%s", t.Pkg, t.Name)
			return TInvalid
		}
		if ga, ok := typeEnv[t.Name]; ok && ga.IsType {
			return ga.Type
		}
		if sc != nil {
			if al, ok := sc.lookupAlias(t.Name); ok {
				return al
			}
		}
		if _, ok := c.aliases[t.Name]; ok {
			return c.resolveAlias(t.Name)
		}
		if ei, ok := c.enumCache[t.Name]; ok {
			return ei.Type
		}
		if sd, ok := c.structs[t.Name]; ok {
			gargs := c.resolveTypeArgs(t.TypeArgs, sc, typeEnv)
			if si := c.getOrInstantiateStruct(sd, gargs, t.Pos); si != nil {
				return si.Type
			}
			return TInvalid
		}
		if id, ok := c.ifaces[t.Name]; ok {
			return &Type{
				Kind:      Interface,
				LibPrefix: c.prog.LibPrefix,
				PkgPath:   c.prog.PkgPath,
				PkgName:   c.prog.PkgName,
				Name:      id.Name,
			}
		}
		c.err(t.Pos, "unknown type %q", t.Name)
		return TInvalid
	}
	return TInvalid
}

func (c *Checker) evalConst(e syntax.Expr, sc *scope, typeEnv map[string]GenArg) *ConstVal {
	if e == nil {
		return nil
	}
	switch ex := e.(type) {
	case *syntax.IntLitExpr:
		v := parseIntLiteral(ex.Lexeme)
		if v == nil {
			return nil
		}
		cv := &ConstVal{Type: &Type{Kind: UntypedInt}, IntVal: v}
		c.prog.ConstVals[ex] = cv
		return cv
	case *syntax.FloatLitExpr:
		s := strings.TrimRight(ex.Lexeme, "fF")
		fv, err := strconv.ParseFloat(s, 64)
		if err != nil {
			return nil
		}
		t := TDouble
		if ex.IsFloat {
			t = TFloat
		}
		cv := &ConstVal{Type: t, FloatVal: fv}
		c.prog.ConstVals[ex] = cv
		return cv
	case *syntax.BoolLitExpr:
		return &ConstVal{Type: TBool, BoolVal: ex.Value}
	case *syntax.NilExpr:
		return &ConstVal{Type: &Type{Kind: UntypedNil}}
	case *syntax.CompositeLitExpr:
		if ex.Type == nil {
			return nil
		}
		t := c.resolveType(ex.Type, sc, typeEnv)
		if t == nil || t.Kind == Invalid {
			return nil
		}
		if t.Kind == Bitset && len(ex.Elems) == 0 {
			return &ConstVal{Type: t, IntVal: big.NewInt(0), IsComp: true}
		}
		if len(ex.Elems) == 0 {
			cv := &ConstVal{Type: t, IsComp: true}
			if t.IsInteger() || t.Kind == Char || t.Kind == Enum || t.Kind == SlotHandle {
				cv.IntVal = big.NewInt(0)
			}
			return cv
		}
		elems := make([]*ConstVal, 0, len(ex.Elems))
		for _, el := range ex.Elems {
			if re, ok := el.(*syntax.RangeExpr); ok {
				lo := c.evalConst(re.Low, sc, typeEnv)
				hi := c.evalConst(re.High, sc, typeEnv)
				if lo == nil || hi == nil {
					return nil
				}
				elems = append(elems, lo, hi)
				continue
			}
			ev := c.evalConst(el, sc, typeEnv)
			if ev == nil {
				return nil
			}
			if t.Kind == Array && t.Elem != nil && !c.assignableConst(ev, t.Elem) {
				return nil
			}
			elems = append(elems, ev)
		}
		return &ConstVal{Type: t, Elems: elems, IsComp: true}
	case *syntax.CharLitExpr:
		return &ConstVal{Type: TChar, IntVal: big.NewInt(parseCharLiteral(ex.Lexeme))}
	case *syntax.StringLitExpr:
		u := unquoteString(ex.Lexeme)
		return &ConstVal{Type: &Type{Kind: UntypedString, StrLen: uint64(len(u)) + 1}, StrVal: u}
	case *syntax.IdentExpr:
		if ga, ok := typeEnv[ex.Name]; ok && !ga.IsType {
			if ga.HasInt {
				return &ConstVal{Type: TSizeT, IntVal: new(big.Int).Set(ga.IntVal)}
			}
			if ga.HasB {
				return &ConstVal{Type: TBool, BoolVal: ga.BoolV}
			}
		}
		if gi, ok := c.globalCache[ex.Name]; ok && gi.IsConst {
			return gi.Val
		}
		if sc != nil {
			if b := sc.lookup(ex.Name); b != nil && b.IsConst && b.ConstVal != nil {
				return b.ConstVal
			}
		}
		return nil
	case *syntax.MemberExpr:
		if id, ok := ex.Target.(*syntax.IdentExpr); ok {
			if ei, ok := c.enumCache[id.Name]; ok && ei.Type.EnumInfo != nil {
				for _, m := range ei.Type.EnumInfo.Members {
					if m.Name == ex.Name {
						return &ConstVal{Type: ei.Type, IntVal: big.NewInt(int64(m.Value)), EnumMem: m.Name}
					}
				}
			}
			if _, mod, dep := c.resolveQualified(id.Name); mod != nil {
				if scnst, ok := mod.Consts[ex.Name]; ok {
					if scnst.IsFloat {
						return &ConstVal{Type: scnst.Type, FloatVal: scnst.FloatVal}
					}
					return &ConstVal{Type: scnst.Type, IntVal: big.NewInt(scnst.IntVal)}
				}
			} else if dep != nil {
				if gi := dep.GlobalsByName[ex.Name]; gi != nil && gi.IsConst && gi.Decl != nil && gi.Decl.Vis == syntax.VisPublic {
					return gi.Val
				}
			}
		}
		if inner, ok := ex.Target.(*syntax.MemberExpr); ok {
			if pkgID, ok := inner.Target.(*syntax.IdentExpr); ok {
				var et *Type
				if _, mod, dep := c.resolveQualified(pkgID.Name); mod != nil {
					et = mod.Enums[inner.Name]
				} else if dep != nil {
					if ei := dep.EnumsByName[inner.Name]; ei != nil && ei.Decl != nil && ei.Decl.Vis == syntax.VisPublic {
						et = ei.Type
					}
				}
				if et != nil && et.EnumInfo != nil {
					for _, m := range et.EnumInfo.Members {
						if m.Name == ex.Name {
							return &ConstVal{Type: et, IntVal: big.NewInt(int64(m.Value)), EnumMem: m.Name}
						}
					}
				}
			}
		}
		return nil
	case *syntax.TypeBoundExpr:
		ft := fundamentalKindToType(ex.Kind)
		iv := TypeInterval(ft)
		if ex.Bound == "min" && iv.Lo != nil {
			return &ConstVal{Type: ft, IntVal: new(big.Int).Set(iv.Lo)}
		}
		if ex.Bound == "max" && iv.Hi != nil {
			return &ConstVal{Type: ft, IntVal: new(big.Int).Set(iv.Hi)}
		}
		return nil
	case *syntax.SizeAlignExpr:
		t := c.resolveType(ex.Type, sc, typeEnv)
		if sz, al, ok := typeSizeAlign(t); ok {
			if ex.Op == syntax.ALIGNOF {
				return &ConstVal{Type: TSizeT, IntVal: big.NewInt(al)}
			}
			return &ConstVal{Type: TSizeT, IntVal: big.NewInt(sz)}
		}
		return nil
	case *syntax.ConversionExpr:
		if ex.Type == nil {
			return nil
		}
		dst := c.resolveType(ex.Type, sc, typeEnv)
		if dst == nil || dst.Kind == Invalid {
			return nil
		}
		ov := c.evalConst(ex.Expr, sc, typeEnv)
		if ov == nil {
			return nil
		}
		switch {
		case dst.IsInteger() || dst.Kind == Char || dst.Kind == Bitset:
			if ov.IntVal != nil {
				if dst.Kind == Bitset {
					if ov.IntVal.Sign() < 0 || ov.IntVal.BitLen() > int(dst.Len) {
						return nil
					}
				} else if !dst.FitsInt(ov.IntVal) {
					return nil
				}
				return &ConstVal{Type: dst, IntVal: new(big.Int).Set(ov.IntVal)}
			}
		case dst.IsFloat():
			if ov.IntVal != nil {
				f, _ := new(big.Float).SetInt(ov.IntVal).Float64()
				return &ConstVal{Type: dst, FloatVal: f}
			}
			if ov.Type != nil && (ov.Type.IsFloat() || ov.Type.Kind == UntypedFloat) {
				return &ConstVal{Type: dst, FloatVal: ov.FloatVal}
			}
		case dst.Kind == Bool:
			if ov.Type != nil && ov.Type.Kind == Bool {
				return &ConstVal{Type: TBool, BoolVal: ov.BoolVal}
			}
		}
		return nil
	case *syntax.UnaryExpr:
		ov := c.evalConst(ex.Operand, sc, typeEnv)
		if ov == nil {
			return nil
		}
		switch ex.Op {
		case syntax.MINUS:
			if ov.IntVal != nil {
				if ov.Type != nil && ov.Type.IsUnsignedInt() {
					return nil
				}
				neg := new(big.Int).Neg(ov.IntVal)
				if !c.inConstRequire && ov.Type != nil && ov.Type.IsInteger() && !ov.Type.FitsInt(neg) {
					return nil
				}
				return &ConstVal{Type: ov.Type, IntVal: neg}
			}
			if ov.Type != nil && (ov.Type.IsFloat() || ov.Type.Kind == UntypedFloat) {
				return &ConstVal{Type: ov.Type, FloatVal: -ov.FloatVal}
			}
			return nil
		case syntax.PLUS:
			return ov
		case syntax.BANG:
			if ov.Type != nil && ov.Type.Kind == Bool {
				return &ConstVal{Type: TBool, BoolVal: !ov.BoolVal}
			}
			return nil
		case syntax.TILDE:
			if ov.IntVal != nil && ov.Type != nil && ov.Type.Kind == Bitset {
				if ov.Type.Len > 0 && ov.Type.Len <= 1024 {
					mask := new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), uint(ov.Type.Len)), big.NewInt(1))
					return &ConstVal{Type: ov.Type, IntVal: new(big.Int).Xor(ov.IntVal, mask)}
				}
				return &ConstVal{Type: ov.Type, IntVal: new(big.Int).Not(ov.IntVal)}
			}
		}
		return nil
	case *syntax.BinaryExpr:
		return c.evalConstBinary(ex.Op, c.evalConst(ex.Left, sc, typeEnv), c.evalConst(ex.Right, sc, typeEnv))
	case *syntax.ChainedCmpExpr:
		ok := true
		for i := 0; i < len(ex.Ops); i++ {
			lv := c.evalConst(ex.Operands[i], sc, typeEnv)
			rv := c.evalConst(ex.Operands[i+1], sc, typeEnv)
			if lv == nil || rv == nil || lv.IntVal == nil || rv.IntVal == nil {
				return nil
			}
			cmp := lv.IntVal.Cmp(rv.IntVal)
			if fn, found := cmpPreds[ex.Ops[i]]; found {
				ok = ok && fn(cmp)
			}
		}
		return &ConstVal{Type: TBool, BoolVal: ok}
	}
	return nil
}

var (
	intArithOps = map[syntax.Kind]func(a, b *big.Int) *big.Int{
		syntax.PLUS:    func(a, b *big.Int) *big.Int { return new(big.Int).Add(a, b) },
		syntax.MINUS:   func(a, b *big.Int) *big.Int { return new(big.Int).Sub(a, b) },
		syntax.STAR:    func(a, b *big.Int) *big.Int { return new(big.Int).Mul(a, b) },
		syntax.SLASH:   func(a, b *big.Int) *big.Int { return new(big.Int).Quo(a, b) },
		syntax.PERCENT: func(a, b *big.Int) *big.Int { return new(big.Int).Rem(a, b) },
	}
	bitsetBinOps = map[syntax.Kind]func(a, b *big.Int) *big.Int{
		syntax.AMP:   func(a, b *big.Int) *big.Int { return new(big.Int).And(a, b) },
		syntax.PIPE:  func(a, b *big.Int) *big.Int { return new(big.Int).Or(a, b) },
		syntax.CARET: func(a, b *big.Int) *big.Int { return new(big.Int).Xor(a, b) },
	}
	cmpPreds = map[syntax.Kind]func(cmp int) bool{
		syntax.LT: func(c int) bool { return c < 0 },
		syntax.LE: func(c int) bool { return c <= 0 },
		syntax.GT: func(c int) bool { return c > 0 },
		syntax.GE: func(c int) bool { return c >= 0 },
		syntax.EQ: func(c int) bool { return c == 0 },
		syntax.NE: func(c int) bool { return c != 0 },
	}
	floatArithOps = map[syntax.Kind]func(a, b float64) float64{
		syntax.PLUS:  func(a, b float64) float64 { return a + b },
		syntax.MINUS: func(a, b float64) float64 { return a - b },
		syntax.STAR:  func(a, b float64) float64 { return a * b },
		syntax.SLASH: func(a, b float64) float64 { return a / b },
	}
)

func (c *Checker) evalConstBinary(op syntax.Kind, lv, rv *ConstVal) *ConstVal {
	if lv == nil || rv == nil {
		return nil
	}
	if lv.IntVal != nil && rv.IntVal != nil {
		resT := lv.Type
		if lv.Type != nil && rv.Type != nil {
			if lv.Type.Kind == UntypedInt && rv.Type.Kind != UntypedInt {
				resT = rv.Type
			} else if rv.Type.Kind == UntypedInt && lv.Type.Kind != UntypedInt {
				resT = lv.Type
			} else if ct, ok := CommonNumericType(lv.Type, rv.Type); ok {
				resT = ct
			}
		}
		if fn, ok := intArithOps[op]; ok {
			if (op == syntax.SLASH || op == syntax.PERCENT) && rv.IntVal.Sign() == 0 {
				return nil
			}
			val := fn(lv.IntVal, rv.IntVal)
			if !c.inConstRequire && resT != nil && resT.IsInteger() && !resT.FitsInt(val) {
				return nil
			}
			return &ConstVal{Type: resT, IntVal: val}
		}
		if fn, ok := bitsetBinOps[op]; ok {
			if lv.Type == nil || lv.Type.Kind != Bitset {
				return nil
			}
			return &ConstVal{Type: lv.Type, IntVal: fn(lv.IntVal, rv.IntVal)}
		}
		if op == syntax.SHL || op == syntax.SHR {
			if lv.Type == nil || lv.Type.Kind != Bitset || rv.IntVal.Sign() < 0 || !rv.IntVal.IsUint64() || (lv.Type.Len > 0 && rv.IntVal.Uint64() >= lv.Type.Len) {
				return nil
			}
			sh := uint(rv.IntVal.Uint64())
			if op == syntax.SHR {
				return &ConstVal{Type: lv.Type, IntVal: new(big.Int).Rsh(lv.IntVal, sh)}
			}
			res := new(big.Int).Lsh(lv.IntVal, sh)
			if lv.Type.Len > 0 && lv.Type.Len <= 1024 {
				mask := new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), uint(lv.Type.Len)), big.NewInt(1))
				res.And(res, mask)
			}
			return &ConstVal{Type: lv.Type, IntVal: res}
		}
		if fn, ok := cmpPreds[op]; ok {
			return &ConstVal{Type: TBool, BoolVal: fn(lv.IntVal.Cmp(rv.IntVal))}
		}
	}
	if lv.Type != nil && rv.Type != nil && (lv.Type.IsFloat() || rv.Type.IsFloat() || lv.Type.Kind == UntypedFloat || rv.Type.Kind == UntypedFloat) {
		lf, lOk := constAsFloat(lv)
		rf, rOk := constAsFloat(rv)
		if lOk && rOk {
			ft := lv.Type
			if ft == nil || ft.Kind == UntypedInt || ft.Kind == UntypedFloat {
				ft = rv.Type
			}
			if ft == nil || ft.Kind == UntypedInt {
				ft = &Type{Kind: UntypedFloat}
			}
			if fn, ok := floatArithOps[op]; ok {
				if op == syntax.SLASH && rf == 0 {
					return nil
				}
				return &ConstVal{Type: ft, FloatVal: fn(lf, rf)}
			}
			if fn, ok := cmpPreds[op]; ok && op != syntax.EQ && op != syntax.NE {
				cmp := 0
				if lf < rf {
					cmp = -1
				} else if lf > rf {
					cmp = 1
				}
				return &ConstVal{Type: TBool, BoolVal: fn(cmp)}
			}
		}
	}
	if lv.Type != nil && lv.Type.Kind == Bool && rv.Type != nil && rv.Type.Kind == Bool {
		switch op {
		case syntax.LAND:
			return &ConstVal{Type: TBool, BoolVal: lv.BoolVal && rv.BoolVal}
		case syntax.LOR:
			return &ConstVal{Type: TBool, BoolVal: lv.BoolVal || rv.BoolVal}
		case syntax.EQ:
			return &ConstVal{Type: TBool, BoolVal: lv.BoolVal == rv.BoolVal}
		case syntax.NE:
			return &ConstVal{Type: TBool, BoolVal: lv.BoolVal != rv.BoolVal}
		}
	}
	return nil
}

func floatFitsDst(f float64, dst *Type) bool {
	return !math.IsNaN(f) && !math.IsInf(f, 0) && (dst.Kind != Float || math.Abs(f) <= math.MaxFloat32)
}

func (c *Checker) assignableConst(cv *ConstVal, dst *Type) bool {
	if cv == nil {
		return false
	}
	if cv.Type.Kind == UntypedInt && dst.IsInteger() {
		return dst.FitsInt(cv.IntVal)
	}
	if cv.Type.Kind == UntypedInt && dst.IsFloat() {
		f, _ := new(big.Float).SetInt(cv.IntVal).Float64()
		return floatFitsDst(f, dst)
	}
	if cv.Type.Kind == UntypedFloat && dst.IsFloat() {
		return floatFitsDst(cv.FloatVal, dst)
	}
	return CanImplicitlyConvert(cv.Type, dst)
}

func (c *Checker) assignableExpr(e syntax.Expr, src, dst *Type) bool {
	if src == nil || dst == nil || src.Kind == Invalid || dst.Kind == Invalid {
		return true
	}
	// Preserve pointer mutability: immut T* must NOT pass for mutable T*.
	if dst.Kind == Pointer {
		if src.Kind == Pointer {
			if src.IsImmut && !dst.IsImmut {
				return false
			}
			return CanImplicitlyConvert(src, dst)
		}
		// Auto-dereference write through mutable pointer
		if dst.IsImmut {
			return false
		}
		if dst.Elem != nil {
			dst = dst.Elem
		}
	} else if src.Kind == Pointer && src.Elem != nil {
		// reads through T* auto-dereference to T.
		src = src.Elem
	}
	if src.Kind == Nullable && dst.Kind != Nullable {
		src = c.narrowNotNil(e, src)
	}
	if src.Kind == UntypedInt {
		if dst.IsInteger() {
			if cv := c.evalConst(e, c.curScope, c.curTypeEnv); cv != nil && cv.IntVal != nil {
				return dst.FitsInt(cv.IntVal)
			}
			return true
		}
		if dst.IsFloat() {
			if cv := c.evalConst(e, c.curScope, c.curTypeEnv); cv != nil && cv.IntVal != nil {
				fv, _ := new(big.Float).SetInt(cv.IntVal).Float64()
				return floatFitsDst(fv, dst)
			}
			return true
		}
	}
	if src.Kind == UntypedFloat && dst.IsFloat() {
		if cv := c.evalConst(e, c.curScope, c.curTypeEnv); cv != nil {
			return floatFitsDst(cv.FloatVal, dst)
		}
		return true
	}
	return CanImplicitlyConvert(src, dst)
}

func (c *Checker) assignableCallArg(e syntax.Expr, src, dst *Type) bool {
	if src == nil || dst == nil || src.Kind == Invalid || dst.Kind == Invalid {
		return true
	}
	if dst.Kind == Pointer {
		if src.Kind != Pointer {
			return false
		}
		if src.IsImmut && !dst.IsImmut {
			return false
		}
		return CanImplicitlyConvert(src, dst)
	}
	return c.assignableExpr(e, src, dst)
}

func (c *Checker) isImmutLValue(e syntax.Expr, sc *scope) (bool, string) {
	switch ex := e.(type) {
	case *syntax.IdentExpr:
		if b := sc.lookup(ex.Name); b != nil {
			if b.IsConst {
				return true, fmt.Sprintf("const binding %q", ex.Name)
			}
			if b.IsImmut {
				return true, fmt.Sprintf("immut binding %q", ex.Name)
			}
			if b.Type != nil && b.Type.IsImmut {
				return true, fmt.Sprintf("immut value %q", ex.Name)
			}
		} else if gi, ok := c.globalCache[ex.Name]; ok && gi != nil {
			if gi.IsConst {
				return true, fmt.Sprintf("const global %q", ex.Name)
			}
			return true, fmt.Sprintf("immut global %q", ex.Name)
		}
	case *syntax.MemberExpr:
		if ex.Name == "len" {
			if tt := c.prog.ExprTypes[ex.Target]; tt != nil {
				base := derefPtr(tt)
				if base.Kind == Array || base.Kind == View || base.Kind == Vec {
					return true, ".len property"
				}
			}
		}
		if tt := c.prog.ExprTypes[ex.Target]; tt != nil && tt.IsImmut {
			return true, fmt.Sprintf("field %q of immut %s", ex.Name, tt)
		}
		return c.isImmutLValue(ex.Target, sc)
	case *syntax.IndexExpr:
		if tt := c.prog.ExprTypes[ex.Target]; tt != nil && tt.IsImmut {
			return true, fmt.Sprintf("element of immut %s", tt)
		}
		return c.isImmutLValue(ex.Target, sc)
	case *syntax.UnaryExpr:
		if ex.Op == syntax.STAR {
			if pt := c.prog.ExprTypes[ex.Operand]; pt != nil && pt.Kind == Pointer && pt.IsImmut {
				return true, fmt.Sprintf("dereference of immut pointer %s", pt)
			}
		}
	}
	return false, ""
}

func (c *Checker) checkFieldInvariantVS(pos syntax.Pos, si *StructType, fieldName string, vs VarState) {
	if !c.prog.Opts.VRACheck || c.vraState == nil || c.vraState.Bot || si == nil {
		return
	}
	for _, f := range si.Fields {
		if f.Name == fieldName && len(f.Invariants) > 0 {
			tmp := c.vraState.Clone()
			tmp.SetVar(f.Name, vs)
			prev := c.vraState
			c.vraState = tmp
			for _, rawInv := range f.Invariants {
				if invExpr, ok := rawInv.(syntax.Expr); ok {
					c.vraCheckContract(pos, invExpr, "private field invariant on "+f.Name)
				}
			}
			c.vraState = prev
			return
		}
	}
}

func (c *Checker) checkServiceCallAccess(pos syntax.Pos, fi *FuncInstance, sc *scope) {
	if fi.IsService && !sc.inMain {
		c.err(pos, "service function %q can only be called directly from main", fi.Name)
	} else if fi.IsService && sc.inMain {
		reported := false
		for cur := sc; cur != nil; cur = cur.parent {
			for _, b := range cur.vars {
				if b.Type != nil && b.Type.ContainsSecret() {
					c.err(pos, "service call %q is prohibited while secret local %q is live in main", fi.Name, b.Name)
					reported = true
					break
				}
			}
			if reported {
				break
			}
		}
		if !reported && sc.fn != nil && sc.fn.HasSecret {
			c.err(pos, "service call %q is prohibited in main when main contains secret locals", fi.Name)
			reported = true
		}
		c.mainSvcCalls = append(c.mainSvcCalls, mainSvcCall{pos: pos, name: fi.Name, reported: reported})
	}
}

func (c *Checker) rejectInterfaceOutsideParam(pos syntax.Pos, t *Type, ctx string) {
	if t == nil {
		return
	}
	switch t.Kind {
	case Interface:
		c.err(pos, "interface type %s is only permitted in function parameter position, not %s", t, ctx)
	case Pointer, Array, Nullable, View, Vec, Slot, Stream:
		c.rejectInterfaceOutsideParam(pos, t.Elem, ctx)
	}
}

func isOSHandleType(t *Type) bool {
	if t == nil || t.Kind != Struct {
		return false
	}
	if t.PkgPath == EncodePkgPath("std/fs") && (t.Name == "File" || t.Name == "Dir") {
		return true
	}
	if t.PkgPath == EncodePkgPath("std/net") && (t.Name == "TcpConn" || t.Name == "TcpListener" || t.Name == "UdpSocket") {
		return true
	}
	return false
}

func isConstExprSyntax(e syntax.Expr) bool {
	switch e.(type) {
	case *syntax.IntLitExpr, *syntax.FloatLitExpr, *syntax.CharLitExpr, *syntax.StringLitExpr, *syntax.BoolLitExpr, *syntax.NilExpr:
		return true
	}
	return false
}

func (c *Checker) checkEqCompatible(pos syntax.Pos, op syntax.Kind, lt, rt *Type) {
	l := StripSecret(lt)
	r := StripSecret(rt)
	if l.Kind == UntypedInt && (r.IsInteger() || r.Kind == Char) {
		return
	}
	if r.Kind == UntypedInt && (l.IsInteger() || l.Kind == Char) {
		return
	}
	if l.Kind == Bitset && r.Kind == Bitset {
		if l.Len != r.Len {
			c.err(pos, "operator %s bitset width mismatch: %s vs %s", op, lt, rt)
		}
		return
	}
	if l.Kind == Enum && r.Kind == Enum {
		if !Equal(l, r) {
			c.err(pos, "operator %s incompatible enum types %s and %s", op, lt, rt)
		}
		return
	}
	if l.IsNumeric() && r.IsNumeric() {
		if _, ok := CommonNumericType(l, r); !ok {
			c.err(pos, "operator %s incompatible numeric types %s and %s", op, lt, rt)
		}
		return
	}
	if l.Kind != r.Kind {
		c.err(pos, "operator %s incompatible operand types %s and %s", op, lt, rt)
	}
}

func (c *Checker) checkOrderedOperands(pos syntax.Pos, op syntax.Kind, lt, rt *Type) {
	l := StripSecret(derefPtr(lt))
	r := StripSecret(derefPtr(rt))
	if l.Kind == Invalid || r.Kind == Invalid {
		return
	}
	// Element-wise array comparisons: only scalar-to-array broadcast is ordered;
	// array-to-array relational comparisons are rejected.
	if l.Kind == Array && r.Kind == Array {
		c.err(pos, "relational operator %s is prohibited on array-to-array operands %s and %s", op, lt, rt)
		return
	} else if l.Kind == Array && l.Elem != nil && l.Elem.Kind != Array && (l.Elem.IsInteger() || l.Elem.Kind == Char) {
		c.checkOrderedOperands(pos, op, l.Elem, r)
		return
	} else if r.Kind == Array && r.Elem != nil && r.Elem.Kind != Array && (r.Elem.IsInteger() || r.Elem.Kind == Char) {
		c.checkOrderedOperands(pos, op, l, r.Elem)
		return
	}
	if l.Kind == UntypedInt && (r.IsNumeric() || r.Kind == Char || r.Kind == UntypedInt || r.Kind == UntypedFloat) {
		return
	}
	if r.Kind == UntypedInt && (l.IsNumeric() || l.Kind == Char || l.Kind == UntypedFloat) {
		return
	}
	if l.Kind == UntypedFloat && (r.IsFloat() || r.Kind == UntypedFloat) {
		return
	}
	if r.Kind == UntypedFloat && l.IsFloat() {
		return
	}
	if l.Kind == Char && r.Kind == Char {
		return
	}
	if l.IsNumeric() && r.IsNumeric() {
		if _, ok := CommonNumericType(l, r); !ok {
			c.err(pos, "operator %s incompatible numeric types %s and %s", op, lt, rt)
		}
		return
	}
	c.err(pos, "operator %s requires compatible numeric or char operands, got %s and %s", op, lt, rt)
}

var compoundOpMap = map[syntax.Kind]syntax.Kind{
	syntax.PLUS_EQ: syntax.PLUS, syntax.MINUS_EQ: syntax.MINUS, syntax.STAR_EQ: syntax.STAR,
	syntax.SLASH_EQ: syntax.SLASH, syntax.PCT_EQ: syntax.PERCENT, syntax.AMP_EQ: syntax.AMP,
	syntax.PIPE_EQ: syntax.PIPE, syntax.CARET_EQ: syntax.CARET, syntax.SHL_EQ: syntax.SHL, syntax.SHR_EQ: syntax.SHR,
}

func compoundToBinaryOp(op syntax.Kind) (syntax.Kind, bool) {
	b, ok := compoundOpMap[op]
	return b, ok
}

func defaultLiteralType(t *Type) *Type {
	if t == nil {
		return TInvalid
	}
	switch t.Kind {
	case UntypedInt:
		return TI32
	case UntypedFloat:
		return TDouble
	case UntypedString:
		return MakeArray(TChar, t.StrLen)
	}
	return t
}

var fundamentalTypeMap = map[syntax.Kind]*Type{
	syntax.KW_INT: TI32, syntax.KW_I32: TI32, syntax.KW_I8: TI8, syntax.KW_I16: TI16, syntax.KW_I64: TI64,
	syntax.KW_UI8: TUI8, syntax.KW_UI16: TUI16, syntax.KW_UI32: TUI32, syntax.KW_UI64: TUI64,
	syntax.KW_SIZE_T: TSizeT, syntax.KW_FLOAT: TFloat, syntax.KW_DOUBLE: TDouble,
	syntax.KW_BOOL: TBool, syntax.KW_CHAR: TChar, syntax.KW_VOID: TVoid,
}

func fundamentalKindToType(k syntax.Kind) *Type {
	if t, ok := fundamentalTypeMap[k]; ok {
		return t
	}
	return TInvalid
}

func switchConstKey(cv *ConstVal) string {
	if cv == nil {
		return ""
	}
	if cv.EnumMem != "" {
		return "enum:" + cv.EnumMem
	}
	if cv.IntVal != nil {
		return "int:" + cv.IntVal.String()
	}
	if cv.Type != nil && cv.Type.Kind == Bool {
		if cv.BoolVal {
			return "bool:true"
		}
		return "bool:false"
	}
	if cv.StrVal != "" {
		return "str:" + cv.StrVal
	}
	return ""
}

func parseIntLiteral(s string) *big.Int {
	base, body := 10, s
	if len(s) >= 2 && s[0] == '0' {
		switch s[1] | 0x20 {
		case 'x':
			base, body = 16, s[2:]
		case 'b':
			base, body = 2, s[2:]
		case 'o':
			base, body = 8, s[2:]
		}
	}
	if v, ok := new(big.Int).SetString(body, base); ok {
		return v
	}
	return nil
}

// TypeSizeAlign computes the C-ABI size and alignment in bytes for t.
func TypeSizeAlign(t *Type) (size int64, align int64, ok bool) {
	return typeSizeAlign(t)
}

func typeSizeAlign(t *Type) (size int64, align int64, ok bool) {
	if t == nil {
		return 0, 0, false
	}
	if bw := t.BitWidth(); bw > 0 {
		sz := int64((bw + 7) / 8)
		if t.Kind == Bitset {
			if t.Len > 64 {
				return sz, 1, true
			}
			switch {
			case sz <= 1:
				return 1, 1, true
			case sz <= 2:
				return 2, 2, true
			case sz <= 4:
				return 4, 4, true
			default:
				return 8, 8, true
			}
		}
		return sz, sz, true
	}
	switch t.Kind {
	case SlotHandle:
		return 16, 8, true
	case Pointer:
		return 8, 8, true
	case View:
		return 16, 8, true
	case Nullable:
		esz, eal, eok := typeSizeAlign(t.Elem)
		if !eok {
			return 0, 0, false
		}
		// struct { T value; uint8_t valid; } padded to eal
		sz := (1 + eal - 1) &^ (eal - 1)
		sz += esz
		sz = (sz + eal - 1) &^ (eal - 1)
		return sz, eal, true
	case Array:
		esz, eal, eok := typeSizeAlign(t.Elem)
		if !eok {
			return 0, 0, false
		}
		return int64(t.Len) * esz, eal, true
	case Struct, Box:
		if t.StructInfo == nil {
			return 0, 0, false
		}
		if len(t.StructInfo.Fields) == 0 {
			return 1, 1, true
		}
		var offset, maxAlign int64 = 0, 1
		for _, f := range t.StructInfo.Fields {
			fsz, fal, fok := typeSizeAlign(f.Type)
			if !fok || fal <= 0 {
				return 0, 0, false
			}
			if fal > maxAlign {
				maxAlign = fal
			}
			offset = (offset + fal - 1) &^ (fal - 1)
			offset += fsz
		}
		total := (offset + maxAlign - 1) &^ (maxAlign - 1)
		return total, maxAlign, true
	}
	return 0, 0, false
}

var simpleEscapes = map[byte]byte{
	'n': '\n', 'r': '\r', 't': '\t', 'a': '\a', 'b': '\b', 'f': '\f', 'v': '\v',
	'?': '?', '\\': '\\', '\'': '\'', '"': '"',
}

func parseEscape(s string, i int) (byte, int) {
	if i >= len(s) {
		return 0, i
	}
	ch := s[i]
	if b, ok := simpleEscapes[ch]; ok {
		return b, i + 1
	}
	if ch == 'x' {
		val, j := 0, i+1
		for j < len(s) && j-i-1 < 2 {
			d := s[j]
			switch {
			case d >= '0' && d <= '9':
				val = val*16 + int(d-'0')
			case (d|0x20) >= 'a' && (d|0x20) <= 'f':
				val = val*16 + int((d|0x20)-'a'+10)
			default:
				goto hexDone
			}
			j++
		}
	hexDone:
		if j > i+1 {
			return byte(val), j
		}
		return 'x', i + 1
	}
	if ch >= '0' && ch <= '7' {
		val, j := int(ch-'0'), i+1
		for j < len(s) && j-i < 3 && s[j] >= '0' && s[j] <= '7' {
			val = val*8 + int(s[j]-'0')
			j++
		}
		return byte(val), j
	}
	return ch, i + 1
}

func parseCharLiteral(s string) int64 {
	if len(s) < 3 {
		return 0
	}
	inner := s[1 : len(s)-1]
	if inner[0] == '\\' && len(inner) >= 2 {
		b, _ := parseEscape(inner, 1)
		return int64(b)
	}
	return int64(inner[0])
}

func unquoteString(s string) string {
	if len(s) < 2 {
		return s
	}
	inner := s[1 : len(s)-1]
	var b strings.Builder
	for i := 0; i < len(inner); i++ {
		if inner[i] == '\\' && i+1 < len(inner) {
			ch, next := parseEscape(inner, i+1)
			b.WriteByte(ch)
			i = next - 1
		} else {
			b.WriteByte(inner[i])
		}
	}
	return b.String()
}

func isOrContainsSecondClass(t *Type) bool {
	if t == nil {
		return false
	}
	if t.IsSecondClass() {
		return true
	}
	if t.Kind == Array && t.Elem != nil {
		return isOrContainsSecondClass(t.Elem)
	}
	return false
}

func findUninitBoxRef(t *Type, name string) (*Type, string, bool) {
	if t == nil {
		return nil, "", false
	}
	switch t.Kind {
	case Pointer, View:
		return t, name, true
	case Box:
		if t.StructInfo != nil {
			for _, f := range t.StructInfo.Fields {
				if ft, fn, has := findUninitBoxRef(f.Type, name+"."+f.Name); has {
					return ft, fn, true
				}
			}
		}
	case Array:
		return findUninitBoxRef(t.Elem, name+"[]")
	}
	return nil, "", false
}

func isInvariantEligibleType(t *Type) bool {
	if t == nil || t.Kind == Invalid {
		return true
	}
	t = StripImmut(StripSecret(t))
	if t.IsInteger() || t.Kind == Bool || t.Kind == Char || t.Kind == Enum || t.Kind == Bitset {
		return true
	}
	if t.Kind == Nullable && t.Elem != nil {
		inner := StripImmut(StripSecret(t.Elem))
		return inner.IsInteger() || inner.Kind == Bool || inner.Kind == Char || inner.Kind == Enum || inner.Kind == Bitset
	}
	if t.Kind == Array && t.Elem != nil {
		inner := StripImmut(StripSecret(t.Elem))
		return inner.IsInteger() || inner.Kind == Char
	}
	return false
}

func unwrapSliceArg(e syntax.Expr) *syntax.SliceExpr {
	for {
		if sl, ok := e.(*syntax.SliceExpr); ok {
			return sl
		}
		if conv, ok := e.(*syntax.ConversionExpr); ok && conv.Expr != nil {
			e = conv.Expr
			continue
		}
		return nil
	}
}

func (c *Checker) isVecOrSlotElem(e syntax.Expr) bool {
	for e != nil {
		switch ex := e.(type) {
		case *syntax.IndexExpr:
			if tt := c.prog.ExprTypes[ex.Target]; tt != nil {
				base := derefPtr(tt)
				if base.Kind == Vec || base.Kind == Slot {
					return true
				}
			}
			e = ex.Target
		case *syntax.MemberExpr:
			e = ex.Target
		default:
			return false
		}
	}
	return false
}

func (c *Checker) isTiledElem(e syntax.Expr) bool {
	for e != nil {
		switch ex := e.(type) {
		case *syntax.IndexExpr:
			if tt := c.prog.ExprTypes[ex.Target]; tt != nil {
				if derefPtr(tt).Tiled {
					return true
				}
			}
			e = ex.Target
		case *syntax.MemberExpr:
			e = ex.Target
		default:
			return false
		}
	}
	return false
}

func (c *Checker) checkSubstTiled(pos syntax.Pos, t *Type) {
	if t == nil || t.Elem == nil {
		return
	}
	if t.Tiled && t.Elem.Kind != GenericParam {
		switch t.Kind {
		case Array:
			c.validateTiledElem(pos, t.Elem, "array")
		case Vec:
			c.validateTiledElem(pos, t.Elem, "vec")
		case Slot:
			c.validateTiledElem(pos, t.Elem, "slot")
		}
	}
	switch t.Kind {
	case Pointer, View, Nullable, Array, Vec, Slot:
		c.checkSubstTiled(pos, t.Elem)
	}
}

func (c *Checker) validateTiledElem(pos syntax.Pos, elem *Type, container string) {
	if elem == nil || elem.Kind != Struct || elem.StructInfo == nil {
		c.err(pos, "tiled %s element type must be a flat struct, got %s", container, elem)
		return
	}
	if elem.ContainsSecret() {
		c.err(pos, "tiled %s cannot hold struct %s containing secret fields", container, elem)
		return
	}
	visited := make(map[*Type]bool)
	c.validateTiledStructFields(pos, elem, elem, container, visited)
}

func (c *Checker) validateTiledStructFields(pos syntax.Pos, root, cur *Type, container string, visited map[*Type]bool) {
	if cur == nil || cur.Kind != Struct || cur.StructInfo == nil || visited[cur] {
		return
	}
	visited[cur] = true
	for _, f := range cur.StructInfo.Fields {
		ft := f.Type
		if ft == nil {
			continue
		}
		if isDisallowedTiledFieldType(ft) {
			c.err(pos, "tiled %s element struct %s field %q has unsupported type %s", container, root, f.Name, ft)
			continue
		}
		base := ft
		disallowed := false
		for base != nil && (base.Kind == Array || base.Kind == Nullable) {
			if base.Tiled {
				disallowed = true
				break
			}
			base = base.Elem
		}
		if disallowed || (base != nil && isDisallowedTiledFieldType(base)) {
			c.err(pos, "tiled %s element struct %s field %q has unsupported type %s", container, root, f.Name, ft)
			continue
		}
		if base != nil && base.Kind == Struct && base.StructInfo != nil {
			c.validateTiledStructFields(pos, root, base, container, visited)
		}
	}
}

func isDisallowedTiledFieldType(t *Type) bool {
	if t == nil {
		return false
	}
	if t.Kind == Nullable {
		return isDisallowedTiledFieldType(t.Elem)
	}
	return t.Tiled || t.Kind == Vec || t.Kind == Slot || t.Kind == Stream ||
		t.Kind == View || t.Kind == Pointer || t.Kind == Box || t.Kind == Interface
}

func (c *Checker) rootIsConstOrImmut(e syntax.Expr, sc *scope) bool {
	for {
		switch ex := e.(type) {
		case *syntax.MemberExpr:
			e = ex.Target
		case *syntax.IndexExpr:
			e = ex.Target
		case *syntax.IdentExpr:
			if sc != nil {
				if b := sc.lookup(ex.Name); b != nil {
					return b.IsConst || b.IsImmut
				}
			}
			if _, ok := c.globalCache[ex.Name]; ok {
				return true
			}
			return false
		default:
			return false
		}
	}
}

func (c *Checker) isPrivateInvField(e syntax.Expr) bool {
	for {
		if ix, ok := e.(*syntax.IndexExpr); ok {
			e = ix.Target
			continue
		}
		break
	}
	me, ok := e.(*syntax.MemberExpr)
	if !ok {
		return false
	}
	tt := c.prog.ExprTypes[me.Target]
	if tt == nil {
		return false
	}
	base := derefPtr(tt)
	if (base.Kind == Struct || base.Kind == Box) && base.StructInfo != nil {
		for _, f := range base.StructInfo.Fields {
			if f.Name == me.Name && f.IsPrivate && f.HasInv {
				return true
			}
		}
	}
	return false
}

func isLvalueExpr(e syntax.Expr) bool {
	switch ex := e.(type) {
	case *syntax.IdentExpr, *syntax.ThisExpr:
		return true
	case *syntax.MemberExpr:
		return isLvalueExpr(ex.Target)
	case *syntax.IndexExpr:
		return isLvalueExpr(ex.Target)
	case *syntax.UnaryExpr:
		return ex.Op == syntax.STAR
	}
	return false
}
