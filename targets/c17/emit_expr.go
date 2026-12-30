package c17

import (
	"fmt"
	"strconv"
	"strings"

	"karsis/ir"
	"karsis/sema"
	"karsis/syntax"
)

var builtinMultiReturns = map[string][]string{
	"net.TcpConn.read":          {"size_t", "int32_t"},
	"net.TcpConn.write":         {"size_t", "int32_t"},
	"net.UdpSocket.sendTo":      {"size_t", "int32_t"},
	"fs.File.read":              {"size_t", "int32_t"},
	"fs.File.readSecret":        {"size_t", "int32_t"},
	"net.TcpConn.readSecret":    {"size_t", "int32_t"},
	"fs.File.write":             {"size_t", "int32_t"},
	"fs.File.stat":              {"KARSIS_OPT_FS_INFO", "int32_t"},
	"net.TcpListener.localAddr": {"KARSIS_NET_SOCKADDR", "int32_t"},
	"net.TcpConn.peerAddr":      {"KARSIS_NET_SOCKADDR", "int32_t"},
	"fs.File.seek":              {"uint64_t", "int32_t"},
	"net.TcpListener.accept":    {"KARSIS_OPT_TCP_CONN", "KARSIS_NET_SOCKADDR", "int32_t"},
	"net.UdpSocket.recvFrom":    {"size_t", "KARSIS_NET_SOCKADDR", "int32_t"},
	"fs.Dir.next":               {"size_t", "uint8_t", "int32_t"},
}

var stdEnumPrefixes = map[string]string{
	"io.Err": "KARSIS_IO_ERR_",
	"conv.Err": "KARSIS_CONV_ERR_",
	"fs.OpenMode": "KARSIS_FS_MODE_",
	"fs.SeekOrigin": "KARSIS_FS_SEEK_",
}

func (g *generator) multiReturnDiscardCType(ct *sema.CallTarget, idx int) string {
	if ct == nil {
		return "int32_t"
	}
	switch ct.Kind {
	case sema.CallUserFunc:
		if ct.FuncInst != nil && idx < len(ct.FuncInst.Returns) {
			return g.cType(ct.FuncInst.Returns[idx].Type)
		}
	case sema.CallMethod:
		if ct.MethodInst != nil && idx < len(ct.MethodInst.Returns) {
			return g.cType(ct.MethodInst.Returns[idx].Type)
		}
	case sema.CallStdFunc:
		if ct.StdFunc != nil && idx < len(ct.StdFunc.Returns) {
			rt := ct.StdFunc.Returns[idx]
			if rt != nil && rt.Kind == sema.GenericParam {
				for ti, tp := range ct.StdFunc.TypeParams {
					if tp == rt.Name && ti < len(ct.TypeArgs) && ct.TypeArgs[ti].Type != nil {
						return g.cType(ct.TypeArgs[ti].Type)
					}
				}
			}
			return g.cType(rt)
		}
	case sema.CallBuiltinMethod:
		if rets, ok := builtinMultiReturns[ct.MethodName]; ok && idx < len(rets) {
			return rets[idx]
		}
	}
	return "int32_t"
}

func (g *generator) emitMultiCall(b *strings.Builder, call *ir.CallExpr, outPtrs []string) {
	ct := call.Target
	if ct == nil {
		return
	}
	switch ct.Kind {
	case sema.CallStdFunc:
		sf := ct.StdFunc
		pkg, name := call.StdPkg, call.StdName
		if pkg == "time" && name == "diff" {
			aC := g.emitExprC(b, call.Args[0], sema.TUI64)
			bC := g.emitExprC(b, call.Args[1], sema.TUI64)
			ta := g.nextTmp("TDA")
			tb := g.nextTmp("TDB")
			g.line(b, "uint64_t %s = (uint64_t)(%s); uint64_t %s = (uint64_t)(%s);", ta, aC, tb, bC)
			g.line(b, "if (%s >= %s) { *%s = %s - %s; *%s = 0u; } else { *%s = 0ULL; *%s = 1u; }",
				ta, tb, outPtrs[0], ta, tb, outPtrs[1], outPtrs[0], outPtrs[1])
			return
		}
		if pkg == "os" && name == "argv" {
			g.line(b, "karsis_os_argv(%s, %s, (size_t)(%s), %s);", outPtrs[0], outPtrs[1],
				g.emitExprC(b, call.Args[0], sema.TSizeT),
				g.emitExprC(b, call.Args[1], sema.MakeView(sema.TChar, false)))
			return
		}
		if pkg == "os" && name == "getenv" {
			kC := g.emitExprC(b, call.Args[0], sema.MakeView(sema.TChar, true))
			arg1T := call.Args[1].Type()
			bufHint := arg1T
			if bufHint == nil {
				bufHint = sema.MakeView(sema.TChar, false)
			}
			bC := g.emitExprC(b, call.Args[1], bufHint)
			wipe := 0
			if arg1T != nil && arg1T.Elem != nil && arg1T.Elem.IsSecret {
				wipe = 1
			}
			tmp := g.nextTmp("GB")
			g.line(b, "{ %s %s = %s; karsis_os_getenv(%s, %s, %s, (uint8_t *)%s.data, %s.len, %d); }",
				g.cType(bufHint), tmp, bC, outPtrs[0], outPtrs[1], kC, tmp, tmp, wipe)
			return
		}
		if pkg == "os" && name == "cwd" {
			g.line(b, "karsis_os_cwd(%s, %s, %s);", outPtrs[0], outPtrs[1],
				g.emitExprC(b, call.Args[0], sema.MakeView(sema.TChar, false)))
			return
		}
		if pkg == "conv" && name == "parse" {
			vt := ct.TypeArgs[0].Type
			bufC := g.emitExprC(b, call.Args[0], sema.MakeView(sema.TChar, true))
			switch vt.Kind {
			case sema.Bool:
				g.line(b, "KARSIS_STD_conv_parse_bool(%s, %s, %s);", outPtrs[0], outPtrs[1], bufC)
				return
			case sema.Float:
				g.line(b, "KARSIS_STD_conv_parse_float(%s, %s, %s);", outPtrs[0], outPtrs[1], bufC)
				return
			case sema.Double:
				g.line(b, "KARSIS_STD_conv_parse_double(%s, %s, %s);", outPtrs[0], outPtrs[1], bufC)
				return
			}
			tmp := g.nextTmp("PARSE")
			body := emitIntParseBodyC(vt, g.cType(vt), tmp+".data", tmp+".len", "*"+outPtrs[0], "*"+outPtrs[1])
			g.line(b, "{ KARSIS_IMVIEW_char %s = %s; *%s = 0; if (%s.len == 0) { *%s = KARSIS_CONV_ERR_EMPTY; } else { %s } }",
				tmp, bufC, outPtrs[0], tmp, outPtrs[1], body)
			return
		}
		if pkg == "conv" && name == "fmt" {
			vt := ct.TypeArgs[0].Type
			vC := g.emitExprC(b, call.Args[0], vt)
			bufC := g.emitExprC(b, call.Args[1], sema.MakeView(sema.TChar, false))
			if vt.Kind == sema.Bool {
				g.line(b, "KARSIS_STD_conv_fmt_bool(%s, %s, %s, %s);", outPtrs[0], outPtrs[1], vC, bufC)
			} else if vt.IsUnsignedInt() {
				g.line(b, "KARSIS_STD_conv_fmt_u64(%s, %s, (uint64_t)(%s), %s);", outPtrs[0], outPtrs[1], vC, bufC)
			} else {
				g.line(b, "KARSIS_STD_conv_fmt_i64(%s, %s, (int64_t)(%s), %s);", outPtrs[0], outPtrs[1], vC, bufC)
			}
			return
		}
		if pkg == "conv" && name == "fmtFloat" {
			vC := g.emitExprC(b, call.Args[0], nil)
			pC := g.emitExprC(b, call.Args[1], sema.TUI8)
			bufC := g.emitExprC(b, call.Args[2], sema.MakeView(sema.TChar, false))
			g.line(b, "KARSIS_STD_conv_fmtFloat(%s, %s, (double)(%s), (uint8_t)(%s), %s);", outPtrs[0], outPtrs[1], vC, pC, bufC)
			return
		}
		if pkg == "ct" && (name == "addCarry" || name == "subBorrow") {
			dstT := ct.TypeArgs[0].Type
			bw := dstT.BitWidth()
			aC := g.emitExprC(b, call.Args[0], dstT)
			bC := g.emitExprC(b, call.Args[1], dstT)
			cC := g.emitExprC(b, call.Args[2], sema.MakeSecret(sema.TBool))
			helper := "KARSIS_CT_ADD_CARRY_U64"
			if name == "subBorrow" {
				helper = "KARSIS_CT_SUB_BORROW_U64"
			}
			g.line(b, "*%s = (%s)%s((uint64_t)(%s), (uint64_t)(%s), (uint8_t)(%s), %du, %s);",
				outPtrs[0], g.cType(dstT), helper, aC, bC, cC, bw, outPtrs[1])
			return
		}
		if pkg == "ct" && name == "wideningMul" {
			dstT := ct.TypeArgs[0].Type
			bw := dstT.BitWidth()
			aC := g.emitExprC(b, call.Args[0], dstT)
			bC := g.emitExprC(b, call.Args[1], dstT)
			g.line(b, "{ uint64_t KARSIS_WH = 0ULL; *%s = (%s)KARSIS_CT_WIDENING_MUL_U64((uint64_t)(%s), (uint64_t)(%s), %du, &KARSIS_WH); *%s = (%s)KARSIS_WH; }",
				outPtrs[0], g.cType(dstT), aC, bC, bw, outPtrs[1], g.cType(dstT))
			return
		}
		if pkg == "conv" && name == "fmtRadix" {
			vC := g.emitExprC(b, call.Args[0], sema.TUI64)
			baseC := g.emitExprC(b, call.Args[1], sema.TUI8)
			bufC := g.emitExprC(b, call.Args[2], sema.MakeView(sema.TChar, false))
			g.line(b, "KARSIS_STD_conv_fmtRadix(%s, %s, (uint64_t)(%s), (uint8_t)(%s), %s);", outPtrs[0], outPtrs[1], vC, baseC, bufC)
			return
		}
		if pkg == "conv" && name == "parseRadix" {
			g.line(b, "karsis_conv_parse_radix(%s, %s, %s, (uint8_t)(%s));", outPtrs[0], outPtrs[1],
				g.emitExprC(b, call.Args[0], sema.MakeView(sema.TChar, true)),
				g.emitExprC(b, call.Args[1], sema.TUI8))
			return
		}
		if pkg == "io" && name == "read" {
			bufC := g.emitExprC(b, call.Args[0], nil)
			elemT := ct.TypeArgs[0].Type
			elemC := g.cType(elemT)
			tmp := g.nextTmp("IORD")
			readFn := "KARSIS_STD_io_read"
			if elemT != nil && elemT.IsSecret {
				readFn = "KARSIS_STD_io_read_secret"
			}
			g.line(b, "{ %s %s = %s; if (%s.len > SIZE_MAX / sizeof(%s)) KARSIS_FAULT_UNWIND(); size_t KARSIS_RB = 0; %s(&KARSIS_RB, %s, %s.data, %s.len * sizeof(%s)); *%s = KARSIS_RB / sizeof(%s); }",
				g.cType(call.Args[0].Type()), tmp, bufC, tmp, elemC, readFn, outPtrs[1], tmp, tmp, elemC, outPtrs[0], elemC)
			return
		}
		if pkg == "io" && name == "termInfo" {
			g.line(b, "KARSIS_STD_io_termInfo(%s, %s);", outPtrs[0], outPtrs[1])
			return
		}
		if pkg == "io" && (name == "write" || name == "ewrite" || name == "readLine") {
			g.line(b, "KARSIS_STD_io_%s(%s, %s, %s);", name, outPtrs[0], outPtrs[1], g.emitExprC(b, call.Args[0], sf.Params[0]))
			return
		}
		if pkg == "net" && name == "tcpConnect" {
			g.line(b, "KARSIS_STD_net_tcpConnect(%s, %s, %s, (uint64_t)(%s));", outPtrs[0], outPtrs[1],
				g.emitExprC(b, call.Args[0], sf.Params[0]), g.emitExprC(b, call.Args[1], sema.TUI64))
			return
		}
		if pkg == "net" && (name == "tcpListen" || name == "udpBind") {
			g.line(b, "KARSIS_STD_net_%s(%s, %s, %s);", name, outPtrs[0], outPtrs[1], g.emitExprC(b, call.Args[0], sf.Params[0]))
			return
		}
		if pkg == "fs" {
			pHint := sema.MakeView(sema.TChar, true)
			switch name {
			case "open":
				g.line(b, "KARSIS_STD_fs_open(%s, %s, %s, %s);", outPtrs[0], outPtrs[1],
					g.emitExprC(b, call.Args[0], pHint), g.emitExprC(b, call.Args[1], sema.TI32))
				return
			case "readFile":
				pC := g.emitExprC(b, call.Args[0], pHint)
				bC := g.emitExprC(b, call.Args[1], sema.MakeView(sema.TUI8, false))
				if arg1T := call.Args[1].Type(); arg1T != nil && arg1T.Elem != nil && arg1T.Elem.IsSecret {
					tmp := g.nextTmp("RFB")
					g.line(b, "{ KARSIS_VIEW_ui8 %s = %s; KARSIS_STD_fs_readFile(%s, %s, %s, %s); if (*%s != KARSIS_IO_ERR_OK && %s.len > 0) KARSIS_WIPE_BYTES(%s.data, %s.len); }",
						tmp, bC, outPtrs[0], outPtrs[1], pC, tmp, outPtrs[1], tmp, tmp, tmp)
				} else {
					g.line(b, "KARSIS_STD_fs_readFile(%s, %s, %s, %s);", outPtrs[0], outPtrs[1], pC, bC)
				}
				return
			case "stat", "openDir":
				g.line(b, "KARSIS_STD_fs_%s(%s, %s, %s);", name, outPtrs[0], outPtrs[1], g.emitExprC(b, call.Args[0], pHint))
				return
			}
		}
		if pkg == "math" && name == "tryToI64" {
			xC := g.emitExprC(b, call.Args[0], nil)
			tmp := g.nextTmp("TI64")
			g.line(b, "{ double %s = (double)(%s); if (isnan(%s) || isinf(%s) || %s < -9223372036854775808.0 || %s >= 9223372036854775808.0) { *%s = 0; *%s = 0u; } else { *%s = (int64_t)%s; *%s = 1u; } }",
				tmp, xC, tmp, tmp, tmp, tmp, outPtrs[0], outPtrs[1], outPtrs[0], tmp, outPtrs[1])
			return
		}
		if pkg == "slice" && name == "splitAt" {
			bufC := g.emitExprC(b, call.Args[0], nil)
			midC := g.emitExprC(b, call.Args[1], sema.TSizeT)
			tb := g.nextTmp("SPB")
			tm := g.nextTmp("SPM")
			vType := g.cType(call.Args[0].Type())
			g.line(b, "{ %s %s = %s; size_t %s = (size_t)(%s);", vType, tb, bufC, tm, midC)
			if g.opts.Hardened {
				g.line(b, "  if (KARSIS_UNLIKELY(%s > %s.len)) KARSIS_FAULT_UNWIND();", tm, tb)
			}
			g.line(b, "  (%s)->data = %s.data; (%s)->len = %s;", outPtrs[0], tb, outPtrs[0], tm)
			g.line(b, "  (%s)->data = (%s.data != NULL && %s < %s.len) ? (%s.data + %s) : %s.data; (%s)->len = %s.len - %s; }", outPtrs[1], tb, tm, tb, tb, tm, tb, outPtrs[1], tb, tm)
			return
		}
		if pkg == "math" && (name == "checkedAdd" || name == "checkedSub" || name == "checkedMul") {
			op := "add"
			if name == "checkedSub" {
				op = "sub"
			} else if name == "checkedMul" {
				op = "mul"
			}
			aC := g.emitExprC(b, call.Args[0], ct.TypeArgs[0].Type)
			bC := g.emitExprC(b, call.Args[1], ct.TypeArgs[0].Type)
			g.line(b, "*%s = __builtin_%s_overflow(%s, %s, %s);", outPtrs[1], op, aC, bC, outPtrs[0])
			g.line(b, "if (*%s) *%s = 0;", outPtrs[1], outPtrs[0])
			return
		}
	case sema.CallUserFunc:
		fi := ct.FuncInst
		args := append([]string{}, outPtrs...)
		for i, a := range call.Args {
			args = append(args, g.emitExprC(b, a, fi.Params[i].Type))
		}
		g.line(b, "%s(%s);", fi.CName, strings.Join(args, ", "))
		if !(g.curFn != nil && g.curFn.Name == "main" && fi.IsService) {
			g.disarmStreams(b, g.collectStreamIdents(call.Args))
		}
		if !g.callerIsSecret() && fi.HasSecret && fi.Name != "main" {
			g.line(b, "KARSIS_SCRUB_STACK_AND_RESET();")
			g.line(b, "KARSIS_SCRUB_REGS();")
		}
	case sema.CallMethod:
		mi := ct.MethodInst
		me := call.Callee.(*ir.MemberExpr)
		recv := g.emitExprC(b, me.Base, nil)
		if !me.AutoDeref {
			recv = "&" + recv
		}
		args := append([]string{}, outPtrs...)
		args = append(args, recv)
		for i, a := range call.Args {
			args = append(args, g.emitExprC(b, a, mi.Params[i].Type))
		}
		g.line(b, "%s(%s);", mi.CName, strings.Join(args, ", "))
		g.disarmStreams(b, g.collectStreamIdents(call.Args))
		if !g.callerIsSecret() && methodTouchesSecret(mi) {
			g.line(b, "KARSIS_SCRUB_STACK_AND_RESET();")
			g.line(b, "KARSIS_SCRUB_REGS();")
		}
	case sema.CallBuiltinMethod:
		me := call.Callee.(*ir.MemberExpr)
		recv := g.emitExprC(b, me.Base, nil)
		recvT := me.Base.Type()
		if recvT != nil && recvT.Kind == sema.Nullable {
			if g.opts.Hardened {
				recv = "&" + g.emitHardenedOptRecv(b, me.Base, recvT, recv, "OPT")
			} else {
				recv = "&" + recv + ".value"
			}
		} else if !me.AutoDeref {
			recv = "&" + recv
		}
		switch ct.MethodName {
		case "time.Deadline.remaining":
			tn, td := g.nextTmp("TN"), g.nextTmp("TD")
			g.line(b, "uint64_t %s = KARSIS_STD_time_now(); uint64_t %s = (%s)->deadline_ns;", tn, td, recv)
			g.line(b, "if (%s != 0ULL && %s < %s) { *%s = %s - %s; *%s = 1u; } else { *%s = 0ULL; *%s = 0u; }",
				td, tn, td, outPtrs[0], td, tn, outPtrs[1], outPtrs[0], outPtrs[1])
		case "time.Cancel.remaining":
			tc, tn, td := g.nextTmp("TC"), g.nextTmp("TN"), g.nextTmp("TD")
			g.line(b, "const KARSIS_TIME_CANCEL *%s = (%s); uint64_t %s = KARSIS_STD_time_now(); uint64_t %s = %s->deadline.deadline_ns;", tc, recv, tn, td, tc)
			g.line(b, "if ((%s->flag != NULL && __atomic_load_n(&(%s->flag->v), __ATOMIC_SEQ_CST)) || %s == 0ULL || %s >= %s) { *%s = 0ULL; *%s = 0u; } else { *%s = %s - %s; *%s = 1u; }",
				tc, tc, td, tn, td, outPtrs[0], outPtrs[1], outPtrs[0], td, tn, outPtrs[1])
		case "fs.File.readSecret":
			bufC := g.emitExprC(b, call.Args[0], nil)
			tmp := g.nextTmp("FRSB")
			g.line(b, "{ %s %s = %s; KARSIS_STD_fs_file_readSecret(%s, %s, %s, %s.data, %s.len); }",
				g.cType(call.Args[0].Type()), tmp, bufC, outPtrs[0], outPtrs[1], recv, tmp, tmp)
		case "net.TcpConn.readSecret":
			bufC := g.emitExprC(b, call.Args[0], nil)
			tmp := g.nextTmp("NRSB")
			g.line(b, "{ %s %s = %s; KARSIS_STD_net_conn_readSecret(%s, %s, %s, %s.data, %s.len); }",
				g.cType(call.Args[0].Type()), tmp, bufC, outPtrs[0], outPtrs[1], recv, tmp, tmp)
		case "net.TcpListener.accept":
			g.line(b, "KARSIS_STD_net_ln_accept(%s, %s, %s, %s);", outPtrs[0], outPtrs[1], outPtrs[2], recv)
		case "net.TcpListener.localAddr", "net.TcpConn.peerAddr", "fs.File.stat":
			fn := map[string]string{
				"net.TcpListener.localAddr": "KARSIS_STD_net_ln_localAddr",
				"net.TcpConn.peerAddr": "KARSIS_STD_net_conn_peerAddr",
				"fs.File.stat": "KARSIS_STD_fs_file_stat",
			}[ct.MethodName]
			g.line(b, "%s(%s, %s, %s);", fn, outPtrs[0], outPtrs[1], recv)
		case "net.TcpConn.read", "net.TcpConn.write", "fs.File.read", "fs.File.write":
			spec := map[string]struct {
				fn    string
				immut bool
			}{
				"net.TcpConn.read":  {"KARSIS_STD_net_conn_read", false},
				"net.TcpConn.write": {"KARSIS_STD_net_conn_write", true},
				"fs.File.read":      {"KARSIS_STD_fs_file_read", false},
				"fs.File.write":     {"KARSIS_STD_fs_file_write", true},
			}[ct.MethodName]
			g.line(b, "%s(%s, %s, %s, %s);", spec.fn, outPtrs[0], outPtrs[1], recv,
				g.emitExprC(b, call.Args[0], sema.MakeView(sema.TUI8, spec.immut)))
		case "net.UdpSocket.recvFrom":
			g.line(b, "KARSIS_STD_net_udp_recvFrom(%s, %s, %s, %s, %s);", outPtrs[0], outPtrs[1], outPtrs[2], recv,
				g.emitExprC(b, call.Args[0], sema.MakeView(sema.TUI8, false)))
		case "net.UdpSocket.sendTo":
			g.line(b, "KARSIS_STD_net_udp_sendTo(%s, %s, %s, %s, %s);", outPtrs[0], outPtrs[1], recv,
				g.emitExprC(b, call.Args[0], sema.MakeView(sema.TUI8, true)), g.emitExprC(b, call.Args[1], nil))
		case "fs.File.seek":
			g.line(b, "KARSIS_STD_fs_file_seek(%s, %s, %s, (int64_t)(%s), %s);", outPtrs[0], outPtrs[1], recv,
				g.emitExprC(b, call.Args[0], sema.TI64), g.emitExprC(b, call.Args[1], sema.TI32))
		case "fs.Dir.next":
			g.line(b, "KARSIS_STD_fs_dir_next(%s, %s, %s, %s, %s);", outPtrs[0], outPtrs[1], outPtrs[2], recv,
				g.emitExprC(b, call.Args[0], sema.MakeView(sema.TChar, false)))
		}
	}
}

func (g *generator) wrapNullableIfNeeded(valC string, srcT, dstT *sema.Type) string {
	if dstT != nil && dstT.Kind == sema.Nullable && srcT != nil && srcT.Kind != sema.Nullable && srcT.Kind != sema.UntypedNil {
		return fmt.Sprintf("((%s){ .value = %s, .valid = 1u })", g.cType(dstT), valC)
	}
	if srcT != nil && srcT.Kind == sema.Nullable && dstT != nil && dstT.Kind != sema.Nullable && dstT.Kind != sema.Void {
		return fmt.Sprintf("((%s).value)", valC)
	}
	return valC
}

func isSliceLvalue(e ir.Expr) bool {
	switch ex := e.(type) {
	case *ir.IdentExpr:
		return true
	case *ir.IndexExpr:
		if ex.Target != nil {
			if tt := ex.Target.Type(); tt != nil {
				if tt.Kind == sema.Pointer && tt.Elem != nil {
					tt = tt.Elem
				}
				if tt.Kind == sema.Vec || tt.Kind == sema.Slot || tt.Tiled || ex.IsBitset {
					return false
				}
			}
		}
		return true
	case *ir.MemberExpr:
		return isSliceLvalue(ex.Base)
	}
	return false
}

func isSecretCmpExpr(e ir.Expr) bool {
	if e == nil {
		return false
	}
	if t := e.Type(); t != nil && t.ContainsSecret() {
		return true
	}
	switch ex := e.(type) {
	case *ir.BinaryExpr:
		return isSecretCmpExpr(ex.Left) || isSecretCmpExpr(ex.Right)
	case *ir.LetExpr:
		return isSecretCmpExpr(ex.Value) || isSecretCmpExpr(ex.Body)
	}
	return false
}

func hardenedArithOpFn(op syntax.Kind) string {
	switch op {
	case syntax.MINUS, syntax.MINUS_EQ, syntax.DEC:
		return "sub"
	case syntax.STAR, syntax.STAR_EQ:
		return "mul"
	default:
		return "add"
	}
}

func (g *generator) emitHardenedArithC(b *strings.Builder, valT *sema.Type, opFn, lhs, rhs, prefix string) string {
	valC := g.cType(valT)
	ovf := g.nextTmp(prefix)
	g.line(b, "%s %s = 0;", valC, ovf)
	g.line(b, "if (KARSIS_UNLIKELY(__builtin_%s_overflow((%s)(%s), (%s)(%s), &%s))) KARSIS_FAULT_UNWIND();", opFn, valC, lhs, valC, rhs, ovf)
	if valT.BitWidth() <= 64 {
		g.line(b, "__asm__ __volatile__(\"\" : \"+r\"(%s));", ovf)
	}
	return ovf
}

func (g *generator) emitHardenedDivCheckC(b *strings.Builder, valT *sema.Type, lhs, rhs string) string {
	valC := g.cType(valT)
	tr := g.nextTmp("DIVR")
	g.line(b, "%s %s = (%s)(%s);", valC, tr, valC, rhs)
	g.line(b, "if (KARSIS_UNLIKELY(%s == 0)) KARSIS_FAULT_UNWIND();", tr)
	if valT.IsSignedInt() {
		if minC := signedMinExprC(valT); minC != "" {
			g.line(b, "if (KARSIS_UNLIKELY((%s) == %s && %s == (%s)-1)) KARSIS_FAULT_UNWIND();", lhs, minC, tr, valC)
		}
	}
	return tr
}

func (g *generator) emitBitsetShiftC(b *strings.Builder, t *sema.Type, isLeft bool, l, r string) (string, bool) {
	shiftOp := ">>"
	if isLeft {
		shiftOp = "<<"
	}
	if t.Len <= 64 {
		shC := r
		if g.opts.Hardened {
			shTmp := g.nextTmp("BSH")
			g.line(b, "size_t %s = (size_t)(%s);", shTmp, r)
			g.line(b, "if (KARSIS_UNLIKELY(%s >= %du)) KARSIS_FAULT_UNWIND();", shTmp, t.Len)
			shC = shTmp
		}
		if t.Len <= 32 {
			mask := ""
			if isLeft && t.Len < 32 {
				mask = fmt.Sprintf(" & ((1u << %du) - 1u)", t.Len)
			}
			if t.IsSecret {
				return fmt.Sprintf("((%s)KARSIS_SECRET_BARRIER_U32((KARSIS_SECRET_BARRIER_U32((uint32_t)(%s)) %s (%s))%s))", g.cType(t), l, shiftOp, shC, mask), true
			}
			return fmt.Sprintf("((%s)(((uint32_t)(%s) %s (%s))%s))", g.cType(t), l, shiftOp, shC, mask), true
		}
		mask := ""
		if isLeft && t.Len < 64 {
			mask = fmt.Sprintf(" & ((UINT64_C(1) << %du) - 1ULL)", t.Len)
		}
		if t.IsSecret {
			return fmt.Sprintf("((%s)KARSIS_SECRET_BARRIER_U64((KARSIS_SECRET_BARRIER_U64((uint64_t)(%s)) %s (%s))%s))", g.cType(t), l, shiftOp, shC, mask), true
		}
		return fmt.Sprintf("((%s)(((uint64_t)(%s) %s (%s))%s))", g.cType(t), l, shiftOp, shC, mask), true
	}
	nb := (t.Len + 7) / 8
	rem := t.Len % 8
	inTmp := g.nextTmp("BSI")
	outTmp := g.nextTmp("BSO")
	shTmp := g.nextTmp("BSH")
	g.line(b, "%s %s = %s; %s %s = {0}; size_t %s = (size_t)(%s);", g.cType(t), inTmp, l, g.cType(t), outTmp, shTmp, r)
	if g.opts.Hardened {
		g.line(b, "if (KARSIS_UNLIKELY(%s >= %du)) KARSIS_FAULT_UNWIND();", shTmp, t.Len)
	}
	if isLeft {
		g.line(b, "if (%s < %du) { size_t KARSIS_BY = %s / 8u; size_t KARSIS_BI = %s %% 8u; for (size_t KARSIS_I = %du; KARSIS_I-- > KARSIS_BY; ) { uint8_t KARSIS_V = (uint8_t)(%s.bytes[KARSIS_I - KARSIS_BY] << KARSIS_BI); if (KARSIS_BI != 0 && KARSIS_I - KARSIS_BY > 0) KARSIS_V |= (uint8_t)(%s.bytes[KARSIS_I - KARSIS_BY - 1u] >> (8u - KARSIS_BI)); %s.bytes[KARSIS_I] = KARSIS_V; } }",
			shTmp, t.Len, shTmp, shTmp, nb, inTmp, inTmp, outTmp)
		if rem != 0 {
			g.line(b, "%s.bytes[%du] &= 0x%02Xu;", outTmp, nb-1, (1<<rem)-1)
		}
	} else {
		g.line(b, "if (%s < %du) { size_t KARSIS_BY = %s / 8u; size_t KARSIS_BI = %s %% 8u; for (size_t KARSIS_I = 0; KARSIS_I + KARSIS_BY < %du; KARSIS_I++) { uint8_t KARSIS_V = (uint8_t)(%s.bytes[KARSIS_I + KARSIS_BY] >> KARSIS_BI); if (KARSIS_BI != 0 && KARSIS_I + KARSIS_BY + 1u < %du) KARSIS_V |= (uint8_t)(%s.bytes[KARSIS_I + KARSIS_BY + 1u] << (8u - KARSIS_BI)); %s.bytes[KARSIS_I] = KARSIS_V; } }",
			shTmp, t.Len, shTmp, shTmp, nb, inTmp, nb, inTmp, outTmp)
	}
	if t.IsSecret {
		g.line(b, "KARSIS_WIPE_BYTES(&%s, sizeof(%s));", inTmp, inTmp)
		g.registerCleanup(b, t, outTmp)
	}
	return outTmp, true
}

func emitCTCmp(op syntax.Kind, lt, rt *sema.Type, l, r string) string {
	widen := arrayCmpWidenType(lt, rt)
	if lt != nil && lt.Kind == sema.Array {
		lt = lt.Elem
	}
	if rt != nil && rt.Kind == sema.Array {
		rt = rt.Elem
	}
	if widen == "__int128" {
		lhi := "_karsis_lhi"
		llo := "_karsis_llo"
		rhi := "_karsis_rhi"
		rlo := "_karsis_rlo"
		eq := fmt.Sprintf("KARSIS_CT_EQ_ZERO_U64((%s ^ %s) | (%s ^ %s))", lhi, rhi, llo, rlo)
		ltExpr := fmt.Sprintf("((uint8_t)(KARSIS_CT_LT_U64(%s, %s) | (KARSIS_CT_EQ_ZERO_U64(%s ^ %s) & KARSIS_CT_LT_U64(%s, %s))))", lhi, rhi, lhi, rhi, llo, rlo)
		gtExpr := fmt.Sprintf("((uint8_t)(KARSIS_CT_LT_U64(%s, %s) | (KARSIS_CT_EQ_ZERO_U64(%s ^ %s) & KARSIS_CT_LT_U64(%s, %s))))", rhi, lhi, rhi, lhi, rlo, llo)
		var resExpr string
		switch op {
		case syntax.EQ:
			resExpr = eq
		case syntax.NE:
			resExpr = fmt.Sprintf("((uint8_t)(%s ^ 1u))", eq)
		case syntax.LT:
			resExpr = ltExpr
		case syntax.GT:
			resExpr = gtExpr
		case syntax.LE:
			resExpr = fmt.Sprintf("((uint8_t)(%s ^ 1u))", gtExpr)
		case syntax.GE:
			resExpr = fmt.Sprintf("((uint8_t)(%s ^ 1u))", ltExpr)
		}
		if resExpr != "" {
			return fmt.Sprintf("(__extension__({ __int128 _karsis_l = (__int128)(%s); __int128 _karsis_r = (__int128)(%s); uint64_t %s = (((uint64_t)KARSIS_SECRET_BARRIER_U64((uint64_t)(_karsis_l >> 64))) ^ (UINT64_C(1) << 63)); uint64_t %s = KARSIS_SECRET_BARRIER_U64((uint64_t)_karsis_l); uint64_t %s = (((uint64_t)KARSIS_SECRET_BARRIER_U64((uint64_t)(_karsis_r >> 64))) ^ (UINT64_C(1) << 63)); uint64_t %s = KARSIS_SECRET_BARRIER_U64((uint64_t)_karsis_r); %s; }))",
				l, r, lhi, llo, rhi, rlo, resExpr)
		}
	}
	isSigned := widen == "int64_t" || (widen == "" && lt != nil && lt.IsSignedInt())
	lb := fmt.Sprintf("((uint64_t)KARSIS_SECRET_BARRIER_U64((uint64_t)(%s)))", l)
	rb := fmt.Sprintf("((uint64_t)KARSIS_SECRET_BARRIER_U64((uint64_t)(%s)))", r)
	if isSigned && op != syntax.EQ && op != syntax.NE {
		lb = fmt.Sprintf("(((uint64_t)(int64_t)KARSIS_SECRET_BARRIER_U64((uint64_t)(int64_t)(%s))) ^ (UINT64_C(1) << 63))", l)
		rb = fmt.Sprintf("(((uint64_t)(int64_t)KARSIS_SECRET_BARRIER_U64((uint64_t)(int64_t)(%s))) ^ (UINT64_C(1) << 63))", r)
	}
	switch op {
	case syntax.EQ:
		return fmt.Sprintf("KARSIS_CT_EQ_ZERO_U64(%s ^ %s)", lb, rb)
	case syntax.NE:
		return fmt.Sprintf("((uint8_t)(KARSIS_CT_EQ_ZERO_U64(%s ^ %s) ^ 1u))", lb, rb)
	case syntax.LT:
		return fmt.Sprintf("KARSIS_CT_LT_U64(%s, %s)", lb, rb)
	case syntax.GT:
		return fmt.Sprintf("KARSIS_CT_LT_U64(%s, %s)", rb, lb)
	case syntax.LE:
		return fmt.Sprintf("((uint8_t)(KARSIS_CT_LT_U64(%s, %s) ^ 1u))", rb, lb)
	case syntax.GE:
		return fmt.Sprintf("((uint8_t)(KARSIS_CT_LT_U64(%s, %s) ^ 1u))", lb, rb)
	}
	return fmt.Sprintf("KARSIS_CT_EQ_ZERO_U64(%s ^ %s)", lb, rb)
}

func (g *generator) emitExprC(b *strings.Builder, e ir.Expr, hint *sema.Type) string {
	if e == nil {
		return "0"
	}
	switch ex := e.(type) {
	case *ir.LitExpr:
		return g.emitLitExprC(b, ex, hint)
	case *ir.IdentExpr:
		return g.emitIdentExprC(ex, hint)
	case *ir.TryExpr:
		return g.emitTryExprC(b, ex, hint)
	case *ir.DeclassifyExpr:
		return g.emitDeclassifyExprC(b, ex)
	case *ir.ConvExpr:
		return g.emitConvExprC(b, ex, hint)
	case *ir.CompositeLitExpr:
		return g.emitCompositeLitExprC(b, ex)
	case *ir.DerefExpr:
		return fmt.Sprintf("(*%s)", g.emitExprC(b, ex.Operand, hint))
	case *ir.UnaryExpr:
		return g.emitUnaryExprC(b, ex, hint)
	case *ir.LetExpr:
		return g.emitLetExprC(b, ex, hint)
	case *ir.BinaryExpr:
		return g.emitBinaryExprC(b, ex, hint)
	case *ir.IndexExpr:
		return g.emitIndexExprC(b, ex)
	case *ir.SliceExpr:
		return g.emitSliceExprC(b, ex, hint)
	case *ir.MemberExpr:
		return g.emitMemberExprC(b, ex)
	case *ir.CallExpr:
		return g.emitCallExpr(b, ex, hint)
	case *ir.SizeAlignExpr:
		if ex.Query == "alignof" {
			return fmt.Sprintf("KARSIS_ALIGNOF(%s)", g.cType(ex.TargetType))
		}
		return fmt.Sprintf("sizeof(%s)", g.cType(ex.TargetType))
	}
	return "0"
}

func (g *generator) emitLitExprC(b *strings.Builder, ex *ir.LitExpr, hint *sema.Type) string {
	switch ex.Kind {
	case ir.LitInt:
		if hint != nil && hint.Kind == sema.UI64 {
			return ex.Lexeme + "ULL"
		}
		if hint != nil && hint.Kind == sema.SizeT {
			if v, err := strconv.ParseUint(ex.Lexeme, 0, 64); err == nil && v > 0x7FFFFFFF {
				return ex.Lexeme + "ULL"
			}
		}
		if hint != nil && hint.Kind == sema.I64 {
			return ex.Lexeme + "LL"
		}
		return ex.Lexeme
	case ir.LitFloat:
		return ex.Lexeme
	case ir.LitChar:
		return "(uint8_t)" + ex.Lexeme
	case ir.LitString:
		if hint != nil && hint.Kind == sema.View {
			vt := g.cType(hint)
			return fmt.Sprintf("((%s){ .data = (const uint8_t *)%s, .len = sizeof(%s) - 1 })", vt, ex.Lexeme, ex.Lexeme)
		}
		if hint != nil && hint.Kind == sema.Array {
			tmp := g.nextTmp("STR")
			at := g.cType(hint)
			g.line(b, "%s %s = {0};", at, tmp)
			g.line(b, "memcpy(%s.data, %s, sizeof(%s));", tmp, ex.Lexeme, ex.Lexeme)
			return tmp
		}
		return ex.Lexeme
	case ir.LitBool:
		if ex.BoolVal {
			return "1u"
		}
		return "0u"
	case ir.LitNil:
		if hint != nil && hint.Kind == sema.Nullable {
			return fmt.Sprintf("((%s)KARSIS_ZERO_DECL)", g.cType(hint))
		}
		return "0"
	}
	return "0"
}

func (g *generator) emitIdentExprC(ex *ir.IdentExpr, hint *sema.Type) string {
	if ex.Name == "this" {
		return "(*self)"
	}
	if alias, ok := g.letAliases[ex.Name]; ok {
		return alias
	}
	nameC := mangleVar(ex.Name)
	if _, isLocal := g.varTypes[ex.Name]; !isLocal && g.isGlobal(ex.Name) {
		nameC = g.mangleGlobal(ex.Name)
	}
	// implicit mut view[T] -> immut view[T] qualification
	if hint != nil && hint.Kind == sema.View && hint.IsImmut {
		if vt, ok := g.varTypes[ex.Name]; ok && vt != nil && vt.Kind == sema.View && !vt.IsImmut {
			return fmt.Sprintf("((%s){ .data = %s.data, .len = %s.len })", g.cType(hint), nameC, nameC)
		}
	}
	return nameC
}

func (g *generator) emitDeclassifyExprC(b *strings.Builder, ex *ir.DeclassifyExpr) string {
	t := ex.Type()
	val := g.emitExprC(b, ex.Operand, nil)
	tmp := g.nextTmp("DEC")
	if t != nil && t.Kind == sema.Array {
		g.line(b, "%s %s = {0};", g.cType(t), tmp)
		srcTmp := g.nextTmp("DECS")
		g.line(b, "%s %s = %s;", g.cType(ex.Operand.Type()), srcTmp, val)
		g.line(b, "for (size_t KARSIS_DI = 0; KARSIS_DI < %d; KARSIS_DI++) %s.data[KARSIS_DI] = %s.data[KARSIS_DI];", t.Len, tmp, srcTmp)
		g.line(b, `__asm__ __volatile__("" : : "r"(&%s) : "memory");`, tmp)
		g.line(b, "KARSIS_WIPE_BYTES(&%s, sizeof(%s));", srcTmp, srcTmp)
	} else {
		g.line(b, "%s %s = %s;", g.cType(t), tmp, val)
		if t != nil && (t.IsInteger() || t.Kind == sema.Bool || t.Kind == sema.Char || t.Kind == sema.SizeT || t.Kind == sema.Enum || (t.Kind == sema.Bitset && t.Len <= 64)) {
			g.line(b, `__asm__ __volatile__("" : "+r"(%s) :: "memory");`, tmp)
		} else {
			g.line(b, `__asm__ __volatile__("" : "+m"(%s) :: "memory");`, tmp)
		}
	}
	g.line(b, "KARSIS_SPEC_BARRIER();")
	return tmp
}

func (g *generator) emitConvExprC(b *strings.Builder, ex *ir.ConvExpr, hint *sema.Type) string {
	t := ex.To
	if t == nil {
		t = ex.Type()
	}
	srcT := ex.Operand.Type()
	if t != nil && t.IsSecret && srcT != nil && !srcT.IsSecret && sema.StripSecret(t).Canonical() == sema.StripSecret(srcT).Canonical() {
		src := g.emitExprC(b, ex.Operand, hint)
		if t.Kind == sema.View && srcT.Kind == sema.View {
			vt := t
			if hint != nil && hint.Kind == sema.View && hint.IsImmut {
				vt = hint
			}
			return g.emitViewCast(vt, src)
		}
		return src
	}
	if t != nil && t.Kind == sema.View {
		if lit, isStr := ex.Operand.(*ir.LitExpr); isStr && lit.Kind == ir.LitString {
			vt := t
			if hint != nil && hint.Kind == sema.View && hint.IsImmut {
				vt = hint
			}
			return g.emitExprC(b, ex.Operand, vt)
		}
	}
	src := g.emitExprC(b, ex.Operand, nil)
	if srcT != nil && srcT.Kind == sema.Nullable && t != nil && t.Kind != sema.Nullable {
		src = g.emitOptCheck(b, src, srcT)
		if t.Kind == sema.Struct || t.Kind == sema.Box || t.Kind == sema.Enum {
			return fmt.Sprintf("((%s).value)", src)
		}
		return fmt.Sprintf("((%s)((%s).value))", g.cType(t), src)
	}
	if t.Kind == sema.View && srcT != nil && srcT.Kind == sema.View {
		vt := t
		if hint != nil && hint.Kind == sema.View && hint.IsImmut {
			vt = hint
		}
		return g.emitViewCast(vt, src)
	}
	if t != nil && t.Kind == sema.Bitset && t.Len > 64 {
		if srcT != nil && srcT.Kind == sema.Bitset && srcT.Len == t.Len {
			return src
		}
		tmp := g.nextTmp("BS")
		g.line(b, "%s %s = {0};", g.cType(t), tmp)
		g.line(b, "{ uint64_t KARSIS_BV = (uint64_t)(%s); for (size_t KARSIS_I = 0; KARSIS_I < 8u && KARSIS_I < sizeof(%s.bytes); KARSIS_I++) { %s.bytes[KARSIS_I] = (uint8_t)(KARSIS_BV >> (KARSIS_I * 8u)); } }", src, tmp, tmp)
		return tmp
	}
	return fmt.Sprintf("((%s)(%s))", g.cType(t), src)
}

func (g *generator) emitCompositeLitExprC(b *strings.Builder, ex *ir.CompositeLitExpr) string {
	t := ex.Type()
	if t.Kind == sema.Vec {
		if t.Tiled {
			return fmt.Sprintf("((%s){ .len = 0, .cap = 0 })", g.cType(t))
		}
		return fmt.Sprintf("((%s){ .data = NULL, .len = 0, .cap = 0 })", g.cType(t))
	}
	if t.Kind == sema.Slot {
		if t.Tiled {
			return fmt.Sprintf("((%s){ .cap = 0, .live = 0, .instance_id = KARSIS_NEXT_SLOT_INSTANCE_ID() })", g.cType(t))
		}
		return fmt.Sprintf("((%s){ .data = NULL, .cap = 0, .live = 0, .instance_id = KARSIS_NEXT_SLOT_INSTANCE_ID() })", g.cType(t))
	}
	if t.Kind == sema.Array {
		tmp := g.nextTmp("ARR")
		g.line(b, "%s %s = {0};", g.cType(t), tmp)
		if len(ex.Elems) == 1 {
			if r, ok := ex.Elems[0].(*ir.RangeExpr); ok {
				lo := g.emitExprC(b, r.Low, t.Elem)
				hi := g.emitExprC(b, r.High, t.Elem)
				elemC := g.cType(t.Elem)
				loTmp := g.nextTmp("RLO")
				hiTmp := g.nextTmp("RHI")
				g.line(b, "%s %s = (%s)(%s);", elemC, loTmp, elemC, lo)
				g.line(b, "%s %s = (%s)(%s);", elemC, hiTmp, elemC, hi)
				valExpr := fmt.Sprintf("(%s)((%s <= %s) ? (%s + KARSIS_RI) : (%s - KARSIS_RI))", elemC, loTmp, hiTmp, loTmp, loTmp)
				if t.Tiled {
					g.line(b, "for (size_t KARSIS_RI = 0; KARSIS_RI < %dULL; KARSIS_RI++) KARSIS_%s_set(&%s, KARSIS_RI, %s);",
						t.Len, t.Canonical(), tmp, valExpr)
				} else {
					g.line(b, "for (size_t KARSIS_RI = 0; KARSIS_RI < %dULL; KARSIS_RI++) %s.data[KARSIS_RI] = %s;",
						t.Len, tmp, valExpr)
				}
				return tmp
			}
		}
		for i, el := range ex.Elems {
			if t.Tiled {
				g.line(b, "KARSIS_%s_set(&%s, %d, %s);", t.Canonical(), tmp, i, g.emitExprC(b, el, t.Elem))
			} else {
				g.line(b, "%s.data[%d] = %s;", tmp, i, g.emitExprC(b, el, t.Elem))
			}
		}
		return tmp
	}
	if (t.Kind == sema.Struct || t.Kind == sema.Box) && t.StructInfo != nil && len(ex.Elems) > 0 {
		tmp := g.nextTmp("LIT")
		g.line(b, "%s %s = {0};", g.cType(t), tmp)
		for i, el := range ex.Elems {
			if i < len(t.StructInfo.Fields) {
				f := t.StructInfo.Fields[i]
				valC := g.emitExprC(b, el, f.Type)
				valC = g.wrapNullableIfNeeded(valC, el.Type(), f.Type)
				fname := mangleField(f.Name)
				if t.PkgPath == sema.EncodePkgPath("std/net") {
					fname = f.Name
				}
				g.line(b, "%s.%s = %s;", tmp, fname, valC)
			}
		}
		return tmp
	}
	return fmt.Sprintf("((%s)KARSIS_ZERO_DECL)", g.cType(t))
}

func (g *generator) emitUnaryExprC(b *strings.Builder, ex *ir.UnaryExpr, hint *sema.Type) string {
	if ex.Op == syntax.MINUS {
		if il, ok := ex.Operand.(*ir.LitExpr); ok && il.Kind == ir.LitInt && il.Lexeme == "9223372036854775808" {
			return "(-9223372036854775807LL - 1LL)"
		}
	}
	op := ex.Op.String()
	operand := g.emitExprC(b, ex.Operand, hint)
	ot := ex.Operand.Type()
	if ex.Op == syntax.AMP {
		if ot != nil && ot.Kind == sema.Pointer {
			return operand
		}
		return "(&" + operand + ")"
	}
	if ot != nil && ot.Kind == sema.Nullable {
		operand = g.emitOptCheck(b, operand, ot)
		operand = "((" + operand + ").value)"
		ot = ot.Elem
	}
	if ex.Op == syntax.TILDE {
		if ot != nil && ot.Kind == sema.Bitset {
			if ot.Len <= 32 {
				mask := ""
				if ot.Len < 32 {
					mask = fmt.Sprintf(" & ((1u << %du) - 1u)", ot.Len)
				}
				if ot.IsSecret {
					return fmt.Sprintf("((%s)KARSIS_SECRET_BARRIER_U32((~KARSIS_SECRET_BARRIER_U32((uint32_t)(%s)))%s))", g.cType(ot), operand, mask)
				}
				return fmt.Sprintf("((%s)((~(uint32_t)(%s))%s))", g.cType(ot), operand, mask)
			}
			if ot.Len <= 64 {
				mask := ""
				if ot.Len < 64 {
					mask = fmt.Sprintf(" & ((UINT64_C(1) << %du) - 1ULL)", ot.Len)
				}
				if ot.IsSecret {
					return fmt.Sprintf("((%s)KARSIS_SECRET_BARRIER_U64((~KARSIS_SECRET_BARRIER_U64((uint64_t)(%s)))%s))", g.cType(ot), operand, mask)
				}
				return fmt.Sprintf("((%s)((~(uint64_t)(%s))%s))", g.cType(ot), operand, mask)
			}
			if ot.Len > 64 {
				nb := (ot.Len + 7) / 8
				rem := ot.Len % 8
				inTmp := g.nextTmp("BSI")
				outTmp := g.nextTmp("BSO")
				g.line(b, "%s %s = %s; %s %s = {0};", g.cType(ot), inTmp, operand, g.cType(ot), outTmp)
				g.line(b, "for (size_t KARSIS_BI = 0; KARSIS_BI < %du; KARSIS_BI++) %s.bytes[KARSIS_BI] = (uint8_t)(~%s.bytes[KARSIS_BI]);", nb, outTmp, inTmp)
				if rem != 0 {
					g.line(b, "%s.bytes[%du] &= 0x%02Xu;", outTmp, nb-1, (1<<rem)-1)
				}
				if ot.IsSecret {
					g.line(b, "KARSIS_WIPE_BYTES(&%s, sizeof(%s));", inTmp, inTmp)
					g.registerCleanup(b, ot, outTmp)
				}
				return outTmp
			}
		}
	}
	if ex.Op == syntax.BANG {
		if ot != nil && ot.IsSecret && ot.Kind == sema.Bool {
			return fmt.Sprintf("KARSIS_CT_EQ_ZERO_U64((uint64_t)KARSIS_SECRET_BARRIER_U32((uint32_t)(%s)))", operand)
		}
	}
	if g.opts.Hardened && ex.Op == syntax.MINUS {
		if ot != nil && !ot.IsSecret && ot.IsSignedInt() {
			if minC := signedMinExprC(ot); minC != "" {
				otC := g.cType(ot)
				tmp := g.nextTmp("NEG")
				g.line(b, "%s %s = (%s)(%s);", otC, tmp, otC, operand)
				g.line(b, "if (KARSIS_UNLIKELY(%s == %s)) KARSIS_FAULT_UNWIND();", tmp, minC)
				return fmt.Sprintf("(-%s)", tmp)
			}
		}
	}
	return fmt.Sprintf("(%s%s)", op, operand)
}

func (g *generator) emitLetExprC(b *strings.Builder, ex *ir.LetExpr, hint *sema.Type) string {
	if id, ok := ex.Value.(*ir.IdentExpr); ok {
		if g.letAliases == nil {
			g.letAliases = make(map[string]string)
		}
		alias := mangleVar(id.Name)
		if id.Name == "this" {
			alias = "(*self)"
		} else if a, ok := g.letAliases[id.Name]; ok {
			alias = a
		} else if _, isLocal := g.varTypes[id.Name]; !isLocal && g.isGlobal(id.Name) {
			alias = g.mangleGlobal(id.Name)
		}
		prevAlias, hadAlias := g.letAliases[ex.Name]
		prevType, hadType := g.varTypes[ex.Name]
		g.letAliases[ex.Name] = alias
		g.varTypes[ex.Name] = ex.Value.Type()
		res := g.emitExprC(b, ex.Body, hint)
		if hadAlias {
			g.letAliases[ex.Name] = prevAlias
		} else {
			delete(g.letAliases, ex.Name)
		}
		if hadType {
			g.varTypes[ex.Name] = prevType
		} else {
			delete(g.varTypes, ex.Name)
		}
		return res
	}
	val := g.emitExprC(b, ex.Value, nil)
	vt := ex.Value.Type()
	cName := mangleVar(ex.Name)
	g.line(b, "%s %s = %s;", g.cType(vt), cName, val)
	if vt != nil && vt.ContainsSecret() {
		if len(g.exitStack) > 0 {
			g.registerCleanup(b, vt, cName)
		} else {
			g.registerRetWipe(b, cName)
		}
	}
	prevAlias, hadAlias := g.letAliases[ex.Name]
	delete(g.letAliases, ex.Name)
	prev, had := g.varTypes[ex.Name]
	g.varTypes[ex.Name] = vt
	res := g.emitExprC(b, ex.Body, hint)
	if hadAlias {
		g.letAliases[ex.Name] = prevAlias
	} else {
		delete(g.letAliases, ex.Name)
	}
	if had {
		g.varTypes[ex.Name] = prev
	} else {
		delete(g.varTypes, ex.Name)
	}
	return res
}

func (g *generator) emitBinaryExprC(b *strings.Builder, ex *ir.BinaryExpr, hint *sema.Type) string {
	lt := ex.Left.Type()
	rt := ex.Right.Type()
	l := g.emitExprC(b, ex.Left, hint)
	if lt != nil && lt.Kind == sema.Pointer {
		l = "(*(" + l + "))"
		lt = lt.Elem
	}
	if ex.Op == syntax.LAND || ex.Op == syntax.LOR {
		// Preserve constant-time non-interference for desugared secret chained comparisons.
		if ex.Op == syntax.LAND && isSecretCmpExpr(ex) {
			r := g.emitExprC(b, ex.Right, sema.TBool)
			if rt != nil && rt.Kind == sema.Pointer {
				r = "(*(" + r + "))"
			}
			return fmt.Sprintf("(%s & %s)", l, r)
		}
		var rb strings.Builder
		g.indent++
		r := g.emitExprC(&rb, ex.Right, sema.TBool)
		g.indent--
		if rt != nil && rt.Kind == sema.Pointer {
			r = "(*(" + r + "))"
		}
		if rb.Len() > 0 {
			tmp := g.nextTmp("SC")
			g.line(b, "uint8_t %s = (%s) ? 1u : 0u;", tmp, l)
			if ex.Op == syntax.LAND {
				g.line(b, "if (%s) {", tmp)
			} else {
				g.line(b, "if (!%s) {", tmp)
			}
			g.indent++
			b.WriteString(rb.String())
			g.line(b, "%s = (%s) ? 1u : 0u;", tmp, r)
			g.indent--
			g.line(b, "}")
			return tmp
		}
		return fmt.Sprintf("(%s %s %s)", l, ex.Op.String(), r)
	}
	r := g.emitExprC(b, ex.Right, lt)
	if rt != nil && rt.Kind == sema.Pointer {
		r = "(*(" + r + "))"
	}
	if (ex.Op == syntax.EQ || ex.Op == syntax.NE) && lt != nil && lt.Kind == sema.Nullable {
		if lit, ok := ex.Right.(*ir.LitExpr); ok && lit.Kind == ir.LitNil {
			if ex.Op == syntax.EQ {
				return fmt.Sprintf("((%s).valid == 0)", l)
			}
			return fmt.Sprintf("((%s).valid != 0)", l)
		}
	}
	if (ex.Op == syntax.EQ || ex.Op == syntax.NE) && rt != nil && rt.Kind == sema.Nullable {
		if lit, ok := ex.Left.(*ir.LitExpr); ok && lit.Kind == ir.LitNil {
			if ex.Op == syntax.EQ {
				return fmt.Sprintf("((%s).valid == 0)", r)
			}
			return fmt.Sprintf("((%s).valid != 0)", r)
		}
	}
	if (ex.Op == syntax.EQ || ex.Op == syntax.NE) && lt != nil && lt.Kind == sema.SlotHandle && rt != nil && rt.Kind == sema.SlotHandle {
		lTmp := g.nextTmp("SHL")
		rTmp := g.nextTmp("SHR")
		g.line(b, "KARSIS_SLOT_HANDLE %s = %s; KARSIS_SLOT_HANDLE %s = %s;", lTmp, l, rTmp, r)
		eq := fmt.Sprintf("((%s.idx == %s.idx && %s.gen == %s.gen && %s.instance_id == %s.instance_id) ? 1u : 0u)", lTmp, rTmp, lTmp, rTmp, lTmp, rTmp)
		if ex.Op == syntax.NE {
			return fmt.Sprintf("((uint8_t)(%s ^ 1u))", eq)
		}
		return eq
	}
	// Narrowed nullable used in binary operations (non-NIL comparisons, arithmetic, bitwise, etc.)
	isEqNe := ex.Op == syntax.EQ || ex.Op == syntax.NE
	lIsNull := lt != nil && lt.Kind == sema.Nullable
	rIsNull := rt != nil && rt.Kind == sema.Nullable
	if lIsNull && (!isEqNe || !rIsNull) {
		l = g.emitOptCheck(b, l, lt)
		l = "((" + l + ").value)"
		lt = lt.Elem
	}
	if rIsNull && (!isEqNe || !lIsNull) {
		r = g.emitOptCheck(b, r, rt)
		r = "((" + r + ").value)"
		rt = rt.Elem
	}
	if ex.Op == syntax.SHL && lt != nil && lt.Kind == sema.Bitset {
		if lt.Len > 64 || lt.IsSecret || lt.Len < 32 || (lt.Len > 32 && lt.Len < 64) || g.opts.Hardened {
			if out, ok := g.emitBitsetShiftC(b, lt, true, l, r); ok {
				return out
			}
		}
	}
	if ex.Op == syntax.SHR && lt != nil && lt.Kind == sema.Bitset && lt.Len <= 64 && g.opts.Hardened {
		shTmp := g.nextTmp("BSH")
		g.line(b, "size_t %s = (size_t)(%s);", shTmp, r)
		g.line(b, "if (KARSIS_UNLIKELY(%s >= %du)) KARSIS_FAULT_UNWIND();", shTmp, lt.Len)
		r = shTmp
	}
	if lt != nil && lt.Kind == sema.Bitset && lt.Len <= 64 && lt.IsSecret &&
		(ex.Op == syntax.SHR || ex.Op == syntax.AMP || ex.Op == syntax.PIPE || ex.Op == syntax.CARET) {
		if lt.Len <= 32 {
			mask := ""
			if lt.Len < 32 && ex.Op != syntax.SHR {
				mask = fmt.Sprintf(" & ((1u << %du) - 1u)", lt.Len)
			}
			return fmt.Sprintf("((%s)KARSIS_SECRET_BARRIER_U32((KARSIS_SECRET_BARRIER_U32((uint32_t)(%s)) %s KARSIS_SECRET_BARRIER_U32((uint32_t)(%s)))%s))", g.cType(lt), l, ex.Op.String(), r, mask)
		}
		mask := ""
		if lt.Len < 64 && ex.Op != syntax.SHR {
			mask = fmt.Sprintf(" & ((UINT64_C(1) << %du) - 1ULL)", lt.Len)
		}
		return fmt.Sprintf("((%s)KARSIS_SECRET_BARRIER_U64((KARSIS_SECRET_BARRIER_U64((uint64_t)(%s)) %s KARSIS_SECRET_BARRIER_U64((uint64_t)(%s)))%s))", g.cType(lt), l, ex.Op.String(), r, mask)
	}
	if lt != nil && lt.Kind == sema.Bitset && lt.Len > 64 {
		nb := (lt.Len + 7) / 8
		rem := lt.Len % 8
		switch ex.Op {
		case syntax.SHR:
			outTmp, _ := g.emitBitsetShiftC(b, lt, false, l, r)
			return outTmp
		case syntax.AMP, syntax.PIPE, syntax.CARET:
			lTmp := g.nextTmp("BSL")
			rTmp := g.nextTmp("BSR")
			outTmp := g.nextTmp("BSO")
			g.line(b, "%s %s = %s; %s %s = %s; %s %s = {0};", g.cType(lt), lTmp, l, g.cType(lt), rTmp, r, g.cType(lt), outTmp)
			g.line(b, "for (size_t KARSIS_I = 0; KARSIS_I < %du; KARSIS_I++) %s.bytes[KARSIS_I] = (uint8_t)(%s.bytes[KARSIS_I] %s %s.bytes[KARSIS_I]);",
				nb, outTmp, lTmp, ex.Op.String(), rTmp)
			if rem != 0 {
				g.line(b, "%s.bytes[%du] &= 0x%02Xu;", outTmp, nb-1, (1<<rem)-1)
			}
			if (lt != nil && lt.IsSecret) || (rt != nil && rt.IsSecret) {
				g.line(b, "KARSIS_WIPE_BYTES(&%s, sizeof(%s)); KARSIS_WIPE_BYTES(&%s, sizeof(%s));", lTmp, lTmp, rTmp, rTmp)
				g.registerCleanup(b, lt, outTmp)
			}
			return outTmp
		case syntax.EQ, syntax.NE:
			lTmp := g.nextTmp("BSL")
			rTmp := g.nextTmp("BSR")
			eqTmp := g.nextTmp("BSEQ")
			if (lt != nil && lt.IsSecret) || (rt != nil && rt.IsSecret) {
				if ex.Op == syntax.NE {
					g.line(b, "%s %s = %s; %s %s = %s; uint8_t %s = (uint8_t)(karsis_ct_eq_bytes(%s.bytes, %du, %s.bytes, %du, 1u) ^ 1u);",
						g.cType(lt), lTmp, l, g.cType(lt), rTmp, r, eqTmp, lTmp, nb, rTmp, nb)
				} else {
					g.line(b, "%s %s = %s; %s %s = %s; uint8_t %s = karsis_ct_eq_bytes(%s.bytes, %du, %s.bytes, %du, 1u);",
						g.cType(lt), lTmp, l, g.cType(lt), rTmp, r, eqTmp, lTmp, nb, rTmp, nb)
				}
				g.line(b, "KARSIS_WIPE_BYTES(&%s, sizeof(%s)); KARSIS_WIPE_BYTES(&%s, sizeof(%s));", lTmp, lTmp, rTmp, rTmp)
				return eqTmp
			}
			cmpOp := "=="
			if ex.Op == syntax.NE {
				cmpOp = "!="
			}
			g.line(b, "%s %s = %s; %s %s = %s; uint8_t %s = (memcmp(%s.bytes, %s.bytes, %du) %s 0) ? 1u : 0u;",
				g.cType(lt), lTmp, l, g.cType(lt), rTmp, r, eqTmp, lTmp, rTmp, nb, cmpOp)
			return eqTmp
		}
	}
	if (lt != nil && lt.IsSecret) || (rt != nil && rt.IsSecret) {
		if lt != nil && lt.Kind == sema.Bool && (ex.Op == syntax.AMP || ex.Op == syntax.PIPE || ex.Op == syntax.CARET) {
			return fmt.Sprintf("((uint8_t)KARSIS_SECRET_BARRIER_U32(KARSIS_SECRET_BARRIER_U32((uint32_t)(%s)) %s KARSIS_SECRET_BARRIER_U32((uint32_t)(%s))))", l, ex.Op.String(), r)
		}
		isScalarSec := lt != nil && (lt.IsInteger() || lt.Kind == sema.Bool || lt.Kind == sema.Char || lt.Kind == sema.SizeT || lt.Kind == sema.Enum || (lt.Kind == sema.Bitset && lt.Len <= 64))
		if isScalarSec && (ex.Op == syntax.EQ || ex.Op == syntax.NE || ex.Op == syntax.LT || ex.Op == syntax.LE || ex.Op == syntax.GT || ex.Op == syntax.GE) {
			return emitCTCmp(ex.Op, lt, rt, l, r)
		}
	}
	if (ex.Op == syntax.EQ || ex.Op == syntax.NE || ex.Op == syntax.LT || ex.Op == syntax.LE || ex.Op == syntax.GT || ex.Op == syntax.GE) &&
		((lt != nil && lt.Kind == sema.Array) || (rt != nil && rt.Kind == sema.Array)) {
		return g.emitArrayCmpC(b, ex.Op, lt, rt, l, r)
	}
	if g.opts.Hardened && (ex.Op == syntax.PLUS || ex.Op == syntax.MINUS || ex.Op == syntax.STAR) &&
		lt != nil && rt != nil && !lt.IsSecret && !rt.IsSecret &&
		(lt.IsInteger() || lt.Kind == sema.SizeT) && (rt.IsInteger() || rt.Kind == sema.SizeT) {
		if bt := ex.Type(); bt != nil && (bt.IsInteger() || bt.Kind == sema.SizeT) && !bt.IsSecret {
			return g.emitHardenedArithC(b, bt, hardenedArithOpFn(ex.Op), l, r, "OVF")
		}
	}
	if g.opts.Hardened && (ex.Op == syntax.SLASH || ex.Op == syntax.PERCENT) &&
		lt != nil && rt != nil && !lt.IsSecret && !rt.IsSecret &&
		(lt.IsInteger() || lt.Kind == sema.SizeT) && (rt.IsInteger() || rt.Kind == sema.SizeT) {
		if bt := ex.Type(); bt != nil && (bt.IsInteger() || bt.Kind == sema.SizeT) && !bt.IsSecret {
			btC := g.cType(bt)
			tl := g.nextTmp("DIVL")
			g.line(b, "%s %s = (%s)(%s);", btC, tl, btC, l)
			tr := g.emitHardenedDivCheckC(b, bt, tl, r)
			return fmt.Sprintf("(%s %s %s)", tl, ex.Op.String(), tr)
		}
	}
	return fmt.Sprintf("(%s %s %s)", l, ex.Op.String(), r)
}

func (g *generator) emitArrayCmpC(b *strings.Builder, op syntax.Kind, lt, rt *sema.Type, l, r string) string {
	arrLen := uint64(0)
	if lt != nil && lt.Kind == sema.Array {
		arrLen = lt.Len
	} else {
		arrLen = rt.Len
	}
	lTmp := g.nextTmp("ARRL")
	rTmp := g.nextTmp("ARRR")
	resTmp := g.nextTmp("ARRC")
	idxTmp := g.nextTmp("ARRI")
	lIsArr := lt != nil && lt.Kind == sema.Array
	rIsArr := rt != nil && rt.Kind == sema.Array
	widenT := arrayCmpWidenType(lt, rt)
	if !lIsArr && widenT != "" {
		g.line(b, "%s %s = (%s)(%s);", widenT, lTmp, widenT, l)
	} else {
		g.line(b, "%s %s = %s;", g.cType(lt), lTmp, l)
	}
	if !rIsArr && widenT != "" {
		g.line(b, "%s %s = (%s)(%s);", widenT, rTmp, widenT, r)
	} else {
		g.line(b, "%s %s = %s;", g.cType(rt), rTmp, r)
	}
	lElem := lTmp
	if lIsArr {
		if lt.Tiled {
			lElem = fmt.Sprintf("KARSIS_%s_get(&%s, %s)", lt.Canonical(), lTmp, idxTmp)
		} else {
			lElem = lTmp + ".data[" + idxTmp + "]"
		}
	}
	rElem := rTmp
	if rIsArr {
		if rt.Tiled {
			rElem = fmt.Sprintf("KARSIS_%s_get(&%s, %s)", rt.Canonical(), rTmp, idxTmp)
		} else {
			rElem = rTmp + ".data[" + idxTmp + "]"
		}
	}
	if widenT != "" {
		lElem = fmt.Sprintf("((%s)(%s))", widenT, lElem)
		rElem = fmt.Sprintf("((%s)(%s))", widenT, rElem)
	}
	isSec := (lt != nil && lt.ContainsSecret()) || (rt != nil && rt.ContainsSecret())
	g.line(b, "uint8_t %s = 1u;", resTmp)
	g.line(b, "for (size_t %s = 0; %s < %du; %s++) {", idxTmp, idxTmp, arrLen, idxTmp)
	g.indent++
	if isSec {
		g.line(b, "%s &= %s;", resTmp, emitCTCmp(op, lt, rt, lElem, rElem))
	} else {
		g.line(b, "if (!(%s %s %s)) { %s = 0u; break; }", lElem, op.String(), rElem, resTmp)
	}
	g.indent--
	g.line(b, "}")
	if isSec {
		g.line(b, "KARSIS_WIPE_BYTES(&%s, sizeof(%s)); KARSIS_WIPE_BYTES(&%s, sizeof(%s));", lTmp, lTmp, rTmp, rTmp)
	}
	return resTmp
}

func (g *generator) emitIndexExprC(b *strings.Builder, ex *ir.IndexExpr) string {
	tt := ex.Target.Type()
	tC := g.emitExprC(b, ex.Target, nil)
	iC := g.emitExprC(b, ex.Index, sema.TSizeT)
	if tt.Kind == sema.Array && tt.Tiled {
		if g.opts.Hardened {
			ti := g.nextTmp("TIDX")
			g.line(b, "size_t %s = (size_t)(%s);", ti, iC)
			g.line(b, "if (KARSIS_UNLIKELY(%s >= %dULL)) KARSIS_FAULT_UNWIND();", ti, tt.Len)
			iC = ti
		}
		if !isExprLvalue(ex.Target) {
			vTmp := g.nextTmp("TVAL")
			g.line(b, "%s %s = (%s);", g.cType(tt), vTmp, tC)
			tC = vTmp
		}
		return fmt.Sprintf("%s_get(&%s, %s)", "KARSIS_"+tt.Canonical(), tC, iC)
	}
	if tt.Kind == sema.Pointer && tt.Elem != nil && tt.Elem.Kind == sema.Array && tt.Elem.Tiled {
		if g.opts.Hardened {
			ti := g.nextTmp("TIDX")
			g.line(b, "size_t %s = (size_t)(%s);", ti, iC)
			g.line(b, "if (KARSIS_UNLIKELY(%s >= %dULL)) KARSIS_FAULT_UNWIND();", ti, tt.Elem.Len)
			iC = ti
		}
		return fmt.Sprintf("%s_get(%s, %s)", "KARSIS_"+tt.Elem.Canonical(), tC, iC)
	}
	if tt.Kind == sema.Vec || tt.Kind == sema.Slot {
		if !isExprLvalue(ex.Target) {
			vTmp := g.nextTmp("CVAL")
			g.line(b, "%s %s = (%s);", g.cType(tt), vTmp, tC)
			tC = vTmp
		}
		return fmt.Sprintf("%s_get(&%s, %s)", "KARSIS_"+tt.Canonical(), tC, iC)
	}
	if tt.Kind == sema.Pointer && tt.Elem != nil && (tt.Elem.Kind == sema.Vec || tt.Elem.Kind == sema.Slot) {
		return fmt.Sprintf("%s_get(%s, %s)", "KARSIS_"+tt.Elem.Canonical(), tC, iC)
	}
	if ex.IsBitset {
		if tt.Len <= 64 {
			if g.opts.Hardened {
				ti := g.nextTmp("BI")
				g.line(b, "size_t %s = (size_t)(%s);", ti, iC)
				g.line(b, "if (KARSIS_UNLIKELY(%s >= %du)) KARSIS_FAULT_UNWIND();", ti, tt.Len)
				iC = ti
			}
			if tt.IsSecret {
				if tt.Len <= 32 {
					return fmt.Sprintf("((uint8_t)KARSIS_SECRET_BARRIER_U32((KARSIS_SECRET_BARRIER_U32((uint32_t)(%s)) >> (%s)) & 1u))", tC, iC)
				}
				return fmt.Sprintf("((uint8_t)KARSIS_SECRET_BARRIER_U64((KARSIS_SECRET_BARRIER_U64((uint64_t)(%s)) >> (%s)) & 1ULL))", tC, iC)
			}
			return fmt.Sprintf("((uint8_t)((((uint64_t)(%s)) >> (%s)) & 1ULL))", tC, iC)
		}
		ti := g.nextTmp("BI")
		g.line(b, "size_t %s = (size_t)(%s);", ti, iC)
		if g.opts.Hardened {
			g.line(b, "if (KARSIS_UNLIKELY(%s >= %du)) KARSIS_FAULT_UNWIND();", ti, tt.Len)
		}
		if tt.IsSecret {
			return fmt.Sprintf("((uint8_t)KARSIS_SECRET_BARRIER_U64((KARSIS_SECRET_BARRIER_U64((uint64_t)(%s).bytes[%s / 8u]) >> (%s %% 8u)) & 1ULL))", tC, ti, ti)
		}
		return fmt.Sprintf("((uint8_t)(((%s).bytes[%s / 8u] >> (%s %% 8u)) & 1u))", tC, ti, ti)
	}
	if g.opts.Hardened {
		baseT := tt
		dotOp := "."
		if tt != nil && tt.Kind == sema.Pointer {
			baseT = tt.Elem
			dotOp = "->"
		}
		if baseT != nil && (baseT.Kind == sema.Array || baseT.Kind == sema.View) {
			tVal := g.nextTmp("IDXT")
			tIdx := g.nextTmp("IDXI")
			if baseT.Kind == sema.Array && tt.Kind != sema.Pointer && isSliceLvalue(ex.Target) {
				dotOp = "->"
				constQual := ""
				if g.isImmutLvalue(ex.Target) {
					constQual = "const "
				}
				g.line(b, "%s%s *%s = &(%s); size_t %s = (size_t)(%s);", constQual, g.cType(tt), tVal, tC, tIdx, iC)
			} else {
				constQual := ""
				ct := g.cType(tt)
				if tt != nil && tt.Kind == sema.Pointer && tt.IsImmut && !strings.HasPrefix(ct, "const ") {
					constQual = "const "
				}
				g.line(b, "%s%s %s = %s; size_t %s = (size_t)(%s);", constQual, ct, tVal, tC, tIdx, iC)
			}
			if baseT.Kind == sema.Array {
				g.line(b, "if (KARSIS_UNLIKELY(%s >= %dULL)) KARSIS_FAULT_UNWIND();", tIdx, baseT.Len)
			} else {
				g.line(b, "if (KARSIS_UNLIKELY(%s >= %s%slen)) KARSIS_FAULT_UNWIND();", tIdx, tVal, dotOp)
			}
			return fmt.Sprintf("%s%sdata[%s]", tVal, dotOp, tIdx)
		}
	}
	if tt.Kind == sema.Pointer {
		return fmt.Sprintf("%s->data[%s]", tC, iC)
	}
	return fmt.Sprintf("%s.data[%s]", tC, iC)
}

func (g *generator) emitSliceExprC(b *strings.Builder, ex *ir.SliceExpr, hint *sema.Type) string {
	tt := ex.Target.Type()
	tC := g.emitExprC(b, ex.Target, nil)
	tVal := g.nextTmp("SLV")
	dotOp := "."
	baseT := tt
	if tt != nil && tt.Kind == sema.Pointer {
		g.line(b, "%s %s = %s;", g.cType(tt), tVal, tC)
		dotOp = "->"
		baseT = tt.Elem
	} else if tt != nil && tt.Kind == sema.Array && isSliceLvalue(ex.Target) {
		constQual := ""
		if g.isImmutLvalue(ex.Target) {
			constQual = "const "
		}
		g.line(b, "%s%s *%s = &(%s);", constQual, g.cType(tt), tVal, tC)
		dotOp = "->"
	} else {
		g.line(b, "%s %s = %s;", g.cType(tt), tVal, tC)
	}
	lo := "0"
	if ex.Low != nil {
		lo = g.emitExprC(b, ex.Low, sema.TSizeT)
	}
	lenExpr := tVal + dotOp + "len"
	if baseT != nil && baseT.Kind == sema.Array {
		lenExpr = fmt.Sprintf("%dULL", baseT.Len)
	}
	hi := lenExpr
	if ex.High != nil {
		hi = g.emitExprC(b, ex.High, sema.TSizeT)
	}
	vt := ex.Type()
	if hint != nil && hint.Kind == sema.View {
		vt = hint
	}
	tLo := g.nextTmp("SLO")
	tHi := g.nextTmp("SHI")
	if g.opts.Hardened || (baseT != nil && baseT.Kind == sema.Vec) {
		tLen := g.nextTmp("SLN")
		g.line(b, "size_t %s = (size_t)(%s); size_t %s = (size_t)(%s); size_t %s = (size_t)(%s);", tLo, lo, tHi, hi, tLen, lenExpr)
		g.line(b, "if (%s > %s || %s > %s) KARSIS_FAULT_UNWIND();", tLo, tHi, tHi, tLen)
	} else {
		g.line(b, "size_t %s = (size_t)(%s); size_t %s = (size_t)(%s);", tLo, lo, tHi, hi)
	}
	return fmt.Sprintf("((%s){ .data = (%s > %s) ? (%s%sdata + %s) : NULL, .len = %s - %s })",
		g.cType(vt), tHi, tLo, tVal, dotOp, tLo, tHi, tLo)
}

func (g *generator) emitMemberExprC(b *strings.Builder, ex *ir.MemberExpr) string {
	// Enum member, stdlib constant (time.MS), or imported package constant (pkg.CONST)?
	if id, ok := ex.Base.(*ir.IdentExpr); ok {
		if id.Name == "this" {
			return "self->" + mangleField(ex.Name)
		}
		if _, isLocal := g.varTypes[id.Name]; !isLocal {
			if mod := sema.GetStdModule(id.Name); mod != nil {
				if scnst, ok := mod.Consts[ex.Name]; ok {
					if scnst.IsFloat {
						return strconv.FormatFloat(scnst.FloatVal, 'g', -1, 64)
					}
					return fmt.Sprintf("%dULL", scnst.IntVal)
				}
			}
			for _, dep := range g.prog.ImportedPkgs {
				if dep.PkgName == id.Name {
					for _, gi := range dep.Globals {
						if gi.Name == ex.Name && gi.IsConst && gi.Val != nil {
							return g.constExprC(gi.Val)
						}
					}
				}
			}
			if et := ex.Type(); et != nil && et.Kind == sema.Enum {
				return fmt.Sprintf("KARSIS_ENUM_%s_%s", et.Canonical(), sema.LenPrefix(ex.Name))
			}
		}
	}
	// pkg.Enum.Member?
	if me, ok := ex.Base.(*ir.MemberExpr); ok {
		if id, ok := me.Base.(*ir.IdentExpr); ok {
			if pfx, ok := stdEnumPrefixes[id.Name+"."+me.Name]; ok {
				return pfx + ex.Name
			}
			if id.Name == "metal" {
				if mod := sema.GetStdModule("metal"); mod != nil {
					if et, ok := mod.Enums[me.Name]; ok && et.EnumInfo != nil {
						for _, m := range et.EnumInfo.Members {
							if m.Name == ex.Name {
								return fmt.Sprintf("%d", m.Value)
							}
						}
					}
				}
			}
			for _, dep := range g.prog.ImportedPkgs {
				if dep.PkgName == id.Name {
					for _, ei := range dep.Enums {
						if ei.Decl != nil && ei.Decl.Name == me.Name {
							return fmt.Sprintf("KARSIS_ENUM_%s_%s", ei.Type.Canonical(), sema.LenPrefix(ex.Name))
						}
					}
				}
			}
		}
	}
	// Direct zero-overhead AoSoA / cold-array / container field access:
	// tiledArr[i].field, tiledVec[i].field, tiledSlot[h].field, vec[i].field, slot[h].field
	if ie, ok := ex.Base.(*ir.IndexExpr); ok {
		if btt := ie.Target.Type(); btt != nil {
			bt := btt
			if bt.Kind == sema.Pointer && bt.Elem != nil {
				bt = bt.Elem
			}
			if bt.Tiled && (bt.Kind == sema.Array || bt.Kind == sema.Vec || bt.Kind == sema.Slot) {
				return g.emitTiledFieldAccess(b, ie, ex.Name)
			}
			if (bt.Kind == sema.Vec || bt.Kind == sema.Slot) && bt.Elem != nil && (bt.Elem.Kind == sema.Struct || bt.Elem.Kind == sema.Box) {
				return g.emitContainerFieldAccess(b, ie, ex.Name)
			}
		}
	}
	tt := ex.Base.Type()
	tC := g.emitExprC(b, ex.Base, nil)
	if ex.Name == "len" && tt != nil {
		if tt.Kind == sema.Array {
			return fmt.Sprintf("%dULL", tt.Len)
		}
		if tt.Kind == sema.Pointer && tt.Elem != nil && tt.Elem.Kind == sema.Array {
			return fmt.Sprintf("((size_t)%dULL)", tt.Elem.Len)
		}
		if tt.Kind == sema.View {
			return tC + ".len"
		}
	}
	if ex.AutoDeref {
		return tC + "->" + mangleField(ex.Name)
	}
	if tt != nil && tt.Kind == sema.Nullable {
		if g.opts.Hardened {
			if isSliceLvalue(ex.Base) {
				constQual := ""
				if g.isImmutLvalue(ex.Base) {
					constQual = "const "
				}
				tmp := g.nextTmp("OPT")
				g.line(b, "%s%s *%s = &(%s);", constQual, g.cType(tt), tmp, tC)
				g.line(b, "if (KARSIS_UNLIKELY(%s->valid != 1u)) KARSIS_FAULT_UNWIND();", tmp)
				return tmp + "->value." + mangleField(ex.Name)
			}
			tC = g.emitOptCheck(b, tC, tt)
		}
		return tC + ".value." + mangleField(ex.Name)
	}
	return stripOuterParens(tC) + "." + mangleField(ex.Name)
}

func (g *generator) isImmutLvalue(e ir.Expr) bool {
	if e == nil {
		return false
	}
	if tt := e.Type(); tt != nil && tt.IsImmut {
		return true
	}
	switch x := e.(type) {
	case *ir.IdentExpr:
		if x.Name == "this" {
			return g.curMethod != nil && g.curMethod.IsImmut
		}
		if _, isLocal := g.varTypes[x.Name]; !isLocal && g.isGlobal(x.Name) {
			return true
		}
	case *ir.MemberExpr:
		return g.isImmutLvalue(x.Base)
	case *ir.IndexExpr:
		return g.isImmutLvalue(x.Target)
	case *ir.DerefExpr:
		return g.isImmutLvalue(x.Operand)
	}
	return false
}
