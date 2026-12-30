package sema

import (
	"math/big"
	"sort"

	"karsis/syntax"
)

func walkExpr(e syntax.Expr, visit func(syntax.Expr) bool) {
	syntax.WalkExpr(e, visit)
}

func collectExprIdents(e syntax.Expr) map[string]bool {
	out := make(map[string]bool)
	walkExpr(e, func(n syntax.Expr) bool {
		if id, ok := n.(*syntax.IdentExpr); ok {
			out[id.Name] = true
		}
		return true
	})
	return out
}

func collectExprAddrTakenVars(e syntax.Expr, out map[string]bool) {
	syntax.WalkExpr(e, func(n syntax.Expr) bool {
		if un, ok := n.(*syntax.UnaryExpr); ok && un.Op == syntax.AMP {
			if id, ok := unwrapAccessRoot(un.Operand).(*syntax.IdentExpr); ok {
				out[id.Name] = true
			}
		}
		return true
	})
}

func walkStmt(st syntax.Stmt, visit func(syntax.Stmt) bool) {
	syntax.WalkStmt(st, visit)
}

func unwrapAccessRoot(e syntax.Expr) syntax.Expr {
	for {
		switch x := e.(type) {
		case *syntax.MemberExpr:
			e = x.Target
		case *syntax.IndexExpr:
			e = x.Target
		case *syntax.SliceExpr:
			e = x.Target
		default:
			return e
		}
	}
}

func collectStmtModifiedVars(st syntax.Stmt) map[string]bool {
	out := make(map[string]bool)
	var visit func(syntax.Stmt) bool
	visit = func(n syntax.Stmt) bool {
		switch s := n.(type) {
		case *syntax.AssignStmt:
			for _, lhs := range s.LHS {
				root := unwrapAccessRoot(lhs)
				if id, ok := root.(*syntax.IdentExpr); ok {
					out[id.Name] = true
				} else if _, ok := root.(*syntax.ThisExpr); ok {
					out["this"] = true
					if me, ok := lhs.(*syntax.MemberExpr); ok {
						out["this."+me.Name] = true
					}
				} else if un, ok := root.(*syntax.UnaryExpr); ok && un.Op == syntax.STAR {
					if id, ok := unwrapAccessRoot(un.Operand).(*syntax.IdentExpr); ok {
						out[id.Name] = true
					}
				}
				collectExprAddrTakenVars(lhs, out)
			}
			collectExprAddrTakenVars(s.RHS, out)
		case *syntax.VarDeclStmt:
			collectExprAddrTakenVars(s.Init, out)
		case *syntax.ShortDeclStmt:
			collectExprAddrTakenVars(s.Init, out)
		case *syntax.ReturnStmt:
			for _, v := range s.Values {
				collectExprAddrTakenVars(v, out)
			}
		case *syntax.IncDecStmt:
			root := unwrapAccessRoot(s.Target)
			if id, ok := root.(*syntax.IdentExpr); ok {
				out[id.Name] = true
			} else if _, ok := root.(*syntax.ThisExpr); ok {
				out["this"] = true
				if me, ok := s.Target.(*syntax.MemberExpr); ok {
					out["this."+me.Name] = true
				}
			} else if un, ok := root.(*syntax.UnaryExpr); ok && un.Op == syntax.STAR {
				if id, ok := unwrapAccessRoot(un.Operand).(*syntax.IdentExpr); ok {
					out[id.Name] = true
				}
			}
		case *syntax.ExprStmt:
			collectExprAddrTakenVars(s.Expr, out)
		case *syntax.ForStmt:
			// Skip s.Init to match prior behavior.
			walkStmt(s.Body, visit)
			walkStmt(s.Post, visit)
			return false
		}
		return true
	}
	walkStmt(st, visit)
	return out
}

func bodyProgressesCondVar(st syntax.Stmt, condVars map[string]bool) bool {
	progress := false
	walkStmt(st, func(n syntax.Stmt) bool {
		if progress {
			return false
		}
		switch s := n.(type) {
		case *syntax.IncDecStmt:
			if id, ok := s.Target.(*syntax.IdentExpr); ok && condVars[id.Name] {
				progress = true
			}
		case *syntax.AssignStmt:
			if len(s.LHS) == 1 {
				if id, ok := s.LHS[0].(*syntax.IdentExpr); ok && condVars[id.Name] {
					if s.Op != syntax.ASSIGN || !isConstExprSyntax(s.RHS) {
						progress = true
					}
				}
			} else {
				for _, lhs := range s.LHS {
					if id, ok := lhs.(*syntax.IdentExpr); ok && condVars[id.Name] {
						progress = true
					}
				}
			}
		}
		return !progress
	})
	return progress
}

// findCycle runs a 3-color DFS starting from roots over edges(u) and invokes onCycle(from, to)
// when a back-edge is discovered. Returning true from onCycle stops the traversal immediately.
func findCycle[N comparable](roots []N, edges func(N) []N, onCycle func(from, to N) bool) bool {
	const (
		unvisited = 0
		visiting  = 1
		visited   = 2
	)
	state := make(map[N]int)
	var dfs func(u N) bool
	dfs = func(u N) bool {
		state[u] = visiting
		for _, v := range edges(u) {
			switch state[v] {
			case visiting:
				if onCycle(u, v) {
					return true
				}
			case unvisited:
				if dfs(v) {
					return true
				}
			}
		}
		state[u] = visited
		return false
	}
	for _, r := range roots {
		if state[r] == unvisited && dfs(r) {
			return true
		}
	}
	return false
}

func (c *Checker) checkGenericTypeCycles() {
	var collectValueDeps func(te syntax.TypeExpr, out *[]string, seen map[string]bool)
	collectValueDeps = func(te syntax.TypeExpr, out *[]string, seen map[string]bool) {
		switch t := te.(type) {
		case *syntax.NamedType:
			if t.Pkg == "" {
				if _, ok := c.structs[t.Name]; ok {
					*out = append(*out, t.Name)
				} else if ad, ok := c.aliases[t.Name]; ok && !seen[t.Name] {
					seen[t.Name] = true
					collectValueDeps(ad.Type, out, seen)
				}
			}
		case *syntax.ArrayType:
			collectValueDeps(t.Elem, out, seen)
		case *syntax.NullableType:
			collectValueDeps(t.Elem, out, seen)
		case *syntax.ImmutType:
			collectValueDeps(t.Elem, out, seen)
		case *syntax.SecretType:
			collectValueDeps(t.Elem, out, seen)
			// Pointer, View, Stream, Vec, Slot break direct value containment.
		}
	}
	type edgeKey struct{ from, to string }
	fieldPos := make(map[edgeKey]syntax.Pos)
	structRoots := make([]string, 0, len(c.structs))
	for name := range c.structs {
		structRoots = append(structRoots, name)
	}
	findCycle(structRoots, func(name string) []string {
		sd := c.structs[name]
		if sd == nil {
			return nil
		}
		var all []string
		for _, f := range sd.Fields {
			var deps []string
			collectValueDeps(f.Type, &deps, make(map[string]bool))
			for _, dep := range deps {
				if _, exists := fieldPos[edgeKey{name, dep}]; !exists {
					fieldPos[edgeKey{name, dep}] = f.Pos
				}
				all = append(all, dep)
			}
		}
		return all
	}, func(name, dep string) bool {
		c.err(fieldPos[edgeKey{name, dep}], "cyclic type containment involving %s -> %s", name, dep)
		return false
	})
	// Check uninstantiated generic functions, methods, and constructors for direct and mutual recursion,
	// including cycles passing through non-generic functions (e.g. a[T] -> b -> a[T]).
	genAdj := make(map[string]map[string]bool)
	isGenFunc := make(map[string]bool)
	genPos := make(map[string]syntax.Pos)
	addGenNode := func(key, self string, body syntax.FnBlock, pos syntax.Pos, isGen bool) {
		if body.Stmts == nil {
			return
		}
		adj := make(map[string]bool)
		c.collectCalledNamesWithSelf(self, body.Stmts, adj)
		genAdj[key], genPos[key] = adj, pos
		if isGen {
			isGenFunc[key] = true
		}
	}
	for name, fd := range c.funcs {
		addGenNode(name, "", fd.Body, fd.Pos, len(fd.TypeParams) > 0)
	}
	for _, sd := range c.structs {
		hasTP := len(sd.TypeParams) > 0
		if sd.Ctor != nil {
			addGenNode(sd.Name+"."+sd.Ctor.Name, sd.Name, sd.Ctor.Body, sd.Ctor.Pos, hasTP)
		}
		for _, md := range sd.Methods {
			addGenNode(sd.Name+"."+md.Name, sd.Name, md.Body, md.Pos, hasTP || len(md.TypeParams) > 0)
		}
	}
	genNames := make([]string, 0, len(isGenFunc))
	for name := range isGenFunc {
		genNames = append(genNames, name)
	}
	sort.Strings(genNames)
	findCycle(genNames, func(u string) []string {
		var out []string
		for v := range genAdj[u] {
			if _, ok := genAdj[v]; ok {
				out = append(out, v)
			}
		}
		return out
	}, func(u, v string) bool {
		if isGenFunc[u] {
			c.err(genPos[u], "prohibited recursion in generic function %q", u)
			return true
		}
		if isGenFunc[v] {
			c.err(genPos[v], "prohibited recursion in generic function %q", v)
			return true
		}
		return false
	})
}

func (c *Checker) collectCalledNamesWithSelf(structName string, stmts []syntax.Stmt, out map[string]bool) {
	exprCalls := func(e syntax.Expr) {
		walkExpr(e, func(n syntax.Expr) bool {
			if ex, ok := n.(*syntax.CallExpr); ok {
				if id, ok := ex.Callee.(*syntax.IdentExpr); ok {
					out[id.Name] = true
				} else if me, ok := ex.Callee.(*syntax.MemberExpr); ok && structName != "" {
					if tid, ok := me.Target.(*syntax.IdentExpr); ok && (tid.Name == "self" || tid.Name == structName) {
						out[structName+"."+me.Name] = true
					} else if _, ok := me.Target.(*syntax.ThisExpr); ok {
						out[structName+"."+me.Name] = true
					}
				}
			}
			return true
		})
	}
	var visit func(syntax.Stmt) bool
	visit = func(st syntax.Stmt) bool {
		switch s := st.(type) {
		case *syntax.IfStmt:
			exprCalls(s.Cond)
			if cv := c.evalConst(s.Cond, nil, nil); cv != nil && cv.Type != nil && cv.Type.Kind == Bool {
				if cv.BoolVal {
					walkStmt(s.Then, visit)
				} else {
					walkStmt(s.Else, visit)
				}
				return false
			}
		case *syntax.ExprStmt:
			exprCalls(s.Expr)
		case *syntax.VarDeclStmt:
			exprCalls(s.Init)
		case *syntax.ShortDeclStmt:
			exprCalls(s.Init)
		case *syntax.AssignStmt:
			for _, lhs := range s.LHS {
				exprCalls(lhs)
			}
			exprCalls(s.RHS)
		case *syntax.IncDecStmt:
			exprCalls(s.Target)
		case *syntax.StreamSendStmt:
			exprCalls(s.Stream)
			exprCalls(s.Value)
		case *syntax.WithStmt:
			exprCalls(s.Receiver)
			exprCalls(s.Handle)
		case *syntax.TryWithStmt:
			exprCalls(s.Receiver)
		case *syntax.ReturnStmt:
			for _, v := range s.Values {
				exprCalls(v)
			}
		case *syntax.ForStmt:
			exprCalls(s.Cond)
		case *syntax.ForRangeStmt:
			exprCalls(s.Iter)
		case *syntax.SwitchStmt:
			exprCalls(s.Tag)
		}
		return true
	}
	for _, st := range stmts {
		walkStmt(st, visit)
	}
}

func (c *Checker) checkCallGraphDAG() {
	callRoots := make([]string, 0, len(c.callEdges))
	for u := range c.callEdges {
		callRoots = append(callRoots, u)
	}
	findCycle(callRoots, func(u string) []string {
		out := make([]string, 0, len(c.callEdges[u]))
		for v := range c.callEdges[u] {
			out = append(out, v)
		}
		return out
	}, func(u, v string) bool {
		c.err(c.callerPos[u], "prohibited recursion detected involving %s -> %s", u, v)
		return true
	})
	// Static --max-streams worst-case live concurrency over monomorphized call DAG)
	if c.prog.Opts.MaxStreams > 0 {
		isProd := make(map[string]bool)
		for _, fi := range c.prog.Funcs {
			if fi.IsProducer {
				isProd[fi.CName] = true
			}
		}
		memo := make(map[string]int)
		visitingDAG := make(map[string]bool)
		var worstLive func(u string) int
		worstLive = func(u string) int {
			if v, ok := memo[u]; ok {
				return v
			}
			if visitingDAG[u] {
				return 0
			}
			visitingDAG[u] = true
			self := 0
			if isProd[u] {
				self = 1
			}
			prodSum := 0
			maxNonProd := 0
			for v := range c.callEdges[u] {
				sub := worstLive(v)
				if isProd[v] {
					prodSum += sub
				} else if sub > maxNonProd {
					maxNonProd = sub
				}
			}
			best := prodSum
			if maxNonProd > best {
				best = maxNonProd
			}
			res := self + best
			delete(visitingDAG, u)
			memo[u] = res
			return res
		}
		worst := 0
		worstCaller := ""
		for _, fi := range c.prog.Funcs {
			if w := worstLive(fi.CName); w > worst {
				worst = w
				worstCaller = fi.CName
			}
		}
		if worst > c.prog.Opts.MaxStreams {
			c.err(c.callerPos[worstCaller], "worst-case concurrent stream producers (%d) exceeds --max-streams=%d", worst, c.prog.Opts.MaxStreams)
		}
	}
}

func stepGoesWrongWay(effOp syntax.Kind, deltaSign int) bool {
	return deltaSign == 0 ||
		((effOp == syntax.LT || effOp == syntax.LE) && deltaSign < 0) ||
		((effOp == syntax.GT || effOp == syntax.GE) && deltaSign > 0)
}

func extractLoopVarAndOp(be *syntax.BinaryExpr, modVars map[string]bool) (loopVar, boundVar string, effOp syntax.Kind) {
	effOp = be.Op
	rid, rOk := be.Right.(*syntax.IdentExpr)
	if lid, lOk := be.Left.(*syntax.IdentExpr); lOk {
		if modVars != nil && !modVars[lid.Name] && rOk && modVars[rid.Name] {
			return rid.Name, lid.Name, flipCmpOp(be.Op)
		}
		if rOk {
			boundVar = rid.Name
		}
		return lid.Name, boundVar, effOp
	}
	if lbe, ok := be.Left.(*syntax.BinaryExpr); ok && modVars != nil && (lbe.Op == syntax.PLUS || lbe.Op == syntax.MINUS) {
		if lid, ok := lbe.Left.(*syntax.IdentExpr); ok && modVars[lid.Name] {
			if rOk {
				boundVar = rid.Name
			}
			return lid.Name, boundVar, effOp
		}
	}
	if rOk && (modVars == nil || modVars[rid.Name]) {
		return rid.Name, "", flipCmpOp(be.Op)
	}
	return "", "", effOp
}

func (c *Checker) checkForBodyContradiction(body syntax.Stmt, loopVar, boundVar string, effOp syntax.Kind, pos syntax.Pos) {
	walkStmt(body, func(st syntax.Stmt) bool {
		switch s := st.(type) {
		case *syntax.IncDecStmt:
			if id, ok := s.Target.(*syntax.IdentExpr); ok {
				if id.Name == loopVar {
					sign := 1
					if s.Op == syntax.DEC {
						sign = -1
					}
					if stepGoesWrongWay(effOp, sign) {
						c.err(s.Pos, "VRA: loop body reverses loop variable %q)", loopVar)
					}
				} else if boundVar != "" && id.Name == boundVar {
					c.err(s.Pos, "VRA: loop body mutates loop bound variable %q)", boundVar)
				}
			}
			checkAddrInExpr(s.Target, loopVar, boundVar, c)
		case *syntax.AssignStmt:
			for _, lhs := range s.LHS {
				if id, ok := lhs.(*syntax.IdentExpr); ok {
					if id.Name == loopVar {
						if s.Op == syntax.ASSIGN {
							c.err(s.Pos, "VRA: loop body resets loop variable %q)", loopVar)
						} else if s.Op == syntax.PLUS_EQ || s.Op == syntax.MINUS_EQ {
							dir := 1
							if s.Op == syntax.MINUS_EQ {
								dir = -1
							}
							if cv := c.evalConst(s.RHS, nil, nil); cv != nil && cv.IntVal != nil {
								deltaSign := dir * cv.IntVal.Sign()
								if stepGoesWrongWay(effOp, deltaSign) {
									c.err(s.Pos, "VRA: loop body reverses loop variable %q)", loopVar)
								}
							} else {
								bad := true
								if c.vraState != nil && !c.vraState.Bot {
									iv := c.vraEval(s.RHS).Iv
									if !iv.Empty {
										if iv.Lo != nil && iv.Lo.Sign() > 0 {
											bad = stepGoesWrongWay(effOp, dir)
										} else if iv.Hi != nil && iv.Hi.Sign() < 0 {
											bad = stepGoesWrongWay(effOp, -dir)
										}
									}
								}
								if bad {
									c.err(s.Pos, "VRA: loop body may reverse or stall loop variable %q with non-constant delta", loopVar)
								}
							}
						} else {
							c.err(s.Pos, "VRA: loop body modifies loop variable %q with non-additive operator %s", loopVar, s.Op)
						}
					} else if boundVar != "" && id.Name == boundVar {
						c.err(s.Pos, "VRA: loop body mutates loop bound variable %q)", boundVar)
					}
				}
				checkAddrInExpr(lhs, loopVar, boundVar, c)
			}
			checkAddrInExpr(s.RHS, loopVar, boundVar, c)
		case *syntax.ReturnStmt:
			for _, v := range s.Values {
				checkAddrInExpr(v, loopVar, boundVar, c)
			}
		case *syntax.IfStmt:
			checkAddrInExpr(s.Cond, loopVar, boundVar, c)
		case *syntax.SwitchStmt:
			checkAddrInExpr(s.Tag, loopVar, boundVar, c)
		case *syntax.ForStmt:
			checkAddrInExpr(s.Cond, loopVar, boundVar, c)
		case *syntax.ExprStmt:
			checkAddrInExpr(s.Expr, loopVar, boundVar, c)
		case *syntax.VarDeclStmt:
			checkAddrInExpr(s.Init, loopVar, boundVar, c)
		case *syntax.ShortDeclStmt:
			checkAddrInExpr(s.Init, loopVar, boundVar, c)
		}
		return true
	})
}

func checkAddrInExpr(e syntax.Expr, loopVar, boundVar string, c *Checker) {
	walkExpr(e, func(n syntax.Expr) bool {
		if ex, ok := n.(*syntax.UnaryExpr); ok && ex.Op == syntax.AMP {
			if id, ok := ex.Operand.(*syntax.IdentExpr); ok {
				if id.Name == loopVar {
					c.err(ex.Pos, "VRA: loop body takes address of loop variable %q)", loopVar)
				} else if boundVar != "" && id.Name == boundVar {
					c.err(ex.Pos, "VRA: loop body takes address of loop bound variable %q)", boundVar)
				}
			}
		}
		return true
	})
}

func signedIntLitStep(e syntax.Expr, negate bool) (*big.Int, bool) {
	il, ok := e.(*syntax.IntLitExpr)
	if !ok {
		return nil, false
	}
	v := parseIntLiteral(il.Lexeme)
	if v == nil {
		return nil, false
	}
	step := new(big.Int).Set(v)
	if negate {
		step.Neg(step)
	}
	return step, true
}

func stepMakesProgress(effOp syntax.Kind, step *big.Int) bool {
	if step.Sign() == 0 || stepGoesWrongWay(effOp, step.Sign()) {
		return false
	}
	if effOp == syntax.NE && step.Cmp(One) != 0 && step.Cmp(Neg1) != 0 {
		return false
	}
	return true
}

func isDivOrShrBy2(e syntax.Expr) (syntax.Expr, bool) {
	be, ok := e.(*syntax.BinaryExpr)
	if !ok {
		return nil, false
	}
	if be.Op == syntax.SLASH || be.Op == syntax.SHR {
		if il, ok := be.Right.(*syntax.IntLitExpr); ok {
			v := parseIntLiteral(il.Lexeme)
			if v != nil && ((be.Op == syntax.SLASH && v.Cmp(big.NewInt(2)) == 0) || (be.Op == syntax.SHR && v.Cmp(big.NewInt(1)) == 0)) {
				return be.Left, true
			}
		}
	}
	return nil, false
}

func isIdentNamed(e syntax.Expr, name string) bool {
	id, ok := e.(*syntax.IdentExpr)
	return ok && id.Name == name
}

func isMidpointExpr(e syntax.Expr, loopVar, boundVar string) bool {
	if loopVar == "" || boundVar == "" {
		return false
	}
	// Pattern: (lo + hi) / 2  or  (hi + lo) / 2
	if inner, ok := isDivOrShrBy2(e); ok {
		if be, ok := inner.(*syntax.BinaryExpr); ok && be.Op == syntax.PLUS {
			return (isIdentNamed(be.Left, loopVar) && isIdentNamed(be.Right, boundVar)) ||
				(isIdentNamed(be.Left, boundVar) && isIdentNamed(be.Right, loopVar))
		}
	}
	// Pattern: lo + (hi - lo) / 2  or  (hi - lo) / 2 + lo
	if be, ok := e.(*syntax.BinaryExpr); ok && be.Op == syntax.PLUS {
		checkHalf := func(half syntax.Expr) bool {
			inner, ok := isDivOrShrBy2(half)
			if !ok {
				return false
			}
			diff, ok := inner.(*syntax.BinaryExpr)
			return ok && diff.Op == syntax.MINUS &&
				isIdentNamed(diff.Left, boundVar) && isIdentNamed(diff.Right, loopVar)
		}
		return (isIdentNamed(be.Left, loopVar) && checkHalf(be.Right)) ||
			(checkHalf(be.Left) && isIdentNamed(be.Right, loopVar))
	}
	return false
}

// bodyHasValidProgress checks whether a loop body (with s.Post == nil) has at least one
// update to loopVar that is not strictly wrong-direction or a zero-step.
// Preserves binary-search patterns like `lo = mid + 1` / `hi = mid - 1`.
func bodyHasValidProgress(st syntax.Stmt, loopVar, boundVar string, effOp syntax.Kind) bool {
	return bodyHasValidProgressWithMid(st, loopVar, boundVar, effOp, false)
}

func bodyHasValidProgressWithMid(st syntax.Stmt, loopVar, boundVar string, effOp syntax.Kind, allowMidBoundAssign bool) bool {
	midpointVars := make(map[string]bool)
	walkStmt(st, func(n syntax.Stmt) bool {
		switch s := n.(type) {
		case *syntax.VarDeclStmt:
			if isMidpointExpr(s.Init, loopVar, boundVar) {
				midpointVars[s.Name] = true
			} else {
				delete(midpointVars, s.Name)
			}
		case *syntax.ShortDeclStmt:
			if len(s.Names) == 1 && isMidpointExpr(s.Init, loopVar, boundVar) {
				midpointVars[s.Names[0]] = true
			} else {
				for _, name := range s.Names {
					delete(midpointVars, name)
				}
			}
		}
		return true
	})
	if len(midpointVars) > 0 {
		// Invalidate any midpoint var that is reassigned in the loop body.
		walkStmt(st, func(n syntax.Stmt) bool {
			if asgn, ok := n.(*syntax.AssignStmt); ok {
				for _, lhs := range asgn.LHS {
					if id, ok := lhs.(*syntax.IdentExpr); ok {
						delete(midpointVars, id.Name)
					}
				}
			} else if inc, ok := n.(*syntax.IncDecStmt); ok {
				if id, ok := inc.Target.(*syntax.IdentExpr); ok {
					delete(midpointVars, id.Name)
				}
			}
			return true
		})
	}
	hasUpdate := false
	hasBadUpdate := false
	neStepDir := 0
	recordNEStepDir := func(sign int) bool {
		if effOp != syntax.NE {
			return true
		}
		if neStepDir == 0 {
			neStepDir = sign
			return true
		}
		if neStepDir != sign {
			hasBadUpdate = true
			return false
		}
		return true
	}
	isGoodAssign := func(s *syntax.AssignStmt) bool {
		if len(s.LHS) != 1 {
			for _, lhs := range s.LHS {
				if id, ok := lhs.(*syntax.IdentExpr); ok && id.Name == loopVar {
					hasUpdate = true
					hasBadUpdate = true
					return false
				}
			}
			return false
		}
		id, ok := s.LHS[0].(*syntax.IdentExpr)
		if !ok {
			return false
		}
		if boundVar != "" && id.Name == boundVar && !isConstExprSyntax(s.RHS) {
			hasUpdate = true
			good := false
			if s.Op == syntax.ASSIGN {
				if rid, ok := s.RHS.(*syntax.IdentExpr); ok && midpointVars[rid.Name] {
					good = effOp == syntax.LT && allowMidBoundAssign
				} else if isMidpointExpr(s.RHS, loopVar, boundVar) {
					good = effOp == syntax.LT && allowMidBoundAssign
				} else if rbe, ok := s.RHS.(*syntax.BinaryExpr); ok && (rbe.Op == syntax.PLUS || rbe.Op == syntax.MINUS) {
					if rid, ok := rbe.Left.(*syntax.IdentExpr); ok && midpointVars[rid.Name] {
						if step, hasStep := signedIntLitStep(rbe.Right, rbe.Op == syntax.MINUS); hasStep {
							good = ((effOp == syntax.LT || effOp == syntax.LE) && step.Sign() < 0) ||
								((effOp == syntax.GT || effOp == syntax.GE) && step.Sign() > 0)
						}
					}
				}
			}
			if !good {
				hasBadUpdate = true
			}
			return good
		}
		if id.Name != loopVar {
			return false
		}
		hasUpdate = true
		good := false
		if s.Op == syntax.PLUS_EQ || s.Op == syntax.MINUS_EQ {
			if step, ok := signedIntLitStep(s.RHS, s.Op == syntax.MINUS_EQ); ok {
				good = stepMakesProgress(effOp, step) && recordNEStepDir(step.Sign())
			}
		} else if s.Op == syntax.ASSIGN && !isConstExprSyntax(s.RHS) {
			if _, isCall := s.RHS.(*syntax.CallExpr); !isCall {
				if rbe, ok := s.RHS.(*syntax.BinaryExpr); ok && (rbe.Op == syntax.PLUS || rbe.Op == syntax.MINUS) {
					if rid, ok := rbe.Left.(*syntax.IdentExpr); ok {
						step, hasStep := signedIntLitStep(rbe.Right, rbe.Op == syntax.MINUS)
						if rid.Name == loopVar {
							// Non-constant delta `i = i + d` is not guaranteed progress.
							good = hasStep && stepMakesProgress(effOp, step) && recordNEStepDir(step.Sign())
						} else if boundVar != "" && midpointVars[rid.Name] && hasStep {
							good = ((effOp == syntax.LT || effOp == syntax.LE) && step.Sign() > 0) ||
								((effOp == syntax.GT || effOp == syntax.GE) && step.Sign() < 0)
						}
					}
				}
			}
		}
		if !good {
			hasBadUpdate = true
		}
		return good
	}
	var stmtProgresses func(syntax.Stmt, bool) (bool, bool)
	anyProgresses := func(stmts []syntax.Stmt, inSwitch bool) (bool, bool) {
		progressed := false
		badCont := false
		for _, sub := range stmts {
			p, bc := stmtProgresses(sub, inSwitch)
			if bc && !progressed {
				badCont = true
			}
			if p {
				progressed = true
			}
		}
		return progressed, badCont
	}
	stmtProgresses = func(n syntax.Stmt, inSwitch bool) (bool, bool) {
		if n == nil {
			return false, false
		}
		switch s := n.(type) {
		case *syntax.ReturnStmt:
			return true, false
		case *syntax.BreakStmt:
			return !inSwitch, false
		case *syntax.ContinueStmt:
			return false, true
		case *syntax.BlockStmt:
			return anyProgresses(s.Stmts, inSwitch)
		case *syntax.IfStmt:
			if s.Else == nil {
				// Record any updates/continues inside then-branch so wrong-direction updates
				// and unprogressed continues are still seen.
				_, tBC := stmtProgresses(s.Then, inSwitch)
				return false, tBC
			}
			t, tBC := stmtProgresses(s.Then, inSwitch)
			e, eBC := stmtProgresses(s.Else, inSwitch)
			return t && e, tBC || eBC
		case *syntax.SwitchStmt:
			all := false
			badCont := false
			if s.Default != nil {
				dp, dbc := anyProgresses(s.Default.Stmts, true)
				all = dp
				if dbc {
					badCont = true
				}
			}
			for _, cc := range s.Cases {
				ok, cbc := anyProgresses(cc.Stmts, true)
				all = all && ok
				if cbc {
					badCont = true
				}
			}
			return all, badCont
		case *syntax.ForStmt, *syntax.ForRangeStmt, *syntax.LoopStmt:
			// Nested loops may execute 0 times and do not guarantee outer-loop progress.
			return false, false
		case *syntax.IncDecStmt:
			if id, ok := s.Target.(*syntax.IdentExpr); ok && id.Name == loopVar {
				hasUpdate = true
				sign := 1
				if s.Op == syntax.DEC {
					sign = -1
				}
				if stepGoesWrongWay(effOp, sign) || !recordNEStepDir(sign) {
					hasBadUpdate = true
					return false, false
				}
				return true, false
			}
			return false, false
		case *syntax.AssignStmt:
			return isGoodAssign(s), false
		}
		return false, false
	}
	good, badCont := stmtProgresses(st, false)
	return hasUpdate && good && !badCont && !hasBadUpdate
}
