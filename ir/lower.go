package ir

import (
	"fmt"
	"math/big"
	"strings"

	"karsis/sema"
	"karsis/syntax"
)

// Lower constructs a lowered IR Program from a semantically checked package.
// Optional deps supply already-lowered imported packages so cross-package
// async propagation marks callers of imported async functions/methods/ctors.
func Lower(prog *sema.CheckedProgram, deps ...*Program) *Program {
	if prog == nil {
		return nil
	}
	l := &lowerer{
		prog: prog,
		out: &Program{
			PkgName:   prog.PkgName,
			PkgPath:   prog.PkgPath,
			LibPrefix: prog.LibPrefix,
			HasSecret: prog.HasSecret,
			Checked:   prog,
		},
		fnMap:     make(map[*sema.FuncInstance]*Func, len(prog.Funcs)),
		methodMap: make(map[*sema.MethodInstance]*Func),
		ctorMap:   make(map[*sema.StructInstance]*Func),
	}
	for _, dep := range deps {
		if dep == nil {
			continue
		}
		for _, fn := range dep.Funcs {
			if fn != nil && fn.Raw != nil {
				l.fnMap[fn.Raw] = fn
			}
		}
		for _, fn := range dep.Methods {
			if fn != nil && fn.RawMethod != nil {
				l.methodMap[fn.RawMethod] = fn
			}
		}
		for _, fn := range dep.Ctors {
			if fn != nil && fn.Owner != nil {
				l.ctorMap[fn.Owner] = fn
			}
		}
	}

	for _, fi := range prog.Funcs {
		if fi == nil {
			continue
		}
		fn := &Func{
			Name:       fi.Name,
			Symbol:     fi.CName,
			Kind:       FuncFree,
			Params:     fi.Params,
			Returns:    fi.Returns,
			IsService:  fi.IsService,
			IsProducer: fi.IsProducer,
			HasSecret:  fi.HasSecret,
			Raw:        fi,
		}
		if fi.Decl != nil {
			l.withFuncScope(fi.TypeEnv, fi.Params, nil, func() {
				fn.Contracts = append(l.lowerConstRequires(fi.Decl.Body.ConstRequires), l.lowerContracts(fi.Decl.Body.Contracts)...)
				fn.Body = l.lowerStmts(fi.Decl.Body.Stmts)
			})
			fn.HasDefer = hasDeferStmt(fn.Body)
		}
		l.out.Funcs = append(l.out.Funcs, fn)
		l.fnMap[fi] = fn
	}

	for _, si := range prog.Structs {
		if si == nil {
			continue
		}
		if si.Ctor != nil {
			ctor := &Func{
				Name:   si.Ctor.Name,
				Symbol: si.CName + "_ctor",
				Kind:   FuncCtor,
				Owner:  si,
				Params: si.CtorParams,
			}
			l.withFuncScope(si.TypeEnv, si.CtorParams, si.Type, func() {
				ctor.Contracts = append(l.lowerConstRequires(si.Ctor.Body.ConstRequires), l.lowerContracts(si.Ctor.Body.Contracts)...)
				ctor.Body = l.lowerStmts(si.Ctor.Body.Stmts)
			})
			ctor.HasDefer = hasDeferStmt(ctor.Body)
			l.out.Ctors = append(l.out.Ctors, ctor)
			l.ctorMap[si] = ctor
		}
		for _, mi := range si.Methods {
			if mi == nil {
				continue
			}
			fn := &Func{
				Name:      mi.Name,
				Symbol:    mi.CName,
				Kind:      FuncMethod,
				Owner:     si,
				Params:    mi.Params,
				Returns:   mi.Returns,
				HasSecret: mi.HasSecret,
				RawMethod: mi,
			}
			if mi.Decl != nil {
				mEnv := mi.TypeEnv
				if mEnv == nil {
					mEnv = si.TypeEnv
				}
				l.withFuncScope(mEnv, mi.Params, si.Type, func() {
					fn.Contracts = append(l.lowerConstRequires(mi.Decl.Body.ConstRequires), l.lowerContracts(mi.Decl.Body.Contracts)...)
					fn.Body = l.lowerStmts(mi.Decl.Body.Stmts)
				})
				fn.HasDefer = hasDeferStmt(fn.Body)
			}
			l.out.Methods = append(l.out.Methods, fn)
			l.methodMap[mi] = fn
		}
	}

	l.propagateAsync()
	return l.out
}

type lowerer struct {
	prog      *sema.CheckedProgram
	out       *Program
	fnMap     map[*sema.FuncInstance]*Func
	methodMap map[*sema.MethodInstance]*Func
	ctorMap   map[*sema.StructInstance]*Func
	typeEnv   map[string]sema.GenArg
	varTypes  map[string]*sema.Type
	tmpID     int
}

func (l *lowerer) withFuncScope(typeEnv map[string]sema.GenArg, params []sema.ParamInfo, thisType *sema.Type, fn func()) {
	prevEnv := l.typeEnv
	prevVars := l.varTypes
	l.typeEnv = typeEnv
	l.varTypes = make(map[string]*sema.Type, len(params)+1)
	if thisType != nil {
		l.varTypes["this"] = thisType
	}
	for _, p := range params {
		if p.Name != "" && p.Type != nil {
			l.varTypes[p.Name] = p.Type
		}
	}
	fn()
	l.typeEnv = prevEnv
	l.varTypes = prevVars
}

func (l *lowerer) withBlockScope(fn func()) {
	prev := l.varTypes
	next := make(map[string]*sema.Type, len(prev))
	for k, v := range prev {
		next[k] = v
	}
	l.varTypes = next
	fn()
	l.varTypes = prev
}

func (l *lowerer) recordVarTypes(names []string, types []*sema.Type) {
	if l.varTypes == nil {
		return
	}
	for i, name := range names {
		if name == "" || name == "_" {
			continue
		}
		if i < len(types) && types[i] != nil {
			l.varTypes[name] = types[i]
		}
	}
}

func (l *lowerer) nextTmp(prefix string) string {
	l.tmpID++
	return fmt.Sprintf("%s_%d", prefix, l.tmpID)
}

func (l *lowerer) exprType(e syntax.Expr) *sema.Type {
	if e == nil || l.prog.ExprTypes == nil {
		return nil
	}
	return l.prog.ExprTypes[e]
}

func (l *lowerer) lowerConstRequires(crs []syntax.ConstRequireDecl) []ContractClause {
	if len(crs) == 0 {
		return nil
	}
	out := make([]ContractClause, 0, len(crs))
	for _, cr := range crs {
		preds := make([]Expr, 0, len(cr.Clauses))
		for _, p := range cr.Clauses {
			if p == nil {
				continue
			}
			preds = append(preds, l.lowerExpr(p))
		}
		out = append(out, ContractClause{
			SrcPos:     cr.Pos,
			Kind:       ContractConstRequire,
			Predicates: preds,
		})
	}
	return out
}

func (l *lowerer) lowerContracts(contracts []syntax.ContractClause) []ContractClause {
	if len(contracts) == 0 {
		return nil
	}
	out := make([]ContractClause, 0, len(contracts))
	for _, cc := range contracts {
		kind := ContractRequire
		if cc.Kind == syntax.ENSURE {
			kind = ContractEnsure
		}
		preds := make([]Expr, 0, len(cc.Clauses))
		for _, p := range cc.Clauses {
			if p == nil {
				continue
			}
			preds = append(preds, l.lowerExpr(p))
		}
		out = append(out, ContractClause{
			SrcPos:     cc.Pos,
			Kind:       kind,
			Predicates: preds,
		})
	}
	return out
}

func (l *lowerer) lowerStmts(stmts []syntax.Stmt) []Stmt {
	if len(stmts) == 0 {
		return nil
	}
	out := make([]Stmt, 0, len(stmts))
	for _, s := range stmts {
		if s == nil {
			continue
		}
		out = append(out, l.lowerStmt(s))
	}
	return out
}

func (l *lowerer) lowerBlock(b *syntax.BlockStmt) []Stmt {
	if b == nil {
		return nil
	}
	var out []Stmt
	l.withBlockScope(func() {
		out = l.lowerStmts(b.Stmts)
	})
	return out
}

func (l *lowerer) lowerStmt(s syntax.Stmt) Stmt {
	switch st := s.(type) {
	case *syntax.VarDeclStmt:
		ts := l.prog.StmtTypes[st]
		init := l.lowerExpr(st.Init)
		l.recordVarTypes([]string{st.Name}, ts)
		return &VarDeclStmt{
			baseStmt: baseStmt{SrcPos: st.Pos},
			Names:    []string{st.Name},
			Types:    ts,
			Init:     init,
			IsConst:  st.IsConst,
		}
	case *syntax.ShortDeclStmt:
		ts := l.prog.StmtTypes[st]
		init := l.lowerExpr(st.Init)
		l.recordVarTypes(st.Names, ts)
		return &VarDeclStmt{
			baseStmt: baseStmt{SrcPos: st.Pos},
			Names:    st.Names,
			Types:    ts,
			Init:     init,
			IsConst:  st.IsConst,
			IsImmut:  st.IsImmut,
		}
	case *syntax.AssignStmt:
		lhs := make([]Expr, len(st.LHS))
		for i, e := range st.LHS {
			lhs[i] = l.lowerExpr(e)
		}
		return &AssignStmt{
			baseStmt: baseStmt{SrcPos: st.Pos},
			Op:       st.Op,
			LHS:      lhs,
			RHS:      l.lowerExpr(st.RHS),
		}
	case *syntax.IncDecStmt:
		op := syntax.PLUS_EQ
		if st.Op == syntax.DEC {
			op = syntax.MINUS_EQ
		}
		target := l.lowerExpr(st.Target)
		one := &LitExpr{
			baseExpr: baseExpr{SrcPos: st.Pos, Typ: target.Type()},
			Kind:     LitInt,
			Lexeme:   "1",
		}
		return &AssignStmt{
			baseStmt: baseStmt{SrcPos: st.Pos},
			Op:       op,
			LHS:      []Expr{target},
			RHS:      one,
		}
	case *syntax.ExprStmt:
		return &ExprStmt{
			baseStmt: baseStmt{SrcPos: st.Pos},
			Expr:     l.lowerExpr(st.Expr),
		}
	case *syntax.IfStmt:
		var elseStmts []Stmt
		if st.Else != nil {
			if eb, ok := st.Else.(*syntax.BlockStmt); ok {
				elseStmts = l.lowerBlock(eb)
			} else {
				elseStmts = []Stmt{l.lowerStmt(st.Else)}
			}
		}
		return &IfStmt{
			baseStmt: baseStmt{SrcPos: st.Pos},
			Cond:     l.lowerExpr(st.Cond),
			Then:     l.lowerBlock(st.Then),
			Else:     elseStmts,
		}
	case *syntax.SwitchStmt:
		tag := l.lowerExpr(st.Tag)
		cases := make([]SwitchCase, len(st.Cases))
		for i, c := range st.Cases {
			exprs := make([]Expr, len(c.Exprs))
			for j, e := range c.Exprs {
				exprs[j] = l.lowerExpr(e)
			}
			var body []Stmt
			l.withBlockScope(func() {
				body = l.lowerStmts(c.Stmts)
			})
			cases[i] = SwitchCase{
				SrcPos: c.Pos,
				Exprs:  exprs,
				Body:   body,
			}
		}
		var def []Stmt
		if st.Default != nil {
			l.withBlockScope(func() {
				def = l.lowerStmts(st.Default.Stmts)
			})
		}
		return &SwitchStmt{
			baseStmt: baseStmt{SrcPos: st.Pos},
			Tag:      tag,
			Cases:    cases,
			Default:  def,
		}
	case *syntax.ForStmt:
		var out *ForStmt
		l.withBlockScope(func() {
			var initStmt, postStmt Stmt
			if st.Init != nil {
				initStmt = l.lowerStmt(st.Init)
			}
			cond := l.lowerExpr(st.Cond)
			if st.Post != nil {
				postStmt = l.lowerStmt(st.Post)
			}
			out = &ForStmt{
				baseStmt: baseStmt{SrcPos: st.Pos},
				Label:    st.Label,
				Init:     initStmt,
				Cond:     cond,
				Post:     postStmt,
				Body:     l.lowerBlock(st.Body),
			}
		})
		return out
	case *syntax.ForRangeStmt:
		return l.lowerForRangeStmt(st)
	case *syntax.LoopStmt:
		return &LoopStmt{
			baseStmt: baseStmt{SrcPos: st.Pos},
			Label:    st.Label,
			Body:     l.lowerBlock(st.Body),
		}
	case *syntax.BreakStmt:
		return &JumpStmt{baseStmt: baseStmt{SrcPos: st.Pos}, Kind: JumpBreak, Label: st.Label}
	case *syntax.ContinueStmt:
		return &JumpStmt{baseStmt: baseStmt{SrcPos: st.Pos}, Kind: JumpContinue, Label: st.Label}
	case *syntax.ReturnStmt:
		vals := make([]Expr, len(st.Values))
		for i, v := range st.Values {
			vals[i] = l.lowerExpr(v)
		}
		return &ReturnStmt{baseStmt: baseStmt{SrcPos: st.Pos}, Values: vals}
	case *syntax.DeferStmt:
		var body []Stmt
		if st.Body != nil {
			if b, ok := st.Body.(*syntax.BlockStmt); ok {
				body = l.lowerBlock(b)
			} else {
				body = []Stmt{l.lowerStmt(st.Body)}
			}
		}
		return &DeferStmt{baseStmt: baseStmt{SrcPos: st.Pos}, Body: body}
	case *syntax.WithStmt:
		var vt *sema.Type
		if ts := l.prog.StmtTypes[st]; len(ts) > 0 {
			vt = ts[0]
		}
		recv := l.lowerExpr(st.Receiver)
		handle := l.lowerExpr(st.Handle)
		var body []Stmt
		l.withBlockScope(func() {
			l.recordVarTypes([]string{st.VarName}, []*sema.Type{vt})
			if st.Body != nil {
				body = l.lowerStmts(st.Body.Stmts)
			}
		})
		return &WithStmt{
			baseStmt: baseStmt{SrcPos: st.Pos},
			Receiver: recv,
			Handle:   handle,
			VarName:  st.VarName,
			VarType:  vt,
			Body:     body,
		}
	case *syntax.TryWithStmt:
		var vt *sema.Type
		if ts := l.prog.StmtTypes[st]; len(ts) > 0 {
			vt = ts[0]
		}
		recv := l.lowerExpr(st.Receiver)
		var body []Stmt
		l.withBlockScope(func() {
			l.recordVarTypes([]string{st.VarName}, []*sema.Type{vt})
			if st.Body != nil {
				body = l.lowerStmts(st.Body.Stmts)
			}
		})
		var elseBody []Stmt
		if st.Else != nil {
			elseBody = l.lowerBlock(st.Else)
		}
		return &TryWithStmt{
			baseStmt: baseStmt{SrcPos: st.Pos},
			Receiver: recv,
			VarName:  st.VarName,
			VarType:  vt,
			Body:     body,
			Else:     elseBody,
		}
	case *syntax.StreamSendStmt:
		return &StreamSendStmt{
			baseStmt: baseStmt{SrcPos: st.Pos},
			Stream:   l.lowerExpr(st.Stream),
			Value:    l.lowerExpr(st.Value),
		}
	case *syntax.BlockStmt:
		return &BlockStmt{
			baseStmt: baseStmt{SrcPos: st.Pos},
			Stmts:    l.lowerBlock(st),
		}
	default:
		return &RawStmt{
			baseStmt: baseStmt{SrcPos: s.GetPos()},
			Raw:      s,
		}
	}
}

func (l *lowerer) lowerForRangeStmt(st *syntax.ForRangeStmt) *ForRangeStmt {
	out := &ForRangeStmt{
		baseStmt: baseStmt{SrcPos: st.Pos},
		Label:    st.Label,
		KeyName:  st.Key,
		ValName:  st.Val,
	}
	if re, ok := st.Iter.(*syntax.RangeExpr); ok {
		out.RangeKind = RangeInt
		out.Low = l.lowerExpr(re.Low)
		out.High = l.lowerExpr(re.High)
		if lo, ok1 := l.constInt(re.Low); ok1 {
			if hi, ok2 := l.constInt(re.High); ok2 && lo.Cmp(hi) > 0 {
				out.Descending = true
			}
		}
		if out.Low != nil {
			out.KeyType = out.Low.Type()
		}
	} else {
		out.Iter = l.lowerExpr(st.Iter)
		if itT := l.exprType(st.Iter); itT != nil {
			switch itT.Kind {
			case sema.Stream:
				out.RangeKind = RangeStream
				out.KeyType = itT.Elem
			case sema.Array:
				out.RangeKind = RangeArray
				out.KeyType = sema.TSizeT
				out.ValType = itT.Elem
			case sema.View:
				out.RangeKind = RangeView
				out.KeyType = sema.TSizeT
				out.ValType = itT.Elem
			case sema.Vec:
				out.RangeKind = RangeVec
				out.KeyType = sema.TSizeT
				out.ValType = itT.Elem
			case sema.Slot:
				out.RangeKind = RangeSlot
				out.KeyType = sema.TSlotHandle
				out.ValType = itT.Elem
			}
		}
	}
	if ts := l.prog.StmtTypes[st]; len(ts) > 0 {
		out.KeyType = ts[0]
		if len(ts) > 1 {
			out.ValType = ts[1]
		}
	}
	l.withBlockScope(func() {
		l.recordVarTypes([]string{out.KeyName, out.ValName}, []*sema.Type{out.KeyType, out.ValType})
		if st.Body != nil {
			out.Body = l.lowerStmts(st.Body.Stmts)
		}
	})
	return out
}

func (l *lowerer) isTypeParamShadowed(name string) bool {
	if l.varTypes != nil {
		if _, ok := l.varTypes[name]; ok {
			return true
		}
	}
	if l.prog != nil && l.prog.GlobalsByName != nil {
		if _, ok := l.prog.GlobalsByName[name]; ok {
			return true
		}
	}
	return false
}

func (l *lowerer) constInt(e syntax.Expr) (*big.Int, bool) {
	if e == nil {
		return nil, false
	}
	if id, ok := e.(*syntax.IdentExpr); ok && l.typeEnv != nil && !l.isTypeParamShadowed(id.Name) {
		if ga, ok := l.typeEnv[id.Name]; ok && ga.HasInt && ga.IntVal != nil {
			return ga.IntVal, true
		}
	}
	if l.prog.ConstVals != nil {
		if cv := l.prog.ConstVals[e]; cv != nil && cv.IntVal != nil {
			return cv.IntVal, true
		}
	}
	switch x := e.(type) {
	case *syntax.IntLitExpr:
		clean := strings.ReplaceAll(x.Lexeme, "_", "")
		if v, ok := new(big.Int).SetString(clean, 0); ok {
			return v, true
		}
	case *syntax.UnaryExpr:
		if x.Op == syntax.MINUS {
			if inner, ok := l.constInt(x.Operand); ok {
				return new(big.Int).Neg(inner), true
			}
		}
	}
	return nil, false
}

func (l *lowerer) lowerExpr(e syntax.Expr) Expr {
	if e == nil {
		return nil
	}
	t := l.exprType(e)
	pos := e.GetPos()
	switch ex := e.(type) {
	case *syntax.IdentExpr:
		// Substitute generic const value parameters into concrete LitInt nodes during IR lowering.
		if l.typeEnv != nil && !l.isTypeParamShadowed(ex.Name) {
			if ga, ok := l.typeEnv[ex.Name]; ok && ga.HasInt && ga.IntVal != nil {
				litT := t
				if litT == nil {
					litT = sema.TSizeT
				}
				return &LitExpr{
					baseExpr: baseExpr{SrcPos: pos, Typ: litT},
					Kind:     LitInt,
					Lexeme:   ga.IntVal.String(),
				}
			}
		}
		var isConst bool
		if l.prog.ConstVals != nil && l.prog.ConstVals[ex] != nil {
			isConst = true
		}
		return &IdentExpr{
			baseExpr: baseExpr{SrcPos: pos, Typ: t},
			Name:     ex.Name,
			IsConst:  isConst,
			IsSecret: t != nil && t.IsSecret,
		}
	case *syntax.ThisExpr:
		return &IdentExpr{
			baseExpr: baseExpr{SrcPos: pos, Typ: t},
			Name:     "this",
			IsSecret: t != nil && t.IsSecret,
		}
	case *syntax.NilExpr:
		return &LitExpr{baseExpr: baseExpr{SrcPos: pos, Typ: t}, Kind: LitNil}
	case *syntax.BoolLitExpr:
		return &LitExpr{baseExpr: baseExpr{SrcPos: pos, Typ: t}, Kind: LitBool, BoolVal: ex.Value}
	case *syntax.IntLitExpr:
		return &LitExpr{baseExpr: baseExpr{SrcPos: pos, Typ: t}, Kind: LitInt, Lexeme: ex.Lexeme}
	case *syntax.FloatLitExpr:
		return &LitExpr{baseExpr: baseExpr{SrcPos: pos, Typ: t}, Kind: LitFloat, Lexeme: ex.Lexeme}
	case *syntax.CharLitExpr:
		return &LitExpr{baseExpr: baseExpr{SrcPos: pos, Typ: t}, Kind: LitChar, Lexeme: ex.Lexeme}
	case *syntax.StringLitExpr:
		return &LitExpr{baseExpr: baseExpr{SrcPos: pos, Typ: t}, Kind: LitString, Lexeme: ex.Lexeme}
	case *syntax.UnaryExpr:
		operand := l.lowerExpr(ex.Operand)
		if ex.Op == syntax.STAR {
			return &DerefExpr{baseExpr: baseExpr{SrcPos: pos, Typ: t}, Operand: operand}
		}
		return &UnaryExpr{baseExpr: baseExpr{SrcPos: pos, Typ: t}, Op: ex.Op, Operand: operand}
	case *syntax.BinaryExpr:
		return &BinaryExpr{
			baseExpr: baseExpr{SrcPos: pos, Typ: t},
			Op:       ex.Op,
			Left:     l.lowerExpr(ex.Left),
			Right:    l.lowerExpr(ex.Right),
		}
	case *syntax.ChainedCmpExpr:
		return l.lowerChainedCmp(ex, t)
	case *syntax.CallExpr:
		return l.lowerCallExpr(ex, t)
	case *syntax.MemberExpr:
		var bt *sema.Type
		if id, ok := ex.Target.(*syntax.IdentExpr); ok && l.varTypes != nil {
			bt = l.varTypes[id.Name]
		}
		if bt == nil {
			bt = l.exprType(ex.Target)
		}
		return &MemberExpr{
			baseExpr:  baseExpr{SrcPos: pos, Typ: t},
			Base:      l.lowerExpr(ex.Target),
			Name:      ex.Name,
			AutoDeref: bt != nil && bt.Kind == sema.Pointer,
		}
	case *syntax.IndexExpr:
		tt := l.exprType(ex.Target)
		return &IndexExpr{
			baseExpr: baseExpr{SrcPos: pos, Typ: t},
			Target:   l.lowerExpr(ex.Target),
			Index:    l.lowerExpr(ex.Index),
			IsBitset: tt != nil && tt.Kind == sema.Bitset,
		}
	case *syntax.SliceExpr:
		return &SliceExpr{
			baseExpr: baseExpr{SrcPos: pos, Typ: t},
			Target:   l.lowerExpr(ex.Target),
			Low:      l.lowerExpr(ex.Low),
			High:     l.lowerExpr(ex.High),
		}
	case *syntax.ConversionExpr:
		return &ConvExpr{
			baseExpr: baseExpr{SrcPos: pos, Typ: t},
			To:       t,
			Operand:  l.lowerExpr(ex.Expr),
		}
	case *syntax.CompositeLitExpr:
		elems := make([]Expr, len(ex.Elems))
		for i, el := range ex.Elems {
			elems[i] = l.lowerExpr(el)
		}
		var typeName string
		if nt, ok := ex.Type.(*syntax.NamedType); ok {
			typeName = nt.Name
		}
		return &CompositeLitExpr{
			baseExpr: baseExpr{SrcPos: pos, Typ: t},
			TypeName: typeName,
			Elems:    elems,
		}
	case *syntax.DeclassifyExpr:
		return &DeclassifyExpr{
			baseExpr: baseExpr{SrcPos: pos, Typ: t},
			Operand:  l.lowerExpr(ex.Expr),
		}
	case *syntax.TryExpr:
		inner := l.lowerExpr(ex.Expr)
		call, _ := inner.(*CallExpr)
		te := &TryExpr{
			baseExpr: baseExpr{SrcPos: pos, Typ: t},
			Call:     call,
		}
		if call != nil {
			call.IsTry = true
			if call.HasOkValue {
				te.OkValue = call.OkValue
				te.HasOkValue = true
			}
		}
		if !te.HasOkValue {
			if okv, ok := enumOkValue(l.exprType(ex.Expr)); ok {
				te.OkValue = okv
				te.HasOkValue = true
			}
		}
		return te
	case *syntax.RangeExpr:
		return &RangeExpr{
			baseExpr: baseExpr{SrcPos: pos, Typ: t},
			Low:      l.lowerExpr(ex.Low),
			High:     l.lowerExpr(ex.High),
		}
	case *syntax.SizeAlignExpr:
		query := "sizeof"
		if ex.Op == syntax.ALIGNOF {
			query = "alignof"
		}
		return &SizeAlignExpr{
			baseExpr:   baseExpr{SrcPos: pos, Typ: t},
			Query:      query,
			TargetType: l.resolveTypeExpr(ex.Type),
		}
	case *syntax.TypeBoundExpr:
		return &TypeBoundExpr{
			baseExpr: baseExpr{SrcPos: pos, Typ: t},
			Kind:     ex.Kind,
			Bound:    ex.Bound,
		}
	default:
		return &RawExpr{
			baseExpr: baseExpr{SrcPos: pos, Typ: t},
			Raw:      e,
		}
	}
}

func (l *lowerer) resolveTypeExpr(te syntax.TypeExpr) *sema.Type {
	if te == nil {
		return sema.TInvalid
	}
	switch t := te.(type) {
	case *syntax.FundamentalType:
		switch t.Kind {
		case syntax.KW_INT, syntax.KW_I32:
			return sema.TI32
		case syntax.KW_I8:
			return sema.TI8
		case syntax.KW_I16:
			return sema.TI16
		case syntax.KW_I64:
			return sema.TI64
		case syntax.KW_UI8:
			return sema.TUI8
		case syntax.KW_UI16:
			return sema.TUI16
		case syntax.KW_UI32:
			return sema.TUI32
		case syntax.KW_UI64:
			return sema.TUI64
		case syntax.KW_SIZE_T:
			return sema.TSizeT
		case syntax.KW_FLOAT:
			return sema.TFloat
		case syntax.KW_DOUBLE:
			return sema.TDouble
		case syntax.KW_BOOL:
			return sema.TBool
		case syntax.KW_CHAR:
			return sema.TChar
		case syntax.KW_VOID:
			return sema.TVoid
		default:
			return sema.TInvalid
		}
	case *syntax.ImmutType:
		return sema.WithImmut(l.resolveTypeExpr(t.Elem), true)
	case *syntax.SecretType:
		return sema.MakeSecret(l.resolveTypeExpr(t.Elem))
	case *syntax.PointerType:
		elem := l.resolveTypeExpr(t.Elem)
		return sema.MakePointer(elem, elem.IsImmut)
	case *syntax.NullableType:
		return sema.MakeNullable(l.resolveTypeExpr(t.Elem))
	case *syntax.ArrayType:
		var n uint64
		if v, ok := l.constInt(t.Len); ok && v.Sign() > 0 {
			n = v.Uint64()
		}
		return sema.MakeArray(l.resolveTypeExpr(t.Elem), n)
	case *syntax.BitsetType:
		var n uint64
		if v, ok := l.constInt(t.Len); ok && v.Sign() > 0 {
			n = v.Uint64()
		}
		return sema.MakeBitset(n, false)
	case *syntax.ViewType:
		return sema.MakeView(l.resolveTypeExpr(t.Elem), false)
	case *syntax.StreamType:
		var n uint64
		if v, ok := l.constInt(t.Len); ok && v.Sign() > 0 {
			n = v.Uint64()
		}
		return sema.MakeStream(l.resolveTypeExpr(t.Elem), n)
	case *syntax.VecType:
		return sema.MakeVec(l.resolveTypeExpr(t.Elem), false)
	case *syntax.SlotType:
		return sema.MakeSlot(l.resolveTypeExpr(t.Elem), false)
	case *syntax.SlotHandleType:
		return sema.TSlotHandle
	case *syntax.NamedType:
		if t.Pkg != "" {
			if mod := sema.GetStdModule(t.Pkg); mod != nil {
				if et, ok := mod.Enums[t.Name]; ok {
					return et
				}
				if st, ok := mod.Structs[t.Name]; ok {
					return st
				}
			}
			for _, dep := range l.prog.ImportedPkgs {
				if dep == nil || dep.PkgName != t.Pkg {
					continue
				}
				if ei := dep.EnumsByName[t.Name]; ei != nil {
					return ei.Type
				}
				if si := dep.StructsByName[t.Name]; si != nil {
					return si.Type
				}
				if ai, ok := dep.Aliases[t.Name]; ok {
					return ai.Type
				}
				if id := dep.Ifaces[t.Name]; id != nil {
					return &sema.Type{Kind: sema.Interface, LibPrefix: dep.LibPrefix, PkgPath: dep.PkgPath, PkgName: dep.PkgName, Name: id.Name}
				}
			}
			return sema.TInvalid
		}
		if ga, ok := l.typeEnv[t.Name]; ok && ga.IsType {
			return ga.Type
		}
		if ei := l.prog.EnumsByName[t.Name]; ei != nil {
			return ei.Type
		}
		if si := l.prog.StructsByName[t.Name]; si != nil {
			return si.Type
		}
		if ai, ok := l.prog.Aliases[t.Name]; ok {
			return ai.Type
		}
		if id := l.prog.Ifaces[t.Name]; id != nil {
			return &sema.Type{Kind: sema.Interface, LibPrefix: l.prog.LibPrefix, PkgPath: l.prog.PkgPath, PkgName: l.prog.PkgName, Name: id.Name}
		}
	}
	return sema.TInvalid
}

func (l *lowerer) lowerChainedCmp(ex *syntax.ChainedCmpExpr, t *sema.Type) Expr {
	if len(ex.Operands) == 0 {
		return &RawExpr{baseExpr: baseExpr{SrcPos: ex.Pos, Typ: t}, Raw: ex}
	}
	if len(ex.Operands) == 1 || len(ex.Ops) == 0 {
		return l.lowerExpr(ex.Operands[0])
	}
	left := l.lowerExpr(ex.Operands[0])
	return l.buildChainedCmp(ex.Pos, left, ex.Ops, ex.Operands[1:], 0)
}

func (l *lowerer) buildChainedCmp(pos syntax.Pos, left Expr, ops []syntax.Kind, rest []syntax.Expr, idx int) Expr {
	right := l.lowerExpr(rest[idx])
	if idx == len(ops)-1 {
		return &BinaryExpr{
			baseExpr: baseExpr{SrcPos: pos, Typ: sema.TBool},
			Op:       ops[idx],
			Left:     left,
			Right:    right,
		}
	}
	tmp := l.nextTmp("__cmp")
	midRef := &IdentExpr{
		baseExpr: baseExpr{SrcPos: right.Pos(), Typ: right.Type()},
		Name:     tmp,
	}
	cmp := &BinaryExpr{
		baseExpr: baseExpr{SrcPos: pos, Typ: sema.TBool},
		Op:       ops[idx],
		Left:     left,
		Right:    midRef,
	}
	tail := l.buildChainedCmp(pos, midRef, ops, rest, idx+1)
	andExpr := &BinaryExpr{
		baseExpr: baseExpr{SrcPos: pos, Typ: sema.TBool},
		Op:       syntax.LAND,
		Left:     cmp,
		Right:    tail,
	}
	return &LetExpr{
		baseExpr: baseExpr{SrcPos: pos, Typ: sema.TBool},
		Name:     tmp,
		Value:    right,
		Body:     andExpr,
	}
}

func (l *lowerer) lowerCallExpr(ex *syntax.CallExpr, t *sema.Type) *CallExpr {
	args := make([]Expr, len(ex.Args))
	for i, a := range ex.Args {
		args[i] = l.lowerExpr(a.Expr)
	}
	ce := &CallExpr{
		baseExpr: baseExpr{SrcPos: ex.Pos, Typ: t},
		Callee:   l.lowerExpr(ex.Callee),
		Args:     args,
	}
	if ct := l.prog.CallTargets[ex]; ct != nil {
		// Inside interface-monomorphized functions, resolve method calls against the
		// specialized receiver's concrete type in l.varTypes instead of the shared AST
		// node's last-checked CallTarget (without mutating the shared CallTarget).
		if ct.Kind == sema.CallMethod && ct.MethodInst != nil {
			if me, ok := ce.Callee.(*MemberExpr); ok && me.Base != nil {
				var vt *sema.Type
				if id, ok := me.Base.(*IdentExpr); ok && l.varTypes != nil {
					vt = l.varTypes[id.Name]
				}
				if vt == nil {
					vt = me.Base.Type()
				}
				if vt == nil {
					if synME, ok := ex.Callee.(*syntax.MemberExpr); ok {
						vt = l.exprType(synME.Target)
					}
				}
				if vt != nil {
					base := vt
					if base.Kind == sema.Pointer {
						base = base.Elem
					}
					if base != nil && (base.Kind == sema.Struct || base.Kind == sema.Box) && (ct.MethodInst.Owner == nil || base.Canonical() != ct.MethodInst.Owner.Type.Canonical()) {
						if sm := l.findMethodOnType(base, me.Name); sm != nil {
							cloned := *ct
							cloned.MethodInst = sm
							ct = &cloned
						}
					}
				}
			}
		}
		ce.Target = ct
		if ct.StdFunc != nil {
			ce.StdPkg = ct.StdFunc.Pkg
			ce.StdName = ct.StdFunc.Name
			ce.ReturnTypes = ct.StdFunc.Returns
		} else if ct.FuncInst != nil {
			ce.ReturnTypes = returnInfoTypes(ct.FuncInst.Returns)
		} else if ct.MethodInst != nil {
			ce.ReturnTypes = returnInfoTypes(ct.MethodInst.Returns)
		}
		if len(ct.TypeArgs) > 0 {
			if isBigEndianArg(ct.TypeArgs[0]) || (len(ct.TypeArgs) > 1 && ct.TypeArgs[0].IsType && isBigEndianArg(ct.TypeArgs[1])) {
				ce.IsBigEndian = true
			}
		}
	}
	if ns, ok := timeUnitNanos(ex); ok {
		ce.TimeUnitNanos = ns
		ce.HasTimeUnit = true
	}
	if len(ce.ReturnTypes) > 0 {
		if okv, ok := enumOkValue(ce.ReturnTypes[len(ce.ReturnTypes)-1]); ok {
			ce.OkValue = okv
			ce.HasOkValue = true
		}
	}
	if !ce.HasOkValue {
		if okv, ok := enumOkValue(t); ok {
			ce.OkValue = okv
			ce.HasOkValue = true
		}
	}
	return ce
}

func returnInfoTypes(rets []sema.ReturnInfo) []*sema.Type {
	if len(rets) == 0 {
		return nil
	}
	out := make([]*sema.Type, len(rets))
	for i, r := range rets {
		out[i] = r.Type
	}
	return out
}

func isBigEndianArg(arg sema.GenArg) bool {
	return arg.EnumM == "BE" || (arg.HasInt && arg.IntVal != nil && arg.IntVal.IsUint64() && arg.IntVal.Uint64() == 1)
}

func timeUnitNanos(ex *syntax.CallExpr) (int64, bool) {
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

func enumOkValue(t *sema.Type) (int64, bool) {
	if t != nil && t.EnumInfo != nil {
		for _, m := range t.EnumInfo.Members {
			if m.Name == "OK" {
				return int64(m.Value), true
			}
		}
	}
	return 0, false
}

func (l *lowerer) findMethodOnType(base *sema.Type, methodName string) *sema.MethodInstance {
	canon := base.Canonical()
	search := func(structs []*sema.StructInstance) *sema.MethodInstance {
		for _, si := range structs {
			if si != nil && si.Type != nil && si.Type.Canonical() == canon {
				for _, sm := range si.Methods {
					if sm.Name == methodName {
						return sm
					}
				}
				return nil
			}
		}
		return nil
	}
	if sm := search(l.prog.Structs); sm != nil {
		return sm
	}
	for _, dep := range l.prog.ImportedPkgs {
		if dep == nil {
			continue
		}
		if sm := search(dep.Structs); sm != nil {
			return sm
		}
	}
	return nil
}

// propagateAsync computes Func.IsAsync via fixed-point iteration over lowered IR bodies.
func (l *lowerer) propagateAsync() {
	all := make([]*Func, 0, len(l.out.Funcs)+len(l.out.Methods)+len(l.out.Ctors))
	all = append(all, l.out.Funcs...)
	all = append(all, l.out.Methods...)
	all = append(all, l.out.Ctors...)

	for _, fn := range all {
		if fn.IsProducer {
			continue
		}
		if hasStreamRange(fn.Body) {
			fn.IsAsync = true
		}
	}

	for changed := true; changed; {
		changed = false
		for _, fn := range all {
			if fn.IsProducer || fn.IsAsync {
				continue
			}
			if callsAsync(fn.Body, l.fnMap, l.methodMap, l.ctorMap) {
				fn.IsAsync = true
				changed = true
			}
		}
	}
}

func hasDeferStmt(stmts []Stmt) bool {
	return walkStmts(stmts, func(s Stmt) bool {
		_, ok := s.(*DeferStmt)
		return ok
	})
}

func hasStreamRange(stmts []Stmt) bool {
	return walkStmts(stmts, func(s Stmt) bool {
		fr, ok := s.(*ForRangeStmt)
		return ok && fr.RangeKind == RangeStream
	})
}

func callsAsync(stmts []Stmt, fnMap map[*sema.FuncInstance]*Func, methodMap map[*sema.MethodInstance]*Func, ctorMap map[*sema.StructInstance]*Func) bool {
	return walkStmtsExprs(stmts, func(e Expr) bool {
		ce, ok := e.(*CallExpr)
		if !ok || ce.Target == nil {
			return false
		}
		if ce.Target.Kind == sema.CallUserFunc && ce.Target.FuncInst != nil && !ce.Target.FuncInst.IsProducer {
			if target := fnMap[ce.Target.FuncInst]; target != nil && target.IsAsync {
				return true
			}
		}
		if ce.Target.Kind == sema.CallMethod && ce.Target.MethodInst != nil {
			if target := methodMap[ce.Target.MethodInst]; target != nil && target.IsAsync {
				return true
			}
		}
		if ce.Target.Kind == sema.CallCtor && ce.Target.StructInst != nil {
			if target := ctorMap[ce.Target.StructInst]; target != nil && target.IsAsync {
				return true
			}
		}
		return false
	})
}

func walkStmts(stmts []Stmt, match func(Stmt) bool) bool {
	for _, s := range stmts {
		if s == nil {
			continue
		}
		if match(s) {
			return true
		}
		switch st := s.(type) {
		case *IfStmt:
			if walkStmts(st.Then, match) || walkStmts(st.Else, match) {
				return true
			}
		case *SwitchStmt:
			for _, c := range st.Cases {
				if walkStmts(c.Body, match) {
					return true
				}
			}
			if walkStmts(st.Default, match) {
				return true
			}
		case *ForStmt:
			if walkStmts([]Stmt{st.Init, st.Post}, match) || walkStmts(st.Body, match) {
				return true
			}
		case *ForRangeStmt:
			if walkStmts(st.Body, match) {
				return true
			}
		case *LoopStmt:
			if walkStmts(st.Body, match) {
				return true
			}
		case *DeferStmt:
			if walkStmts(st.Body, match) {
				return true
			}
		case *WithStmt:
			if walkStmts(st.Body, match) {
				return true
			}
		case *TryWithStmt:
			if walkStmts(st.Body, match) || walkStmts(st.Else, match) {
				return true
			}
		case *BlockStmt:
			if walkStmts(st.Stmts, match) {
				return true
			}
		}
	}
	return false
}

func walkStmtsExprs(stmts []Stmt, match func(Expr) bool) bool {
	for _, s := range stmts {
		if s == nil {
			continue
		}
		switch st := s.(type) {
		case *VarDeclStmt:
			if walkExpr(st.Init, match) {
				return true
			}
		case *AssignStmt:
			for _, l := range st.LHS {
				if walkExpr(l, match) {
					return true
				}
			}
			if walkExpr(st.RHS, match) {
				return true
			}
		case *ExprStmt:
			if walkExpr(st.Expr, match) {
				return true
			}
		case *IfStmt:
			if walkExpr(st.Cond, match) || walkStmtsExprs(st.Then, match) || walkStmtsExprs(st.Else, match) {
				return true
			}
		case *SwitchStmt:
			if walkExpr(st.Tag, match) {
				return true
			}
			for _, c := range st.Cases {
				for _, e := range c.Exprs {
					if walkExpr(e, match) {
						return true
					}
				}
				if walkStmtsExprs(c.Body, match) {
					return true
				}
			}
			if walkStmtsExprs(st.Default, match) {
				return true
			}
		case *ForStmt:
			if walkStmtsExprs([]Stmt{st.Init}, match) || walkExpr(st.Cond, match) || walkStmtsExprs([]Stmt{st.Post}, match) || walkStmtsExprs(st.Body, match) {
				return true
			}
		case *ForRangeStmt:
			if walkExpr(st.Iter, match) || walkExpr(st.Low, match) || walkExpr(st.High, match) || walkStmtsExprs(st.Body, match) {
				return true
			}
		case *LoopStmt:
			if walkStmtsExprs(st.Body, match) {
				return true
			}
		case *ReturnStmt:
			for _, v := range st.Values {
				if walkExpr(v, match) {
					return true
				}
			}
		case *DeferStmt:
			if walkStmtsExprs(st.Body, match) {
				return true
			}
		case *WithStmt:
			if walkExpr(st.Receiver, match) || walkExpr(st.Handle, match) || walkStmtsExprs(st.Body, match) {
				return true
			}
		case *TryWithStmt:
			if walkExpr(st.Receiver, match) || walkStmtsExprs(st.Body, match) || walkStmtsExprs(st.Else, match) {
				return true
			}
		case *StreamSendStmt:
			if walkExpr(st.Stream, match) || walkExpr(st.Value, match) {
				return true
			}
		case *BlockStmt:
			if walkStmtsExprs(st.Stmts, match) {
				return true
			}
		}
	}
	return false
}

func walkExpr(e Expr, match func(Expr) bool) bool {
	if e == nil {
		return false
	}
	if match(e) {
		return true
	}
	switch ex := e.(type) {
	case *UnaryExpr:
		return walkExpr(ex.Operand, match)
	case *BinaryExpr:
		return walkExpr(ex.Left, match) || walkExpr(ex.Right, match)
	case *LetExpr:
		return walkExpr(ex.Value, match) || walkExpr(ex.Body, match)
	case *CallExpr:
		if walkExpr(ex.Callee, match) {
			return true
		}
		for _, a := range ex.Args {
			if walkExpr(a, match) {
				return true
			}
		}
	case *MemberExpr:
		return walkExpr(ex.Base, match)
	case *IndexExpr:
		return walkExpr(ex.Target, match) || walkExpr(ex.Index, match)
	case *SliceExpr:
		return walkExpr(ex.Target, match) || walkExpr(ex.Low, match) || walkExpr(ex.High, match)
	case *ConvExpr:
		return walkExpr(ex.Operand, match)
	case *DerefExpr:
		return walkExpr(ex.Operand, match)
	case *CompositeLitExpr:
		for _, el := range ex.Elems {
			if walkExpr(el, match) {
				return true
			}
		}
	case *DeclassifyExpr:
		return walkExpr(ex.Operand, match)
	case *TryExpr:
		if ex.Call != nil {
			return walkExpr(ex.Call, match)
		}
	case *RangeExpr:
		return walkExpr(ex.Low, match) || walkExpr(ex.High, match)
	}
	return false
}
