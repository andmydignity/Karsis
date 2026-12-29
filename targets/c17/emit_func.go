package c17

import (
	"fmt"
	"strings"

	"karsis/ir"
	"karsis/sema"
	"karsis/syntax"
)

func methodTouchesSecret(mi *sema.MethodInstance) bool {
	if mi == nil {
		return false
	}
	if mi.HasSecret {
		return true
	}
	return mi.Owner != nil && mi.Owner.Type != nil && mi.Owner.Type.ContainsSecret()
}

func (g *generator) hasSecretTU() bool {
	if !(g.pkgMode || g.opts.Mode == "single") {
		return false
	}
	for _, si := range g.prog.Structs {
		for _, mi := range si.Methods {
			if methodTouchesSecret(mi) {
				return true
			}
		}
	}
	for _, fi := range g.prog.Funcs {
		if fi.HasSecret && fi.Name != "main" && !fi.IsProducer {
			return true
		}
	}
	return false
}

func (g *generator) emitFuncProtos() {
	secTU := g.hasSecretTU()
	for _, si := range g.prog.Structs {
		isStructPub := g.pkgMode && si.Decl != nil && si.Decl.Vis == syntax.VisPublic
		if si.Ctor != nil {
			var params []string
			params = append(params, si.CName+" *self")
			for _, p := range si.CtorParams {
				params = append(params, g.cType(p.Type)+" "+mangleVar(p.Name))
			}
			sig := fmt.Sprintf("void %s_CTOR(%s)", si.CName, strings.Join(params, ", "))
			if isStructPub {
				fmt.Fprintf(&g.pubHeaderBuf, "%s;\n", sig)
			} else if secTU {
				fmt.Fprintf(&g.protoBuf, "%s;\n", sig)
				fmt.Fprintf(&g.secretProtoBuf, "extern %s;\n", sig)
			} else {
				fmt.Fprintf(&g.protoBuf, "static %s;\n", sig)
			}
		}
		for _, mi := range si.Methods {
			isMethPub := isStructPub && mi.Decl != nil && mi.Decl.Vis == syntax.VisPublic
			if (g.pkgMode || g.opts.Mode == "single") && methodTouchesSecret(mi) {
				fmt.Fprintf(&g.pubHeaderBuf, "KARSIS_NOIPA %s;\n", g.methodSig(mi))
			} else if isMethPub {
				fmt.Fprintf(&g.pubHeaderBuf, "%s;\n", g.methodSig(mi))
			} else if secTU {
				sig := g.methodSig(mi)
				fmt.Fprintf(&g.protoBuf, "%s;\n", sig)
				fmt.Fprintf(&g.secretProtoBuf, "extern %s;\n", sig)
			} else {
				fmt.Fprintf(&g.protoBuf, "static %s;\n", g.methodSig(mi))
			}
		}
	}
	for _, fi := range g.prog.Funcs {
		if g.irFuncs[fi] == nil {
			continue
		}
		isPub := g.pkgMode && fi.Decl != nil && fi.Decl.Vis == syntax.VisPublic && fi.Name != "main"
		isSecSplit := (g.pkgMode || g.opts.Mode == "single") && fi.HasSecret && fi.Name != "main" && !fi.IsProducer
		qual := "static "
		dst := &g.protoBuf
		if isPub || isSecSplit {
			qual = ""
			dst = &g.pubHeaderBuf
		} else if secTU && fi.Name != "main" {
			qual = ""
		}
		if fi.HasSecret && fi.Name != "main" && !fi.IsProducer {
			qual = qual + "KARSIS_NOIPA "
		}
		if fi.IsProducer {
			pktC := g.cType(fi.Returns[0].Type)
			sig := fmt.Sprintf("%s %s(%s)", pktC, fi.CName, g.paramListC(fi.Params))
			fmt.Fprintf(dst, "%s%s;\n", qual, sig)
			if secTU && !isPub && !isSecSplit && fi.Name != "main" {
				fmt.Fprintf(&g.secretProtoBuf, "extern %s;\n", sig)
			}
		} else {
			sig := g.funcSig(fi)
			fmt.Fprintf(dst, "%s%s;\n", qual, sig)
			if secTU && !isPub && !isSecSplit && fi.Name != "main" {
				fmt.Fprintf(&g.secretProtoBuf, "extern %s;\n", sig)
			}
		}
	}
}

func (g *generator) paramListC(params []sema.ParamInfo) string {
	if len(params) == 0 {
		return "void"
	}
	parts := make([]string, len(params))
	for i, p := range params {
		parts[i] = g.cType(p.Type) + " " + mangleVar(p.Name)
	}
	return strings.Join(parts, ", ")
}

func isSecretScalarOutParam(rets []sema.ReturnInfo) bool {
	return len(rets) == 1 && rets[0].Type != nil && rets[0].Type.Kind != sema.Void && rets[0].Type.IsSecret
}

func isSecretScalarOutParamTypes(rets []*sema.Type) bool {
	return len(rets) == 1 && rets[0] != nil && rets[0].Kind != sema.Void && rets[0].IsSecret
}

func (g *generator) callerIsSecret() bool {
	if g.curFn != nil && g.curFn.HasSecret {
		return true
	}
	if g.curMethod != nil && methodTouchesSecret(g.curMethod) {
		return true
	}
	return false
}

func (g *generator) emitOptCheck(b *strings.Builder, expr string, optT *sema.Type) string {
	if !g.opts.Hardened || optT == nil || optT.Kind != sema.Nullable {
		return expr
	}
	tmp := g.nextTmp("OPT")
	g.line(b, "%s %s = %s;", g.cType(optT), tmp, expr)
	g.line(b, "if (KARSIS_UNLIKELY(%s.valid != 1u)) KARSIS_FAULT_UNWIND();", tmp)
	return tmp
}

func (g *generator) lowerContractExpr(e syntax.Expr) ir.Expr {
	if e == nil {
		return nil
	}
	tmp := *g.prog
	tmp.Structs = nil
	tmp.Funcs = []*sema.FuncInstance{{
		Decl: &syntax.FuncDecl{Body: syntax.FnBlock{Stmts: []syntax.Stmt{&syntax.ExprStmt{Expr: e}}}},
	}}
	if lp := ir.Lower(&tmp); lp != nil && len(lp.Funcs) == 1 && len(lp.Funcs[0].Body) == 1 {
		if es, ok := lp.Funcs[0].Body[0].(*ir.ExprStmt); ok {
			return es.Expr
		}
	}
	return nil
}

func (g *generator) emitContractChecks(b *strings.Builder, contracts []ir.ContractClause, kind ir.ContractKind, failStmt string) {
	for _, cc := range contracts {
		if cc.Kind != kind {
			continue
		}
		for _, pred := range cc.Predicates {
			cond := stripOuterParens(g.emitExprC(b, pred, sema.TBool))
			if failStmt == "KARSIS_BOUNDARY_FAIL();" {
				g.line(b, "if (KARSIS_UNLIKELY(!(%s))) %s", cond, failStmt)
			} else {
				g.line(b, "if (KARSIS_UNLIKELY(KARSIS_OBS((uint8_t)(!(%s))))) %s", cond, failStmt)
			}
		}
	}
}

func (g *generator) emitEnsureChecks(b *strings.Builder, contracts []ir.ContractClause) {
	if !g.opts.Hardened {
		return
	}
	g.emitContractChecks(b, contracts, ir.ContractEnsure, "KARSIS_FAULT_UNWIND();")
}

func (g *generator) currentContracts() []ir.ContractClause {
	if g.curMethod != nil {
		if fnIR := g.irMethods[g.curMethod]; fnIR != nil {
			return fnIR.Contracts
		}
		return nil
	}
	if g.curFn != nil {
		if fnIR := g.irFuncs[g.curFn]; fnIR != nil {
			return fnIR.Contracts
		}
		return nil
	}
	return nil
}

func (g *generator) emitSecretRetWipeNode(b *strings.Builder, tmp string, cType string) {
	cn := g.nextTmp("SRW")
	g.line(b, "KARSIS_CLEANUP_NODE_T %s;", cn)
	g.line(b, "KARSIS_CLEANUP_NODE_INIT_WIPE(&%s, &%s, sizeof(%s));", cn, tmp, cType)
	g.line(b, "KARSIS_CLEANUP_PUSH(&%s);", cn)
	if len(g.exitStack) > 0 {
		top := len(g.exitStack) - 1
		g.exitStack[top] = append(g.exitStack[top], exitEntry{cln: fmt.Sprintf("KARSIS_CLEANUP_POP(&%s); KARSIS_WIPE_BYTES(&%s, sizeof(%s));", cn, tmp, tmp)})
	}
}

func (g *generator) emitReturnParamsC(rets []sema.ReturnInfo) (retC string, params []string) {
	retC = "void"
	if isSecretScalarOutParam(rets) {
		params = append(params, fmt.Sprintf("%s *ret_0", g.cType(rets[0].Type)))
	} else if len(rets) == 1 && rets[0].Type.Kind != sema.Void {
		retC = g.cType(rets[0].Type)
	} else if len(rets) > 1 {
		for i, r := range rets {
			params = append(params, fmt.Sprintf("%s *ret_%d", g.cType(r.Type), i))
		}
	}
	return retC, params
}

func (g *generator) funcSig(fi *sema.FuncInstance) string {
	retC, params := g.emitReturnParamsC(fi.Returns)
	for _, p := range fi.Params {
		params = append(params, g.cType(p.Type)+" "+mangleVar(p.Name))
	}
	if len(params) == 0 {
		params = append(params, "void")
	}
	return fmt.Sprintf("%s %s(%s)", retC, fi.CName, strings.Join(params, ", "))
}

func (g *generator) methodSig(mi *sema.MethodInstance) string {
	retC, params := g.emitReturnParamsC(mi.Returns)
	if mi.IsImmut {
		params = append(params, "const "+mi.Owner.CName+" *self")
	} else {
		params = append(params, mi.Owner.CName+" *self")
	}
	for _, p := range mi.Params {
		params = append(params, g.cType(p.Type)+" "+mangleVar(p.Name))
	}
	return fmt.Sprintf("%s %s(%s)", retC, mi.CName, strings.Join(params, ", "))
}

func (g *generator) emitFuncBodies() {
	// Struct constructors and methods
	for _, si := range g.prog.Structs {
		if si.Ctor != nil {
			g.emitCtorBody(si)
		}
		for _, mi := range si.Methods {
			g.emitMethodBody(mi)
		}
	}
	// Functions
	for _, fi := range g.prog.Funcs {
		if g.irFuncs[fi] == nil {
			continue
		}
		if fi.IsProducer {
			g.emitProducer(fi)
		} else {
			g.emitFuncBody(fi)
		}
	}
}

func (g *generator) emitCtorBody(si *sema.StructInstance) {
	var params []string
	params = append(params, si.CName+" *self")
	g.varTypes = map[string]*sema.Type{"this": si.Type}
	for _, p := range si.CtorParams {
		g.varTypes[p.Name] = p.Type
		params = append(params, g.cType(p.Type)+" "+mangleVar(p.Name))
	}
	isStructPub := g.pkgMode && si.Decl != nil && si.Decl.Vis == syntax.VisPublic
	ctorQual := "static "
	if isStructPub || g.hasSecretTU() {
		ctorQual = ""
	}
	fmt.Fprintf(&g.bodyBuf, "%svoid %s_CTOR(%s) {\n", ctorQual, si.CName, strings.Join(params, ", "))
	g.indent = 1
	g.exitStack = [][]exitEntry{nil}
	g.retNames = nil
	g.retTypes = nil
	g.line(&g.bodyBuf, "KARSIS_ZERO_OBJ(*self);")
	ctorIR := g.irCtors[si]
	if g.opts.Hardened && ctorIR != nil {
		g.emitContractChecks(&g.bodyBuf, ctorIR.Contracts, ir.ContractRequire, "KARSIS_FAULT_UNWIND();")
	}
	if ctorIR != nil {
		for _, st := range ctorIR.Body {
			g.emitStmt(&g.bodyBuf, st)
		}
	}
	g.emitBlockExit(&g.bodyBuf)
	g.indent = 0
	g.bodyBuf.WriteString("}\n\n")
}

func (g *generator) emitCallableBody(target *strings.Builder, rets []sema.ReturnInfo, body []ir.Stmt, contracts []ir.ContractClause, isSec bool, updateSP bool, isService bool) {
	g.indent = 1
	if updateSP {
		g.line(target, "KARSIS_SP_LOW_UPDATE(KARSIS_GET_SP());")
	}
	g.exitStack = [][]exitEntry{nil}
	if !isService {
		g.streamCleanupNodes = make(map[string]string)
	}
	g.retNames = nil
	g.retTypes = nil
	g.retWipes = nil
	for _, r := range rets {
		g.retNames = append(g.retNames, r.Name)
		g.retTypes = append(g.retTypes, r.Type)
		if r.Name != "" && r.Type.Kind != sema.Void {
			g.varTypes[r.Name] = r.Type
			rv := mangleVar(r.Name)
			g.line(target, "%s %s = {0};", g.cType(r.Type), rv)
			if !isService && r.Type.ContainsSecret() && (isSecretScalarOutParam(rets) || len(rets) > 1) {
				g.registerRetWipe(target, rv)
			}
		}
	}
	if g.opts.Hardened && len(contracts) > 0 {
		g.emitContractChecks(target, contracts, ir.ContractRequire, "KARSIS_FAULT_UNWIND();")
	}
	if isService {
		g.loopDepth = 0
	}
	for _, st := range body {
		g.emitStmt(target, st)
	}
	g.emitBlockExit(target)
	if g.opts.Hardened && len(contracts) > 0 && (len(rets) == 0 || (len(rets) == 1 && rets[0].Type.Kind == sema.Void)) {
		g.emitEnsureChecks(target, contracts)
	}
	if !isService && isSecretScalarOutParam(rets) && rets[0].Name != "" {
		g.line(target, "*ret_0 = %s;", mangleVar(rets[0].Name))
	}
	if !isService {
		g.emitRetWipes(target)
	}
	if isSec && (isService || len(rets) == 0 || (len(rets) == 1 && rets[0].Type.Kind == sema.Void) || len(rets) > 1 || isSecretScalarOutParam(rets)) {
		g.line(target, "KARSIS_SCRUB_REGS();")
	}
	g.indent = 0
	target.WriteString("}\n\n")
}

func (g *generator) emitMethodBody(mi *sema.MethodInstance) {
	g.curMethod = mi
	g.curFn = nil
	g.inProd = false
	g.prodClearUW = ""
	g.varTypes = map[string]*sema.Type{"this": mi.Owner.Type}
	for _, p := range mi.Params {
		g.varTypes[p.Name] = p.Type
	}
	isSec := methodTouchesSecret(mi)
	isSecSplit := (g.pkgMode || g.opts.Mode == "single") && isSec
	target := &g.bodyBuf
	isStructPub := g.pkgMode && mi.Owner != nil && mi.Owner.Decl != nil && mi.Owner.Decl.Vis == syntax.VisPublic
	isMethPub := isStructPub && mi.Decl != nil && mi.Decl.Vis == syntax.VisPublic
	qual := "static "
	if isSecSplit {
		target = &g.secretBuf
		qual = "KARSIS_NOIPA "
	} else if isMethPub || g.hasSecretTU() {
		qual = ""
	}
	fmt.Fprintf(target, "%s%s {\n", qual, g.methodSig(mi))
	var body []ir.Stmt
	var contracts []ir.ContractClause
	if fnIR := g.irMethods[mi]; fnIR != nil {
		body = fnIR.Body
		contracts = fnIR.Contracts
	}
	g.emitCallableBody(target, mi.Returns, body, contracts, isSec, isSec, false)
	g.curMethod = nil
}

func (g *generator) emitFuncBody(fi *sema.FuncInstance) {
	g.curFn = fi
	g.curMethod = nil
	g.inProd = false
	g.prodClearUW = ""
	g.varTypes = make(map[string]*sema.Type)
	g.streamCleanupNodes = make(map[string]string)
	for _, p := range fi.Params {
		g.varTypes[p.Name] = p.Type
	}
	isSecSplit := (g.pkgMode || g.opts.Mode == "single") && fi.HasSecret && fi.Name != "main" && !fi.IsProducer
	target := &g.bodyBuf
	if isSecSplit {
		target = &g.secretBuf
	}
	if fi.Decl != nil && fi.Decl.Pos.Line > 0 && fi.Decl.Pos.File != "" {
		g.emitCommentsBefore(target, fi.Decl.Pos)
		fmt.Fprintf(target, "#line %d %q\n", fi.Decl.Pos.Line, fi.Decl.Pos.File)
	}
	qual := "static "
	if (g.pkgMode && fi.Decl != nil && fi.Decl.Vis == syntax.VisPublic && fi.Name != "main") || isSecSplit || (g.hasSecretTU() && fi.Name != "main") {
		qual = ""
	}
	if fi.HasSecret && fi.Name != "main" {
		qual = qual + "KARSIS_NOIPA "
	}
	fmt.Fprintf(target, "%s%s {\n", qual, g.funcSig(fi))
	var body []ir.Stmt
	var contracts []ir.ContractClause
	if fnIR := g.irFuncs[fi]; fnIR != nil {
		body = fnIR.Body
		contracts = fnIR.Contracts
	}
	g.emitCallableBody(target, fi.Returns, body, contracts, fi.HasSecret, fi.HasSecret && fi.Name != "main", false)
	g.curFn = nil
}

func (g *generator) emitProducer(fi *sema.FuncInstance) {
	strT := fi.Returns[0].Type
	chType := "KARSIS_" + strT.Canonical()
	argsStruct := fi.CName + "_ARGS"
	retName := fi.Returns[0].Name

	fmt.Fprintf(&g.bodyBuf, "typedef struct %s {\n", argsStruct)
	fmt.Fprintf(&g.bodyBuf, "    %s *ch;\n", chType)
	for _, p := range fi.Params {
		fmt.Fprintf(&g.bodyBuf, "    %s %s;\n", g.cType(p.Type), mangleVar(p.Name))
	}
	g.bodyBuf.WriteString("} " + argsStruct + ";\n")

	clearUWName := fi.CName + "_CLEAR_UW"
	fmt.Fprintf(&g.bodyBuf, "static void %s(void *KARSIS_UW_P) {\n", clearUWName)
	fmt.Fprintf(&g.bodyBuf, "    %s *KARSIS_UW_CH = (%s *)KARSIS_UW_P;\n", chType, chType)
	fmt.Fprintf(&g.bodyBuf, "    if (!KARSIS_UW_CH) return;\n")
	fmt.Fprintf(&g.bodyBuf, "    pthread_mutex_lock(&KARSIS_UW_CH->mtx); KARSIS_UW_CH->upstream_wake = NULL; KARSIS_UW_CH->upstream_ctx = NULL; pthread_mutex_unlock(&KARSIS_UW_CH->mtx);\n")
	fmt.Fprintf(&g.bodyBuf, "}\n")

	var bodyParams []string
	var bodyArgs []string
	bodyParams = append(bodyParams, chType+" *"+mangleVar(retName))
	bodyArgs = append(bodyArgs, mangleVar(retName))
	for _, p := range fi.Params {
		bodyParams = append(bodyParams, g.cType(p.Type)+" "+mangleVar(p.Name))
		bodyArgs = append(bodyArgs, mangleVar(p.Name))
	}
	bodyFn := fi.CName + "_BODY"
	fmt.Fprintf(&g.bodyBuf, "static KARSIS_NOIPA void %s(%s) {\n", bodyFn, strings.Join(bodyParams, ", "))
	g.indent = 1
	g.varTypes = map[string]*sema.Type{retName: strT}
	for _, p := range fi.Params {
		g.varTypes[p.Name] = p.Type
	}
	g.streamCleanupNodes = make(map[string]string)
	g.inProd = true
	g.prodRet = mangleVar(retName)
	g.prodClearUW = clearUWName
	g.exitStack = [][]exitEntry{nil}
	g.retNames = []string{retName}
	g.retTypes = []*sema.Type{strT}
	for _, p := range fi.Params {
		if p.Type.Kind == sema.Stream {
			pVar := mangleVar(p.Name)
			cn := g.nextTmp("PCN")
			g.line(&g.bodyBuf, "KARSIS_CLEANUP_NODE_T %s;", cn)
			g.line(&g.bodyBuf, "KARSIS_CLEANUP_NODE_INIT_FN(&%s, %s, KARSIS_%s_join); KARSIS_CLEANUP_PUSH(&%s);", cn, pVar, p.Type.Canonical(), cn)
			g.streamCleanupNodes[pVar] = cn
			g.exitStack[len(g.exitStack)-1] = append(g.exitStack[len(g.exitStack)-1],
				exitEntry{cln: fmt.Sprintf("KARSIS_CLEANUP_POP(&%s); if (%s) KARSIS_%s_join(%s);", cn, pVar, p.Type.Canonical(), pVar)})
		}
	}
	if fnIR := g.irFuncs[fi]; fnIR != nil {
		for _, st := range fnIR.Body {
			g.emitStmt(&g.bodyBuf, st)
		}
	}
	g.emitBlockExit(&g.bodyBuf)
	g.indent = 0
	g.bodyBuf.WriteString("}\n")
	g.inProd = false
	g.prodClearUW = ""

	fmt.Fprintf(&g.bodyBuf, "static KARSIS_STUB_ATTR void *%s_THREAD(void *KARSIS_RAW) {\n", fi.CName)
	g.indent = 1
	g.line(&g.bodyBuf, "%s *KARSIS_PA = (%s *)KARSIS_RAW;", argsStruct, argsStruct)
	g.line(&g.bodyBuf, "%s *%s = KARSIS_PA->ch;", chType, mangleVar(retName))
	for _, p := range fi.Params {
		g.line(&g.bodyBuf, "%s %s = KARSIS_PA->%s;", g.cType(p.Type), mangleVar(p.Name), mangleVar(p.Name))
	}
	g.line(&g.bodyBuf, "free(KARSIS_PA);")
	g.line(&g.bodyBuf, "KARSIS_SP_LOW_SET(KARSIS_GET_SP());")
	g.line(&g.bodyBuf, "KARSIS_ENV_T KARSIS_PENV = {0};")
	g.line(&g.bodyBuf, "KARSIS_PENV.is_producer = 1;")
	g.line(&g.bodyBuf, "KARSIS_PENV.cancel_fd = %s->cancel_pipe[0];", mangleVar(retName))
	g.line(&g.bodyBuf, "KARSIS_PENV.cleanup_mark = KARSIS_CLEANUP_LIST;")
	g.line(&g.bodyBuf, "KARSIS_ACTIVE_ENV = &KARSIS_PENV;")
	g.line(&g.bodyBuf, "if (setjmp(KARSIS_PENV.buf) == 0) {")
	g.indent++
	g.line(&g.bodyBuf, "%s(%s);", bodyFn, strings.Join(bodyArgs, ", "))
	g.indent--
	g.line(&g.bodyBuf, "} else {")
	g.indent++
	g.line(&g.bodyBuf, "KARSIS_CLEANUP_ALL();")
	g.indent--
	g.line(&g.bodyBuf, "}")
	g.line(&g.bodyBuf, "KARSIS_ACTIVE_ENV = NULL;")
	g.line(&g.bodyBuf, "KARSIS_WIPE_BYTES(&KARSIS_PENV, sizeof(KARSIS_PENV));")
	g.line(&g.bodyBuf, "%s_close_write(%s);", chType, mangleVar(retName))
	if g.anyHasSecret() {
		g.line(&g.bodyBuf, "KARSIS_SCRUB_STACK_AND_RESET();")
		g.line(&g.bodyBuf, "KARSIS_SCRUB_REGS();")
	}
	g.line(&g.bodyBuf, "%s_task_finish(%s);", chType, mangleVar(retName))
	g.line(&g.bodyBuf, "return NULL;")
	g.indent = 0
	g.bodyBuf.WriteString("}\n")
	fmt.Fprintf(&g.bodyBuf, "static void %s_TASK(void *p) { (void)%s_THREAD(p); }\n", fi.CName, fi.CName)

	// Spawn wrapper
	qual := "static "
	if (g.pkgMode && fi.Decl != nil && fi.Decl.Vis == syntax.VisPublic && fi.Name != "main") || (g.hasSecretTU() && fi.Name != "main") {
		qual = ""
	}
	fmt.Fprintf(&g.bodyBuf, "%s%s *%s(%s) {\n", qual, chType, fi.CName, g.paramListC(fi.Params))
	g.indent = 1
	if fnIR := g.irFuncs[fi]; g.opts.Hardened && fnIR != nil && len(fnIR.Contracts) > 0 {
		prevVT := g.varTypes
		g.varTypes = make(map[string]*sema.Type)
		for _, p := range fi.Params {
			g.varTypes[p.Name] = p.Type
		}
		g.emitContractChecks(&g.bodyBuf, fnIR.Contracts, ir.ContractRequire, "KARSIS_FAULT_UNWIND();")
		g.varTypes = prevVT
	}
	g.line(&g.bodyBuf, "%s *ch = (%s *)calloc(1, sizeof(%s));", chType, chType, chType)
	g.line(&g.bodyBuf, "if (!ch) KARSIS_FAULT_UNWIND();")
	g.line(&g.bodyBuf, "pthread_mutex_init(&ch->mtx, NULL);")
	g.line(&g.bodyBuf, "pthread_cond_init(&ch->cond, NULL);")
	g.line(&g.bodyBuf, "ch->cancel_pipe[0] = -1; ch->cancel_pipe[1] = -1;")
	g.line(&g.bodyBuf, "if (pipe(ch->cancel_pipe) == 0) { fcntl(ch->cancel_pipe[0], F_SETFL, O_NONBLOCK); fcntl(ch->cancel_pipe[1], F_SETFL, O_NONBLOCK); }")
	g.line(&g.bodyBuf, "%s *args = (%s *)calloc(1, sizeof(%s));", argsStruct, argsStruct, argsStruct)
	g.line(&g.bodyBuf, "if (!args) goto fail;")
	g.line(&g.bodyBuf, "args->ch = ch;")
	for _, p := range fi.Params {
		g.line(&g.bodyBuf, "args->%s = %s;", mangleVar(p.Name), mangleVar(p.Name))
	}
	g.line(&g.bodyBuf, "if (karsis_ws_global_submit(%s_TASK, args)) { ch->pooled = 1; }", fi.CName)
	g.line(&g.bodyBuf, "else if (pthread_create(&ch->th, NULL, %s_THREAD, args) != 0) goto fail;", fi.CName)
	g.line(&g.bodyBuf, "ch->started = 1;")
	g.line(&g.bodyBuf, "return ch;")
	g.indent = 0
	g.bodyBuf.WriteString("fail:\n")
	g.indent = 1
	for _, p := range fi.Params {
		if p.Type.Kind == sema.Stream {
			pCh := "KARSIS_" + p.Type.Canonical()
			g.line(&g.bodyBuf, "%s_join(%s);", pCh, mangleVar(p.Name))
		}
	}
	g.line(&g.bodyBuf, "if (ch->cancel_pipe[0] >= 0) close(ch->cancel_pipe[0]);")
	g.line(&g.bodyBuf, "if (ch->cancel_pipe[1] >= 0) close(ch->cancel_pipe[1]);")
	g.line(&g.bodyBuf, "pthread_cond_destroy(&ch->cond); pthread_mutex_destroy(&ch->mtx);")
	g.line(&g.bodyBuf, "free(args); free(ch); KARSIS_FAULT_UNWIND();")
	g.indent = 0
	g.bodyBuf.WriteString("}\n\n")
}

func (g *generator) anyHasSecret() bool {
	if g.prog.HasSecret {
		return true
	}
	seen := make(map[*sema.CheckedProgram]bool)
	var visit func(p *sema.CheckedProgram) bool
	visit = func(p *sema.CheckedProgram) bool {
		if p == nil || seen[p] {
			return false
		}
		seen[p] = true
		if p.HasSecret {
			return true
		}
		for _, dep := range p.ImportedPkgs {
			if visit(dep) {
				return true
			}
		}
		return false
	}
	return visit(g.prog)
}

func (g *generator) emitMainWrapper() {
	var userMain *sema.FuncInstance
	for _, fi := range g.prog.Funcs {
		if fi.Name == "main" {
			userMain = fi
			break
		}
	}
	if userMain == nil {
		return
	}
	scrub := ""
	if g.anyHasSecret() {
		scrub = "    KARSIS_SCRUB_STACK_AND_RESET();\n    KARSIS_SCRUB_REGS();\n"
	}
	retI32 := len(userMain.Returns) == 1 && userMain.Returns[0].Type.Kind == sema.I32
	g.bodyBuf.WriteString("int main(int argc, char **argv) {\n#if !defined(KARSIS_METAL)\n    KARSIS_ARGC = argc; KARSIS_ARGV = argv;\n    signal(SIGPIPE, SIG_IGN);\n#else\n    (void)argc; (void)argv;\n#endif\n    KARSIS_SP_LOW_SET(KARSIS_GET_SP());\n")
	if g.opts.SelfTest {
		fmt.Fprintf(&g.bodyBuf, "    %s();\n", g.postRuntimeName())
	}
	if retI32 {
		fmt.Fprintf(&g.bodyBuf, "    int32_t rc = karsis_user_main();\n    KARSIS_CLEANUP_ALL();\n%s    return (int)rc;\n}\n", scrub)
	} else {
		fmt.Fprintf(&g.bodyBuf, "    karsis_user_main();\n    KARSIS_CLEANUP_ALL();\n%s    return 0;\n}\n", scrub)
	}
}

func (g *generator) postRuntimeName() string {
	pkg := g.prog.PkgPath
	if pkg == "" {
		pkg = "main"
	}
	if g.prog.LibPrefix != "" {
		return "KARSIS_POST_RUNTIME_" + g.prog.LibPrefix + "_" + pkg
	}
	return "KARSIS_POST_RUNTIME_" + pkg
}
