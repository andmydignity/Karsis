package c17

import (
	"fmt"
	"math/big"
	"strings"

	"karsis/ir"
	"karsis/sema"
	"karsis/syntax"
	"karsis/targets/shared"
)

func (g *generator) emitBlockExit(b *strings.Builder) {
	if len(g.exitStack) > 0 {
		entries := g.exitStack[len(g.exitStack)-1]
		for i := len(entries) - 1; i >= 0; i-- {
			if len(entries[i].def) > 0 {
				for _, sub := range entries[i].def {
					g.emitStmt(b, sub)
				}
			} else if entries[i].cln != "" {
				g.line(b, "%s", entries[i].cln)
			}
		}
	}
}

func stripOuterParens(s string) string {
	for len(s) >= 2 && s[0] == '(' && s[len(s)-1] == ')' {
		depth := 0
		balanced := true
		for i := 0; i < len(s)-1; i++ {
			if s[i] == '(' {
				depth++
			} else if s[i] == ')' {
				depth--
				if depth == 0 {
					balanced = false
					break
				}
			}
		}
		if !balanced {
			break
		}
		s = s[1 : len(s)-1]
	}
	return s
}

func (g *generator) hasPendingExits() bool {
	for _, entries := range g.exitStack {
		if len(entries) > 0 {
			return true
		}
	}
	return false
}

func (g *generator) emitAllExits(b *strings.Builder) {
	g.emitExitsDownTo(b, 0)
}

func (g *generator) emitExitsDownTo(b *strings.Builder, targetDepth int) {
	for depth := len(g.exitStack) - 1; depth >= targetDepth && depth >= 0; depth-- {
		entries := g.exitStack[depth]
		for i := len(entries) - 1; i >= 0; i-- {
			if len(entries[i].def) > 0 {
				for _, sub := range entries[i].def {
					g.emitStmt(b, sub)
				}
			} else if entries[i].cln != "" {
				g.line(b, "%s", entries[i].cln)
			}
		}
	}
}

func (g *generator) withExitScope(b *strings.Builder, fn func()) {
	g.exitStack = append(g.exitStack, nil)
	fn()
	g.emitBlockExit(b)
	g.exitStack = g.exitStack[:len(g.exitStack)-1]
}

func (g *generator) emitSingleVarDecl(b *strings.Builder, name string, ty *sema.Type, initExpr ir.Expr) {
	if ty == nil && initExpr != nil {
		ty = initExpr.Type()
	}
	g.varTypes[name] = ty
	ct := g.cType(ty)
	if name != "_" && ty != nil && ty.Kind != sema.Nullable {
		if call, ok := initExpr.(*ir.CallExpr); ok && call.Target != nil && call.Target.Kind == sema.CallCtor && call.Target.StructInst != nil {
			si := call.Target.StructInst
			v := mangleVar(name)
			g.line(b, "%s %s = {0};", si.CName, v)
			args := []string{"&" + v}
			for i, a := range call.Args {
				var pHint *sema.Type
				if i < len(si.CtorParams) {
					pHint = si.CtorParams[i].Type
				}
				ac := g.emitExprC(b, a, pHint)
				args = append(args, g.wrapNullableIfNeeded(ac, a.Type(), pHint))
			}
			g.line(b, "%s_CTOR(%s);", si.CName, strings.Join(args, ", "))
			g.registerCleanup(b, ty, v)
			return
		}
	}
	init := g.emitExprC(b, initExpr, ty)
	var srcT *sema.Type
	if initExpr != nil {
		srcT = initExpr.Type()
	}
	if srcT != nil && srcT.Kind == sema.Pointer && ty != nil && ty.Kind != sema.Pointer && ty.Kind != sema.Void {
		init = "(*(" + init + "))"
		srcT = srcT.Elem
	}
	init = g.wrapNullableIfNeeded(init, srcT, ty)
	if name == "_" {
		g.line(b, "(void)(%s);", init)
		return
	}
	g.line(b, "%s %s = %s;", ct, mangleVar(name), init)
	g.registerCleanup(b, ty, mangleVar(name))
}

func (g *generator) emitLoopBody(b *strings.Builder, stmts []ir.Stmt, contLbl ...string) {
	g.breakExitStack = append(g.breakExitStack, len(g.exitStack))
	g.continueExitStack = append(g.continueExitStack, len(g.exitStack))
	g.withExitScope(b, func() {
		for _, sub := range stmts {
			g.emitStmt(b, sub)
		}
	})
	if len(contLbl) > 0 && contLbl[0] != "" {
		g.line(b, "%s:;", contLbl[0])
	}
	g.continueExitStack = g.continueExitStack[:len(g.continueExitStack)-1]
	g.breakExitStack = g.breakExitStack[:len(g.breakExitStack)-1]
}

func (g *generator) pushLoopLabel(label string) (loopLabelInfo, func()) {
	if label == "" {
		return loopLabelInfo{}, func() {}
	}
	if g.loopLabels == nil {
		g.loopLabels = make(map[string]loopLabelInfo)
	}
	info := loopLabelInfo{
		brk:       g.nextTmp("LBL_BRK"),
		cont:      g.nextTmp("LBL_CONT"),
		exitDepth: len(g.exitStack),
	}
	prev, had := g.loopLabels[label]
	g.loopLabels[label] = info
	return info, func() {
		if had {
			g.loopLabels[label] = prev
		} else {
			delete(g.loopLabels, label)
		}
	}
}

func (g *generator) currentIsSecret() bool {
	return (g.curFn != nil && g.curFn.HasSecret) || methodTouchesSecret(g.curMethod)
}

func (g *generator) emitReturnPreEpilogue(b *strings.Builder) {
	g.emitAllExits(b)
	g.emitEnsureChecks(b, g.currentContracts())
}

func (g *generator) emitReturnPostEpilogue(b *strings.Builder) {
	g.emitRetWipes(b)
	if g.currentIsSecret() {
		g.line(b, "KARSIS_SCRUB_REGS();")
	}
}

func (g *generator) emitReturnEpilogue(b *strings.Builder) {
	g.emitReturnPreEpilogue(b)
	g.emitReturnPostEpilogue(b)
}

type discWipe struct {
	tmp string
	cn  string
}

func (g *generator) pushDiscWipe(b *strings.Builder, wipes *[]discWipe, tmp string) {
	cn := g.pushWipeNode(b, tmp)
	*wipes = append(*wipes, discWipe{tmp: tmp, cn: cn})
}

func (g *generator) popDiscWipes(b *strings.Builder, wipes []discWipe) {
	for i := len(wipes) - 1; i >= 0; i-- {
		dw := wipes[i]
		g.line(b, "KARSIS_CLEANUP_POP(&%s); KARSIS_WIPE_BYTES(&%s, sizeof(%s));", dw.cn, dw.tmp, dw.tmp)
	}
}

func (g *generator) emitTryErrReturn(b *strings.Builder, errVar string) {
	if len(g.retTypes) == 1 {
		g.emitReturnEpilogue(b)
		g.line(b, "return %s;", errVar)
		return
	}
	for i := 0; i < len(g.retTypes)-1; i++ {
		g.line(b, "*ret_%d = (%s){0};", i, g.cType(g.retTypes[i]))
	}
	g.line(b, "*ret_%d = %s;", len(g.retTypes)-1, errVar)
	g.emitReturnEpilogue(b)
	g.line(b, "return;")
}

func (g *generator) emitEndLoopLabel(b *strings.Builder, lbl loopLabelInfo, popLbl func()) {
	popLbl()
	if lbl.brk != "" {
		g.line(b, "%s:;", lbl.brk)
	}
}

func (g *generator) emitTryErrCheck(b *strings.Builder, errTmp string, hasOk bool, okVal int64, errT *sema.Type) {
	g.line(b, "if (%s != %s) {", errTmp, g.enumOkValueC(hasOk, okVal, errT))
	g.indent++
	g.emitTryErrReturn(b, errTmp)
	g.indent--
	g.line(b, "}")
}

func (g *generator) emitTryExprC(b *strings.Builder, ex *ir.TryExpr, _ *sema.Type) string {
	resT := ex.Type()
	errT := g.retTypes[len(g.retTypes)-1]
	errTmp := g.nextTmp("TRYE")
	if ex.Call != nil && resT != nil && resT.Kind != sema.Void {
		valTmp := g.nextTmp("TRYV")
		g.line(b, "%s %s = {0}; %s %s = {0};", g.cType(resT), valTmp, g.cType(errT), errTmp)
		g.emitMultiCall(b, ex.Call, []string{"&" + valTmp, "&" + errTmp})
		g.emitTryErrCheck(b, errTmp, ex.HasOkValue, ex.OkValue, errT)
		return valTmp
	}
	var errExpr ir.Expr
	if ex.Call != nil {
		errExpr = ex.Call
	}
	errVal := g.emitExprC(b, errExpr, errT)
	g.line(b, "%s %s = %s;", g.cType(errT), errTmp, errVal)
	g.emitTryErrCheck(b, errTmp, ex.HasOkValue, ex.OkValue, errT)
	return "((void)0)"
}

func (g *generator) enumOkValueC(hasOk bool, okVal int64, errT *sema.Type) string {
	if hasOk {
		return fmt.Sprintf("%d", okVal)
	}
	v, _ := shared.EnumOkValue(errT)
	return fmt.Sprintf("%d", v)
}

func (g *generator) emitBreakableBlock(b *strings.Builder, stmts []ir.Stmt) {
	g.breakExitStack = append(g.breakExitStack, len(g.exitStack))
	g.withExitScope(b, func() {
		for _, sub := range stmts {
			g.emitStmt(b, sub)
		}
	})
	g.breakExitStack = g.breakExitStack[:len(g.breakExitStack)-1]
}

func (g *generator) emitStmt(b *strings.Builder, st ir.Stmt) {
	if st == nil {
		return
	}
	g.emitCommentsBefore(b, st.Pos())
	switch s := st.(type) {
	case *ir.BlockStmt:
		g.line(b, "{")
		g.indent++
		g.withExitScope(b, func() {
			for _, sub := range s.Stmts {
				g.emitStmt(b, sub)
			}
		})
		g.indent--
		g.line(b, "}")
	case *ir.RawStmt:
		// Compile-time only (*syntax.LocalTypeAliasStmt, *syntax.ConstRequireStmt)
	case *ir.DeferStmt:
		if len(g.exitStack) > 0 {
			g.exitStack[len(g.exitStack)-1] = append(g.exitStack[len(g.exitStack)-1], exitEntry{def: s.Body})
		}
	case *ir.VarDeclStmt:
		g.emitVarDeclStmt(b, s)
	case *ir.AssignStmt:
		g.emitAssignStmt(b, s)
	case *ir.StreamSendStmt:
		st := s.Stream.Type()
		chType := "KARSIS_" + st.Canonical()
		pktT := sema.MakeArray(st.Elem, st.Len)
		sC := g.emitExprC(b, s.Stream, nil)
		vC := g.emitExprC(b, s.Value, pktT)
		g.line(b, "%s_send(%s, %s);", chType, sC, vC)
	case *ir.IfStmt:
		g.emitIfStmt(b, s)
	case *ir.SwitchStmt:
		g.emitSwitchStmt(b, s)
	case *ir.ForStmt:
		g.emitForStmt(b, s)
	case *ir.ForRangeStmt:
		g.emitForRange(b, s)
	case *ir.LoopStmt:
		g.emitLoopStmt(b, s)
	case *ir.WithStmt:
		g.emitWithStmt(b, s)
	case *ir.ReturnStmt:
		g.emitReturnStmt(b, s)
	case *ir.JumpStmt:
		g.emitJumpStmt(b, s)
	case *ir.ExprStmt:
		e := g.emitExprC(b, s.Expr, nil)
		g.line(b, "%s;", e)
	}
}

func (g *generator) emitVarDeclStmt(b *strings.Builder, s *ir.VarDeclStmt) {
	if len(s.Names) == 1 {
		var ty *sema.Type
		if len(s.Types) > 0 {
			ty = s.Types[0]
		}
		g.emitSingleVarDecl(b, s.Names[0], ty, s.Init)
		return
	}
	// Multi-return short decl (supports `a, b := try f(...)`)
	initExpr := s.Init
	var tryErrTmp string
	var tryErrT *sema.Type
	var tryHasOk bool
	var tryOkVal int64
	if te, isTry := s.Init.(*ir.TryExpr); isTry {
		initExpr = te.Call
		tryErrT = g.retTypes[len(g.retTypes)-1]
		tryHasOk = te.HasOkValue
		tryOkVal = te.OkValue
	}
	call, ok := initExpr.(*ir.CallExpr)
	if !ok || call == nil {
		return
	}
	var outPtrs []string
	var discWipes []discWipe
	for i, name := range s.Names {
		ty := s.Types[i]
		g.varTypes[name] = ty
		if name == "_" {
			tmp := g.nextTmp("DISC")
			g.line(b, "%s %s = {0};", g.cType(ty), tmp)
			if ty != nil && ty.ContainsSecret() {
				g.pushDiscWipe(b, &discWipes, tmp)
			}
			outPtrs = append(outPtrs, "&"+tmp)
		} else {
			g.line(b, "%s %s = {0};", g.cType(ty), mangleVar(name))
			outPtrs = append(outPtrs, "&"+mangleVar(name))
		}
	}
	if tryErrT != nil {
		tryErrTmp = g.nextTmp("TRYE")
		g.line(b, "%s %s = {0};", g.cType(tryErrT), tryErrTmp)
		outPtrs = append(outPtrs, "&"+tryErrTmp)
	}
	g.emitMultiCall(b, call, outPtrs)
	g.popDiscWipes(b, discWipes)
	if tryErrT != nil {
		g.emitTryErrCheck(b, tryErrTmp, tryHasOk, tryOkVal, tryErrT)
	}
	for i, name := range s.Names {
		if name != "_" {
			g.registerCleanup(b, s.Types[i], mangleVar(name))
		}
	}
}

func (g *generator) emitAssignStmt(b *strings.Builder, s *ir.AssignStmt) {
	if len(s.LHS) == 1 {
		if id, ok := s.LHS[0].(*ir.IdentExpr); ok && id.Name == "_" {
			rhs := g.emitExprC(b, s.RHS, nil)
			g.line(b, "(void)(%s);", rhs)
			return
		}
		if ie, ok := s.LHS[0].(*ir.IndexExpr); ok {
			if ie.IsBitset {
				g.emitBitsetIndexAssign(b, ie, s.RHS)
				return
			}
			if tt := ie.Target.Type(); tt != nil {
				bt := tt
				if bt.Kind == sema.Pointer && bt.Elem != nil {
					bt = bt.Elem
				}
				if bt.Kind == sema.Vec || bt.Kind == sema.Slot {
					g.emitContainerIndexAssign(b, ie, s.Op, s.RHS)
					return
				}
			}
			if tt := ie.Target.Type(); tt != nil {
				bt := tt
				ptrOp := "&"
				if bt.Kind == sema.Pointer && bt.Elem != nil {
					bt = bt.Elem
					ptrOp = ""
				}
				if bt.Kind == sema.Array && bt.Tiled {
					tC := g.emitExprC(b, ie.Target, nil)
					iC := g.emitExprC(b, ie.Index, sema.TSizeT)
					rC := g.emitExprC(b, s.RHS, bt.Elem)
					rC = stripOuterParens(g.wrapNullableIfNeeded(rC, s.RHS.Type(), bt.Elem))
					prefix := "KARSIS_" + bt.Canonical()
					if s.Op == syntax.ASSIGN {
						if g.opts.Hardened {
							ti := g.nextTmp("TI")
							g.line(b, "size_t %s = (size_t)(%s);", ti, iC)
							g.line(b, "if (KARSIS_UNLIKELY(%s >= %dULL)) KARSIS_FAULT_UNWIND();", ti, bt.Len)
							iC = ti
						}
						g.line(b, "%s_set(%s%s, %s, %s);", prefix, ptrOp, tC, iC, rC)
						return
					}
					tp := g.nextTmp("TP")
					ti := g.nextTmp("TI")
					g.line(b, "%s *%s = %s%s;", g.cType(bt), tp, ptrOp, tC)
					g.line(b, "size_t %s = (size_t)(%s);", ti, iC)
					if g.opts.Hardened {
						g.line(b, "if (KARSIS_UNLIKELY(%s >= %dULL)) KARSIS_FAULT_UNWIND();", ti, bt.Len)
					}
					elemT := bt.Elem
					elemC := g.cType(elemT)
					cur := g.nextTmp("TV")
					g.line(b, "%s %s = %s_get(%s, %s);", elemC, cur, prefix, tp, ti)
					op := strings.TrimSuffix(s.Op.String(), "=")
					if g.opts.Hardened && elemT != nil && !elemT.IsSecret && (elemT.IsInteger() || elemT.Kind == sema.SizeT) {
						if s.Op == syntax.PLUS_EQ || s.Op == syntax.MINUS_EQ || s.Op == syntax.STAR_EQ {
							ovf := g.emitHardenedArithC(b, elemT, hardenedArithOpFn(s.Op), cur, rC, "TOVF")
							g.line(b, "%s_set(%s, %s, %s);", prefix, tp, ti, ovf)
							return
						}
						if s.Op == syntax.SLASH_EQ || s.Op == syntax.PCT_EQ {
							tr := g.emitHardenedDivCheckC(b, elemT, cur, rC)
							g.line(b, "%s_set(%s, %s, (%s)(%s %s %s));", prefix, tp, ti, elemC, cur, op, tr)
							return
						}
					}
					g.line(b, "%s_set(%s, %s, (%s)(%s %s (%s)));", prefix, tp, ti, elemC, cur, op, rC)
					return
				}
			}
		}
		lhsT := s.LHS[0].Type()
		lhs := g.emitExprC(b, s.LHS[0], nil)
		valT := lhsT
		if lhsT != nil && lhsT.Kind == sema.Pointer && lhsT.Elem != nil {
			lhs = "(*" + lhs + ")"
			valT = lhsT.Elem
		}
		isHardenedArithEq := g.opts.Hardened && valT != nil && !valT.IsSecret &&
			(valT.IsInteger() || valT.Kind == sema.SizeT) &&
			(s.Op == syntax.PLUS_EQ || s.Op == syntax.MINUS_EQ || s.Op == syntax.STAR_EQ ||
				s.Op == syntax.SLASH_EQ || s.Op == syntax.PCT_EQ)
		lp := ""
		if isHardenedArithEq {
			valC := g.cType(valT)
			lp = g.nextTmp("LP")
			g.line(b, "%s *%s = &(%s);", valC, lp, lhs)
		}
		rhs := g.emitExprC(b, s.RHS, valT)
		rhs = stripOuterParens(g.wrapNullableIfNeeded(rhs, s.RHS.Type(), valT))
		if isHardenedArithEq && (s.Op == syntax.PLUS_EQ || s.Op == syntax.MINUS_EQ || s.Op == syntax.STAR_EQ) {
			ovf := g.emitHardenedArithC(b, valT, hardenedArithOpFn(s.Op), "*"+lp, rhs, "OVF")
			g.line(b, "*%s = %s;", lp, ovf)
			return
		}
		if isHardenedArithEq && (s.Op == syntax.SLASH_EQ || s.Op == syntax.PCT_EQ) {
			tr := g.emitHardenedDivCheckC(b, valT, "*"+lp, rhs)
			g.line(b, "*%s %s %s;", lp, s.Op.String(), tr)
			return
		}
		if valT != nil && valT.Kind == sema.Bitset && (s.Op == syntax.SHL_EQ || s.Op == syntax.SHR_EQ) {
			bsp := g.nextTmp("BSP")
			g.line(b, "%s *%s = &(%s);", g.cType(valT), bsp, lhs)
			outC, _ := g.emitBitsetShiftC(b, valT, s.Op == syntax.SHL_EQ, "*"+bsp, rhs)
			g.line(b, "*%s = %s;", bsp, outC)
			return
		}
		g.line(b, "%s %s %s;", lhs, s.Op.String(), rhs)
		return
	}
	if call, ok := s.RHS.(*ir.CallExpr); ok {
		g.emitMultiAssign(b, s, call)
	}
}

func (g *generator) emitBitsetIndexAssign(b *strings.Builder, ie *ir.IndexExpr, rhs ir.Expr) {
	tt := ie.Target.Type()
	tC := g.emitExprC(b, ie.Target, nil)
	iC := g.emitExprC(b, ie.Index, sema.TSizeT)
	rC := g.emitExprC(b, rhs, sema.TBool)
	ti := g.nextTmp("BI")
	tv := g.nextTmp("BV")
	if tt.Len > 64 {
		chk := ""
		if g.opts.Hardened {
			chk = fmt.Sprintf("if (KARSIS_UNLIKELY(%s >= %du)) KARSIS_FAULT_UNWIND(); ", ti, tt.Len)
		}
		if tt.IsSecret {
			g.line(b, "{ size_t %s = (size_t)(%s); %suint8_t %s = (uint8_t)KARSIS_SECRET_BARRIER_U64((uint64_t)((uint8_t)(%s) & 1u)); uint8_t KARSIS_BM = (uint8_t)(1u << (%s %% 8u)); uint8_t *KARSIS_BP = &((%s).bytes[%s / 8u]); uint8_t KARSIS_CUR = (uint8_t)KARSIS_SECRET_BARRIER_U64((uint64_t)(*KARSIS_BP)); *KARSIS_BP = (uint8_t)KARSIS_SECRET_BARRIER_U64((uint64_t)((KARSIS_CUR & (uint8_t)(~KARSIS_BM)) | ((uint8_t)(-((uint8_t)%s)) & KARSIS_BM))); }",
				ti, iC, chk, tv, rC, ti, tC, ti, tv)
		} else {
			g.line(b, "{ size_t %s = (size_t)(%s); %suint8_t %s = (uint8_t)(%s) & 1u; uint8_t KARSIS_BM = (uint8_t)(1u << (%s %% 8u)); uint8_t *KARSIS_BP = &((%s).bytes[%s / 8u]); *KARSIS_BP = (uint8_t)((*KARSIS_BP & (uint8_t)(~KARSIS_BM)) | ((uint8_t)(-((uint8_t)%s)) & KARSIS_BM)); }",
				ti, iC, chk, tv, rC, ti, tC, ti, tv)
		}
		return
	}
	castT := "uint64_t"
	barrier := "KARSIS_SECRET_BARRIER_U64"
	if tt.Len <= 32 {
		castT = "uint32_t"
		barrier = "KARSIS_SECRET_BARRIER_U32"
	}
	chk := ""
	if g.opts.Hardened {
		chk = fmt.Sprintf("if (KARSIS_UNLIKELY(%s >= %du)) KARSIS_FAULT_UNWIND(); ", ti, tt.Len)
	}
	tp := g.nextTmp("BSWP")
	if tt.IsSecret {
		g.line(b, "{ %s *%s = &(%s); size_t %s = (size_t)(%s); %s%s %s = %s((%s)((uint8_t)(%s) & 1u)); %s KARSIS_BM = (%s)(1ULL << %s); %s KARSIS_CUR = %s((%s)(*%s)); *%s = (%s)%s((KARSIS_CUR & (%s)(~KARSIS_BM)) | ((%s)(-(%s)%s) & KARSIS_BM)); }",
			g.cType(tt), tp, tC, ti, iC, chk, castT, tv, barrier, castT, rC, castT, castT, ti, castT, barrier, castT, tp, tp, castT, barrier, castT, castT, castT, tv)
	} else {
		g.line(b, "{ %s *%s = &(%s); size_t %s = (size_t)(%s); %s%s %s = (%s)((uint8_t)(%s) & 1u); %s KARSIS_BM = (%s)(1ULL << %s); *%s = (%s)((*%s & (%s)(~KARSIS_BM)) | ((%s)(-(%s)%s) & KARSIS_BM)); }",
			g.cType(tt), tp, tC, ti, iC, chk, castT, tv, castT, rC, castT, castT, ti, tp, castT, tp, castT, castT, castT, tv)
	}
}

func (g *generator) emitContainerIndexAssign(b *strings.Builder, ie *ir.IndexExpr, opKind syntax.Kind, rhsExpr ir.Expr) {
	tt := ie.Target.Type()
	baseT := tt
	ptrOp := "&"
	if tt.Kind == sema.Pointer && tt.Elem != nil {
		baseT = tt.Elem
		ptrOp = ""
	}
	tC := g.emitExprC(b, ie.Target, nil)
	tp := g.nextTmp("CSP")
	if ptrOp != "" {
		g.line(b, "%s *%s = &(%s);", g.cType(baseT), tp, tC)
	} else {
		g.line(b, "%s *%s = %s;", g.cType(baseT), tp, tC)
	}
	idxHint := sema.TSizeT
	if baseT.Kind == sema.Slot {
		idxHint = sema.TSlotHandle
	}
	iC := g.emitExprC(b, ie.Index, idxHint)
	elemT := baseT.Elem
	prefix := "KARSIS_" + baseT.Canonical()
	ti := g.nextTmp("CSI")
	g.line(b, "%s %s = %s;", g.cType(idxHint), ti, iC)
	rhs := g.emitExprC(b, rhsExpr, elemT)
	rhs = stripOuterParens(g.wrapNullableIfNeeded(rhs, rhsExpr.Type(), elemT))
	if opKind == syntax.ASSIGN {
		g.line(b, "%s_set(%s, %s, %s);", prefix, tp, ti, rhs)
		return
	}
	op := strings.TrimSuffix(opKind.String(), "=")
	cur := g.nextTmp("CSV")
	elemC := g.cType(elemT)
	g.line(b, "%s %s = %s_get(%s, %s);", elemC, cur, prefix, tp, ti)
	if g.opts.Hardened && elemT != nil && !elemT.IsSecret && (elemT.IsInteger() || elemT.Kind == sema.SizeT) {
		if opKind == syntax.PLUS_EQ || opKind == syntax.MINUS_EQ || opKind == syntax.STAR_EQ {
			ovf := g.emitHardenedArithC(b, elemT, hardenedArithOpFn(opKind), cur, rhs, "COVF")
			g.line(b, "%s_set(%s, %s, %s);", prefix, tp, ti, ovf)
			return
		}
		if opKind == syntax.SLASH_EQ || opKind == syntax.PCT_EQ {
			tr := g.emitHardenedDivCheckC(b, elemT, cur, rhs)
			g.line(b, "%s_set(%s, %s, (%s)(%s %s %s));", prefix, tp, ti, elemC, cur, op, tr)
			return
		}
	}
	g.line(b, "%s_set(%s, %s, (%s)(%s %s (%s)));", prefix, tp, ti, elemC, cur, op, rhs)
}

func (g *generator) emitMultiAssign(b *strings.Builder, s *ir.AssignStmt, call *ir.CallExpr) {
	var outPtrs []string
	var discWipes []discWipe
	ct := call.Target
	for i, l := range s.LHS {
		if id, ok := l.(*ir.IdentExpr); ok && id.Name == "_" {
			tmp := g.nextTmp("DISC")
			discType := g.multiReturnDiscardCType(ct, i)
			g.line(b, "%s %s = {0};", discType, tmp)
			if g.multiReturnDiscardIsSecret(ct, i) {
				g.pushDiscWipe(b, &discWipes, tmp)
			}
			outPtrs = append(outPtrs, "&"+tmp)
		} else {
			outPtrs = append(outPtrs, "&"+g.emitExprC(b, l, nil))
		}
	}
	g.emitMultiCall(b, call, outPtrs)
	g.popDiscWipes(b, discWipes)
}

func (g *generator) emitIfStmt(b *strings.Builder, s *ir.IfStmt) {
	cond := stripOuterParens(g.emitExprC(b, s.Cond, sema.TBool))
	g.line(b, "if (%s) {", cond)
	g.indent++
	g.withExitScope(b, func() {
		for _, sub := range s.Then {
			g.emitStmt(b, sub)
		}
	})
	g.indent--
	if len(s.Else) > 0 {
		g.line(b, "} else {")
		g.indent++
		if len(s.Else) == 1 {
			if _, isIf := s.Else[0].(*ir.IfStmt); isIf {
				g.emitStmt(b, s.Else[0])
			} else {
				g.withExitScope(b, func() {
					g.emitStmt(b, s.Else[0])
				})
			}
		} else {
			g.withExitScope(b, func() {
				for _, sub := range s.Else {
					g.emitStmt(b, sub)
				}
			})
		}
		g.indent--
	}
	g.line(b, "}")
}

func (g *generator) emitSwitchStmt(b *strings.Builder, s *ir.SwitchStmt) {
	tag := g.emitExprC(b, s.Tag, nil)
	if t := s.Tag.Type(); g.opts.Hardened && t != nil && t.Kind == sema.Enum {
		tagTmp := g.nextTmp("SWT")
		g.line(b, "%s %s = (%s);", g.cType(t), tagTmp, tag)
		g.line(b, "__asm__ __volatile__(\"\" : \"+r\"(%s));", tagTmp)
		tag = tagTmp
	}
	g.line(b, "switch (%s) {", tag)
	for _, cc := range s.Cases {
		for _, e := range cc.Exprs {
			g.line(b, "case %s:", g.emitExprC(b, e, nil))
		}
		g.indent++
		g.line(b, "{")
		g.indent++
		g.emitBreakableBlock(b, cc.Body)
		g.indent--
		g.line(b, "}")
		g.line(b, "break;")
		g.indent--
	}
	if s.Default != nil {
		g.line(b, "default:")
		g.indent++
		g.emitBreakableBlock(b, s.Default)
		g.line(b, "break;")
		g.indent--
	} else if t := s.Tag.Type(); t != nil && t.Kind == sema.Enum {
		g.line(b, "default: KARSIS_FAULT_UNWIND();")
	}
	g.line(b, "}")
}

func (g *generator) emitForStmt(b *strings.Builder, s *ir.ForStmt) {
	if s.Post != nil {
		var initStr, condStr, postStr string
		ok := true
		prevIndent := g.indent
		prevExitLen := len(g.exitStack)
		g.indent = 0
		g.exitStack = append(g.exitStack, nil)

		captureSingleStmt := func(st ir.Stmt) (string, bool) {
			if st == nil {
				return "", true
			}
			var sb strings.Builder
			g.emitStmt(&sb, st)
			// Reject if stmt registered a cleanup/defer on exitStack.
			if len(g.exitStack[len(g.exitStack)-1]) > 0 {
				return "", false
			}
			out := strings.TrimSpace(sb.String())
			if out == "" || strings.Contains(out, "\n") || !strings.HasSuffix(out, ";") {
				return "", false
			}
			if strings.Contains(out, "{") || strings.Contains(out, "}") {
				return "", false
			}
			return strings.TrimSuffix(out, ";"), true
		}

		if s.Init != nil {
			initStr, ok = captureSingleStmt(s.Init)
		}
		if ok && s.Cond != nil {
			var cb strings.Builder
			condStr = stripOuterParens(g.emitExprC(&cb, s.Cond, sema.TBool))
			if cb.Len() != 0 {
				ok = false
			}
		}
		if ok {
			postStr, ok = captureSingleStmt(s.Post)
		}
		hasCleanup := len(g.exitStack[len(g.exitStack)-1]) > 0
		g.exitStack = g.exitStack[:prevExitLen]
		g.indent = prevIndent

		if ok && !hasCleanup {
			lbl, popLbl := g.pushLoopLabel(s.Label)
			g.line(b, "for (%s; %s; %s) {", initStr, condStr, postStr)
			g.indent++
			g.emitLoopBody(b, s.Body, lbl.cont)
			g.indent--
			g.line(b, "}")
			g.emitEndLoopLabel(b, lbl, popLbl)
			return
		}
	}

	g.line(b, "{")
	g.indent++
	g.exitStack = append(g.exitStack, nil)
	if s.Init != nil {
		g.emitStmt(b, s.Init)
	}
	lbl, popLbl := g.pushLoopLabel(s.Label)
	if s.Post != nil {
		firstTmp := g.nextTmp("FORF")
		g.line(b, "int %s = 1;", firstTmp)
		g.line(b, "for (;;) {")
		g.indent++
		g.line(b, "if (!%s) {", firstTmp)
		g.indent++
		g.emitStmt(b, s.Post)
		g.indent--
		g.line(b, "}")
		g.line(b, "%s = 0;", firstTmp)
		if s.Cond != nil {
			cond := stripOuterParens(g.emitExprC(b, s.Cond, sema.TBool))
			g.line(b, "if (!(%s)) break;", cond)
		}
		g.emitLoopBody(b, s.Body, lbl.cont)
		g.indent--
		g.line(b, "}")
	} else {
		if s.Cond == nil {
			g.line(b, "for (;;) {")
			g.indent++
		} else {
			var cb strings.Builder
			g.indent++
			cond := stripOuterParens(g.emitExprC(&cb, s.Cond, sema.TBool))
			g.indent--
			if cb.Len() == 0 {
				g.line(b, "while (%s) {", cond)
				g.indent++
			} else {
				g.line(b, "while (1) {")
				g.indent++
				b.WriteString(cb.String())
				g.line(b, "if (!(%s)) break;", cond)
			}
		}
		g.emitLoopBody(b, s.Body, lbl.cont)
		g.indent--
		g.line(b, "}")
	}
	g.emitEndLoopLabel(b, lbl, popLbl)
	g.emitBlockExit(b)
	g.exitStack = g.exitStack[:len(g.exitStack)-1]
	g.indent--
	g.line(b, "}")
}

func (g *generator) emitLoopStmt(b *strings.Builder, s *ir.LoopStmt) {
	isOuterServiceLoop := g.curFn != nil && g.curFn.IsService && g.loopDepth == 0
	lbl, popLbl := g.pushLoopLabel(s.Label)
	g.line(b, "for (;;) {")
	g.indent++
	g.loopDepth++
	if isOuterServiceLoop {
		b.WriteString("#if !defined(KARSIS_METAL)\n")
		g.line(b, "if (KARSIS_ACTIVE_ENV != NULL && KARSIS_ACTIVE_ENV->iter_ptr != NULL) (*KARSIS_ACTIVE_ENV->iter_ptr)++;")
		b.WriteString("#endif\n")
	}
	g.emitLoopBody(b, s.Body, lbl.cont)
	g.loopDepth--
	g.indent--
	g.line(b, "}")
	g.emitEndLoopLabel(b, lbl, popLbl)
}

func (g *generator) emitWithStmt(b *strings.Builder, s *ir.WithStmt) {
	// slot.with(h, elem) { ... }
	if s.Receiver != nil && s.Handle != nil {
		slotT := s.Receiver.Type()
		if slotT != nil && slotT.Kind == sema.Slot {
			slotC := g.emitExprC(b, s.Receiver, nil)
			hC := g.emitExprC(b, s.Handle, sema.TSlotHandle)
			prefix := "KARSIS_" + slotT.Canonical()
			elemC := g.cType(slotT.Elem)
			g.line(b, "{")
			g.indent++
			slotPtr := g.nextTmp("WS")
			g.line(b, "%s *%s = &(%s);", g.cType(slotT), slotPtr, slotC)
			hTmp := g.nextTmp("WH")
			g.line(b, "KARSIS_SLOT_HANDLE %s = %s;", hTmp, hC)
			g.line(b, "if (!%s_contains(%s, %s)) KARSIS_FAULT_UNWIND();", prefix, slotPtr, hTmp)
			if s.VarName != "" && s.VarName != "_" {
				if slotT.Tiled {
					valTmp := g.nextTmp("WV")
					g.line(b, "%s %s = %s_get(%s, %s);", elemC, valTmp, prefix, slotPtr, hTmp)
					g.line(b, "%s *%s = &%s;", elemC, mangleVar(s.VarName), valTmp)
					g.varTypes[s.VarName] = sema.MakePointer(slotT.Elem, false)
					g.withExitScope(b, func() {
						if slotT.Elem != nil && slotT.Elem.ContainsSecret() {
							g.registerCleanup(b, slotT.Elem, valTmp)
						}
						g.exitStack[len(g.exitStack)-1] = append(g.exitStack[len(g.exitStack)-1],
							exitEntry{cln: fmt.Sprintf("%s_set(%s, %s, %s);", prefix, slotPtr, hTmp, valTmp)})
						for _, sub := range s.Body {
							g.emitStmt(b, sub)
						}
					})
					g.indent--
					g.line(b, "}")
					return
				}
				g.line(b, "%s *%s = &%s->data[%s.idx].val;", elemC, mangleVar(s.VarName), slotPtr, hTmp)
				g.varTypes[s.VarName] = sema.MakePointer(slotT.Elem, false)
			}
			g.withExitScope(b, func() {
				for _, sub := range s.Body {
					g.emitStmt(b, sub)
				}
			})
			g.indent--
			g.line(b, "}")
			return
		}
	}
}

func (g *generator) emitReturnStmt(b *strings.Builder, s *ir.ReturnStmt) {
	if g.inProd {
		g.emitAllExits(b)
		g.line(b, "return;")
		return
	}
	if len(s.Values) == 0 {
		g.emitReturnPreEpilogue(b)
		if isSecretScalarOutParamTypes(g.retTypes) {
			if g.retNames[0] != "" {
				g.line(b, "*ret_0 = %s;", mangleVar(g.retNames[0]))
			}
			g.emitReturnPostEpilogue(b)
			g.line(b, "return;")
		} else if len(g.retTypes) == 1 && g.retTypes[0].Kind != sema.Void && g.retNames[0] != "" {
			if g.currentIsSecret() {
				g.emitReturnPostEpilogue(b)
			}
			g.line(b, "return %s;", mangleVar(g.retNames[0]))
		} else if len(g.retTypes) > 1 {
			for i, rn := range g.retNames {
				g.line(b, "*ret_%d = %s;", i, mangleVar(rn))
			}
			g.emitReturnPostEpilogue(b)
			g.line(b, "return;")
		} else {
			g.emitReturnPostEpilogue(b)
			g.line(b, "return;")
		}
		return
	}
	if len(s.Values) == 1 {
		if len(g.retTypes) > 1 {
			if ce, ok := s.Values[0].(*ir.CallExpr); ok {
				var tmps []string
				var wipeNodes []string
				for _, rt := range g.retTypes {
					tmp := g.nextTmp("mret")
					tmps = append(tmps, tmp)
					rtC := g.cType(rt)
					g.line(b, "%s %s = {0};", rtC, tmp)
					if rt.ContainsSecret() {
						cn := g.nextTmp("SRW")
						g.line(b, "KARSIS_CLEANUP_NODE_T %s;", cn)
						g.line(b, "KARSIS_CLEANUP_NODE_INIT_WIPE(&%s, &%s, sizeof(%s));", cn, tmp, rtC)
						g.line(b, "KARSIS_CLEANUP_PUSH(&%s);", cn)
						wipeNodes = append(wipeNodes, cn)
					}
				}
				var outPtrs []string
				for _, tmp := range tmps {
					outPtrs = append(outPtrs, "&"+tmp)
				}
				g.emitMultiCall(b, ce, outPtrs)
				for i, tmp := range tmps {
					if g.opts.Hardened && i < len(g.retNames) && g.retNames[i] != "" {
						g.line(b, "%s = %s;", mangleVar(g.retNames[i]), tmp)
					}
				}
				g.emitReturnPreEpilogue(b)
				for i, tmp := range tmps {
					g.line(b, "*ret_%d = %s;", i, tmp)
				}
				for i := len(wipeNodes) - 1; i >= 0; i-- {
					g.line(b, "KARSIS_CLEANUP_POP(&%s);", wipeNodes[i])
				}
				for i, tmp := range tmps {
					if g.retTypes[i].ContainsSecret() {
						g.line(b, "KARSIS_WIPE_BYTES(&%s, sizeof(%s));", tmp, tmp)
					}
				}
				g.emitReturnPostEpilogue(b)
				g.line(b, "return;")
				return
			}
		}
		v := g.emitExprC(b, s.Values[0], g.retTypes[0])
		valT := s.Values[0].Type()
		if valT != nil && valT.Kind == sema.Pointer && g.retTypes[0] != nil && g.retTypes[0].Kind != sema.Pointer {
			v = "(*(" + v + "))"
			valT = valT.Elem
		}
		v = g.wrapNullableIfNeeded(v, valT, g.retTypes[0])
		if isSecretScalarOutParamTypes(g.retTypes) {
			tmp := g.nextTmp("ret")
			retC := g.cType(g.retTypes[0])
			g.line(b, "%s %s = %s;", retC, tmp, v)
			cn := g.nextTmp("SRW")
			g.line(b, "KARSIS_CLEANUP_NODE_T %s;", cn)
			g.line(b, "KARSIS_CLEANUP_NODE_INIT_WIPE(&%s, &%s, sizeof(%s));", cn, tmp, retC)
			g.line(b, "KARSIS_CLEANUP_PUSH(&%s);", cn)
			if len(g.retNames) > 0 && g.retNames[0] != "" {
				g.line(b, "%s = %s;", mangleVar(g.retNames[0]), tmp)
			}
			g.emitReturnPreEpilogue(b)
			g.line(b, "*ret_0 = %s;", tmp)
			g.line(b, "KARSIS_CLEANUP_POP(&%s);", cn)
			g.line(b, "KARSIS_WIPE_BYTES(&%s, sizeof(%s));", tmp, tmp)
			g.emitReturnPostEpilogue(b)
			g.line(b, "return;")
			return
		}
		if !g.hasPendingExits() && !g.opts.Hardened && !(g.curFn != nil && g.curFn.IsService) && !g.currentIsSecret() {
			g.line(b, "return %s;", v)
			return
		}
		tmp := g.nextTmp("ret")
		g.line(b, "%s %s = %s;", g.cType(g.retTypes[0]), tmp, v)
		if len(g.retNames) > 0 && g.retNames[0] != "" && g.opts.Hardened {
			g.line(b, "%s = %s;", mangleVar(g.retNames[0]), tmp)
		}
		g.emitReturnPreEpilogue(b)
		if g.currentIsSecret() {
			g.emitReturnPostEpilogue(b)
		}
		g.line(b, "return %s;", tmp)
		return
	}
	var tmps []string
	var wipeNodes []string
	for i, val := range s.Values {
		v := g.emitExprC(b, val, g.retTypes[i])
		v = g.wrapNullableIfNeeded(v, val.Type(), g.retTypes[i])
		tmp := g.nextTmp("mret")
		tmps = append(tmps, tmp)
		rtC := g.cType(g.retTypes[i])
		g.line(b, "%s %s = %s;", rtC, tmp, v)
		if g.retTypes[i].ContainsSecret() {
			cn := g.nextTmp("SRW")
			g.line(b, "KARSIS_CLEANUP_NODE_T %s;", cn)
			g.line(b, "KARSIS_CLEANUP_NODE_INIT_WIPE(&%s, &%s, sizeof(%s));", cn, tmp, rtC)
			g.line(b, "KARSIS_CLEANUP_PUSH(&%s);", cn)
			wipeNodes = append(wipeNodes, cn)
		}
	}
	for i, tmp := range tmps {
		if g.opts.Hardened && i < len(g.retNames) && g.retNames[i] != "" {
			g.line(b, "%s = %s;", mangleVar(g.retNames[i]), tmp)
		}
	}
	g.emitReturnPreEpilogue(b)
	for i, tmp := range tmps {
		g.line(b, "*ret_%d = %s;", i, tmp)
	}
	for i := len(wipeNodes) - 1; i >= 0; i-- {
		g.line(b, "KARSIS_CLEANUP_POP(&%s);", wipeNodes[i])
	}
	for i, tmp := range tmps {
		if g.retTypes[i].ContainsSecret() {
			g.line(b, "KARSIS_WIPE_BYTES(&%s, sizeof(%s));", tmp, tmp)
		}
	}
	g.emitReturnPostEpilogue(b)
	g.line(b, "return;")
}

func (g *generator) emitJumpStmt(b *strings.Builder, s *ir.JumpStmt) {
	if s.Kind == ir.JumpBreak {
		if s.Label != "" {
			if info, ok := g.loopLabels[s.Label]; ok {
				g.emitExitsDownTo(b, info.exitDepth)
				g.line(b, "goto %s;", info.brk)
				return
			}
		}
		if len(g.breakExitStack) > 0 {
			g.emitExitsDownTo(b, g.breakExitStack[len(g.breakExitStack)-1])
		}
		g.line(b, "break;")
	} else {
		if s.Label != "" {
			if info, ok := g.loopLabels[s.Label]; ok {
				g.emitExitsDownTo(b, info.exitDepth)
				g.line(b, "goto %s;", info.cont)
				return
			}
		}
		if len(g.continueExitStack) > 0 {
			g.emitExitsDownTo(b, g.continueExitStack[len(g.continueExitStack)-1])
		}
		g.line(b, "continue;")
	}
}

func parseSimpleIntLit(e ir.Expr) (*big.Int, bool) {
	switch ex := e.(type) {
	case *ir.LitExpr:
		if ex.Kind != ir.LitInt {
			return nil, false
		}
		s := strings.ReplaceAll(ex.Lexeme, "_", "")
		if v, ok := new(big.Int).SetString(s, 0); ok {
			return v, true
		}
	case *ir.UnaryExpr:
		if ex.Op == syntax.MINUS {
			if v, ok := parseSimpleIntLit(ex.Operand); ok {
				return new(big.Int).Neg(v), true
			}
		}
	}
	return nil, false
}

func (g *generator) emitForRange(b *strings.Builder, s *ir.ForRangeStmt) {
	if s.RangeKind == ir.RangeInt {
		it := s.KeyType
		if it == nil && s.Low != nil {
			it = s.Low.Type()
		}
		ct := g.cType(it)
		kVar := mangleVar(s.KeyName)
		if s.KeyName == "_" {
			kVar = g.nextTmp("RIGN")
		}
		// Clean C `for` loop when both bounds are compile-time constants strictly inside [minT, maxT].
		if loV, okL := parseSimpleIntLit(s.Low); okL {
			if hiV, okH := parseSimpleIntLit(s.High); okH {
				minT, maxT, hasB := it.IntBounds()
				if hasB && loV.Cmp(minT) >= 0 && loV.Cmp(maxT) <= 0 && hiV.Cmp(minT) >= 0 && hiV.Cmp(maxT) <= 0 {
					if !s.Descending && hiV.Cmp(maxT) < 0 {
						lbl, popLbl := g.pushLoopLabel(s.Label)
						g.line(b, "for (%s %s = %s; %s <= %s; %s++) {", ct, kVar, loV.String(), kVar, hiV.String(), kVar)
						g.indent++
						g.emitLoopBody(b, s.Body, lbl.cont)
						g.indent--
						g.line(b, "}")
						g.emitEndLoopLabel(b, lbl, popLbl)
						return
					} else if s.Descending && hiV.Cmp(minT) > 0 {
						lbl, popLbl := g.pushLoopLabel(s.Label)
						g.line(b, "for (%s %s = %s; %s >= %s; %s--) {", ct, kVar, loV.String(), kVar, hiV.String(), kVar)
						g.indent++
						g.emitLoopBody(b, s.Body, lbl.cont)
						g.indent--
						g.line(b, "}")
						g.emitEndLoopLabel(b, lbl, popLbl)
						return
					}
				}
			}
		}
		loTmp := g.nextTmp("RLO")
		hiTmp := g.nextTmp("RHI")
		g.line(b, "{")
		g.indent++
		firstTmp := g.nextTmp("RF")
		g.line(b, "%s %s = %s;", ct, loTmp, g.emitExprC(b, s.Low, it))
		g.line(b, "%s %s = %s;", ct, hiTmp, g.emitExprC(b, s.High, it))
		g.line(b, "%s %s = %s;", ct, kVar, loTmp)
		g.line(b, "int %s = 1;", firstTmp)
		lbl, popLbl := g.pushLoopLabel(s.Label)
		g.line(b, "for (;;) {")
		g.indent++
		g.line(b, "if (!%s) {", firstTmp)
		g.indent++
		g.line(b, "if (%s == %s) break;", kVar, hiTmp)
		g.line(b, "%s += (%s <= %s) ? 1 : -1;", kVar, loTmp, hiTmp)
		g.indent--
		g.line(b, "}")
		g.line(b, "%s = 0;", firstTmp)
		g.emitLoopBody(b, s.Body, lbl.cont)
		g.indent--
		g.line(b, "}")
		g.emitEndLoopLabel(b, lbl, popLbl)
		g.indent--
		g.line(b, "}")
		return
	}
	iterT := s.Iter.Type()
	iterC := g.emitExprC(b, s.Iter, nil)
	if _, isIdent := s.Iter.(*ir.IdentExpr); !isIdent {
		iterTmp := g.nextTmp("ITER")
		g.line(b, "%s %s = %s;", g.cType(iterT), iterTmp, iterC)
		iterC = iterTmp
		if !isExprLvalue(s.Iter) && iterT != nil && (iterT.Kind == sema.Vec || iterT.Kind == sema.Slot) {
			g.registerCleanup(b, iterT, iterTmp)
		}
	}
	switch s.RangeKind {
	case ir.RangeStream:
		chType := "KARSIS_" + iterT.Canonical()
		pktT := sema.MakeArray(iterT.Elem, iterT.Len)
		kVar := mangleVar(s.KeyName)
		if s.KeyName == "_" {
			kVar = g.nextTmp("PKT")
		}
		g.line(b, "{")
		g.indent++
		g.exitStack = append(g.exitStack, nil)
		if g.inProd && g.prodRet != "" {
			uwCN := ""
			if g.prodClearUW != "" {
				uwCN = g.nextTmp("UWCN")
				g.line(b, "KARSIS_CLEANUP_NODE_T %s;", uwCN)
				g.line(b, "KARSIS_CLEANUP_NODE_INIT_FN(&%s, %s, %s); KARSIS_CLEANUP_PUSH(&%s);", uwCN, g.prodRet, g.prodClearUW, uwCN)
			}
			g.line(b, "pthread_mutex_lock(&%s->mtx); %s->upstream_wake = %s_wake; %s->upstream_ctx = %s; int KARSIS_UW_CLOSED = %s->read_closed; pthread_mutex_unlock(&%s->mtx); if (KARSIS_UW_CLOSED) %s_wake(%s);",
				g.prodRet, g.prodRet, chType, g.prodRet, iterC, g.prodRet, g.prodRet, chType, iterC)
			g.exitStack[len(g.exitStack)-1] = append(g.exitStack[len(g.exitStack)-1], exitEntry{
				cln: fmt.Sprintf("%s_close_read(%s);", chType, iterC),
			})
			if uwCN != "" {
				g.exitStack[len(g.exitStack)-1] = append(g.exitStack[len(g.exitStack)-1], exitEntry{
					cln: fmt.Sprintf("KARSIS_CLEANUP_POP(&%s); %s(%s);", uwCN, g.prodClearUW, g.prodRet),
				})
			} else {
				g.exitStack[len(g.exitStack)-1] = append(g.exitStack[len(g.exitStack)-1], exitEntry{
					cln: fmt.Sprintf("pthread_mutex_lock(&%s->mtx); %s->upstream_wake = NULL; %s->upstream_ctx = NULL; pthread_mutex_unlock(&%s->mtx);",
						g.prodRet, g.prodRet, g.prodRet, g.prodRet),
				})
			}
		} else {
			g.exitStack[len(g.exitStack)-1] = append(g.exitStack[len(g.exitStack)-1], exitEntry{
				cln: fmt.Sprintf("%s_close_read(%s);", chType, iterC),
			})
		}
		g.line(b, "%s %s = {0};", g.cType(pktT), kVar)
		lbl, popLbl := g.pushLoopLabel(s.Label)
		g.line(b, "while (%s_recv(%s, &%s)) {", chType, iterC, kVar)
		g.indent++
		isOuterServiceLoop := g.curFn != nil && g.curFn.IsService && g.loopDepth == 0
		g.loopDepth++
		if isOuterServiceLoop {
			b.WriteString("#if !defined(KARSIS_METAL)\n")
			g.line(b, "if (KARSIS_ACTIVE_ENV != NULL && KARSIS_ACTIVE_ENV->iter_ptr != NULL) (*KARSIS_ACTIVE_ENV->iter_ptr)++;")
			b.WriteString("#endif\n")
		}
		g.emitLoopBody(b, s.Body, lbl.cont)
		g.loopDepth--
		g.indent--
		g.line(b, "}")
		g.emitEndLoopLabel(b, lbl, popLbl)
		g.emitBlockExit(b)
		g.exitStack = g.exitStack[:len(g.exitStack)-1]
		g.indent--
		g.line(b, "}")
	case ir.RangeSlot:
		idx := g.nextTmp("SIDX")
		lbl, popLbl := g.pushLoopLabel(s.Label)
		g.line(b, "for (size_t %s = 0; %s < %s.cap; %s++) {", idx, idx, iterC, idx)
		g.indent++
		if iterT.Tiled {
			prefix := "KARSIS_" + iterT.Canonical()
			hTmp := g.nextTmp("SH")
			g.line(b, "if (!%s.hot[%s >> 3]._karsis_alive[%s & 7u]) continue;", iterC, idx, idx)
			g.line(b, "KARSIS_SLOT_HANDLE %s = (KARSIS_SLOT_HANDLE){ (uint32_t)%s, %s.hot[%s >> 3]._karsis_gen[%s & 7u], %s.instance_id };",
				hTmp, idx, iterC, idx, idx, iterC)
			if s.KeyName != "" && s.KeyName != "_" {
				g.line(b, "KARSIS_SLOT_HANDLE %s = %s;", mangleVar(s.KeyName), hTmp)
				g.varTypes[s.KeyName] = sema.TSlotHandle
			}
			if s.ValName != "" && s.ValName != "_" {
				g.line(b, "%s %s = %s_get(&%s, %s);", g.cType(iterT.Elem), mangleVar(s.ValName), prefix, iterC, hTmp)
				g.varTypes[s.ValName] = iterT.Elem
			}
		} else {
			g.line(b, "if (!%s.data[%s].alive) continue;", iterC, idx)
			if s.KeyName != "" && s.KeyName != "_" {
				g.line(b, "KARSIS_SLOT_HANDLE %s = (KARSIS_SLOT_HANDLE){ (uint32_t)%s, %s.data[%s].gen, %s.instance_id };",
					mangleVar(s.KeyName), idx, iterC, idx, iterC)
				g.varTypes[s.KeyName] = sema.TSlotHandle
			}
			if s.ValName != "" && s.ValName != "_" {
				g.line(b, "%s %s = %s.data[%s].val;", g.cType(iterT.Elem), mangleVar(s.ValName), iterC, idx)
				g.varTypes[s.ValName] = iterT.Elem
			}
		}
		g.breakExitStack = append(g.breakExitStack, len(g.exitStack))
		g.continueExitStack = append(g.continueExitStack, len(g.exitStack))
		g.exitStack = append(g.exitStack, nil)
		if s.ValName != "" && s.ValName != "_" && iterT.Elem != nil && iterT.Elem.ContainsSecret() {
			g.registerCleanup(b, iterT.Elem, mangleVar(s.ValName))
		}
		for _, sub := range s.Body {
			g.emitStmt(b, sub)
		}
		g.emitBlockExit(b)
		if lbl.cont != "" {
			g.line(b, "%s:;", lbl.cont)
		}
		g.exitStack = g.exitStack[:len(g.exitStack)-1]
		g.continueExitStack = g.continueExitStack[:len(g.continueExitStack)-1]
		g.breakExitStack = g.breakExitStack[:len(g.breakExitStack)-1]
		g.indent--
		g.line(b, "}")
		g.emitEndLoopLabel(b, lbl, popLbl)
	case ir.RangeArray, ir.RangeView, ir.RangeVec:
		idx := g.nextTmp("IDX")
		lenExpr := iterC + ".len"
		dataExpr := iterC + ".data"
		if s.RangeKind == ir.RangeArray {
			lenExpr = fmt.Sprintf("%dULL", iterT.Len)
		}
		lbl, popLbl := g.pushLoopLabel(s.Label)
		g.line(b, "for (size_t %s = 0; %s < %s; %s++) {", idx, idx, lenExpr, idx)
		g.indent++
		if s.KeyName != "_" {
			g.line(b, "size_t %s = %s;", mangleVar(s.KeyName), idx)
			g.varTypes[s.KeyName] = sema.TSizeT
		}
		if s.ValName != "" && s.ValName != "_" {
			if iterT.Tiled {
				g.line(b, "%s %s = KARSIS_%s_get(&%s, %s);", g.cType(iterT.Elem), mangleVar(s.ValName), iterT.Canonical(), iterC, idx)
			} else {
				g.line(b, "%s %s = %s[%s];", g.cType(iterT.Elem), mangleVar(s.ValName), dataExpr, idx)
			}
			g.varTypes[s.ValName] = iterT.Elem
		}
		g.breakExitStack = append(g.breakExitStack, len(g.exitStack))
		g.continueExitStack = append(g.continueExitStack, len(g.exitStack))
		g.exitStack = append(g.exitStack, nil)
		if s.ValName != "" && s.ValName != "_" && iterT.Elem != nil && iterT.Elem.ContainsSecret() {
			g.registerCleanup(b, iterT.Elem, mangleVar(s.ValName))
		}
		for _, sub := range s.Body {
			g.emitStmt(b, sub)
		}
		g.emitBlockExit(b)
		if lbl.cont != "" {
			g.line(b, "%s:;", lbl.cont)
		}
		g.exitStack = g.exitStack[:len(g.exitStack)-1]
		g.continueExitStack = g.continueExitStack[:len(g.continueExitStack)-1]
		g.breakExitStack = g.breakExitStack[:len(g.breakExitStack)-1]
		g.indent--
		g.line(b, "}")
		g.emitEndLoopLabel(b, lbl, popLbl)
	}
}

func (g *generator) pushWipeNode(b *strings.Builder, cVar string) string {
	cn := g.nextTmp("CN")
	g.line(b, "KARSIS_CLEANUP_NODE_T %s;", cn)
	g.line(b, "KARSIS_CLEANUP_NODE_INIT_WIPE(&%s, &%s, sizeof(%s)); KARSIS_CLEANUP_PUSH(&%s);", cn, cVar, cVar, cn)
	return cn
}

func (g *generator) registerRetWipe(b *strings.Builder, cVar string) {
	g.retWipes = append(g.retWipes, retWipeEntry{cn: g.pushWipeNode(b, cVar), cVar: cVar})
}

func (g *generator) emitRetWipes(b *strings.Builder) {
	for i := len(g.retWipes) - 1; i >= 0; i-- {
		rw := g.retWipes[i]
		g.line(b, "KARSIS_CLEANUP_POP(&%s); KARSIS_WIPE_BYTES(&%s, sizeof(%s));", rw.cn, rw.cVar, rw.cVar)
	}
}

func (g *generator) multiReturnDiscardIsSecret(ct *sema.CallTarget, idx int) bool {
	if ct == nil {
		return false
	}
	switch ct.Kind {
	case sema.CallUserFunc:
		if ct.FuncInst != nil && idx < len(ct.FuncInst.Returns) && ct.FuncInst.Returns[idx].Type != nil {
			return ct.FuncInst.Returns[idx].Type.ContainsSecret()
		}
	case sema.CallMethod:
		if ct.MethodInst != nil && idx < len(ct.MethodInst.Returns) && ct.MethodInst.Returns[idx].Type != nil {
			return ct.MethodInst.Returns[idx].Type.ContainsSecret()
		}
	case sema.CallStdFunc:
		if ct.StdFunc != nil && idx < len(ct.StdFunc.Returns) && ct.StdFunc.Returns[idx] != nil {
			rt := ct.StdFunc.Returns[idx]
			if rt.Kind == sema.GenericParam {
				for ti, tp := range ct.StdFunc.TypeParams {
					if tp == rt.Name && ti < len(ct.TypeArgs) && ct.TypeArgs[ti].Type != nil {
						return ct.TypeArgs[ti].Type.ContainsSecret()
					}
				}
			}
			return rt.ContainsSecret()
		}
	}
	return false
}

func (g *generator) registerCleanup(b *strings.Builder, ty *sema.Type, cVar string) {
	if ty == nil || len(g.exitStack) == 0 {
		return
	}
	switch ty.Kind {
	case sema.Vec, sema.Slot:
		cn := g.nextTmp("CN")
		g.line(b, "KARSIS_CLEANUP_NODE_T %s;", cn)
		g.line(b, "KARSIS_CLEANUP_NODE_INIT_FN(&%s, &%s, KARSIS_%s_free); KARSIS_CLEANUP_PUSH(&%s);", cn, cVar, ty.Canonical(), cn)
		g.exitStack[len(g.exitStack)-1] = append(g.exitStack[len(g.exitStack)-1],
			exitEntry{cln: fmt.Sprintf("KARSIS_CLEANUP_POP(&%s); KARSIS_%s_free(&%s);", cn, ty.Canonical(), cVar)})
	case sema.Stream:
		cn := g.nextTmp("CN")
		g.line(b, "KARSIS_CLEANUP_NODE_T %s;", cn)
		g.line(b, "KARSIS_CLEANUP_NODE_INIT_FN(&%s, %s, KARSIS_%s_fault_join); KARSIS_CLEANUP_PUSH(&%s);", cn, cVar, ty.Canonical(), cn)
		if g.streamCleanupNodes == nil {
			g.streamCleanupNodes = make(map[string]string)
		}
		g.streamCleanupNodes[cVar] = cn
		g.exitStack[len(g.exitStack)-1] = append(g.exitStack[len(g.exitStack)-1],
			exitEntry{cln: fmt.Sprintf("KARSIS_CLEANUP_POP(&%s); if (%s) KARSIS_%s_join(%s);", cn, cVar, ty.Canonical(), cVar)})
	default:
		if ty.ContainsSecret() {
			cn := g.pushWipeNode(b, cVar)
			g.exitStack[len(g.exitStack)-1] = append(g.exitStack[len(g.exitStack)-1],
				exitEntry{cln: fmt.Sprintf("KARSIS_CLEANUP_POP(&%s); KARSIS_WIPE_BYTES(&%s, sizeof(%s));", cn, cVar, cVar)})
		}
	}
}

func (g *generator) collectStreamIdents(args []ir.Expr) []string {
	var out []string
	for _, a := range args {
		id, ok := a.(*ir.IdentExpr)
		if !ok {
			continue
		}
		ty := a.Type()
		if ty == nil {
			ty = g.varTypes[id.Name]
		}
		if ty != nil && ty.Kind == sema.Stream {
			out = append(out, mangleVar(id.Name))
		}
	}
	return out
}

func (g *generator) disarmStreams(b *strings.Builder, cVars []string) {
	for _, cVar := range cVars {
		if g.streamCleanupNodes != nil {
			if cn := g.streamCleanupNodes[cVar]; cn != "" {
				g.line(b, "%s.ptr = NULL; %s = NULL;", cn, cVar)
				continue
			}
		}
		g.line(b, "%s = NULL;", cVar)
	}
}

func (g *generator) emitCallWithStreamDisarm(b *strings.Builder, ex *ir.CallExpr, callExpr string, args []ir.Expr) string {
	disarmed := g.collectStreamIdents(args)
	if len(disarmed) == 0 {
		return callExpr
	}
	retT := ex.Type()
	if retT != nil && retT.Kind != sema.Void {
		tmp := g.nextTmp("SMV")
		g.line(b, "%s %s = %s;", g.cType(retT), tmp, callExpr)
		g.disarmStreams(b, disarmed)
		return tmp
	}
	g.line(b, "%s;", callExpr)
	g.disarmStreams(b, disarmed)
	return "((void)0)"
}
