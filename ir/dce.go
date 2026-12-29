package ir

import "karsis/sema"

// EliminateDeadCode removes functions, methods, and constructors that are not
// reachable from program entry points (main, metalTrap, metalSchedule).
// When the program has no main function (e.g. library packages or snippets),
// all definitions are preserved unchanged.
func (p *Program) EliminateDeadCode() {
	if p == nil {
		return
	}
	funcByInst := make(map[*sema.FuncInstance]*Func, len(p.Funcs))
	methodByInst := make(map[*sema.MethodInstance]*Func, len(p.Methods))
	ctorByInst := make(map[*sema.StructInstance]*Func, len(p.Ctors))

	var work []*Func
	liveFn := make(map[*Func]bool)
	enqueue := func(fn *Func) {
		if fn != nil && !liveFn[fn] {
			liveFn[fn] = true
			work = append(work, fn)
		}
	}

	hasMain := false
	for _, fn := range p.Funcs {
		if fn.Raw != nil {
			funcByInst[fn.Raw] = fn
		}
		if fn.Name == "main" {
			hasMain = true
			enqueue(fn)
		} else if fn.Name == "metalTrap" || fn.Name == "metalSchedule" {
			enqueue(fn)
		}
	}
	if !hasMain {
		return
	}
	for _, md := range p.Methods {
		if md.RawMethod != nil {
			methodByInst[md.RawMethod] = md
		}
	}
	for _, ct := range p.Ctors {
		if ct.Owner != nil {
			ctorByInst[ct.Owner] = ct
		}
	}

	for len(work) > 0 {
		cur := work[0]
		work = work[1:]
		visitExpr := func(e Expr) bool {
			call, ok := e.(*CallExpr)
			if !ok || call.Target == nil {
				return false
			}
			switch call.Target.Kind {
			case sema.CallUserFunc:
				enqueue(funcByInst[call.Target.FuncInst])
			case sema.CallMethod:
				enqueue(methodByInst[call.Target.MethodInst])
			case sema.CallCtor:
				enqueue(ctorByInst[call.Target.StructInst])
			}
			return false
		}
		for _, cl := range cur.Contracts {
			for _, pred := range cl.Predicates {
				walkExpr(pred, visitExpr)
			}
		}
		walkStmtsExprs(cur.Body, visitExpr)
	}

	keep := func(list []*Func) []*Func {
		out := list[:0]
		for _, fn := range list {
			if liveFn[fn] {
				out = append(out, fn)
			}
		}
		return out
	}
	p.Funcs = keep(p.Funcs)
	p.Methods = keep(p.Methods)
	p.Ctors = keep(p.Ctors)
}
