package ts

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"karsis/ir"
	"karsis/sema"
	"karsis/syntax"
)

func TestR7PointerToContainersUnwrap(t *testing.T) {
	e := newCovEmitter()
	arrT := sema.MakeArray(sema.TI32, 4)
	viewT := sema.MakeView(sema.TI32, false)
	vecT := sema.MakeVec(sema.TI32, false)
	slotT := sema.MakeSlot(sema.TI32, false)

	pArr := &ir.IdentExpr{Name: "pa"}
	pArr.Typ = sema.MakePointer(arrT, false)
	pView := &ir.IdentExpr{Name: "pw"}
	pView.Typ = sema.MakePointer(viewT, false)
	pVec := &ir.IdentExpr{Name: "pv"}
	pVec.Typ = sema.MakePointer(vecT, false)
	pSlot := &ir.IdentExpr{Name: "ps"}
	pSlot.Typ = sema.MakePointer(slotT, false)
	idx0 := &ir.LitExpr{Kind: ir.LitInt, Lexeme: "0"}
	idx0.Typ = sema.TSizeT
	rhs9 := &ir.LitExpr{Kind: ir.LitInt, Lexeme: "9"}
	rhs9.Typ = sema.TI32

	iArr := &ir.IndexExpr{Target: pArr, Index: idx0}
	iArr.Typ = sema.TI32
	if got := e.emitExpr(iArr); got != "pa.value[0]" {
		t.Fatalf("(*arr)[0] = %q, want pa.value[0]", got)
	}
	iView := &ir.IndexExpr{Target: pView, Index: idx0}
	iView.Typ = sema.TI32
	if got := e.emitExpr(iView); !strings.Contains(got, "pw.value.data[pw.value.offset + (0)]") {
		t.Fatalf("(*view)[0] = %q, want pw.value.data[...]", got)
	}
	iVec := &ir.IndexExpr{Target: pVec, Index: idx0}
	iVec.Typ = sema.TI32
	if got := e.emitExpr(iVec); got != "pv.value.get(0)" {
		t.Fatalf("(*vec)[0] = %q, want pv.value.get(0)", got)
	}
	iSlot := &ir.IndexExpr{Target: pSlot, Index: idx0}
	iSlot.Typ = sema.TI32
	if got := e.emitExpr(iSlot); got != "ps.value.get(0)" {
		t.Fatalf("(*slot)[0] = %q, want ps.value.get(0)", got)
	}
	sView := &ir.SliceExpr{Target: pView, Low: idx0}
	sView.Typ = viewT
	if got := e.emitExpr(sView); !strings.Contains(got, "rt.karsisSubView(") || !strings.Contains(got, "pw.value") {
		t.Fatalf("(*view)[0:] = %q, want subview on pw.value", got)
	}

	gotCall := e.emitExpr(&ir.CallExpr{
		Callee: &ir.MemberExpr{Base: pVec, Name: "push"},
		Args:   []ir.Expr{idx0},
		Target: &sema.CallTarget{Kind: sema.CallBuiltinMethod, MethodName: "vec.push"},
	})
	if gotCall != "pv.value.push(0)" {
		t.Fatalf("(*vec).push(0) = %q, want pv.value.push(0)", gotCall)
	}

	e.emitAssignStmt(&ir.AssignStmt{
		LHS: []ir.Expr{iVec},
		Op:  syntax.ASSIGN,
		RHS: rhs9,
	})
	if !strings.Contains(e.String(), "pv.value.set(0, 9);") {
		t.Fatalf("expected pv.value.set(0, 9);, got %q", e.String())
	}
}

func TestR7SlotWithFlushesDefersBeforeWriteback(t *testing.T) {
	e := newCovEmitter()
	slotT := sema.MakeSlot(sema.TI32, false)
	recv := &ir.IdentExpr{Name: "s"}
	recv.Typ = slotT
	handle := &ir.IdentExpr{Name: "h"}
	handle.Typ = sema.TSlotHandle
	s := &ir.WithStmt{
		Receiver: recv,
		Handle:   handle,
		VarName:  "x",
		Body: []ir.Stmt{
			&ir.DeferStmt{
				Body: []ir.Stmt{
					&ir.ExprStmt{Expr: &ir.IdentExpr{Name: "DEFER_RAN"}},
				},
			},
		},
	}
	e.emitStmt(s)
	out := e.String()
	idxDefer := strings.Index(out, "DEFER_RAN")
	idxSet := strings.Index(out, ".set(")
	if idxDefer < 0 || idxSet < 0 {
		t.Fatalf("expected both defer and slot.set in finally, got:\n%s", out)
	}
	if idxDefer > idxSet {
		t.Fatalf("expected defer flushed BEFORE slot.set writeback, got:\n%s", out)
	}
}

func TestR7RuntimeSliceCopyMinAndOverlap(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("runtime", "karsis_runtime.ts"))
	if err != nil {
		t.Fatal(err)
	}
	src := string(data)
	start := strings.Index(src, "export function karsisSliceCopy")
	if start < 0 {
		t.Fatal("karsisSliceCopy not found")
	}
	end := strings.Index(src[start:], "export function karsisSliceFill")
	if end < 0 {
		t.Fatal("karsisSliceFill not found")
	}
	fn := src[start : start+end]
	if !strings.Contains(fn, "Math.min(dst.len, src.len)") {
		t.Fatalf("expected Math.min(dst.len, src.len) in karsisSliceCopy:\n%s", fn)
	}
	if !strings.Contains(fn, "dst.data === src.data && dst.offset > src.offset") {
		t.Fatalf("expected backward copy check for overlapping slice.copy:\n%s", fn)
	}
}
