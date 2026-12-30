package c17

import (
	"fmt"
	"strings"

	"karsis/ir"
	"karsis/sema"
)

func (g *generator) emitViewCast(vt *sema.Type, argC string) string {
	constKw := ""
	if vt.IsImmut {
		constKw = "const "
	}
	return fmt.Sprintf("((%s){ .data = (%s%s *)(%s).data, .len = (%s).len })",
		g.cType(vt), constKw, g.cType(vt.Elem), argC, argC)
}

func (g *generator) exprTypeOrStrHint(e ir.Expr, hint *sema.Type) *sema.Type {
	if lit, isStr := e.(*ir.LitExpr); isStr && lit.Kind == ir.LitString {
		return hint
	}
	if _, isSlice := e.(*ir.SliceExpr); isSlice && hint != nil && hint.Kind == sema.View {
		return hint
	}
	return e.Type()
}

func (g *generator) emitCallWithSecretScrub(b *strings.Builder, ex *ir.CallExpr, cName string, args []string, rets []sema.ReturnInfo, disarm bool, scrub bool) string {
	if isSecretScalarOutParam(rets) {
		tmp := g.nextTmp("SRET")
		rtC := g.cType(rets[0].Type)
		g.line(b, "%s %s = {0};", rtC, tmp)
		g.emitSecretRetWipeNode(b, tmp, rtC)
		callArgs := append([]string{"&" + tmp}, args...)
		g.line(b, "%s(%s);", cName, strings.Join(callArgs, ", "))
		if disarm {
			g.disarmStreams(b, g.collectStreamIdents(ex.Args))
		}
		if scrub {
			g.line(b, "KARSIS_SCRUB_STACK_AND_RESET();")
			g.line(b, "KARSIS_SCRUB_REGS();")
		}
		return tmp
	}
	callExpr := fmt.Sprintf("%s(%s)", cName, strings.Join(args, ", "))
	var callC string
	if !disarm {
		callC = callExpr
	} else {
		callC = g.emitCallWithStreamDisarm(b, ex, callExpr, ex.Args)
	}
	if scrub {
		if len(rets) == 1 && rets[0].Type.Kind != sema.Void {
			tmp := g.nextTmp("SRES")
			g.line(b, "%s %s = %s;", g.cType(rets[0].Type), tmp, callC)
			g.line(b, "KARSIS_SCRUB_STACK_AND_RESET();")
			g.line(b, "KARSIS_SCRUB_REGS();")
			return tmp
		}
		g.line(b, "%s;", callC)
		g.line(b, "KARSIS_SCRUB_STACK_AND_RESET();")
		g.line(b, "KARSIS_SCRUB_REGS();")
		return "((void)0)"
	}
	return callC
}

var metalZeroArgFns = map[string]string{
	"halt":             "KARSIS_STD_metal_halt()",
	"irqDisable":       "KARSIS_STD_metal_irqDisable()",
	"irqEnable":        "KARSIS_STD_metal_irqEnable()",
	"irqSave":          "KARSIS_STD_metal_irqSave()",
	"irqEnabled":       "KARSIS_STD_metal_irqEnabled()",
	"waitForInterrupt": "KARSIS_STD_metal_waitForInterrupt()",
	"pause":            "KARSIS_STD_metal_pause()",
	"cpuId":            "KARSIS_STD_metal_cpuId()",
	"hwCpuId":          "KARSIS_STD_metal_hwCpuId()",
	"tlbFlushAll":      "KARSIS_STD_metal_tlbFlushAll()",
}

var ctBinOps = map[string]string{
	"wrapAdd": "+", "wrapSub": "-", "wrapMul": "*",
	"and": "&", "or": "|", "xor": "^",
}

var mathFloatPreds = map[string]string{
	"isNan": "isnan", "isInf": "isinf", "isFinite": "isfinite",
}

var mathFloat1 = map[string]string{
	"sqrt": "sqrt", "sin": "sin", "cos": "cos", "tan": "tan",
	"log": "log", "exp": "exp", "floor": "floor", "ceil": "ceil",
	"round": "round",
}

var mathFloat2 = map[string]bool{
	"atan2": true, "pow": true,
}

var builtinRecvFmt = map[string]string{
	"vec.len": "(%s.len)", "vec.capacity": "(%s.cap)",
	"vec.isEmpty": "(%s.len == 0)", "vec.clear": "(%s.len = 0)",
	"slot.liveCount": "(%s.live)", "slot.capacity": "(%s.cap)",
	"slot.isEmpty": "(%s.live == 0)",
	"time.SystemTime.asSecs": "((%s).secs)", "time.SystemTime.subsecNanos": "((%s).nanos)",
	"time.SystemTime.toUTC": "KARSIS_STD_time_toUTC(%s)",
	"time.DateTime.toSystemTime": "KARSIS_STD_time_toSystemTime(%s)",
	"time.Duration.isZero": "((uint8_t)((%s) == 0ULL))",
	"conv.StrBuf.len": "((%s).count)", "conv.StrBuf.err": "((%s).code)", "conv.StrBuf.raw": "((%s).data)",
	"io.Chunk.len": "((%s).count)", "io.Chunk.err": "((%s).code)", "io.Chunk.raw": "((%s).data)",
	"metal.PhysAddr.value": "((%s).raw)", "metal.VirtAddr.value": "((%s).raw)", "metal.PageFrame.value": "((%s).raw)",
	"metal.VirtAddr.isPageAligned": "(((%s).raw %% KARSIS_METAL_PAGE_SIZE) == 0)",
	"metal.PageFrame.toPhysAddr":   "%s",
}

var builtinPrefix0 = map[string]string{
	"stream.close": "%s_close_write(%s)",
	"vec.pop":      "%s_pop(&%s)",
	"slot.clear":   "%s_clear(&%s)",
}

var builtinPrefix1 = map[string]string{
	"vec.push": "%s_push(&%s, %s)", "vec.get": "%s_get(&%s, %s)",
	"vec.tryGet": "%s_tryGet(&%s, %s)", "vec.reserve": "%s_reserve(&%s, %s)",
	"slot.insert": "%s_insert(&%s, %s)", "slot.get": "%s_get(&%s, %s)",
	"slot.tryGet": "%s_tryGet(&%s, %s)", "slot.contains": "%s_contains(&%s, %s)",
	"slot.remove": "%s_remove(&%s, %s)",
}

func ctBitWidth(t *sema.Type) uint64 {
	if t != nil {
		return uint64(t.BitWidth())
	}
	return 64
}

func ctByteShift(idxVar, sizeVar string, isBE bool) string {
	if isBE {
		return fmt.Sprintf("((%s - 1u - %s) * 8u)", sizeVar, idxVar)
	}
	return fmt.Sprintf("(%s * 8u)", idxVar)
}

func ctBarrierAndCast(t *sema.Type) (string, string) {
	if t != nil && t.BitWidth() <= 32 {
		return "KARSIS_SECRET_BARRIER_U32", "uint32_t"
	}
	return "KARSIS_SECRET_BARRIER_U64", "uint64_t"
}

var nullableRecvMethods = map[string]string{
	"net.TcpConn.close":         "KARSIS_STD_net_conn_close",
	"net.TcpConn.shutdownWrite": "KARSIS_STD_net_conn_shutdownWrite",
	"net.TcpListener.close":     "KARSIS_STD_net_ln_close",
	"net.UdpSocket.close":       "KARSIS_STD_net_udp_close",
	"fs.File.flush":             "KARSIS_STD_fs_file_flush",
	"fs.File.close":             "KARSIS_STD_fs_file_close",
	"fs.Dir.close":              "KARSIS_STD_fs_dir_close",
}

func (g *generator) emitCallExpr(b *strings.Builder, ex *ir.CallExpr, hint *sema.Type) string {
	ct := ex.Target
	if ct == nil {
		return "0"
	}
	switch ct.Kind {
	case sema.CallConv:
		return g.emitConvCall(b, ex, ct, hint)
	case sema.CallCtor:
		return g.emitCtorCall(b, ex, ct)
	case sema.CallUserFunc:
		return g.emitUserFuncCall(b, ex, ct)
	case sema.CallMethod:
		return g.emitMethodCall(b, ex, ct)
	case sema.CallBuiltinMethod:
		return g.emitBuiltinMethodCall(b, ex, ct)
	case sema.CallStdFunc:
		return g.emitStdFuncCall(b, ex, ct)
	}
	return "0"
}

func (g *generator) emitConvCall(b *strings.Builder, ex *ir.CallExpr, ct *sema.CallTarget, hint *sema.Type) string {
	if len(ex.Args) == 0 {
		return fmt.Sprintf("((%s){0})", g.cType(ct.ConvType))
	}
	argC := g.emitExprC(b, ex.Args[0], nil)
	srcT := ex.Args[0].Type()
	if srcT != nil && srcT.Kind == sema.Nullable {
		argC = g.emitOptCheck(b, argC, srcT)
		return fmt.Sprintf("((%s).value)", argC)
	}
	if ct.ConvType != nil && ct.ConvType.Kind == sema.View && srcT != nil && srcT.Kind == sema.View {
		vt := ct.ConvType
		if hint != nil && hint.Kind == sema.View && hint.IsImmut {
			vt = hint
		}
		return g.emitViewCast(vt, argC)
	}
	if ct.ConvType != nil && ct.ConvType.PkgPath == stdMetalPkg {
		return fmt.Sprintf("((KARSIS_METAL_ADDR){ (uint64_t)(%s) })", argC)
	}
	if ct.ConvType != nil && ct.ConvType.PkgPath == stdAtomicPkg && ct.ConvType.Name == "Bool" {
		return fmt.Sprintf("((KARSIS_ATOMIC_BOOL){ .v = (uint8_t)((%s) ? 1u : 0u) })", argC)
	}
	if ct.ConvType != nil && ct.ConvType.Kind == sema.Bitset && ct.ConvType.Len > 64 {
		if srcT != nil && srcT.Kind == sema.Bitset && srcT.Len == ct.ConvType.Len {
			return argC
		}
		tmp := g.nextTmp("BS")
		g.line(b, "%s %s = {0};", g.cType(ct.ConvType), tmp)
		g.line(b, "{ uint64_t KARSIS_BV = (uint64_t)(%s); for (size_t KARSIS_I = 0; KARSIS_I < 8u && KARSIS_I < sizeof(%s.bytes); KARSIS_I++) { %s.bytes[KARSIS_I] = (uint8_t)(KARSIS_BV >> (KARSIS_I * 8u)); } }", argC, tmp, tmp)
		return tmp
	}
	return fmt.Sprintf("((%s)(%s))", g.cType(ct.ConvType), argC)
}

func (g *generator) emitCtorCall(b *strings.Builder, ex *ir.CallExpr, ct *sema.CallTarget) string {
	si := ct.StructInst
	tmp := g.nextTmp("OBJ")
	g.line(b, "%s %s = {0};", si.CName, tmp)
	args := []string{"&" + tmp}
	for i, a := range ex.Args {
		var pHint *sema.Type
		if i < len(si.CtorParams) {
			pHint = si.CtorParams[i].Type
		}
		argC := g.emitExprC(b, a, pHint)
		if pHint != nil {
			argC = g.wrapNullableIfNeeded(argC, a.Type(), pHint)
		}
		args = append(args, argC)
	}
	g.line(b, "%s_CTOR(%s);", si.CName, strings.Join(args, ", "))
	if si.Type != nil && si.Type.ContainsSecret() {
		g.registerCleanup(b, si.Type, tmp)
	}
	return tmp
}

func (g *generator) emitUserFuncCall(b *strings.Builder, ex *ir.CallExpr, ct *sema.CallTarget) string {
	fi := ct.FuncInst
	var args []string
	isVar := fi.Decl != nil && len(fi.Decl.Params) > 0 && fi.Decl.Params[len(fi.Decl.Params)-1].IsVariadic && len(fi.Params) > 0
	varIdx := len(fi.Params) - 1
	isSpread := false
	if isVar && len(ex.Args) == varIdx+1 {
		if at := ex.Args[varIdx].Type(); at != nil && at.Kind == sema.View && fi.Params[varIdx].Type != nil &&
			fi.Params[varIdx].Type.Kind == sema.View && at.Elem != nil && fi.Params[varIdx].Type.Elem != nil &&
			at.Elem.Canonical() == fi.Params[varIdx].Type.Elem.Canonical() {
			isSpread = true
		}
	}
	if isVar && !isSpread {
		for i := 0; i < varIdx && i < len(ex.Args); i++ {
			ac := g.emitExprC(b, ex.Args[i], fi.Params[i].Type)
			args = append(args, g.wrapNullableIfNeeded(ac, ex.Args[i].Type(), fi.Params[i].Type))
		}
		vt := fi.Params[varIdx].Type
		elemT := vt.Elem
		vArgs := ex.Args[varIdx:]
		if len(vArgs) == 0 {
			args = append(args, fmt.Sprintf("((%s){ .data = NULL, .len = 0u })", g.cType(vt)))
		} else {
			var vals []string
			for _, a := range vArgs {
				ac := g.emitExprC(b, a, elemT)
				vals = append(vals, g.wrapNullableIfNeeded(ac, a.Type(), elemT))
			}
			arrTmp := g.nextTmp("VARGS")
			g.line(b, "%s %s[%d] = { %s };", g.cType(elemT), arrTmp, len(vals), strings.Join(vals, ", "))
			if elemT != nil && elemT.ContainsSecret() {
				g.registerCleanup(b, sema.MakeArray(elemT, uint64(len(vals))), arrTmp)
			}
			args = append(args, fmt.Sprintf("((%s){ .data = %s, .len = %du })", g.cType(vt), arrTmp, len(vals)))
		}
	} else {
		for i, a := range ex.Args {
			var pHint *sema.Type
			if i < len(fi.Params) {
				pHint = fi.Params[i].Type
			}
			ac := g.emitExprC(b, a, pHint)
			args = append(args, g.wrapNullableIfNeeded(ac, a.Type(), pHint))
		}
	}
	disarm := !(g.curFn != nil && g.curFn.Name == "main" && fi.IsService)
	scrub := !g.callerIsSecret() && fi.HasSecret && fi.Name != "main"
	return g.emitCallWithSecretScrub(b, ex, fi.CName, args, fi.Returns, disarm, scrub)
}

func (g *generator) emitHardenedOptRecv(b *strings.Builder, base ir.Expr, recvT *sema.Type, recv, pfx string) string {
	tmp := g.nextTmp(pfx)
	if isExprLvalue(base) {
		g.line(b, "%s *%s = &(%s);", g.cType(recvT), tmp, recv)
		g.line(b, "if (KARSIS_UNLIKELY(%s->valid != 1u)) KARSIS_FAULT_UNWIND();", tmp)
		return tmp + "->value"
	}
	g.line(b, "%s %s = %s;", g.cType(recvT), tmp, recv)
	g.line(b, "if (KARSIS_UNLIKELY(%s.valid != 1u)) KARSIS_FAULT_UNWIND();", tmp)
	return tmp + ".value"
}

func (g *generator) emitMethodCall(b *strings.Builder, ex *ir.CallExpr, ct *sema.CallTarget) string {
	mi := ct.MethodInst
	me := ex.Callee.(*ir.MemberExpr)
	recv := g.emitExprC(b, me.Base, nil)
	recvT := me.Base.Type()
	if id, ok := me.Base.(*ir.IdentExpr); ok {
		if vt, ok := g.varTypes[id.Name]; ok && vt != nil {
			recvT = vt
		}
	}
	if recvT.Kind == sema.Nullable {
		if g.opts.Hardened {
			recv = "&" + g.emitHardenedOptRecv(b, me.Base, recvT, recv, "OPT")
		} else {
			recv = "&" + recv + ".value"
		}
	} else if recvT.Kind != sema.Pointer {
		if id, ok := me.Base.(*ir.IdentExpr); ok && id.Name == "this" {
			recv = "self"
		} else if isSliceLvalue(me.Base) {
			recv = "&" + recv
		} else {
			rtmp := g.nextTmp("RECV")
			g.line(b, "%s %s = %s;", g.cType(recvT), rtmp, recv)
			recv = "&" + rtmp
		}
	}
	args := []string{recv}
	for i, a := range ex.Args {
		ac := g.emitExprC(b, a, mi.Params[i].Type)
		args = append(args, g.wrapNullableIfNeeded(ac, a.Type(), mi.Params[i].Type))
	}
	scrub := !g.callerIsSecret() && methodTouchesSecret(mi)
	return g.emitCallWithSecretScrub(b, ex, mi.CName, args, mi.Returns, true, scrub)
}

func (g *generator) emitBuiltinMethodCall(b *strings.Builder, ex *ir.CallExpr, ct *sema.CallTarget) string {
	me := ex.Callee.(*ir.MemberExpr)
	recv := g.emitExprC(b, me.Base, nil)
	recvT := me.Base.Type()
	if recvT != nil && recvT.Kind == sema.Pointer && recvT.Elem != nil && (recvT.Elem.Kind == sema.Vec || recvT.Elem.Kind == sema.Slot) {
		recv = "(*(" + recv + "))"
		recvT = recvT.Elem
	}
	prefix := "KARSIS_" + recvT.Canonical()
	if f, ok := builtinRecvFmt[ct.MethodName]; ok {
		return fmt.Sprintf(f, recv)
	}
	if f, ok := builtinPrefix0[ct.MethodName]; ok {
		return fmt.Sprintf(f, prefix, recv)
	}
	if f, ok := builtinPrefix1[ct.MethodName]; ok {
		var hint *sema.Type
		switch ct.MethodName {
		case "vec.push", "slot.insert":
			hint = recvT.Elem
		case "vec.get", "vec.tryGet", "vec.reserve":
			hint = sema.TSizeT
		default:
			hint = sema.TSlotHandle
		}
		return fmt.Sprintf(f, prefix, recv, g.emitExprC(b, ex.Args[0], hint))
	}
	switch ct.MethodName {
	case "stream.isClosed":
		return fmt.Sprintf("__atomic_load_n(&(%s->read_closed), __ATOMIC_ACQUIRE)", recv)
	case "vec.set":
		return fmt.Sprintf("%s_set(&%s, %s, %s)", prefix, recv, g.emitExprC(b, ex.Args[0], sema.TSizeT), g.emitExprC(b, ex.Args[1], recvT.Elem))
	case "slot.set":
		return fmt.Sprintf("%s_set(&%s, %s, %s)", prefix, recv, g.emitExprC(b, ex.Args[0], sema.TSlotHandle), g.emitExprC(b, ex.Args[1], recvT.Elem))
	case "time.Duration.to":
		ns := int64(1)
		if ex.HasTimeUnit {
			ns = ex.TimeUnitNanos
		}
		return fmt.Sprintf("((uint64_t)((%s) / %dULL))", recv, ns)
	case "time.Instant.elapsed":
		tn, ts := g.nextTmp("TN"), g.nextTmp("TS")
		g.line(b, "uint64_t %s = KARSIS_STD_time_now(); uint64_t %s = (uint64_t)(%s);", tn, ts, recv)
		return fmt.Sprintf("((%s >= %s) ? (%s - %s) : 0ULL)", tn, ts, tn, ts)
	case "time.Deadline.expired":
		tn, td := g.nextTmp("TN"), g.nextTmp("TD")
		g.line(b, "uint64_t %s = KARSIS_STD_time_now(); uint64_t %s = (%s).deadline_ns;", tn, td, recv)
		return fmt.Sprintf("((uint8_t)((%s != 0ULL && %s >= %s) ? 1u : 0u))", td, tn, td)
	case "time.Cancel.cancelled":
		tc := g.nextTmp("TC")
		g.line(b, "KARSIS_TIME_CANCEL %s = (%s);", tc, recv)
		return fmt.Sprintf("((uint8_t)((%s.flag != NULL && __atomic_load_n(&(%s.flag->v), __ATOMIC_SEQ_CST)) ? 1u : 0u))", tc, tc)
	case "time.Cancel.expired":
		tn, td := g.nextTmp("TN"), g.nextTmp("TD")
		g.line(b, "uint64_t %s = KARSIS_STD_time_now(); uint64_t %s = (%s).deadline.deadline_ns;", tn, td, recv)
		return fmt.Sprintf("((uint8_t)((%s != 0ULL && %s >= %s) ? 1u : 0u))", td, tn, td)
	case "time.Cancel.done":
		tc, tn, td := g.nextTmp("TC"), g.nextTmp("TN"), g.nextTmp("TD")
		g.line(b, "KARSIS_TIME_CANCEL %s = (%s); uint64_t %s = KARSIS_STD_time_now(); uint64_t %s = %s.deadline.deadline_ns;", tc, recv, tn, td, tc)
		return fmt.Sprintf("((uint8_t)(((%s.flag != NULL && __atomic_load_n(&(%s.flag->v), __ATOMIC_SEQ_CST)) || (%s != 0ULL && %s >= %s)) ? 1u : 0u))", tc, tc, td, tn, td)
	case "atomic.Bool.load":
		return fmt.Sprintf("((uint8_t)(__atomic_load_n(&((%s).v), __ATOMIC_SEQ_CST) ? 1u : 0u))", recv)
	case "atomic.Bool.store":
		return fmt.Sprintf("__atomic_store_n(&((%s).v), (uint8_t)((%s) ? 1u : 0u), __ATOMIC_SEQ_CST)", recv, g.emitExprC(b, ex.Args[0], sema.TBool))
	case "atomic.Bool.swap":
		return fmt.Sprintf("((uint8_t)(__atomic_exchange_n(&((%s).v), (uint8_t)((%s) ? 1u : 0u), __ATOMIC_SEQ_CST) ? 1u : 0u))", recv, g.emitExprC(b, ex.Args[0], sema.TBool))
	case "net.TcpConn.setTimeout":
		if recvT != nil && recvT.Kind == sema.Nullable {
			if g.opts.Hardened {
				recv = g.emitHardenedOptRecv(b, me.Base, recvT, recv, "NR")
			} else {
				recv += ".value"
			}
		}
		return fmt.Sprintf("KARSIS_STD_net_conn_setTimeout(&%s, (uint64_t)(%s))", recv, g.emitExprC(b, ex.Args[0], sema.TUI64))
	case "net.TcpConn.close", "net.TcpConn.shutdownWrite", "net.TcpListener.close", "net.UdpSocket.close",
		"fs.File.flush", "fs.File.close", "fs.Dir.close":
		if recvT != nil && recvT.Kind == sema.Nullable {
			if g.opts.Hardened {
				recv = g.emitHardenedOptRecv(b, me.Base, recvT, recv, "NR")
			} else {
				recv += ".value"
			}
		}
		return fmt.Sprintf("%s(&%s)", nullableRecvMethods[ct.MethodName], recv)
	case "conv.StrBuf.reset", "conv.StrBuf.str", "conv.StrBuf.ch", "conv.StrBuf.fmt", "conv.StrBuf.fmtRadix", "conv.StrBuf.fmtFloat":
		sbTmp := g.nextTmp("SB")
		g.line(b, "%s *%s = &(%s);", g.cType(recvT), sbTmp, recv)
		switch ct.MethodName {
		case "conv.StrBuf.reset":
			return fmt.Sprintf("karsis_strbuf_reset(&%s->count, &%s->code)", sbTmp, sbTmp)
		case "conv.StrBuf.str":
			return fmt.Sprintf("karsis_strbuf_str(%s->data.data, %du, &%s->count, &%s->code, %s)", sbTmp, recvT.Len, sbTmp, sbTmp, g.emitExprC(b, ex.Args[0], sema.MakeView(sema.TChar, true)))
		case "conv.StrBuf.ch":
			return fmt.Sprintf("karsis_strbuf_ch(%s->data.data, %du, &%s->count, &%s->code, (uint8_t)(%s))", sbTmp, recvT.Len, sbTmp, sbTmp, g.emitExprC(b, ex.Args[0], sema.TChar))
		case "conv.StrBuf.fmt":
			vt := ct.TypeArgs[0].Type
			vC := g.emitExprC(b, ex.Args[0], vt)
			if vt.Kind == sema.Bool {
				return fmt.Sprintf("karsis_strbuf_fmt_bool(%s->data.data, %du, &%s->count, &%s->code, (uint8_t)(%s))", sbTmp, recvT.Len, sbTmp, sbTmp, vC)
			} else if vt.IsUnsignedInt() {
				return fmt.Sprintf("karsis_strbuf_fmt_u64(%s->data.data, %du, &%s->count, &%s->code, (uint64_t)(%s))", sbTmp, recvT.Len, sbTmp, sbTmp, vC)
			}
			return fmt.Sprintf("karsis_strbuf_fmt_i64(%s->data.data, %du, &%s->count, &%s->code, (int64_t)(%s))", sbTmp, recvT.Len, sbTmp, sbTmp, vC)
		case "conv.StrBuf.fmtRadix":
			return fmt.Sprintf("karsis_strbuf_fmtRadix(%s->data.data, %du, &%s->count, &%s->code, (uint64_t)(%s), (uint8_t)(%s))", sbTmp, recvT.Len, sbTmp, sbTmp,
				g.emitExprC(b, ex.Args[0], sema.TUI64), g.emitExprC(b, ex.Args[1], sema.TUI8))
		case "conv.StrBuf.fmtFloat":
			return fmt.Sprintf("karsis_strbuf_fmtFloat(%s->data.data, %du, &%s->count, &%s->code, (double)(%s), (uint8_t)(%s))", sbTmp, recvT.Len, sbTmp, sbTmp,
				g.emitExprC(b, ex.Args[0], nil), g.emitExprC(b, ex.Args[1], sema.TUI8))
		}
	case "metal.PhysAddr.toPageFrame":
		optC := g.cType(ex.Type())
		return fmt.Sprintf("((((%s).raw %% KARSIS_METAL_PAGE_SIZE) == 0) ? (%s){ %s, 1 } : (%s){ {0}, 0 })", recv, optC, recv, optC)
	}
	return "0"
}

func (g *generator) emitStdFuncCall(b *strings.Builder, ex *ir.CallExpr, ct *sema.CallTarget) string {
	pkg, name := ex.StdPkg, ex.StdName
	switch pkg {
	case "fs":
		if name == "readStream" {
			return g.emitReadStreamCall(b, ex, ct, pkg)
		}
		return g.emitStdFsCall(b, ex, name)
	case "net":
		if name == "ipv4" {
			return fmt.Sprintf("KARSIS_STD_net_ipv4((uint8_t)(%s), (uint8_t)(%s), (uint8_t)(%s), (uint8_t)(%s))",
				g.emitExprC(b, ex.Args[0], sema.TUI8),
				g.emitExprC(b, ex.Args[1], sema.TUI8),
				g.emitExprC(b, ex.Args[2], sema.TUI8),
				g.emitExprC(b, ex.Args[3], sema.TUI8))
		}
		if name == "ipv6" {
			arrT := sema.MakeArray(sema.TUI8, 16)
			return fmt.Sprintf("KARSIS_STD_net_ipv6(%s)", g.emitExprC(b, ex.Args[0], arrT))
		}
		if name == "readStream" {
			return g.emitReadStreamCall(b, ex, ct, pkg)
		}
	case "io":
		return g.emitStdIOCall(b, ex, ct, name)
	case "os":
		return g.emitStdOSCall(b, ex, ct, name)
	case "metal":
		return g.emitStdMetalCall(b, ex, name)
	case "binary", "slice":
		return g.emitStdSliceCall(b, ex, ct, name)
	case "time":
		return g.emitStdTimeCall(b, ex, name)
	case "math":
		return g.emitStdMathCall(b, ex, ct, name)
	case "ct":
		return g.emitStdCtCall(b, ex, ct, name)
	}
	return "0"
}

func (g *generator) emitReadStreamCall(b *strings.Builder, ex *ir.CallExpr, ct *sema.CallTarget, pkg string) string {
	n := ct.TypeArgs[0].IntVal.Uint64()
	chT := ex.Type()
	chType := "KARSIS_" + chT.Canonical()
	g.cType(chT) // ensure stream & chunk wrappers emitted
	if pkg == "io" {
		g.ensureReadStreamHelper("io", n, chType)
		return fmt.Sprintf("KARSIS_STD_io_readStream_%d()", n)
	}
	hC := g.emitExprC(b, ex.Args[0], nil)
	if pkg == "fs" {
		g.ensureReadStreamHelper("fs", n, chType)
		return fmt.Sprintf("KARSIS_STD_fs_readStream_%d(%s)", n, hC)
	}
	g.ensureReadStreamHelper("net", n, chType)
	return fmt.Sprintf("KARSIS_STD_net_readStream_%d(%s)", n, hC)
}

func (g *generator) emitStdFsCall(b *strings.Builder, ex *ir.CallExpr, name string) string {
	switch name {
	case "writeFile":
		return fmt.Sprintf("KARSIS_STD_fs_writeFile(%s, %s)",
			g.emitExprC(b, ex.Args[0], sema.MakeView(sema.TChar, true)),
			g.emitExprC(b, ex.Args[1], sema.MakeView(sema.TUI8, true)))
	case "remove":
		return fmt.Sprintf("KARSIS_STD_fs_remove(%s)", g.emitExprC(b, ex.Args[0], sema.MakeView(sema.TChar, true)))
	case "mkdir":
		return fmt.Sprintf("KARSIS_STD_fs_mkdir(%s)", g.emitExprC(b, ex.Args[0], sema.MakeView(sema.TChar, true)))
	case "rename":
		return fmt.Sprintf("KARSIS_STD_fs_rename(%s, %s)",
			g.emitExprC(b, ex.Args[0], sema.MakeView(sema.TChar, true)),
			g.emitExprC(b, ex.Args[1], sema.MakeView(sema.TChar, true)))
	}
	return "0"
}

func (g *generator) emitStdIOCall(b *strings.Builder, ex *ir.CallExpr, ct *sema.CallTarget, name string) string {
	switch name {
	case "print", "println", "eprint", "eprintln":
		argC := g.emitExprC(b, ex.Args[0], sema.MakeView(sema.TChar, true))
		return fmt.Sprintf("KARSIS_STD_io_%s(%s)", name, argC)
	case "flush":
		return "KARSIS_STD_io_flush()"
	case "readStream":
		return g.emitReadStreamCall(b, ex, ct, "io")
	case "parseStream":
		valT := ct.TypeArgs[0].Type
		n := ct.TypeArgs[1].IntVal.Uint64()
		inC := g.emitExprC(b, ex.Args[0], nil)
		delimC := g.emitExprC(b, ex.Args[1], sema.TChar)
		inT := ex.Args[0].Type()
		outT := ex.Type()
		inChType := "KARSIS_" + inT.Canonical()
		outChType := "KARSIS_" + outT.Canonical()
		g.cType(outT)
		g.ensureParseStreamHelper(valT, n, inChType, outChType)
		return g.emitCallWithStreamDisarm(b, ex, fmt.Sprintf("KARSIS_STD_io_parseStream_%s_%d(%s, (char)(%s))", valT.Canonical(), n, inC, delimC), ex.Args[:1])
	}
	return "0"
}

func (g *generator) emitStdOSCall(b *strings.Builder, ex *ir.CallExpr, ct *sema.CallTarget, name string) string {
	switch name {
	case "exit":
		return fmt.Sprintf("KARSIS_STD_os_exit(%s)", g.emitExprC(b, ex.Args[0], sema.TI32))
	case "argc":
		return "KARSIS_STD_os_argc()"
	case "randomBytes":
		bufC := g.emitExprC(b, ex.Args[0], nil)
		elemT := ct.TypeArgs[0].Type
		elemC := g.cType(elemT)
		tmp := g.nextTmp("RNDB")
		retT := g.nextTmp("RNDE")
		g.line(b, "int32_t %s = KARSIS_IO_ERR_OK; { %s %s = %s; if (%s.len > SIZE_MAX / sizeof(%s)) KARSIS_FAULT_UNWIND(); %s = KARSIS_STD_os_randomBytes(%s.data, %s.len * sizeof(%s)); }",
			retT, g.cType(ex.Args[0].Type()), tmp, bufC, tmp, elemC, retT, tmp, tmp, elemC)
		return retT
	case "chdir":
		return fmt.Sprintf("karsis_os_chdir(%s)", g.emitExprC(b, ex.Args[0], sema.MakeView(sema.TChar, true)))
	}
	return "0"
}

func (g *generator) emitStdMetalCall(b *strings.Builder, ex *ir.CallExpr, name string) string {
	if expr, ok := metalZeroArgFns[name]; ok {
		return expr
	}
	switch name {
	case "fence":
		kC := g.emitExprC(b, ex.Args[0], sema.TI32)
		return fmt.Sprintf("KARSIS_STD_metal_fence((int32_t)(%s))", kC)
	case "irqRestore":
		pC := g.emitExprC(b, ex.Args[0], sema.TBool)
		return fmt.Sprintf("KARSIS_STD_metal_irqRestore((uint8_t)(%s))", pC)
	case "tlbFlushPage":
		aC := g.emitExprC(b, ex.Args[0], nil)
		return fmt.Sprintf("KARSIS_STD_metal_tlbFlushPage(%s)", aC)
	case "tlbFlushAsid":
		aC := g.emitExprC(b, ex.Args[0], sema.TUI16)
		return fmt.Sprintf("KARSIS_STD_metal_tlbFlushAsid((uint16_t)(%s))", aC)
	case "physZeroPage":
		aC := g.emitExprC(b, ex.Args[0], nil)
		return fmt.Sprintf("KARSIS_WIPE_BYTES((void *)(uintptr_t)(%s).raw, KARSIS_METAL_PAGE_SIZE)", aC)
	}
	return "0"
}

func (g *generator) emitStdSliceCall(b *strings.Builder, ex *ir.CallExpr, ct *sema.CallTarget, name string) string {
	switch name {
	case "cstrLen":
		return fmt.Sprintf("KARSIS_STD_slice_cstrLen(%s)", g.emitExprC(b, ex.Args[0], sema.MakeView(sema.TChar, true)))
	case "swap":
		aC := g.emitExprC(b, ex.Args[0], nil)
		bC := g.emitExprC(b, ex.Args[1], nil)
		elemT := ct.TypeArgs[0].Type
		elemC := g.cType(elemT)
		tmp := g.nextTmp("SWP")
		pa := g.nextTmp("SWPA")
		pb := g.nextTmp("SWPB")
		if elemT != nil && elemT.ContainsSecret() {
			g.line(b, "{ volatile uint8_t *%s = (volatile uint8_t *)(%s); volatile uint8_t *%s = (volatile uint8_t *)(%s); for (size_t %s = 0; %s < sizeof(%s); %s++) { uint8_t KARSIS_SB = %s[%s]; %s[%s] = %s[%s]; %s[%s] = KARSIS_SB; KARSIS_WIPE_BYTES(&KARSIS_SB, sizeof(KARSIS_SB)); } __asm__ __volatile__(\"\" ::: \"memory\"); }", pa, aC, pb, bC, tmp, tmp, elemC, tmp, pa, tmp, pa, tmp, pb, tmp, pb, tmp)
		} else {
			g.line(b, "{ %s *%s = (%s); %s *%s = (%s); %s %s = *%s; *%s = *%s; *%s = %s; }", elemC, pa, aC, elemC, pb, bC, elemC, tmp, pa, pa, pb, pb, tmp)
		}
		return "0"
	case "fill":
		dC := g.emitExprC(b, ex.Args[0], nil)
		elemT := ct.TypeArgs[0].Type
		vC := g.emitExprC(b, ex.Args[1], elemT)
		td := g.nextTmp("FLD")
		tmp := g.nextTmp("FLV")
		if elemT != nil && elemT.ContainsSecret() {
			g.line(b, "{ %s %s = %s; %s %s = %s; const volatile uint8_t *KARSIS_FV = (const volatile uint8_t *)&%s; for (size_t KARSIS_FI = 0; KARSIS_FI < %s.len; KARSIS_FI++) { volatile uint8_t *KARSIS_FP = (volatile uint8_t *)(%s.data + KARSIS_FI); for (size_t KARSIS_FB = 0; KARSIS_FB < sizeof(%s); KARSIS_FB++) KARSIS_FP[KARSIS_FB] = KARSIS_FV[KARSIS_FB]; } __asm__ __volatile__(\"\" ::: \"memory\"); KARSIS_WIPE_BYTES(&%s, sizeof(%s)); }",
				g.cType(ex.Args[0].Type()), td, dC, g.cType(elemT), tmp, vC, tmp, td, td, g.cType(elemT), tmp, tmp)
		} else {
			g.line(b, "{ %s %s = %s; %s %s = %s; for (size_t KARSIS_FI = 0; KARSIS_FI < %s.len; KARSIS_FI++) %s.data[KARSIS_FI] = %s; }",
				g.cType(ex.Args[0].Type()), td, dC, g.cType(elemT), tmp, vC, td, td, tmp)
		}
		return "0"
	case "copy":
		imHint := sema.MakeView(ct.TypeArgs[0].Type, true)
		dC := g.emitExprC(b, ex.Args[0], nil)
		sC := g.emitExprC(b, ex.Args[1], imHint)
		elemT := ct.TypeArgs[0].Type
		sT := g.exprTypeOrStrHint(ex.Args[1], imHint)
		td, ts := g.nextTmp("SCD"), g.nextTmp("SCS")
		sec := 0
		if elemT != nil && elemT.ContainsSecret() {
			sec = 1
		}
		g.line(b, "{ %s %s = %s; %s %s = %s; karsis_slice_copy(%s.data, %s.len, %s.data, %s.len, sizeof(%s), %d); }",
			g.cType(ex.Args[0].Type()), td, dC, g.cType(sT), ts, sC, td, td, ts, ts, g.cType(elemT), sec)
		return "0"
	case "eq":
		imHint := sema.MakeView(ct.TypeArgs[0].Type, true)
		aC := g.emitExprC(b, ex.Args[0], imHint)
		bC := g.emitExprC(b, ex.Args[1], imHint)
		elemC := g.cType(ct.TypeArgs[0].Type)
		aT := g.exprTypeOrStrHint(ex.Args[0], imHint)
		bT := g.exprTypeOrStrHint(ex.Args[1], imHint)
		tmp := g.nextTmp("SEQ")
		ta := g.nextTmp("SEA")
		tb := g.nextTmp("SEB")
		g.line(b, "uint8_t %s = 0u; { %s %s = %s; %s %s = %s; %s = (%s.len == %s.len && (%s.len == 0 || memcmp(%s.data, %s.data, %s.len * sizeof(%s)) == 0)) ? 1u : 0u; }",
			tmp, g.cType(aT), ta, aC, g.cType(bT), tb, bC, tmp, ta, tb, ta, ta, tb, ta, elemC)
		return tmp
	case "find":
		sC := g.emitExprC(b, ex.Args[0], nil)
		elemT := ct.TypeArgs[0].Type
		vC := g.emitExprC(b, ex.Args[1], elemT)
		optT := sema.MakeNullable(sema.TSizeT)
		g.ensureOptWrapper(optT)
		tmp := g.nextTmp("SFND")
		ts := g.nextTmp("FS")
		tv := g.nextTmp("FV")
		sT := ex.Args[0].Type()
		if elemT != nil && elemT.Kind == sema.Bitset && elemT.Len > 64 {
			g.line(b, "%s %s = {0}; { %s %s = %s; %s %s = %s; for (size_t KARSIS_SI = 0; KARSIS_SI < %s.len; KARSIS_SI++) { if (memcmp(&%s.data[KARSIS_SI], &%s, sizeof(%s)) == 0) { %s.value = KARSIS_SI; %s.valid = 1u; break; } } }", g.cType(optT), tmp, g.cType(sT), ts, sC, g.cType(elemT), tv, vC, ts, ts, tv, g.cType(elemT), tmp, tmp)
		} else {
			g.line(b, "%s %s = {0}; { %s %s = %s; %s %s = %s; for (size_t KARSIS_SI = 0; KARSIS_SI < %s.len; KARSIS_SI++) { if (%s.data[KARSIS_SI] == %s) { %s.value = KARSIS_SI; %s.valid = 1u; break; } } }", g.cType(optT), tmp, g.cType(sT), ts, sC, g.cType(elemT), tv, vC, ts, ts, tv, tmp, tmp)
		}
		return tmp
	case "toBytes":
		dC := g.emitExprC(b, ex.Args[0], nil)
		elemT := ct.TypeArgs[1].Type
		vC := g.emitExprC(b, ex.Args[1], elemT)
		elemC := g.cType(elemT)
		td := g.nextTmp("TBD")
		dT := ex.Args[0].Type()
		if ex.IsBigEndian {
			g.line(b, "{ %s %s = %s; %s KARSIS_TBV = %s; size_t KARSIS_TBN = sizeof(%s); if (%s.len < KARSIS_TBN) KARSIS_FAULT_UNWIND(); const uint8_t *KARSIS_TBP = (const uint8_t *)&KARSIS_TBV; for (size_t KARSIS_TBI = 0; KARSIS_TBI < KARSIS_TBN; KARSIS_TBI++) %s.data[KARSIS_TBI] = KARSIS_TBP[KARSIS_TBN - 1u - KARSIS_TBI]; }", g.cType(dT), td, dC, elemC, vC, elemC, td, td)
		} else {
			g.line(b, "{ %s %s = %s; %s KARSIS_TBV = %s; size_t KARSIS_TBN = sizeof(%s); if (%s.len < KARSIS_TBN) KARSIS_FAULT_UNWIND(); memcpy(%s.data, &KARSIS_TBV, KARSIS_TBN); }", g.cType(dT), td, dC, elemC, vC, elemC, td, td)
		}
		return "0"
	case "fromBytes":
		sC := g.emitExprC(b, ex.Args[0], nil)
		elemT := ct.TypeArgs[0].Type
		elemC := g.cType(elemT)
		tmp := g.nextTmp("FB")
		ts := g.nextTmp("FBS")
		sT := ex.Args[0].Type()
		if ex.IsBigEndian {
			g.line(b, "%s %s = (%s)0; { %s %s = %s; size_t KARSIS_FBN = sizeof(%s); if (%s.len < KARSIS_FBN) KARSIS_FAULT_UNWIND(); uint8_t *KARSIS_FBP = (uint8_t *)&%s; for (size_t KARSIS_FBI = 0; KARSIS_FBI < KARSIS_FBN; KARSIS_FBI++) KARSIS_FBP[KARSIS_FBN - 1u - KARSIS_FBI] = %s.data[KARSIS_FBI]; }", elemC, tmp, elemC, g.cType(sT), ts, sC, elemC, ts, tmp, ts)
		} else {
			g.line(b, "%s %s = (%s)0; { %s %s = %s; size_t KARSIS_FBN = sizeof(%s); if (%s.len < KARSIS_FBN) KARSIS_FAULT_UNWIND(); memcpy(&%s, %s.data, KARSIS_FBN); }", elemC, tmp, elemC, g.cType(sT), ts, sC, elemC, ts, tmp, ts)
		}
		return tmp
	case "startsWith", "endsWith":
		imHint := sema.MakeView(ct.TypeArgs[0].Type, true)
		aC := g.emitExprC(b, ex.Args[0], imHint)
		pC := g.emitExprC(b, ex.Args[1], imHint)
		aT := g.exprTypeOrStrHint(ex.Args[0], imHint)
		pT := g.exprTypeOrStrHint(ex.Args[1], imHint)
		elemC := g.cType(ct.TypeArgs[0].Type)
		prefix, aPrefix, pPrefix := "SSW", "SWA", "SWP"
		if name == "endsWith" {
			prefix, aPrefix, pPrefix = "SEW", "EWA", "EWP"
		}
		tmp := g.nextTmp(prefix)
		ta := g.nextTmp(aPrefix)
		tp := g.nextTmp(pPrefix)
		hayPtr := ta + ".data"
		if name == "endsWith" {
			hayPtr = fmt.Sprintf("%s.data + (%s.len - %s.len)", ta, ta, tp)
		}
		g.line(b, "uint8_t %s = 0u; { %s %s = %s; %s %s = %s; %s = (%s.len <= %s.len && (%s.len == 0 || memcmp(%s, %s.data, %s.len * sizeof(%s)) == 0)) ? 1u : 0u; }",
			tmp, g.cType(aT), ta, aC, g.cType(pT), tp, pC, tmp, tp, ta, tp, hayPtr, tp, tp, elemC)
		return tmp
	case "shiftLeft":
		dC := g.emitExprC(b, ex.Args[0], nil)
		kC := g.emitExprC(b, ex.Args[1], sema.TSizeT)
		elemT := ct.TypeArgs[0].Type
		td := g.nextTmp("SHD")
		sec := 0
		if elemT != nil && elemT.ContainsSecret() {
			sec = 1
		}
		g.line(b, "{ %s %s = %s; karsis_slice_shift_left(%s.data, %s.len, (size_t)(%s), sizeof(%s), %d); }",
			g.cType(ex.Args[0].Type()), td, dC, td, td, kC, g.cType(elemT), sec)
		return "0"
	case "findSub":
		imHint := sema.MakeView(ct.TypeArgs[0].Type, true)
		hC := g.emitExprC(b, ex.Args[0], imHint)
		nC := g.emitExprC(b, ex.Args[1], imHint)
		hT := g.exprTypeOrStrHint(ex.Args[0], imHint)
		nT := g.exprTypeOrStrHint(ex.Args[1], imHint)
		optT := sema.MakeNullable(sema.TSizeT)
		g.ensureOptWrapper(optT)
		tmp, th, tn := g.nextTmp("SFNDS"), g.nextTmp("FSH"), g.nextTmp("FSN")
		g.line(b, "%s %s = {0}; { %s %s = %s; %s %s = %s; %s.valid = karsis_slice_find_sub(%s.data, %s.len, %s.data, %s.len, sizeof(%s), &%s.value); }",
			g.cType(optT), tmp, g.cType(hT), th, hC, g.cType(nT), tn, nC, tmp, th, th, tn, tn, g.cType(ct.TypeArgs[0].Type), tmp)
		return tmp
	}
	return "0"
}

func (g *generator) emitStdTimeCall(b *strings.Builder, ex *ir.CallExpr, name string) string {
	switch name {
	case "unixNow":
		return "KARSIS_STD_time_unixNow()"
	case "utcNow":
		return "KARSIS_STD_time_toUTC(KARSIS_STD_time_unixNow())"
	case "now":
		return "KARSIS_STD_time_now()"
	case "noDeadline":
		return "((KARSIS_TIME_DEADLINE){ 0ULL })"
	case "cancelNone":
		return "((KARSIS_TIME_CANCEL){ { 0ULL }, NULL })"
	case "cancelWithDeadline":
		dlC := g.emitExprC(b, ex.Args[0], nil)
		return fmt.Sprintf("((KARSIS_TIME_CANCEL){ %s, NULL })", dlC)
	case "cancelWithFlag":
		dlC := g.emitExprC(b, ex.Args[0], nil)
		flC := g.emitExprC(b, ex.Args[1], nil)
		return fmt.Sprintf("((KARSIS_TIME_CANCEL){ %s, (%s) })", dlC, flC)
	case "after":
		durC := g.emitExprC(b, ex.Args[0], sema.TUI64)
		tn := g.nextTmp("TN")
		td := g.nextTmp("TD")
		g.line(b, "uint64_t %s = KARSIS_STD_time_now(); uint64_t %s = (uint64_t)(%s);", tn, td, durC)
		return fmt.Sprintf("((KARSIS_TIME_DEADLINE){ (%s > UINT64_MAX - %s) ? UINT64_MAX : (%s + %s) })", td, tn, tn, td)
	case "from":
		valC := g.emitExprC(b, ex.Args[0], sema.TUI64)
		ns := int64(1)
		if ex.HasTimeUnit {
			ns = ex.TimeUnitNanos
		}
		return fmt.Sprintf("((uint64_t)((%s) * %dULL))", valC, ns)
	case "ns":
		return fmt.Sprintf("((uint64_t)(%s))", g.emitExprC(b, ex.Args[0], sema.TUI64))
	case "us":
		return fmt.Sprintf("((uint64_t)((%s) * 1000ULL))", g.emitExprC(b, ex.Args[0], sema.TUI64))
	case "ms":
		return fmt.Sprintf("((uint64_t)((%s) * 1000000ULL))", g.emitExprC(b, ex.Args[0], sema.TUI64))
	case "sec":
		return fmt.Sprintf("((uint64_t)((%s) * 1000000000ULL))", g.emitExprC(b, ex.Args[0], sema.TUI64))
	case "sleep":
		return fmt.Sprintf("KARSIS_STD_time_sleep(%s)", g.emitExprC(b, ex.Args[0], sema.TUI64))
	}
	return "0"
}

func (g *generator) emitStdMathCall(b *strings.Builder, ex *ir.CallExpr, ct *sema.CallTarget, name string) string {
	if fn, ok := mathFloatPreds[name]; ok {
		return fmt.Sprintf("((uint8_t)(%s((double)(%s)) ? 1u : 0u))", fn, g.emitExprC(b, ex.Args[0], nil))
	}
	if fn, ok := mathFloat1[name]; ok {
		aC := g.emitExprC(b, ex.Args[0], nil)
		ft := ct.TypeArgs[0].Type
		if ft != nil && ft.Kind == sema.Float {
			return fmt.Sprintf("((%s)%sf((float)(%s)))", g.cType(ft), fn, aC)
		}
		return fmt.Sprintf("((%s)%s((double)(%s)))", g.cType(ft), fn, aC)
	}
	if mathFloat2[name] {
		aC := g.emitExprC(b, ex.Args[0], nil)
		bC := g.emitExprC(b, ex.Args[1], nil)
		ft := ct.TypeArgs[0].Type
		if ft != nil && ft.Kind == sema.Float {
			return fmt.Sprintf("((%s)%sf((float)(%s), (float)(%s)))", g.cType(ft), name, aC, bC)
		}
		return fmt.Sprintf("((%s)%s((double)(%s), (double)(%s)))", g.cType(ft), name, aC, bC)
	}
	switch name {
	case "abs":
		t := ct.TypeArgs[0].Type
		tC := g.cType(t)
		aC := g.emitExprC(b, ex.Args[0], t)
		if t != nil && t.IsFloat() {
			if t.Kind == sema.Float {
				return fmt.Sprintf("((%s)fabsf((float)(%s)))", tC, aC)
			}
			return fmt.Sprintf("((%s)fabs((double)(%s)))", tC, aC)
		}
		tmp := g.nextTmp("ABSI")
		g.line(b, "%s %s = %s;", tC, tmp, aC)
		if t.IsUnsignedInt() {
			return tmp
		}
		minExpr := "INT64_MIN"
		switch t.Kind {
		case sema.I8:
			minExpr = "INT8_MIN"
		case sema.I16:
			minExpr = "INT16_MIN"
		case sema.I32:
			minExpr = "INT32_MIN"
		}
		g.line(b, "if (%s == %s) KARSIS_FAULT_UNWIND();", tmp, minExpr)
		return fmt.Sprintf("((%s < 0) ? ((%s)(-%s)) : %s)", tmp, tC, tmp, tmp)
	case "min", "max":
		t := ct.TypeArgs[0].Type
		tC := g.cType(t)
		aC := g.emitExprC(b, ex.Args[0], t)
		bC := g.emitExprC(b, ex.Args[1], t)
		if t != nil && t.IsFloat() {
			fn := "fmin"
			if name == "max" {
				fn = "fmax"
			}
			if t.Kind == sema.Float {
				return fmt.Sprintf("((%s)%sf((float)(%s), (float)(%s)))", tC, fn, aC, bC)
			}
			return fmt.Sprintf("((%s)%s((double)(%s), (double)(%s)))", tC, fn, aC, bC)
		}
		pfx, cmp := "MIN", "<"
		if name == "max" {
			pfx, cmp = "MAX", ">"
		}
		ta := g.nextTmp(pfx + "A")
		tb := g.nextTmp(pfx + "B")
		g.line(b, "%s %s = %s; %s %s = %s;", tC, ta, aC, tC, tb, bC)
		return fmt.Sprintf("((%s %s %s) ? %s : %s)", ta, cmp, tb, ta, tb)
	case "clamp":
		t := ct.TypeArgs[0].Type
		xC := g.emitExprC(b, ex.Args[0], t)
		loC := g.emitExprC(b, ex.Args[1], t)
		hiC := g.emitExprC(b, ex.Args[2], t)
		if t != nil && t.IsFloat() {
			tx := g.nextTmp("FCLX")
			tl := g.nextTmp("FCLL")
			th := g.nextTmp("FCLH")
			g.line(b, "double %s = (double)(%s), %s = (double)(%s), %s = (double)(%s);", tx, xC, tl, loC, th, hiC)
			return fmt.Sprintf("((%s)((isnan(%s) || isnan(%s) || isnan(%s) || %s > %s) ? (double)NAN : ((%s < %s) ? %s : ((%s > %s) ? %s : %s))))",
				g.cType(t), tx, tl, th, tl, th, tx, tl, tl, tx, th, th, tx)
		}
		tx := g.nextTmp("CLX")
		tl := g.nextTmp("CLL")
		th := g.nextTmp("CLH")
		tC := g.cType(t)
		g.line(b, "%s %s = %s; %s %s = %s; %s %s = %s;", tC, tx, xC, tC, tl, loC, tC, th, hiC)
		return fmt.Sprintf("((%s < %s) ? %s : ((%s > %s) ? %s : %s))", tx, tl, tl, tx, th, th, tx)
	case "clampToI32":
		xC := g.emitExprC(b, ex.Args[0], nil)
		loC := g.emitExprC(b, ex.Args[1], sema.TI32)
		hiC := g.emitExprC(b, ex.Args[2], sema.TI32)
		tx := g.nextTmp("C32X")
		tl := g.nextTmp("C32L")
		th := g.nextTmp("C32H")
		g.line(b, "double %s = (double)(%s); int32_t %s = (int32_t)(%s); int32_t %s = (int32_t)(%s);", tx, xC, tl, loC, th, hiC)
		return fmt.Sprintf("((isnan(%s) || %s <= (double)%s) ? %s : ((%s >= (double)%s) ? %s : (int32_t)%s))",
			tx, tx, tl, tl, tx, th, th, tx)
	}
	return "0"
}

func (g *generator) emitStdCtCall(b *strings.Builder, ex *ir.CallExpr, ct *sema.CallTarget, name string) string {
	if op, ok := ctBinOps[name]; ok {
		dstT := ct.TypeArgs[0].Type
		barrier, cast := ctBarrierAndCast(dstT)
		aC := g.emitExprC(b, ex.Args[0], dstT)
		bC := g.emitExprC(b, ex.Args[1], dstT)
		return fmt.Sprintf("((%s)%s(%s((%s)(%s)) %s %s((%s)(%s))))", g.cType(dstT), barrier, barrier, cast, aC, op, barrier, cast, bC)
	}
	switch name {
	case "select":
		cC := g.emitExprC(b, ex.Args[0], sema.MakeSecret(sema.TBool))
		aC := g.emitExprC(b, ex.Args[1], nil)
		bC := g.emitExprC(b, ex.Args[2], nil)
		return fmt.Sprintf("((%s)KARSIS_CT_SELECT_U64((uint8_t)(%s), (uint64_t)(%s), (uint64_t)(%s)))", g.cType(ct.TypeArgs[0].Type), cC, aC, bC)
	case "maskToBitset":
		n := ct.TypeArgs[0].IntVal.Uint64()
		srcT := ct.TypeArgs[1].Type
		aC := g.emitExprC(b, ex.Args[0], sema.MakeSecret(srcT))
		resT := ex.Type()
		resC := g.cType(resT)
		if n > 64 {
			tmp := g.nextTmp("MBS")
			g.line(b, "%s %s = KARSIS_ZERO_DECL; { uint64_t %s_v = KARSIS_SECRET_BARRIER_U64((uint64_t)(%s)); memcpy(%s.bytes, &%s_v, sizeof(%s_v)); KARSIS_WIPE_BYTES(&%s_v, sizeof(%s_v)); }", resC, tmp, tmp, aC, tmp, tmp, tmp, tmp, tmp)
			if resT != nil && resT.IsSecret {
				g.registerCleanup(b, resT, tmp)
			}
			return tmp
		}
		maskExpr := "UINT64_MAX"
		if n < 64 {
			maskExpr = fmt.Sprintf("((1ULL << %du) - 1ULL)", n)
		}
		if n <= 32 {
			return fmt.Sprintf("((%s)(KARSIS_SECRET_BARRIER_U32((uint32_t)(%s)) & (uint32_t)(%s)))", resC, aC, maskExpr)
		}
		return fmt.Sprintf("((%s)(KARSIS_SECRET_BARRIER_U64((uint64_t)(%s)) & %s))", resC, aC, maskExpr)
	case "not":
		dstT := ct.TypeArgs[0].Type
		barrier, cast := ctBarrierAndCast(dstT)
		aC := g.emitExprC(b, ex.Args[0], dstT)
		return fmt.Sprintf("((%s)%s(~(%s((%s)(%s)))))", g.cType(dstT), barrier, barrier, cast, aC)
	case "shl", "shr":
		dstT := ct.TypeArgs[0].Type
		bw := ctBitWidth(dstT)
		fn := "KARSIS_CT_SHL_U64"
		if name == "shr" {
			fn = "KARSIS_CT_SHR_U64"
		}
		aC := g.emitExprC(b, ex.Args[0], dstT)
		kC := g.emitExprC(b, ex.Args[1], sema.TUI8)
		aCast := fmt.Sprintf("(uint64_t)(%s)", aC)
		if name == "shr" && dstT != nil && dstT.IsSignedInt() && bw < 64 {
			aCast = fmt.Sprintf("(uint64_t)(uint%d_t)(%s)", bw, aC)
		}
		return fmt.Sprintf("((%s)KARSIS_SECRET_BARRIER_U64(%s(KARSIS_SECRET_BARRIER_U64(%s), (uint8_t)(KARSIS_SECRET_BARRIER_U64((uint64_t)(%s)) & %du))))",
			g.cType(dstT), fn, aCast, kC, bw-1)
	case "rotl", "rotr":
		dstT := ct.TypeArgs[0].Type
		bw := ctBitWidth(dstT)
		mask := bw - 1
		barrier, cast := ctBarrierAndCast(dstT)
		aC := g.emitExprC(b, ex.Args[0], dstT)
		kC := g.emitExprC(b, ex.Args[1], sema.TUI8)
		tx, tk, res := g.nextTmp("ROTX"), g.nextTmp("ROTK"), g.nextTmp("ROT")
		g.line(b, "%s %s = %s((%s)(%s)); %s %s = %s((%s)(%s)) & %du;", cast, tx, barrier, cast, aC, cast, tk, barrier, cast, kC, mask)
		if name == "rotl" {
			g.line(b, "%s %s = (%s)%s((%s << %s) | (%s >> ((%du - %s) & %du)));", g.cType(dstT), res, g.cType(dstT), barrier, tx, tk, tx, bw, tk, mask)
		} else {
			g.line(b, "%s %s = (%s)%s((%s >> %s) | (%s << ((%du - %s) & %du)));", g.cType(dstT), res, g.cType(dstT), barrier, tx, tk, tx, bw, tk, mask)
		}
		g.line(b, "KARSIS_WIPE_BYTES(&%s, sizeof(%s)); KARSIS_WIPE_BYTES(&%s, sizeof(%s));", tx, tx, tk, tk)
		return res
	case "trunc":
		dstT := ct.TypeArgs[0].Type
		aC := g.emitExprC(b, ex.Args[0], nil)
		return fmt.Sprintf("((%s)KARSIS_SECRET_BARRIER_U64((uint64_t)(%s)))", g.cType(dstT), aC)
	case "eq":
		aC := g.emitExprC(b, ex.Args[0], nil)
		bC := g.emitExprC(b, ex.Args[1], nil)
		tmp, ta, tb := g.nextTmp("CTEQ"), g.nextTmp("CTA"), g.nextTmp("CTB")
		g.line(b, "uint8_t %s = 0u; { %s %s = %s; %s %s = %s; %s = karsis_ct_eq_bytes(%s.data, %s.len, %s.data, %s.len, sizeof(%s)); }",
			tmp, g.cType(ex.Args[0].Type()), ta, aC, g.cType(ex.Args[1].Type()), tb, bC, tmp, ta, ta, tb, tb, g.cType(ct.TypeArgs[0].Type))
		return tmp
	case "isZero":
		aC := g.emitExprC(b, ex.Args[0], nil)
		tmp, ta := g.nextTmp("CTZ"), g.nextTmp("CTZA")
		g.line(b, "uint8_t %s = 1u; { %s %s = %s; %s = karsis_ct_is_zero_bytes(%s.data, %s.len, sizeof(%s)); }",
			tmp, g.cType(ex.Args[0].Type()), ta, aC, tmp, ta, ta, g.cType(ct.TypeArgs[0].Type))
		return tmp
	case "xorSlice":
		dC := g.emitExprC(b, ex.Args[0], nil)
		aC := g.emitExprC(b, ex.Args[1], nil)
		bC := g.emitExprC(b, ex.Args[2], nil)
		elemC := g.cType(ct.TypeArgs[0].Type)
		td := g.nextTmp("CTXD")
		ta := g.nextTmp("CTXA")
		tb := g.nextTmp("CTXB")
		g.line(b, "{ %s %s = %s; %s %s = %s; %s %s = %s; if (%s.len != %s.len || %s.len < %s.len) KARSIS_FAULT_UNWIND(); volatile %s *KARSIS_XD = (volatile %s *)%s.data; for (size_t KARSIS_XI = 0; KARSIS_XI < %s.len; KARSIS_XI++) KARSIS_XD[KARSIS_XI] = (%s)KARSIS_SECRET_BARRIER_U64((uint64_t)%s.data[KARSIS_XI] ^ (uint64_t)%s.data[KARSIS_XI]); __asm__ __volatile__(\"\" ::: \"memory\"); }",
			g.cType(ex.Args[0].Type()), td, dC, g.cType(ex.Args[1].Type()), ta, aC, g.cType(ex.Args[2].Type()), tb, bC, ta, tb, td, ta, elemC, elemC, td, ta, elemC, ta, tb)
		return "0"
	case "wipe":
		dC := g.emitExprC(b, ex.Args[0], nil)
		elemC := g.cType(ct.TypeArgs[0].Type)
		td := g.nextTmp("CTWD")
		g.line(b, "{ %s %s = %s; KARSIS_WIPE_BYTES(%s.data, %s.len * sizeof(%s)); }", g.cType(ex.Args[0].Type()), td, dC, td, td, elemC)
		return "0"
	case "cswap":
		cC := g.emitExprC(b, ex.Args[0], sema.MakeSecret(sema.TBool))
		aC := g.emitExprC(b, ex.Args[1], nil)
		bC := g.emitExprC(b, ex.Args[2], nil)
		elemC := g.cType(ct.TypeArgs[0].Type)
		tc := g.nextTmp("CSC")
		pa := g.nextTmp("CSPA")
		pb := g.nextTmp("CSPB")
		ta := g.nextTmp("CSA")
		tb := g.nextTmp("CSB")
		g.line(b, "{ uint8_t %s = (uint8_t)(%s); %s *%s = (%s); %s *%s = (%s); uint64_t %s = (uint64_t)(*%s); uint64_t %s = (uint64_t)(*%s); *%s = (%s)KARSIS_CT_SELECT_U64(%s, %s, %s); *%s = (%s)KARSIS_CT_SELECT_U64(%s, %s, %s); KARSIS_WIPE_BYTES(&%s, sizeof(%s)); KARSIS_WIPE_BYTES(&%s, sizeof(%s)); KARSIS_WIPE_BYTES(&%s, sizeof(%s)); }",
			tc, cC, elemC, pa, aC, elemC, pb, bC, ta, pa, tb, pb, pa, elemC, tc, tb, ta, pb, elemC, tc, ta, tb, ta, ta, tb, tb, tc, tc)
		return "0"
	case "selectSlice":
		cC := g.emitExprC(b, ex.Args[0], sema.MakeSecret(sema.TBool))
		dC := g.emitExprC(b, ex.Args[1], nil)
		aC := g.emitExprC(b, ex.Args[2], nil)
		bC := g.emitExprC(b, ex.Args[3], nil)
		td, ta, tb := g.nextTmp("CTSD"), g.nextTmp("CTSA"), g.nextTmp("CTSB")
		g.line(b, "{ %s %s = %s; %s %s = %s; %s %s = %s; karsis_ct_select_bytes((uint8_t)(%s), %s.data, %s.len, %s.data, %s.len, %s.data, %s.len, sizeof(%s)); }",
			g.cType(ex.Args[1].Type()), td, dC, g.cType(ex.Args[2].Type()), ta, aC, g.cType(ex.Args[3].Type()), tb, bC, cC, td, td, ta, ta, tb, tb, g.cType(ct.TypeArgs[0].Type))
		return "0"
	case "declassifySlice":
		dC := g.emitExprC(b, ex.Args[0], nil)
		sC := g.emitExprC(b, ex.Args[1], nil)
		td, ts := g.nextTmp("CTDD"), g.nextTmp("CTDS")
		g.line(b, "{ %s %s = %s; %s %s = %s; karsis_ct_declassify_bytes(%s.data, %s.len, %s.data, %s.len, sizeof(%s)); }",
			g.cType(ex.Args[0].Type()), td, dC, g.cType(ex.Args[1].Type()), ts, sC, td, td, ts, ts, g.cType(ct.TypeArgs[0].Type))
		return "0"
	case "toBytes":
		dC := g.emitExprC(b, ex.Args[0], nil)
		elemT := ct.TypeArgs[1].Type
		vC := g.emitExprC(b, ex.Args[1], elemT)
		elemC := g.cType(elemT)
		td := g.nextTmp("CTBD")
		tbv := g.nextTmp("CTBV")
		g.line(b, "{ %s %s = %s; uint64_t %s = (uint64_t)(%s); size_t KARSIS_TBN = sizeof(%s); if (%s.len < KARSIS_TBN) KARSIS_FAULT_UNWIND(); for (size_t KARSIS_TBI = 0; KARSIS_TBI < KARSIS_TBN; KARSIS_TBI++) %s.data[KARSIS_TBI] = (uint8_t)KARSIS_SECRET_BARRIER_U64((%s >> %s) & 0xFFULL); KARSIS_WIPE_BYTES(&%s, sizeof(%s)); }",
			g.cType(ex.Args[0].Type()), td, dC, tbv, vC, elemC, td, td, tbv, ctByteShift("KARSIS_TBI", "KARSIS_TBN", ex.IsBigEndian), tbv, tbv)
		return "0"
	case "fromBytes":
		sC := g.emitExprC(b, ex.Args[0], nil)
		elemT := ct.TypeArgs[0].Type
		elemC := g.cType(elemT)
		tmp := g.nextTmp("CTFB")
		ts := g.nextTmp("CTFS")
		acc := g.nextTmp("CTFA")
		g.line(b, "%s %s = (%s)0; { %s %s = %s; uint64_t %s = 0ULL; size_t KARSIS_FBN = sizeof(%s); if (%s.len < KARSIS_FBN) KARSIS_FAULT_UNWIND(); for (size_t KARSIS_FBI = 0; KARSIS_FBI < KARSIS_FBN; KARSIS_FBI++) %s |= KARSIS_SECRET_BARRIER_U64((uint64_t)%s.data[KARSIS_FBI]) << %s; %s = (%s)KARSIS_SECRET_BARRIER_U64(%s); KARSIS_WIPE_BYTES(&%s, sizeof(%s)); }",
			elemC, tmp, elemC, g.cType(ex.Args[0].Type()), ts, sC, acc, elemC, ts, acc, ts, ctByteShift("KARSIS_FBI", "KARSIS_FBN", ex.IsBigEndian), tmp, elemC, acc, acc, acc)
		return tmp
	}
	return "0"
}

func arrayCmpWidenType(a, b *sema.Type) string {
	if a == nil || b == nil {
		return ""
	}
	if a.Kind == sema.Array {
		a = a.Elem
	}
	if b.Kind == sema.Array {
		b = b.Elem
	}
	if a == nil || b == nil {
		return ""
	}
	aInt := a.IsInteger() || a.Kind == sema.SizeT || a.Kind == sema.Char
	bInt := b.IsInteger() || b.Kind == sema.SizeT || b.Kind == sema.Char
	if !aInt || !bInt {
		return ""
	}
	aU64 := a.Kind == sema.UI64 || a.Kind == sema.SizeT
	bU64 := b.Kind == sema.UI64 || b.Kind == sema.SizeT
	if aU64 && bU64 {
		return "uint64_t"
	}
	if (aU64 && b.IsSignedInt()) || (bU64 && a.IsSignedInt()) {
		return "__int128"
	}
	return "int64_t"
}
