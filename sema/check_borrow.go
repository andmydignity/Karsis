package sema

import (
	"fmt"
	"math/big"
	"strings"

	"karsis/syntax"
)

func (c *Checker) checkCtorDefiniteAssignment(pos syntax.Pos, stmts []syntax.Stmt, si *StructType, checkFallthrough bool) {
	if si == nil || len(si.Fields) == 0 {
		return
	}
	required := make(map[string]bool, len(si.Fields))
	for _, f := range si.Fields {
		required[f.Name] = true
	}
	assigned := c.checkCtorStmts(stmts, required, make(map[string]bool))
	if checkFallthrough {
		for _, f := range si.Fields {
			if required[f.Name] && !assigned[f.Name] {
				c.err(pos, "constructor may exit without definitely assigning field this.%s", f.Name)
			}
		}
	}
}

func intersectAssigned(dst map[string]bool, required map[string]bool, sets ...map[string]bool) {
	if len(sets) == 0 {
		return
	}
	for k := range required {
		allHave := true
		for _, m := range sets {
			if !m[k] {
				allHave = false
				break
			}
		}
		if allHave {
			dst[k] = true
		}
	}
}

func (c *Checker) checkCtorStmts(stmts []syntax.Stmt, required, inAssigned map[string]bool) map[string]bool {
	assigned := make(map[string]bool, len(inAssigned))
	for k, v := range inAssigned {
		assigned[k] = v
	}
	allAssigned := func() bool {
		for f := range required {
			if !assigned[f] {
				return false
			}
		}
		return true
	}
	var visit func(syntax.Expr) bool
	visit = func(n syntax.Expr) bool {
		switch ex := n.(type) {
		case *syntax.ThisExpr:
			if !allAssigned() {
				c.err(ex.Pos, "constructor cannot use 'this' before all fields are definitely assigned")
			}
		case *syntax.MemberExpr:
			if _, isThis := ex.Target.(*syntax.ThisExpr); isThis {
				if required[ex.Name] && !assigned[ex.Name] {
					c.err(ex.Pos, "constructor reads field this.%s before it is definitely assigned", ex.Name)
				}
				return false
			}
		case *syntax.UnaryExpr:
			if ex.Op == syntax.AMP {
				if me, ok := ex.Operand.(*syntax.MemberExpr); ok {
					if _, isThis := me.Target.(*syntax.ThisExpr); isThis && required[me.Name] && !assigned[me.Name] {
						c.err(ex.Pos, "constructor cannot take address of field this.%s before it is definitely assigned", me.Name)
						return false
					}
				}
			}
		case *syntax.CallExpr:
			if me, ok := ex.Callee.(*syntax.MemberExpr); ok {
				if _, isThis := me.Target.(*syntax.ThisExpr); isThis && !allAssigned() {
					c.err(ex.Pos, "constructor cannot call method this.%s() before all fields are definitely assigned", me.Name)
					for _, a := range ex.Args {
						walkExpr(a.Expr, visit)
					}
					return false
				}
			}
		}
		return true
	}
	checkExpr := func(e syntax.Expr) {
		walkExpr(e, visit)
	}
	for _, st := range stmts {
		switch s := st.(type) {
		case *syntax.AssignStmt:
			checkExpr(s.RHS)
			for _, lhs := range s.LHS {
				if me, ok := lhs.(*syntax.MemberExpr); ok {
					if _, isThis := me.Target.(*syntax.ThisExpr); isThis {
						if s.Op != syntax.ASSIGN && required[me.Name] && !assigned[me.Name] {
							c.err(s.Pos, "constructor reads field this.%s before it is definitely assigned", me.Name)
						}
						assigned[me.Name] = true
						continue
					}
				} else if ix, ok := lhs.(*syntax.IndexExpr); ok {
					if me, ok := ix.Target.(*syntax.MemberExpr); ok {
						if _, isThis := me.Target.(*syntax.ThisExpr); isThis && required[me.Name] && !assigned[me.Name] {
							c.err(s.Pos, "constructor performs partial write to field this.%s before it is definitely assigned", me.Name)
							checkExpr(ix.Index)
							continue
						}
					}
				}
				checkExpr(lhs)
			}
		case *syntax.IncDecStmt:
			checkExpr(s.Target)
		case *syntax.ExprStmt:
			checkExpr(s.Expr)
		case *syntax.VarDeclStmt:
			checkExpr(s.Init)
		case *syntax.ShortDeclStmt:
			checkExpr(s.Init)
		case *syntax.ReturnStmt:
			for _, v := range s.Values {
				checkExpr(v)
			}
			for f := range required {
				if !assigned[f] {
					c.err(s.Pos, "constructor may return without definitely assigning field this.%s", f)
				}
			}
		case *syntax.BlockStmt:
			assigned = c.checkCtorStmts(s.Stmts, required, assigned)
		case *syntax.IfStmt:
			checkExpr(s.Cond)
			thenSet := c.checkCtorStmts([]syntax.Stmt{s.Then}, required, assigned)
			if s.Else != nil {
				elseSet := c.checkCtorStmts([]syntax.Stmt{s.Else}, required, assigned)
				thenRet, elseRet := blockAlwaysReturns(s.Then), blockAlwaysReturns(s.Else)
				if !thenRet && !elseRet {
					intersectAssigned(assigned, required, thenSet, elseSet)
				} else if thenRet && !elseRet {
					assigned = elseSet
				} else if !thenRet && elseRet {
					assigned = thenSet
				}
			}
		case *syntax.SwitchStmt:
			checkExpr(s.Tag)
			var sets []map[string]bool
			addBranch := func(bs []syntax.Stmt) {
				bset := c.checkCtorStmts(bs, required, assigned)
				if len(bs) == 0 || !blockAlwaysReturns(bs[len(bs)-1]) {
					sets = append(sets, bset)
				}
			}
			for _, cs := range s.Cases {
				addBranch(cs.Stmts)
			}
			if s.Default != nil {
				addBranch(s.Default.Stmts)
				intersectAssigned(assigned, required, sets...)
			}
		case *syntax.ForStmt:
			if s.Init != nil {
				assigned = c.checkCtorStmts([]syntax.Stmt{s.Init}, required, assigned)
			}
			checkExpr(s.Cond)
			c.checkCtorStmts([]syntax.Stmt{s.Body}, required, assigned)
			if s.Post != nil {
				c.checkCtorStmts([]syntax.Stmt{s.Post}, required, assigned)
			}
		case *syntax.ForRangeStmt:
			checkExpr(s.Iter)
			c.checkCtorStmts([]syntax.Stmt{s.Body}, required, assigned)
		case *syntax.LoopStmt:
			c.checkCtorStmts([]syntax.Stmt{s.Body}, required, assigned)
		case *syntax.DeferStmt:
			c.checkCtorStmts([]syntax.Stmt{s.Body}, required, assigned)
		case *syntax.WithStmt:
			checkExpr(s.Receiver)
			checkExpr(s.Handle)
			c.checkCtorStmts([]syntax.Stmt{s.Body}, required, assigned)
		case *syntax.TryWithStmt:
			checkExpr(s.Receiver)
			c.checkCtorStmts([]syntax.Stmt{s.Body}, required, assigned)
			if s.Else != nil {
				c.checkCtorStmts([]syntax.Stmt{s.Else}, required, assigned)
			}
		case *syntax.StreamSendStmt:
			checkExpr(s.Stream)
			checkExpr(s.Value)
		}
	}
	return assigned
}

func (c *Checker) extractBorrowRef(e syntax.Expr, sc *scope) (borrowRef, bool) {
	if e == nil {
		return borrowRef{}, false
	}
	cur := e
	isAddr := false
	for {
		cur = unwrapConv(cur)
		if un, ok := cur.(*syntax.UnaryExpr); ok && un.Op == syntax.AMP {
			isAddr = true
			cur = un.Operand
		} else {
			break
		}
	}
	var hasSpan bool
	var lo, hi *big.Int
	var outerSpans []struct{ lo, hi *big.Int }
	for {
		cur = unwrapConv(cur)
		sl, ok := cur.(*syntax.SliceExpr)
		if !ok {
			break
		}
		hasSpan = true
		var sLo, sHi *big.Int
		if sl.Low != nil {
			if cv := c.evalConst(sl.Low, sc, c.curTypeEnv); cv != nil && cv.IntVal != nil {
				sLo = new(big.Int).Set(cv.IntVal)
			}
		} else {
			sLo = big.NewInt(0)
		}
		if sl.High != nil {
			if cv := c.evalConst(sl.High, sc, c.curTypeEnv); cv != nil && cv.IntVal != nil {
				sHi = new(big.Int).Set(cv.IntVal)
			}
		} else if tt := c.prog.ExprTypes[sl.Target]; tt != nil && tt.Kind == Array {
			sHi = new(big.Int).SetUint64(tt.Len)
		}
		outerSpans = append(outerSpans, struct{ lo, hi *big.Int }{lo: sLo, hi: sHi})
		cur = sl.Target
	}
	if len(outerSpans) > 0 {
		// Compose from innermost slice outward so offsets are relative to base container.
		last := outerSpans[len(outerSpans)-1]
		lo, hi = last.lo, last.hi
		for i := len(outerSpans) - 2; i >= 0; i-- {
			o := outerSpans[i]
			var newLo, newHi *big.Int
			if lo != nil && o.lo != nil {
				newLo = new(big.Int).Add(lo, o.lo)
			}
			if o.hi != nil {
				if lo != nil {
					newHi = new(big.Int).Add(lo, o.hi)
				}
			} else {
				newHi = hi
			}
			if newHi != nil && hi != nil && newHi.Cmp(hi) > 0 {
				newHi = hi
			}
			lo, hi = newLo, newHi
		}
	}
	var revSegs []borrowPathSeg
	var revIvs []*Interval
	for {
		switch x := cur.(type) {
		case *syntax.MemberExpr:
			revSegs = append(revSegs, borrowPathSeg{isIndex: false, text: x.Name})
			revIvs = append(revIvs, nil)
			cur = x.Target
		case *syntax.IndexExpr:
			var text string
			var snap *Interval
			if cv := c.evalConst(x.Index, sc, c.curTypeEnv); cv != nil && cv.IntVal != nil {
				text = cv.IntVal.String()
				iv := ConstInterval(new(big.Int).Set(cv.IntVal))
				snap = &iv
			} else if id, ok := x.Index.(*syntax.IdentExpr); ok {
				text = id.Name
				if c.vraState != nil && !c.vraState.Bot {
					if vs, exists := c.vraState.Vars[id.Name]; exists && !vs.Iv.Empty {
						iv := Interval{}
						if vs.Iv.Lo != nil {
							iv.Lo = new(big.Int).Set(vs.Iv.Lo)
						}
						if vs.Iv.Hi != nil {
							iv.Hi = new(big.Int).Set(vs.Iv.Hi)
						}
						if iv.Lo != nil && iv.Hi != nil && iv.Lo.Cmp(iv.Hi) == 0 {
							text = iv.Lo.String()
						}
						snap = &iv
					}
				}
			} else {
				text = "*"
			}
			revSegs = append(revSegs, borrowPathSeg{isIndex: true, text: text})
			revIvs = append(revIvs, snap)
			cur = x.Target
		case *syntax.SliceExpr:
			// Indexing or selecting through a slice obscures offsets relative to
			// the base container; conservatively track the base container itself.
			revSegs = nil
			revIvs = nil
			hasSpan = false
			lo = nil
			hi = nil
			cur = x.Target
		case *syntax.UnaryExpr:
			if x.Op == syntax.STAR {
				cur = x.Operand
			} else {
				goto done
			}
		default:
			goto done
		}
	}
done:
	var root string
	if id, ok := cur.(*syntax.IdentExpr); ok {
		root = id.Name
	} else if _, ok := cur.(*syntax.ThisExpr); ok {
		root = "this"
	} else {
		return borrowRef{}, false
	}
	var b strings.Builder
	var segIvs []*Interval
	if len(revSegs) > 0 {
		segIvs = make([]*Interval, len(revSegs))
	}
	for i := len(revSegs) - 1; i >= 0; i-- {
		segIvs[len(revSegs)-1-i] = revIvs[i]
		if revSegs[i].isIndex {
			b.WriteByte('[')
			b.WriteString(revSegs[i].text)
			b.WriteByte(']')
		} else {
			b.WriteByte('.')
			b.WriteString(revSegs[i].text)
		}
	}
	ref := borrowRef{
		root:    root,
		path:    b.String(),
		isMut:   isAddr,
		hasSpan: hasSpan,
		lo:      lo,
		hi:      hi,
		segIvs:  segIvs,
		pos:     e.GetPos(),
	}
	return ref, true
}

type borrowPathSeg struct {
	isIndex bool
	text    string
}

func parseBorrowPath(path string) []borrowPathSeg {
	var segs []borrowPathSeg
	i := 0
	for i < len(path) {
		switch path[i] {
		case '.':
			i++
			start := i
			for i < len(path) && path[i] != '.' && path[i] != '[' {
				i++
			}
			segs = append(segs, borrowPathSeg{isIndex: false, text: path[start:i]})
		case '[':
			i++
			start := i
			for i < len(path) && path[i] != ']' {
				i++
			}
			segs = append(segs, borrowPathSeg{isIndex: true, text: path[start:i]})
			if i < len(path) && path[i] == ']' {
				i++
			}
		default:
			i++
		}
	}
	return segs
}

func (c *Checker) indexSegsDisjoint(a, b string) bool {
	return c.indexSegsDisjointWith(a, b, nil, nil, true)
}

func (c *Checker) indexSegsDisjointWith(a, b string, aSnap, bSnap *Interval, useCurrentVRA bool) bool {
	if a == b || a == "*" || b == "*" {
		return false
	}
	// Disjoint only if both are known integer constants that differ.
	av, aOk := new(big.Int).SetString(a, 10)
	bv, bOk := new(big.Int).SetString(b, 10)
	if aOk && bOk {
		return av.Cmp(bv) != 0
	}
	// Or if snapshotted intervals (or current VRA at the same program point) prove disjointness.
	if useCurrentVRA && c.vraState != nil && !c.vraState.Bot && !aOk && !bOk {
		if c.vraState.diffLe(a, b, Neg1) || c.vraState.diffLe(b, a, Neg1) {
			return true
		}
	}
	segIv := func(s string, v *big.Int, ok bool, snap *Interval) (Interval, bool) {
		if ok {
			return ConstInterval(v), true
		}
		if snap != nil && !snap.Empty {
			return *snap, true
		}
		if useCurrentVRA && c.vraState != nil && !c.vraState.Bot {
			if vs, exists := c.vraState.Vars[s]; exists && !vs.Iv.Empty {
				return vs.Iv, true
			}
		}
		return Interval{}, false
	}
	aIv, haveA := segIv(a, av, aOk, aSnap)
	bIv, haveB := segIv(b, bv, bOk, bSnap)
	if haveA && haveB {
		return (aIv.Hi != nil && bIv.Lo != nil && aIv.Hi.Cmp(bIv.Lo) < 0) ||
			(bIv.Hi != nil && aIv.Lo != nil && bIv.Hi.Cmp(aIv.Lo) < 0)
	}
	return false
}

func (c *Checker) borrowsOverlap(a, b borrowRef) bool {
	return c.borrowsOverlapWith(a, b, true)
}

func (c *Checker) borrowsOverlapWith(a, b borrowRef, useCurrentVRA bool) bool {
	if a.root != b.root {
		return false
	}
	if a.path == b.path {
		if a.hasSpan && b.hasSpan && a.lo != nil && a.hi != nil && b.lo != nil && b.hi != nil {
			// Empty ranges are vacuously disjoint.
			if a.lo.Cmp(a.hi) == 0 || b.lo.Cmp(b.hi) == 0 {
				return false
			}
			// Half-open [lo1, hi1) and [lo2, hi2) overlap iff lo1 < hi2 && lo2 < hi1.
			return a.lo.Cmp(b.hi) < 0 && b.lo.Cmp(a.hi) < 0
		}
		return true
	}
	if a.path == "" || b.path == "" {
		return true
	}
	aSegs := parseBorrowPath(a.path)
	bSegs := parseBorrowPath(b.path)
	for i := 0; i < len(aSegs) && i < len(bSegs); i++ {
		as, bs := aSegs[i], bSegs[i]
		if as.isIndex != bs.isIndex {
			return true
		}
		if !as.isIndex {
			if as.text != bs.text {
				return false
			}
		} else {
			var aSnap, bSnap *Interval
			if i < len(a.segIvs) {
				aSnap = a.segIvs[i]
			}
			if i < len(b.segIvs) {
				bSnap = b.segIvs[i]
			}
			if c.indexSegsDisjointWith(as.text, bs.text, aSnap, bSnap, useCurrentVRA) {
				return false
			}
		}
	}
	return true
}

func isRefKind(k Kind) bool {
	return k == Pointer || k == View || k == Box || k == Vec || k == Slot
}

func isBoxBorrowField(ft *Type) bool {
	if ft == nil {
		return false
	}
	return isRefKind(ft.Kind) || (ft.Kind == Array && ft.Elem != nil && ft.Elem.Kind == Box)
}

func walkBoxLitBorrows(expr syntax.Expr, fieldT *Type, parentImmut bool, onLeaf func(expr syntax.Expr, fieldT *Type, isMut bool)) {
	if fieldT == nil {
		return
	}
	if fieldT.Kind == Array && fieldT.Elem != nil && fieldT.Elem.Kind == Box {
		if nestedCL, isCL := expr.(*syntax.CompositeLitExpr); isCL {
			for _, nel := range nestedCL.Elems {
				walkBoxLitBorrows(nel, fieldT.Elem, parentImmut || fieldT.IsImmut, onLeaf)
			}
			return
		}
	}
	if fieldT.Kind == Box && fieldT.StructInfo != nil {
		if nestedCL, isCL := expr.(*syntax.CompositeLitExpr); isCL {
			for i, nel := range nestedCL.Elems {
				if i >= len(fieldT.StructInfo.Fields) {
					break
				}
				nft := fieldT.StructInfo.Fields[i].Type
				if !isBoxBorrowField(nft) {
					continue
				}
				walkBoxLitBorrows(nel, nft, parentImmut || fieldT.IsImmut, onLeaf)
			}
			return
		}
	}
	onLeaf(expr, fieldT, !parentImmut && !fieldT.IsImmut)
}

func (c *Checker) recordBorrow(holder string, init syntax.Expr, t *Type, isImmut bool, pos syntax.Pos, sc *scope) {
	if sc == nil || holder == "" || holder == "_" || t == nil {
		return
	}
	if t.Kind != View && t.Kind != Box && t.Kind != Pointer {
		return
	}
	if t.Kind == Pointer {
		ref, ok := c.extractBorrowRef(init, sc)
		if !ok || ref.root == holder {
			return
		}
		b := sc.lookup(ref.root)
		if b == nil || !b.NoEscape {
			return
		}
		ref.holder = holder
		ref.isMut = !isImmut && !t.IsImmut
		ref.pos = pos
		c.checkBorrowFreeze(pos, ref, ref.isMut, true, sc)
		sc.borrows = append(sc.borrows, ref)
		return
	}
	// For local box initialized with a composite literal or constructor call, record borrow-freeze entries for each borrowed field/arg.
	if t.Kind == Box && t.StructInfo != nil {
		if cl, ok := init.(*syntax.CompositeLitExpr); ok {
			walkBoxLitBorrows(cl, t, isImmut, func(expr syntax.Expr, _ *Type, isMut bool) {
				if ref, ok := c.extractBorrowRef(expr, sc); ok && ref.root != holder && sc.lookup(ref.root) != nil {
					ref.holder = holder
					ref.isMut = isMut
					ref.pos = expr.GetPos()
					c.checkBorrowFreeze(expr.GetPos(), ref, ref.isMut, true, sc)
					sc.borrows = append(sc.borrows, ref)
				}
			})
			return
		}
		if call, ok := init.(*syntax.CallExpr); ok {
			if ct := c.prog.CallTargets[call]; ct != nil && ct.Kind == CallCtor && ct.StructInst != nil {
				ctorParams, _ := c.ctorSig(ct.StructInst)
				for i, arg := range call.Args {
					if i >= len(ctorParams) {
						break
					}
					pt := ctorParams[i].Type
					if pt == nil || !isBoxBorrowField(pt) {
						continue
					}
					walkBoxLitBorrows(arg.Expr, pt, isImmut, func(expr syntax.Expr, _ *Type, isMut bool) {
						if ref, ok := c.extractBorrowRef(expr, sc); ok && ref.root != holder && sc.lookup(ref.root) != nil {
							ref.holder = holder
							ref.isMut = isMut
							ref.pos = expr.GetPos()
							c.checkBorrowFreeze(expr.GetPos(), ref, ref.isMut, true, sc)
							sc.borrows = append(sc.borrows, ref)
						}
					})
				}
				return
			}
		}
	}
	ref, ok := c.extractBorrowRef(init, sc)
	if !ok || ref.root == holder {
		return
	}
	// Do not record borrows of primitive/non-slice rvalue literals or calls.
	if b := sc.lookup(ref.root); b == nil {
		return
	}
	ref.holder = holder
	ref.isMut = !isImmut && !t.IsImmut
	ref.pos = pos
	// Check compatibility with existing active borrows in scope.
	c.checkBorrowFreeze(pos, ref, ref.isMut, true, sc)
	sc.borrows = append(sc.borrows, ref)
}

func (c *Checker) checkBorrowFreeze(pos syntax.Pos, ref borrowRef, isMutAccess bool, isRead bool, sc *scope) {
	for cur := sc; cur != nil; cur = cur.parent {
		for _, active := range cur.borrows {
			if active.holder == ref.root {
				continue
			}
			// Whole-root + immut/mutable borrow-freeze (Clause 8.1):
			// any live borrow of ref.root freezes the entire root regardless of field/sub-slice path.
			if active.root != ref.root {
				continue
			}
			if active.isMut && (isMutAccess || isRead) {
				c.err(pos, "borrow-freeze violation: %q is mutably borrowed by %q", ref.root, active.holder)
				return
			}
			if !active.isMut && isMutAccess {
				c.err(pos, "borrow-freeze violation: %q is immutably borrowed by %q", ref.root, active.holder)
				return
			}
		}
	}
}

func (c *Checker) checkNoAliasing(pos syntax.Pos, name string, args []syntax.CallArg, params []ParamInfo, recvExpr syntax.Expr, recvMut bool, sc *scope) {
	isIdenticalBorrow := func(a, b borrowRef) bool {
		if a.root != b.root || a.path != b.path || a.hasSpan != b.hasSpan {
			return false
		}
		if a.hasSpan {
			return a.lo != nil && b.lo != nil && a.hi != nil && b.hi != nil &&
				a.lo.Cmp(b.lo) == 0 && a.hi.Cmp(b.hi) == 0
		}
		return true
	}
	type namedRef struct {
		label string
		ref   borrowRef
	}
	var refs []namedRef
	addWithBoxMembers := func(label string, ref borrowRef) {
		refs = append(refs, namedRef{label: label, ref: ref})
		// Transitively inspect borrowed members inside a local box recorded in scope borrows.
		visited := map[string]bool{ref.root: true}
		type queueItem struct {
			holder string
			isMut  bool
		}
		queue := []queueItem{{holder: ref.root, isMut: ref.isMut}}
		for len(queue) > 0 {
			it := queue[0]
			queue = queue[1:]
			for cur := sc; cur != nil; cur = cur.parent {
				for _, active := range cur.borrows {
					if active.holder == it.holder {
						member := active
						member.isMut = it.isMut || active.isMut
						refs = append(refs, namedRef{label: label + " (box member)", ref: member})
						if !visited[active.root] {
							visited[active.root] = true
							queue = append(queue, queueItem{holder: active.root, isMut: member.isMut})
						}
					}
				}
			}
		}
	}
	if recvExpr != nil {
		if ref, ok := c.extractBorrowRef(recvExpr, sc); ok {
			ref.isMut = recvMut
			addWithBoxMembers("this", ref)
		}
	}
	for i, a := range args {
		if i >= len(params) || params[i].Type == nil || !isRefKind(params[i].Type.Kind) {
			continue
		}
		if ref, ok := c.extractBorrowRef(a.Expr, sc); ok {
			ref.isMut = !params[i].Type.IsImmut
			lbl := params[i].Name
			if lbl == "" {
				lbl = fmt.Sprintf("arg %d", i)
			}
			addWithBoxMembers(lbl, ref)
		}
	}
	exemptIdentical := name == "ct.selectSlice" || name == "ct.xorSlice"
	for i := 0; i < len(refs); i++ {
		for j := i + 1; j < len(refs); j++ {
			if (refs[i].ref.isMut || refs[j].ref.isMut) && c.borrowsOverlap(refs[i].ref, refs[j].ref) {
				if exemptIdentical && isIdenticalBorrow(refs[i].ref, refs[j].ref) {
					continue
				}
				c.err(pos, "no-aliasing violation in call to %s: %s and %s alias %q", name, refs[i].label, refs[j].label, refs[i].ref.root)
			}
		}
	}
}

type builtinBorrowRule struct {
	prefix string
	isMut  func(method string) bool
}

var builtinBorrowRules = []builtinBorrowRule{
	{"vec.", func(m string) bool { return vecMethodTable[m].mut }},
	{"slot.", func(m string) bool { return slotMethodTable[m].mut }},
	{"conv.StrBuf.", func(m string) bool {
		return m == "reset" || m == "str" || m == "ch" || m == "fmt" || m == "fmtRadix" || m == "fmtFloat"
	}},
	{"net.TcpConn.", func(m string) bool { return m != "peerAddr" }},
	{"net.TcpListener.", func(m string) bool { return m != "localAddr" }},
	{"net.UdpSocket.", func(string) bool { return true }},
	{"fs.File.", func(m string) bool { return m != "stat" }},
	{"fs.Dir.", func(string) bool { return true }},
}

var builtinMutViewElem = map[string]*Type{
	"net.TcpConn.read":       TUI8,
	"net.UdpSocket.recvFrom": TUI8,
	"fs.File.read":           TUI8,
	"fs.File.readSecret":     TUI8,
	"net.TcpConn.readSecret": TUI8,
	"fs.Dir.next":            TChar,
}

func builtinMethodBorrowInfo(fullName string) (isMutRecv bool, params []ParamInfo) {
	for _, r := range builtinBorrowRules {
		if strings.HasPrefix(fullName, r.prefix) {
			isMutRecv = r.isMut(strings.TrimPrefix(fullName, r.prefix))
			break
		}
	}
	if elem, ok := builtinMutViewElem[fullName]; ok {
		params = []ParamInfo{{Type: MakeView(elem, false)}}
	}
	return isMutRecv, params
}

func (c *Checker) collectExprMutBorrows(e syntax.Expr, sc *scope) map[string]bool {
	out := make(map[string]bool)
	addRef := func(target syntax.Expr) {
		if ref, ok := c.extractBorrowRef(target, sc); ok {
			out[ref.root] = true
		}
	}
	syntax.WalkExpr(e, func(x syntax.Expr) bool {
		switch ex := x.(type) {
		case *syntax.UnaryExpr:
			if ex.Op == syntax.AMP {
				addRef(ex.Operand)
			}
		case *syntax.CallExpr:
			ct := c.prog.CallTargets[ex]
			if ct == nil {
				return true
			}
			var params []ParamInfo
			switch ct.Kind {
			case CallUserFunc:
				if ct.FuncInst != nil {
					params = ct.FuncInst.Params
				}
			case CallMethod:
				if ct.MethodInst != nil {
					params = ct.MethodInst.Params
					if !ct.MethodInst.IsImmut {
						if me, ok := ex.Callee.(*syntax.MemberExpr); ok {
							addRef(me.Target)
						}
					}
				}
			case CallStdFunc:
				if ct.StdFunc != nil {
					for _, p := range ct.StdFunc.Params {
						params = append(params, ParamInfo{Type: p})
					}
				}
			case CallBuiltinMethod:
				var isMutRecv bool
				isMutRecv, params = builtinMethodBorrowInfo(ct.MethodName)
				if isMutRecv {
					if me, ok := ex.Callee.(*syntax.MemberExpr); ok {
						addRef(me.Target)
					}
				}
			}
			for i, a := range ex.Args {
				if i < len(params) && params[i].Type != nil && !params[i].Type.IsImmut && isRefKind(params[i].Type.Kind) {
					addRef(a.Expr)
				}
			}
		}
		return true
	})
	return out
}

func (c *Checker) checkSiblingConflict(pos syntax.Pos, left, right syntax.Expr, sc *scope) {
	lMut := c.collectExprMutBorrows(left, sc)
	rMut := c.collectExprMutBorrows(right, sc)
	if len(lMut) == 0 && len(rMut) == 0 {
		return
	}
	lIds := collectExprIdents(left)
	rIds := collectExprIdents(right)
	for v := range lMut {
		if rIds[v] || rMut[v] {
			c.err(pos, "sibling conflict: %q is mutably borrowed on left and accessed on right", v)
		}
	}
	for v := range rMut {
		if lIds[v] {
			c.err(pos, "sibling conflict: %q is mutably borrowed on right and accessed on left", v)
		}
	}
}

func (c *Checker) checkAssignSiblingConflict(pos syntax.Pos, lhs, rhs syntax.Expr, sc *scope) {
	rMut := c.collectExprMutBorrows(rhs, sc)
	if len(rMut) == 0 {
		return
	}
	lIds := collectExprIdents(lhs)
	for v := range rMut {
		if lIds[v] {
			c.err(pos, "sibling conflict: %q is mutably borrowed on RHS while targeted by assignment LHS", v)
		}
	}
}

func (c *Checker) checkContainerSiblingConflict(pos syntax.Pos, target, arg syntax.Expr, sc *scope) {
	c.checkAssignSiblingConflict(pos, target, arg, sc)
	if tref, ok := c.extractBorrowRef(target, sc); ok && tref.root != "" {
		if exprReadsBorrow(arg, tref, c, sc) {
			c.err(pos, "sibling conflict: %q is mutated by method receiver while read in argument", tref.root)
		}
	}
}

func exprReadsBorrow(e syntax.Expr, target borrowRef, c *Checker, sc *scope) bool {
	found := false
	walkExpr(e, func(n syntax.Expr) bool {
		if found {
			return false
		}
		if ref, ok := c.extractBorrowRef(n, sc); ok && ref.root == target.root && ref.path == target.path {
			found = true
			return false
		}
		if id, ok := n.(*syntax.IdentExpr); ok && target.path == "" && id.Name == target.root {
			found = true
			return false
		}
		return true
	})
	return found
}

func (c *Checker) checkCallArgs(pos syntax.Pos, name string, params []ParamInfo, args []syntax.CallArg, argTypes []*Type, sc *scope) {
	c.checkNoAliasing(pos, name, args, params, nil, false, sc)
	checkArg := func(i int, dst *Type, paramName string, isVar bool) {
		if !c.assignableCallArg(args[i].Expr, argTypes[i], dst) {
			if isVar {
				c.err(args[i].Expr.GetPos(), "cannot pass %s as variadic parameter %q (%s) of %s", argTypes[i], paramName, dst, name)
			} else {
				c.err(args[i].Expr.GetPos(), "cannot pass %s as parameter %q (%s) of %s", argTypes[i], paramName, dst, name)
			}
		}
		if sc != nil {
			c.checkArgMoveAndIterLock(args[i].Expr, dst, sc)
		}
	}
	if len(params) > 0 && params[len(params)-1].IsVariadic {
		fixed := len(params) - 1
		if len(args) < fixed {
			c.err(pos, "%s expects at least %d argument(s), got %d", name, fixed, len(args))
			return
		}
		for i := 0; i < fixed; i++ {
			if args[i].Ellipsis {
				c.err(args[i].Expr.GetPos(), "ellipsis '...' is only allowed on the last argument of a variadic call")
			}
			checkArg(i, params[i].Type, params[i].Name, false)
		}
		vp := params[fixed]
		for i := fixed; i < len(args); i++ {
			dst := vp.Type.Elem
			if args[i].Ellipsis {
				if i != len(args)-1 {
					c.err(args[i].Expr.GetPos(), "ellipsis '...' is only allowed on the last argument of a variadic call")
				}
				dst = vp.Type
			}
			checkArg(i, dst, vp.Name, true)
		}
		return
	}
	if len(args) != len(params) {
		c.err(pos, "%s expects %d argument(s), got %d", name, len(params), len(args))
		return
	}
	for i, p := range params {
		if args[i].Ellipsis {
			c.err(args[i].Expr.GetPos(), "ellipsis '...' cannot be used in call to non-variadic function %s", name)
		}
		checkArg(i, p.Type, p.Name, false)
	}
}

func (c *Checker) widenMutableBorrows(params []ParamInfo, args []syntax.CallArg, sc *scope) {
	if c.vraState == nil || c.vraState.Bot {
		return
	}
	n := len(params)
	if len(args) < n {
		n = len(args)
	}
	for i := 0; i < n; i++ {
		pt := params[i].Type
		if pt == nil || pt.IsImmut {
			continue
		}
		if pt.Kind != Pointer && pt.Kind != View && pt.Kind != Box {
			continue
		}
		target := args[i].Expr
		if un, ok := target.(*syntax.UnaryExpr); ok && un.Op == syntax.AMP {
			target = un.Operand
		}
		c.widenExprRoot(target, sc)
	}
}

func unwrapConv(e syntax.Expr) syntax.Expr {
	for {
		if conv, ok := e.(*syntax.ConversionExpr); ok && conv.Expr != nil {
			e = conv.Expr
		} else {
			return e
		}
	}
}

func (c *Checker) seedViewLen(name string, init syntax.Expr) {
	c.seedViewLenInto(c.vraState, name, init)
}

func (c *Checker) seedViewLenInto(st *State, name string, init syntax.Expr) {
	if st == nil || st.Bot {
		return
	}
	vLen := name + ".len"
	iv := c.vraEvalSliceLen(init)
	if iv.Lo != nil && iv.Hi != nil && iv.Lo.Cmp(iv.Hi) == 0 {
		st.SetVar(vLen, VarState{Iv: iv, Cong: ConstCong(iv.Lo)})
	} else {
		st.SetVar(vLen, VarState{Iv: iv, Cong: TopCong()})
	}
	// Only emit relational DBM edges within the same abstract state to avoid
	// cross-scope variable name collisions when seeding call-arg states.
	if st != c.vraState || init == nil {
		return
	}
	e := unwrapConv(init)
	if sl, ok := e.(*syntax.SliceExpr); ok {
		if tt := c.prog.ExprTypes[sl.Target]; tt != nil && tt.Kind == Vec {
			return
		}
		tLenKey := lenKey(sl.Target)
		loZero := sl.Low == nil
		loNonNeg := sl.Low == nil
		if sl.Low != nil {
			loIv := c.vraEval(sl.Low).Iv
			if cVal, ok := loIv.IsConst(); ok && cVal.Sign() == 0 {
				loZero = true
			}
			if loIv.Lo != nil && loIv.Lo.Sign() >= 0 {
				loNonNeg = true
			}
		}
		if sl.Low == nil && sl.High == nil {
			if tLenKey != "" && tLenKey != vLen {
				st.AddDiff(vLen, tLenKey, Zero)
				st.AddDiff(tLenKey, vLen, Zero)
			}
		} else if sl.High != nil && loZero {
			if hiKey := dbmKey(sl.High); hiKey != "" && hiKey != vLen && !c.exprIsOrWrapsFloat(sl.High) {
				st.AddDiff(vLen, hiKey, Zero)
				st.AddDiff(hiKey, vLen, Zero)
			}
			if tLenKey != "" && tLenKey != vLen {
				st.AddDiff(vLen, tLenKey, Zero)
			}
		} else if loNonNeg {
			if tLenKey != "" && tLenKey != vLen {
				st.AddDiff(vLen, tLenKey, Zero)
			}
			if sl.High != nil && !c.exprIsOrWrapsFloat(sl.High) {
				if hiKey := dbmKey(sl.High); hiKey != "" && hiKey != vLen {
					st.AddDiff(vLen, hiKey, Zero)
				}
			}
		}
		return
	}
	if otherLen := lenKey(e); otherLen != "" && otherLen != vLen {
		st.AddDiff(vLen, otherLen, Zero)
		st.AddDiff(otherLen, vLen, Zero)
	}
}

func (c *Checker) widenExprRoot(root syntax.Expr, sc *scope) {
	if c.vraState == nil || c.vraState.Bot || root == nil {
		return
	}
	root = unwrapAccessRoot(root)
	if id, ok := root.(*syntax.IdentExpr); ok {
		if b := sc.lookup(id.Name); b != nil && b.Type != nil {
			c.vraState.SetVar(id.Name, NewVarState(b.Type))
			ClearGuardPredsReferencing(c.vraState, id.Name)
		}
		c.havocFieldsPrefix(id.Name + ".")
	} else if _, isThis := root.(*syntax.ThisExpr); isThis {
		c.havocThisFields()
	}
}

func iterLockRoot(e syntax.Expr) string {
	for e != nil {
		switch ex := e.(type) {
		case *syntax.IdentExpr:
			return ex.Name
		case *syntax.UnaryExpr:
			if ex.Op == syntax.AMP || ex.Op == syntax.STAR {
				e = ex.Operand
				continue
			}
			return ""
		case *syntax.SliceExpr:
			e = ex.Target
		case *syntax.IndexExpr:
			e = ex.Target
		case *syntax.ConversionExpr:
			e = ex.Expr
		case *syntax.MemberExpr:
			e = ex.Target
		default:
			return ""
		}
	}
	return ""
}

func (c *Checker) checkStreamMove(pos syntax.Pos, expr syntax.Expr, sc *scope, ctx string) {
	id, ok := expr.(*syntax.IdentExpr)
	if !ok || sc == nil {
		return
	}
	b := sc.lookup(id.Name)
	if b == nil || b.Type == nil || b.Type.Kind != Stream {
		return
	}
	if b.Moved {
		return // already reported by IdentExpr lookup
	}
	crossedLoop := false
	for cur := sc; cur != nil; cur = cur.parent {
		if cur.vars[id.Name] == b {
			break
		}
		if cur.isLoop {
			crossedLoop = true
		}
	}
	if crossedLoop {
		c.err(pos, "cannot move outer-scope stream %q inside a loop", id.Name)
	}
	if ctx == "call" && sc.inSvc && b.IsParam {
		c.err(pos, "service inbound stream parameter %q cannot be moved into a callee", id.Name)
	}
	b.Moved = true
}

func (c *Checker) checkArgMoveAndIterLock(arg syntax.Expr, paramT *Type, sc *scope) {
	if paramT == nil || arg == nil || sc == nil {
		return
	}
	if paramT.Kind == Stream {
		c.checkStreamMove(arg.GetPos(), arg, sc, "call")
		return
	}
	if isRefKind(paramT.Kind) && !paramT.IsImmut {
		if root := iterLockRoot(arg); root != "" && sc.isIterLocked(root) {
			c.err(arg.GetPos(), "cannot pass %q as mutable argument while iterating over it", root)
		}
	}
}
