package ts

import (
	"fmt"
	"strings"

	"karsis/ir"
	"karsis/sema"
	"karsis/syntax"
	"karsis/targets/shared"
)

func (e *emitter) flushDefersAt(depth int) {
	if depth < 0 || depth >= len(e.defers) {
		return
	}
	ds := e.defers[depth]
	if len(ds) == 0 {
		return
	}
	flag := e.deferFlags[depth]
	if flag != "" {
		e.line("if (!%s) {", flag)
		e.Indent++
		e.line("%s = true;", flag)
	}
	for i := len(ds) - 1; i >= 0; i-- {
		e.emitStmts(ds[i])
	}
	if flag != "" {
		e.Indent--
		e.line("}")
	}
}

func (e *emitter) flushDefers() {
	if len(e.defers) > 0 {
		e.flushDefersAt(len(e.defers) - 1)
	}
}

func (e *emitter) flushAllDefers() { e.flushDefersFrom(0) }

func (e *emitter) flushDefersFrom(base int) {
	if base < 0 {
		base = 0
	}
	for b := len(e.defers) - 1; b >= base; b-- {
		e.flushDefersAt(b)
	}
}

func (e *emitter) emitCompoundRHS(lhsVal string, op syntax.Kind, rhsVal string, lt, rt *sema.Type) string {
	leftStr, rightStr, bigExpr := promoteBigInt(lhsVal, rhsVal, lt, rt)
	if op == syntax.SLASH_EQ || op == syntax.PCT_EQ {
		if (lt != nil && lt.IsInteger()) || (rt != nil && rt.IsInteger()) {
			fn := "rt.karsisDiv"
			if op == syntax.PCT_EQ {
				fn = "rt.karsisMod"
			}
			suffix := "Int"
			if bigExpr {
				suffix = "Big"
			}
			callExpr := fmt.Sprintf("%s%s(%s, %s)", fn, suffix, leftStr, rightStr)
			if lt != nil && (lt.IsInteger() || lt.Kind == sema.Char || lt.Kind == sema.Bitset) {
				return maskInt(callExpr, lt, bigExpr)
			}
			return callExpr
		}
	}
	if bigExpr && (op == syntax.SHL_EQ || op == syntax.SHR_EQ) {
		if lt == nil || lt.Kind != sema.Bitset || lt.Len <= 64 {
			rightStr = "(" + rightStr + " & 63n)"
		}
		if op == syntax.SHR_EQ && lt != nil && (lt.Kind == sema.UI64 || (lt.Kind == sema.Bitset && lt.Len > 32 && lt.Len <= 64)) {
			leftStr = "BigInt.asUintN(64, " + leftStr + ")"
		}
	}
	exprStr := "(" + leftStr + " " + assignOpToBinOp(op, lt) + " " + rightStr + ")"
	if op == syntax.STAR_EQ && !bigExpr && lt != nil && (lt.IsInteger() || lt.Kind == sema.Char) {
		exprStr = "Math.imul(" + leftStr + ", " + rightStr + ")"
	}
	if lt != nil && (lt.IsInteger() || lt.Kind == sema.Char || lt.Kind == sema.Bitset) {
		return maskInt(exprStr, lt, bigExpr)
	}
	if lt != nil && lt.Kind == sema.Float {
		return "Math.fround(" + exprStr + ")"
	}
	return exprStr
}

func (e *emitter) emitBindLHS(lhsExpr ir.Expr) string {
	lhsT := lhsExpr.Type()
	deref := func(s string) string {
		if lhsT != nil && lhsT.Kind == sema.Pointer {
			return s + ".value"
		}
		return s
	}
	switch lx := lhsExpr.(type) {
	case *ir.IndexExpr:
		tgtTmp, idxTmp := e.nextTmp("tgt"), e.nextTmp("idx")
		e.line("const %s = %s;", tgtTmp, e.emitExpr(lx.Target))
		e.line("const %s = %s;", idxTmp, e.emitExpr(lx.Index))
		tt := lx.Target.Type()
		tgtRef := tgtTmp
		if tt != nil && tt.Kind == sema.Pointer && tt.Elem != nil && (tt.Elem.Kind == sema.Array || tt.Elem.Kind == sema.View) {
			tgtRef = tgtTmp + ".value"
			tt = tt.Elem
		}
		if tt != nil && tt.Kind == sema.View {
			return deref(tgtRef + ".data[" + tgtRef + ".offset + (" + idxTmp + ")]")
		}
		return deref(tgtRef + "[" + idxTmp + "]")
	case *ir.MemberExpr:
		tgtTmp := e.nextTmp("tgt")
		e.line("const %s = %s;", tgtTmp, e.emitExpr(lx.Base))
		if lx.AutoDeref {
			tgtTmp += ".value"
		}
		return deref(tgtTmp + "." + tsIdent(lx.Name))
	case *ir.DerefExpr:
		ptrTmp := e.nextTmp("ptr")
		e.line("const %s = %s;", ptrTmp, e.emitExpr(lx.Operand))
		return ptrTmp + ".value"
	}
	return deref(e.emitExpr(lhsExpr))
}

var assignOpMap = map[syntax.Kind]string{
	syntax.PLUS_EQ: "+", syntax.MINUS_EQ: "-", syntax.STAR_EQ: "*",
	syntax.SLASH_EQ: "/", syntax.PCT_EQ: "%", syntax.AMP_EQ: "&",
	syntax.PIPE_EQ: "|", syntax.CARET_EQ: "^", syntax.SHL_EQ: "<<",
}

func assignOpToBinOp(op syntax.Kind, lt *sema.Type) string {
	if op == syntax.SHR_EQ {
		return shiftRightOp(lt)
	}
	return assignOpMap[op]
}

func (e *emitter) emitStmtInline(st ir.Stmt) string {
	savedB, savedIndent := e.Builder, e.Indent
	e.Builder, e.Indent = strings.Builder{}, 0
	e.emitStmt(st)
	out := strings.TrimSpace(e.String())
	e.Builder, e.Indent = savedB, savedIndent
	if !strings.Contains(out, "\n") && !strings.HasPrefix(out, "const ") && !strings.HasPrefix(out, "let ") && !strings.HasPrefix(out, "{") {
		return strings.TrimSuffix(out, ";")
	}
	return "(() => { " + strings.ReplaceAll(out, "\n", " ") + " })()"
}

func (e *emitter) emitEnsureContracts() {
	if e.curFn != nil && !e.curFn.IsProducer {
		e.emitContracts(e.curFn.Contracts, ir.ContractEnsure)
	}
}

func (e *emitter) withDeferScope(fn func()) {
	e.defers = append(e.defers, nil)
	fn()
	e.flushDefers()
	e.defers = e.defers[:len(e.defers)-1]
}

func (e *emitter) withLoopScope(fn func()) {
	base := len(e.defers)
	e.breakDeferBase = append(e.breakDeferBase, base)
	e.continueDeferBase = append(e.continueDeferBase, base)
	e.withDeferScope(fn)
	e.continueDeferBase = e.continueDeferBase[:len(e.continueDeferBase)-1]
	e.breakDeferBase = e.breakDeferBase[:len(e.breakDeferBase)-1]
}

func (e *emitter) emitLabeledLoop(label, header string, body func()) {
	lblPrefix, popLbl := e.pushLoopLabel(label)
	e.line("%s%s {", lblPrefix, header)
	e.Indent++
	body()
	e.Indent--
	e.line("}")
	popLbl()
}

func (e *emitter) emitSwitchArmBody(stmts []ir.Stmt) {
	e.Indent++
	e.breakDeferBase = append(e.breakDeferBase, len(e.defers))
	e.withDeferScope(func() { e.emitStmts(stmts) })
	e.breakDeferBase = e.breakDeferBase[:len(e.breakDeferBase)-1]
	e.line("break;")
	e.Indent--
}

func (e *emitter) emitContracts(contracts []ir.ContractClause, kind ir.ContractKind) {
	label := "require"
	if kind == ir.ContractEnsure {
		label = "ensure"
	}
	for _, cc := range contracts {
		if cc.Kind != kind {
			continue
		}
		for _, pred := range cc.Predicates {
			e.line("if (!(%s)) rt.karsisFault(%q);", e.emitExpr(pred), label+" contract violated")
		}
	}
}

func (e *emitter) emitStmts(stmts []ir.Stmt) {
	for _, st := range stmts {
		e.emitStmt(st)
	}
}

func declKW(isConst bool) string {
	if isConst {
		return "const"
	}
	return "let"
}

func (e *emitter) emitLocalDecl(name string, isConst bool, init ir.Expr, types []*sema.Type) {
	var t *sema.Type
	if init != nil {
		t = init.Type()
	}
	if len(types) > 0 && types[0] != nil {
		t = types[0]
	}
	e.line("%s %s: %s = %s;", declKW(isConst), tsIdent(name), tsTypeName(t), e.emitExprAs(init, t))
}

func (e *emitter) emitJumpStmt(kw, label string, bases []int) {
	if label != "" {
		if base, ok := e.loopDeferBase[label]; ok {
			e.flushDefersFrom(base)
		}
		e.line("%s %s;", kw, tsIdent(label))
		return
	}
	if len(bases) > 0 {
		e.flushDefersFrom(bases[len(bases)-1])
	}
	e.line("%s;", kw)
}

func (e *emitter) emitStmt(st ir.Stmt) {
	if st == nil {
		return
	}
	switch s := st.(type) {
	case *ir.BlockStmt:
		e.line("{")
		e.Indent++
		e.withDeferScope(func() { e.emitStmts(s.Stmts) })
		e.Indent--
		e.line("}")
	case *ir.RawStmt:
		switch s.Raw.(type) {
		case *syntax.LocalTypeAliasStmt, *syntax.ConstRequireStmt, nil:
		}
	case *ir.VarDeclStmt:
		if len(s.Names) == 1 {
			if s.Names[0] == "_" {
				e.line("%s;", e.emitExpr(s.Init))
				return
			}
			e.emitLocalDecl(s.Names[0], s.IsConst, s.Init, s.Types)
			return
		}
		var tmp string
		if te, isTry := s.Init.(*ir.TryExpr); isTry {
			tmp = e.nextTmp("try")
			e.line("const %s = %s;", tmp, e.emitExpr(te.Call))
			var errT *sema.Type
			if len(e.retTypes) > 0 {
				errT = e.retTypes[len(e.retTypes)-1]
			}
			e.emitTryErrCheck(fmt.Sprintf("%s[%d]", tmp, len(s.Names)), te.OkValue, te.HasOkValue, errT)
		} else {
			tmp = e.nextTmp("mv")
			e.line("const %s = %s;", tmp, e.emitExpr(s.Init))
		}
		kw := declKW(s.IsConst)
		for i, name := range s.Names {
			if name != "_" {
				e.line("%s %s = %s[%d];", kw, tsIdent(name), tmp, i)
			}
		}
	case *ir.AssignStmt:
		e.emitAssignStmt(s)
	case *ir.IfStmt:
		e.emitIfStmt(s, false)
	case *ir.SwitchStmt:
		tag := "true"
		if s.Tag != nil {
			tag = e.emitExpr(s.Tag)
		}
		e.line("switch (%s) {", tag)
		e.Indent++
		for _, c := range s.Cases {
			for _, ex := range c.Exprs {
				e.line("case %s:", e.emitExpr(ex))
			}
			e.line("{")
			e.emitSwitchArmBody(c.Body)
			e.line("}")
		}
		if len(s.Default) > 0 {
			e.line("default: {")
			e.emitSwitchArmBody(s.Default)
			e.line("}")
		}
		e.Indent--
		e.line("}")
	case *ir.ForStmt:
		e.line("{")
		e.Indent++
		e.withDeferScope(func() {
			if s.Init != nil {
				e.emitStmt(s.Init)
			}
			cond, post := "true", ""
			if s.Cond != nil {
				cond = e.emitExpr(s.Cond)
			}
			if s.Post != nil {
				post = e.emitStmtInline(s.Post)
			}
			e.emitLabeledLoop(s.Label, fmt.Sprintf("for (; %s; %s)", cond, post), func() {
				e.withLoopScope(func() { e.emitStmts(s.Body) })
			})
		})
		e.Indent--
		e.line("}")
	case *ir.ForRangeStmt:
		e.emitForRangeStmt(s)
	case *ir.LoopStmt:
		e.emitLabeledLoop(s.Label, "while (true)", func() {
			e.withLoopScope(func() { e.emitStmts(s.Body) })
		})
	case *ir.WithStmt:
		e.line("{")
		e.Indent++
		e.defers = append(e.defers, nil)
		if s.Handle != nil {
			recvTmp, hTmp, flag, depth := e.nextTmp("recv"), e.nextTmp("h"), e.nextTmp("df"), len(e.defers)-1
			e.line("const %s = %s;", recvTmp, e.emitExpr(s.Receiver))
			e.line("const %s = %s;", hTmp, e.emitExpr(s.Handle))
			e.deferFlags[depth] = flag
			e.line("let %s = false;", flag)
			e.line("const %s = rt.karsisRef(%s.get(%s));", tsIdent(s.VarName), recvTmp, hTmp)
			e.line("try {")
			e.Indent++
			e.emitStmts(s.Body)
			e.Indent--
			e.line("} finally {")
			e.Indent++
			e.flushDefers()
			e.line("%s.set(%s, %s.value);", recvTmp, hTmp, tsIdent(s.VarName))
			e.Indent--
			e.line("}")
			delete(e.deferFlags, depth)
		} else {
			e.emitStmts(s.Body)
			e.flushDefers()
		}
		e.defers = e.defers[:len(e.defers)-1]
		e.Indent--
		e.line("}")
	case *ir.TryWithStmt:
		tmp := e.nextTmp("tw")
		recvType := s.Receiver.Type()
		e.line("{")
		e.Indent++
		e.line("const %s = %s;", tmp, e.emitExpr(s.Receiver))
		e.line("if (%s.valid) {", tmp)
		e.Indent++
		if s.VarName != "" && s.VarName != "_" {
			if recvType != nil && recvType.Kind == sema.Nullable {
				e.line("const %s: %s = %s.value;", tsIdent(s.VarName), tsTypeName(recvType.Elem), tmp)
			} else {
				e.line("const %s = %s.value;", tsIdent(s.VarName), tmp)
			}
		}
		e.withDeferScope(func() { e.emitStmts(s.Body) })
		e.Indent--
		if s.Else != nil {
			e.line("} else {")
			e.Indent++
			e.withDeferScope(func() { e.emitStmts(s.Else) })
			e.Indent--
		}
		e.line("}")
		e.Indent--
		e.line("}")
	case *ir.DeferStmt:
		if len(e.defers) > 0 {
			e.defers[len(e.defers)-1] = append(e.defers[len(e.defers)-1], s.Body)
		}
	case *ir.ReturnStmt:
		e.emitReturnStmt(s)
	case *ir.JumpStmt:
		kw := "break"
		if s.Kind == ir.JumpContinue {
			kw = "continue"
		}
		bases := e.breakDeferBase
		if s.Kind == ir.JumpContinue {
			bases = e.continueDeferBase
		}
		e.emitJumpStmt(kw, s.Label, bases)
	case *ir.ExprStmt:
		e.line("%s;", e.emitExpr(s.Expr))
	case *ir.StreamSendStmt:
		e.line("yield %s;", e.emitExpr(s.Value))
	}
}

func (e *emitter) emitIfStmt(s *ir.IfStmt, contElse bool) {
	cond := stripOuterParens(e.emitExpr(s.Cond))
	if contElse {
		e.WriteString("if (" + cond + ") {\n")
	} else {
		e.line("if (%s) {", cond)
	}
	e.Indent++
	e.withDeferScope(func() { e.emitStmts(s.Then) })
	e.Indent--
	if len(s.Else) > 0 {
		if len(s.Else) == 1 {
			if elif, ok := s.Else[0].(*ir.IfStmt); ok {
				e.WriteString(strings.Repeat("  ", e.Indent) + "} else ")
				e.emitIfStmt(elif, true)
				return
			}
		}
		e.line("} else {")
		e.Indent++
		e.withDeferScope(func() { e.emitStmts(s.Else) })
		e.Indent--
	}
	e.line("}")
}

func (e *emitter) emitAssignStmt(s *ir.AssignStmt) {
	if len(s.LHS) > 1 {
		tmp := e.nextTmp("mv")
		e.line("const %s = %s;", tmp, e.emitExpr(s.RHS))
		for i, l := range s.LHS {
			if id, ok := l.(*ir.IdentExpr); ok && id.Name == "_" {
				continue
			}
			if idx, ok := l.(*ir.IndexExpr); ok {
				if tt := idx.Target.Type(); tt != nil {
					isPtr := false
					if tt.Kind == sema.Pointer && tt.Elem != nil && (tt.Elem.Kind == sema.Vec || tt.Elem.Kind == sema.Slot) {
						tt = tt.Elem
						isPtr = true
					}
					if tt.Kind == sema.Vec || tt.Kind == sema.Slot {
						tgt := e.emitExpr(idx.Target)
						if isPtr {
							tgt += ".value"
						}
						e.line("%s.set(%s, %s[%d]);", tgt, e.emitExpr(idx.Index), tmp, i)
						continue
					}
				}
			}
			lhs := e.emitExpr(l)
			if lt := l.Type(); lt != nil && lt.Kind == sema.Pointer {
				lhs += ".value"
			}
			e.line("%s = %s[%d];", lhs, tmp, i)
		}
		return
	}
	if id, ok := s.LHS[0].(*ir.IdentExpr); ok && id.Name == "_" {
		e.line("%s;", e.emitExpr(s.RHS))
		return
	}
	if idx, ok := s.LHS[0].(*ir.IndexExpr); ok {
		tt := idx.Target.Type()
		if idx.IsBitset && s.Op == syntax.ASSIGN {
			if tt != nil && tt.Kind == sema.Pointer && tt.Elem != nil && tt.Elem.Kind == sema.Bitset {
				tt = tt.Elem
			}
			tgt := e.emitBindLHS(idx.Target)
			idxExpr, rhs := e.emitExpr(idx.Index), e.emitExpr(s.RHS)
			mask, wrap := "(1 << ("+idxExpr+"))", func(ex string) string {
				if tt != nil && tt.Len > 0 && tt.Len < 32 {
					return fmt.Sprintf("(((%s) & %d) >>> 0)", ex, (uint32(1)<<tt.Len)-1)
				}
				return "(" + ex + ") >>> 0"
			}
			if tt != nil && tt.Len > 32 {
				mask, wrap = "(1n << BigInt("+idxExpr+"))", func(ex string) string { return fmt.Sprintf("BigInt.asUintN(%d, %s)", tt.Len, ex) }
			}
			if bl, ok := s.RHS.(*ir.LitExpr); ok && bl.Kind == ir.LitBool {
				op := "& ~"
				if bl.BoolVal {
					op = "| "
				}
				e.line("%s = %s;", tgt, wrap("("+tgt+") "+op+mask))
			} else {
				mTmp := e.nextTmp("bmask")
				e.line("const %s = %s;", mTmp, mask)
				e.line("%s = (%s) ? %s : %s;", tgt, rhs, wrap("("+tgt+") | "+mTmp), wrap("("+tgt+") & ~"+mTmp))
			}
			return
		}
		if tt != nil {
			isPtr := false
			if tt.Kind == sema.Pointer && tt.Elem != nil && (tt.Elem.Kind == sema.Vec || tt.Elem.Kind == sema.Slot) {
				tt = tt.Elem
				isPtr = true
			}
			if tt.Kind == sema.Vec || tt.Kind == sema.Slot {
				tgt, idxExpr := e.emitExpr(idx.Target), e.emitExpr(idx.Index)
				if isPtr {
					tgt += ".value"
				}
				if s.Op == syntax.ASSIGN {
					e.line("%s.set(%s, %s);", tgt, idxExpr, e.emitExprAs(s.RHS, tt.Elem))
					return
				}
				tgtTmp, idxTmp := e.nextTmp("tgt"), e.nextTmp("idx")
				e.line("const %s = %s;", tgtTmp, tgt)
				e.line("const %s = %s;", idxTmp, idxExpr)
				e.line("%s.set(%s, %s);", tgtTmp, idxTmp, e.emitCompoundRHS(tgtTmp+".get("+idxTmp+")", s.Op, e.emitExpr(s.RHS), tt.Elem, s.RHS.Type()))
				return
			}
		}
	}
	lt, rt := s.LHS[0].Type(), s.RHS.Type()
	if s.Op == syntax.ASSIGN {
		lhs := e.emitExpr(s.LHS[0])
		if lt != nil && lt.Kind == sema.Pointer && !(rt != nil && rt.Kind == sema.Pointer) {
			lhs, lt = lhs+".value", lt.Elem
		}
		e.line("%s = %s;", lhs, e.emitExprAs(s.RHS, lt))
		return
	}
	if lt != nil && lt.Kind == sema.Pointer {
		lt = lt.Elem
	}
	if (lt != nil && (lt.IsInteger() || lt.Kind == sema.Char || lt.Kind == sema.Float || lt.Kind == sema.Bitset)) || isBigIntType(lt) != isBigIntType(rt) {
		acc := e.emitBindLHS(s.LHS[0])
		rhs := e.emitExpr(s.RHS)
		e.line("%s = %s;", acc, e.emitCompoundRHS(acc, s.Op, rhs, lt, rt))
		return
	}
	rhs := e.emitExpr(s.RHS)
	lhs := e.emitExpr(s.LHS[0])
	if pt := s.LHS[0].Type(); pt != nil && pt.Kind == sema.Pointer {
		lhs += ".value"
	}
	if lit, ok := s.RHS.(*ir.LitExpr); ok && lit.Kind == ir.LitInt && lit.Lexeme == "1" {
		if s.Op == syntax.PLUS_EQ {
			e.line("%s++;", lhs)
			return
		}
		if s.Op == syntax.MINUS_EQ {
			e.line("%s--;", lhs)
			return
		}
	}
	e.line("%s %s= %s;", lhs, assignOpToBinOp(s.Op, lt), rhs)
}

func (e *emitter) emitForRangeStmt(s *ir.ForRangeStmt) {
	body := func() { e.withLoopScope(func() { e.emitStmts(s.Body) }) }
	key := tsIdent(s.KeyName)
	if s.RangeKind == ir.RangeInt {
		loTmp, hiTmp, stepTmp := e.nextTmp("lo"), e.nextTmp("hi"), e.nextTmp("step")
		lt, ht := s.Low.Type(), s.High.Type()
		loExpr, hiExpr := e.emitExpr(s.Low), e.emitExpr(s.High)
		zero, one, negOne := "0", "1", "-1"
		if isBigIntType(s.KeyType) || isBigIntType(lt) || isBigIntType(ht) {
			zero, one, negOne = "0n", "1n", "-1n"
			if !isBigIntType(lt) {
				loExpr = "BigInt(" + loExpr + ")"
			}
			if !isBigIntType(ht) {
				hiExpr = "BigInt(" + hiExpr + ")"
			}
		}
		e.line("{")
		e.Indent++
		e.line("const %s = %s;", loTmp, loExpr)
		e.line("const %s = %s;", hiTmp, hiExpr)
		e.line("const %s = %s <= %s ? %s : %s;", stepTmp, loTmp, hiTmp, one, negOne)
		header := fmt.Sprintf("for (let %s = %s; %s > %s ? %s <= %s : %s >= %s; %s += %s)", key, loTmp, stepTmp, zero, key, hiTmp, key, hiTmp, key, stepTmp)
		e.emitLabeledLoop(s.Label, header, body)
		e.Indent--
		e.line("}")
		return
	}
	it := e.emitExpr(s.Iter)
	switch s.RangeKind {
	case ir.RangeStream:
		e.emitLabeledLoop(s.Label, fmt.Sprintf("for await (const %s of %s)", key, it), body)
		return
	case ir.RangeSlot:
		binding := key
		if s.ValName != "" {
			binding += ", " + tsIdent(s.ValName)
		}
		e.emitLabeledLoop(s.Label, fmt.Sprintf("for (const [%s] of %s)", binding, it), body)
		return
	case ir.RangeView:
		vTmp := e.nextTmp("view")
		e.line("const %s = %s;", vTmp, it)
		e.emitLabeledLoop(s.Label, fmt.Sprintf("for (let %s = 0; %s < %s.len; %s++)", key, key, vTmp, key), func() {
			if s.ValName != "" {
				e.line("const %s = %s.data[%s.offset + %s];", tsIdent(s.ValName), vTmp, vTmp, key)
			}
			body()
		})
		return
	}
	arrExpr := it
	if s.RangeKind == ir.RangeVec {
		arrExpr += ".items"
	}
	header := fmt.Sprintf("for (let %s = 0; %s < %s.length; %s++)", key, key, arrExpr, key)
	if s.ValName != "" {
		header = fmt.Sprintf("for (const [%s, %s] of %s.entries())", key, tsIdent(s.ValName), arrExpr)
	}
	e.emitLabeledLoop(s.Label, header, body)
}

func (e *emitter) emitReturnStmt(s *ir.ReturnStmt) {
	if e.curFn != nil && e.curFn.IsProducer {
		e.flushAllDefers()
		e.line("return;")
		return
	}
	if len(s.Values) == 0 {
		e.flushAllDefers()
		e.emitEnsureContracts()
		e.emitNamedReturnTail(true)
		return
	}
	retTmp := e.nextTmp("ret")
	if len(s.Values) == 1 {
		var retDst *sema.Type
		if len(e.retTypes) == 1 {
			retDst = e.retTypes[0]
		}
		valExpr := e.emitExprAs(s.Values[0], retDst)
		hasNamed := len(e.retNames) == 1 && e.retNames[0] != "" && e.retTypes[0].Kind != sema.Void
		hasDefers := false
		for _, d := range e.defers {
			if len(d) > 0 {
				hasDefers = true
				break
			}
		}
		hasEnsure := false
		if e.curFn != nil {
			for _, cc := range e.curFn.Contracts {
				if cc.Kind == ir.ContractEnsure {
					hasEnsure = true
					break
				}
			}
		}
		if !hasNamed && !hasDefers && !hasEnsure {
			e.line("return %s;", valExpr)
			return
		}
		e.line("const %s = %s;", retTmp, valExpr)
		if hasNamed {
			e.line("%s = %s;", tsIdent(e.retNames[0]), retTmp)
		}
	} else {
		vs := make([]string, len(s.Values))
		for i, v := range s.Values {
			var retDst *sema.Type
			if i < len(e.retTypes) {
				retDst = e.retTypes[i]
			}
			vs[i] = e.emitExprAs(v, retDst)
		}
		e.line("const %s = [%s];", retTmp, strings.Join(vs, ", "))
		for i, n := range e.retNames {
			if n != "" && i < len(e.retTypes) && e.retTypes[i].Kind != sema.Void {
				e.line("%s = %s[%d];", tsIdent(n), retTmp, i)
			}
		}
	}
	e.flushAllDefers()
	e.emitEnsureContracts()
	e.line("return %s;", retTmp)
}

func (e *emitter) pushLoopLabel(label string) (string, func()) {
	if label == "" {
		return "", func() {}
	}
	if e.loopDeferBase == nil {
		e.loopDeferBase = make(map[string]int)
	}
	prev, had := e.loopDeferBase[label]
	e.loopDeferBase[label] = len(e.defers)
	return tsIdent(label) + ": ", func() {
		if had {
			e.loopDeferBase[label] = prev
		} else {
			delete(e.loopDeferBase, label)
		}
	}
}

func (e *emitter) emitTryErrCheck(errExpr string, okValue int64, hasOkValue bool, errT *sema.Type) {
	okVal := "0"
	if hasOkValue {
		okVal = fmt.Sprintf("%d", okValue)
	} else if v, ok := shared.EnumOkValue(errT); ok {
		okVal = fmt.Sprintf("%d", v)
	}
	e.line("if (%s !== %s) {", errExpr, okVal)
	e.Indent++
	if len(e.retTypes) == 1 {
		if len(e.retNames) == 1 && e.retNames[0] != "" && e.retTypes[0].Kind != sema.Void {
			e.line("%s = %s;", tsIdent(e.retNames[0]), errExpr)
		}
		e.flushAllDefers()
		e.emitEnsureContracts()
		e.line("return %s;", errExpr)
	} else {
		parts := make([]string, len(e.retTypes))
		for i := 0; i < len(e.retTypes)-1; i++ {
			parts[i] = tsZeroExpr(e.retTypes[i])
		}
		parts[len(e.retTypes)-1] = errExpr
		for i, n := range e.retNames {
			if n != "" && i < len(e.retTypes) && e.retTypes[i].Kind != sema.Void {
				e.line("%s = %s;", tsIdent(n), parts[i])
			}
		}
		e.flushAllDefers()
		e.emitEnsureContracts()
		e.line("return [%s];", strings.Join(parts, ", "))
	}
	e.Indent--
	e.line("}")
}

func (e *emitter) emitTryExpr(x *ir.TryExpr) string {
	resT, tmp := x.Type(), e.nextTmp("try")
	var errT *sema.Type
	if len(e.retTypes) > 0 {
		errT = e.retTypes[len(e.retTypes)-1]
	}
	e.line("const %s = %s;", tmp, e.emitExpr(x.Call))
	if resT != nil && resT.Kind != sema.Void {
		e.emitTryErrCheck(tmp+"[1]", x.OkValue, x.HasOkValue, errT)
		return tmp + "[0]"
	}
	e.emitTryErrCheck(tmp, x.OkValue, x.HasOkValue, errT)
	return "undefined"
}
