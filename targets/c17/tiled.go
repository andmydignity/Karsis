package c17

import (
	"fmt"
	"strings"

	"karsis/ir"
	"karsis/sema"
)

const tiledLaneWidth = 8

func isColdField(elem *sema.Type, name string) bool {
	if elem == nil || elem.StructInfo == nil {
		return false
	}
	for _, f := range elem.StructInfo.Fields {
		if f.Name == name {
			return f.Cold
		}
	}
	return false
}

func (g *generator) emitTiledStructDefs(dst *strings.Builder, name string, elem *sema.Type) (hasHot, hasCold bool, scatterBody, gatherBody string) {
	elemC := g.cType(elem)
	var hotFields, coldFields strings.Builder
	var gather, scatter strings.Builder
	fmt.Fprintf(&gather, "%s out = {0};\n", elemC)

	if elem.StructInfo != nil {
		for _, f := range elem.StructInfo.Fields {
			ftC := g.cType(f.Type)
			fn := mangleField(f.Name)
			if f.Cold {
				hasCold = true
				fmt.Fprintf(&coldFields, "    %s %s;\n", ftC, fn)
				fmt.Fprintf(&gather, "    out.%s = a->cold[idx].%s;\n", fn, fn)
				fmt.Fprintf(&scatter, "    a->cold[idx].%s = val.%s;\n", fn, fn)
			} else {
				hasHot = true
				fmt.Fprintf(&hotFields, "    %s %s[%d];\n", ftC, fn, tiledLaneWidth)
				fmt.Fprintf(&gather, "    out.%s = a->hot[idx >> 3].%s[idx & 7u];\n", fn, fn)
				fmt.Fprintf(&scatter, "    a->hot[idx >> 3].%s[idx & 7u] = val.%s;\n", fn, fn)
			}
		}
	}
	fmt.Fprintf(&gather, "    return out;")

	if hasHot {
		fmt.Fprintf(dst, "typedef struct %s_CHUNK {\n%s} %s_CHUNK;\n", name, hotFields.String(), name)
	}
	if hasCold {
		fmt.Fprintf(dst, "typedef struct %s_COLD {\n%s} %s_COLD;\n", name, coldFields.String(), name)
	}
	return hasHot, hasCold, scatter.String(), gather.String()
}

func (g *generator) emitTiledArrayWrapper(dst *strings.Builder, t *sema.Type) {
	key := t.Canonical()
	name := "KARSIS_" + key
	elemC := g.cType(t.Elem)
	chunks := (t.Len + tiledLaneWidth - 1) / tiledLaneWidth
	if chunks == 0 {
		chunks = 1
	}

	var sb strings.Builder
	fmt.Fprintf(&sb, "#ifndef KARSIS_DEF_%s\n#define KARSIS_DEF_%s\n", key, key)
	hasHot, hasCold, scatter, gather := g.emitTiledStructDefs(&sb, name, t.Elem)
	fmt.Fprintf(&sb, "typedef struct %s {\n", name)
	if hasHot {
		fmt.Fprintf(&sb, "    %s_CHUNK hot[%d];\n", name, chunks)
	}
	if hasCold {
		fmt.Fprintf(&sb, "    %s_COLD cold[%d];\n", name, t.Len)
	}
	if !hasHot && !hasCold {
		sb.WriteString("    uint8_t _empty;\n")
	}
	fmt.Fprintf(&sb, "} %s;\n", name)
	fmt.Fprintf(&sb, "static inline %s %s_get(const %s *a, size_t idx) {\n    %s\n}\n", elemC, name, name, gather)
	fmt.Fprintf(&sb, "static inline void %s_set(%s *a, size_t idx, %s val) {\n%s}\n", name, name, elemC, scatter)
	sb.WriteString("#endif\n")
	dst.WriteString(sb.String())
}

func (g *generator) emitTiledVecWrapper(dst *strings.Builder, t *sema.Type) {
	key := t.Canonical()
	name := "KARSIS_" + key
	elemC := g.cType(t.Elem)
	optT := sema.MakeNullable(t.Elem)
	g.ensureOptWrapper(optT)
	optC := g.cType(optT)

	var sb strings.Builder
	fmt.Fprintf(&sb, "#ifndef KARSIS_DEF_%s\n#define KARSIS_DEF_%s\n", key, key)
	hasHot, hasCold, scatter, gather := g.emitTiledStructDefs(&sb, name, t.Elem)
	fmt.Fprintf(&sb, "typedef struct %s {\n", name)
	if hasHot {
		fmt.Fprintf(&sb, "    %s_CHUNK *hot;\n", name)
	}
	if hasCold {
		fmt.Fprintf(&sb, "    %s_COLD *cold;\n", name)
	}
	sb.WriteString("    size_t len;\n    size_t cap;\n")
	fmt.Fprintf(&sb, "} %s;\n", name)

	// free
	fmt.Fprintf(&sb, "static inline void %s_free(void *p) {\n    %s *v = (%s *)p;\n", name, name, name)
	if hasHot {
		sb.WriteString("    free(v->hot); v->hot = NULL;\n")
	}
	if hasCold {
		sb.WriteString("    free(v->cold); v->cold = NULL;\n")
	}
	sb.WriteString("    v->len = 0; v->cap = 0;\n}\n")

	// reserve (rounds up to multiple of 8 lanes)
	fmt.Fprintf(&sb, "static inline void %s_reserve(%s *v, size_t n) {\n", name, name)
	sb.WriteString("    if (n <= v->cap) return;\n")
	sb.WriteString("    size_t chunks = (n + 7u) >> 3;\n")
	sb.WriteString("    size_t nc = chunks << 3;\n")
	if hasHot {
		fmt.Fprintf(&sb, "    %s_CHUNK *nh = (%s_CHUNK *)realloc(v->hot, chunks * sizeof(%s_CHUNK));\n", name, name, name)
		sb.WriteString("    if (!nh) KARSIS_FAULT_UNWIND();\n    v->hot = nh;\n")
	}
	if hasCold {
		fmt.Fprintf(&sb, "    %s_COLD *ncold = (%s_COLD *)realloc(v->cold, nc * sizeof(%s_COLD));\n", name, name, name)
		sb.WriteString("    if (!ncold) KARSIS_FAULT_UNWIND();\n    v->cold = ncold;\n")
	}
	sb.WriteString("    v->cap = nc;\n}\n")

	// get / set / push / pop / tryGet
	fmt.Fprintf(&sb, "static inline %s %s_get(const %s *a, size_t idx) {\n    if (idx >= a->len) KARSIS_FAULT_UNWIND();\n    %s\n}\n", elemC, name, name, gather)
	fmt.Fprintf(&sb, "static inline void %s_set(%s *a, size_t idx, %s val) {\n    if (idx >= a->len) KARSIS_FAULT_UNWIND();\n%s}\n", name, name, elemC, scatter)
	fmt.Fprintf(&sb, "static inline size_t %s_push(%s *v, %s val) {\n    if (v->len == v->cap) { %s_reserve(v, v->cap ? v->cap * 2u : 8u); }\n    size_t idx = v->len++;\n    %s_set(v, idx, val);\n    return idx;\n}\n", name, name, elemC, name, name)
	fmt.Fprintf(&sb, "static inline %s %s_pop(%s *v) {\n    if (v->len == 0) return (%s)KARSIS_ZERO_DECL;\n    size_t idx = --v->len;\n    %s val = {0};\n    {\n        const %s *a = v;\n        %s out = {0};\n", optC, name, name, optC, elemC, name, elemC)
	if t.Elem.StructInfo != nil {
		for _, f := range t.Elem.StructInfo.Fields {
			fn := mangleField(f.Name)
			if f.Cold {
				fmt.Fprintf(&sb, "        out.%s = a->cold[idx].%s;\n", fn, fn)
			} else {
				fmt.Fprintf(&sb, "        out.%s = a->hot[idx >> 3].%s[idx & 7u];\n", fn, fn)
			}
		}
	}
	fmt.Fprintf(&sb, "        val = out;\n    }\n    return (%s){ .value = val, .valid = 1u };\n}\n", optC)
	fmt.Fprintf(&sb, "static inline %s %s_tryGet(const %s *v, size_t idx) {\n    if (idx >= v->len) return (%s)KARSIS_ZERO_DECL;\n    return (%s){ .value = %s_get(v, idx), .valid = 1u };\n}\n", optC, name, name, optC, optC, name)
	sb.WriteString("#endif\n")
	dst.WriteString(sb.String())
}

func (g *generator) emitTiledSlotWrapper(dst *strings.Builder, t *sema.Type) {
	key := t.Canonical()
	name := "KARSIS_" + key
	elemC := g.cType(t.Elem)
	optT := sema.MakeNullable(t.Elem)
	g.ensureOptWrapper(optT)
	optC := g.cType(optT)

	var sb strings.Builder
	fmt.Fprintf(&sb, "#ifndef KARSIS_DEF_%s\n#define KARSIS_DEF_%s\n", key, key)
	var hotFields, coldFields strings.Builder
	var gather, scatter strings.Builder
	hasCold := false
	hotFields.WriteString("    uint8_t alive[8];\n    uint32_t gen[8];\n")
	fmt.Fprintf(&gather, "%s out = {0};\n", elemC)
	if t.Elem.StructInfo != nil {
		for _, f := range t.Elem.StructInfo.Fields {
			ftC := g.cType(f.Type)
			fn := mangleField(f.Name)
			if f.Cold {
				hasCold = true
				fmt.Fprintf(&coldFields, "    %s %s;\n", ftC, fn)
				fmt.Fprintf(&gather, "    out.%s = a->cold[idx].%s;\n", fn, fn)
				fmt.Fprintf(&scatter, "    a->cold[idx].%s = val.%s;\n", fn, fn)
			} else {
				fmt.Fprintf(&hotFields, "    %s %s[8];\n", ftC, fn)
				fmt.Fprintf(&gather, "    out.%s = a->hot[idx >> 3].%s[idx & 7u];\n", fn, fn)
				fmt.Fprintf(&scatter, "    a->hot[idx >> 3].%s[idx & 7u] = val.%s;\n", fn, fn)
			}
		}
	}
	fmt.Fprintf(&gather, "    return out;")
	fmt.Fprintf(&sb, "typedef struct %s_CHUNK {\n%s} %s_CHUNK;\n", name, hotFields.String(), name)
	if hasCold {
		fmt.Fprintf(&sb, "typedef struct %s_COLD {\n%s} %s_COLD;\n", name, coldFields.String(), name)
	}
	fmt.Fprintf(&sb, "typedef struct %s {\n    %s_CHUNK *hot;\n", name, name)
	if hasCold {
		fmt.Fprintf(&sb, "    %s_COLD *cold;\n", name)
	}
	sb.WriteString("    size_t cap;\n    size_t live;\n    uint64_t instance_id;\n")
	fmt.Fprintf(&sb, "} %s;\n", name)
	fmt.Fprintf(&sb, "static inline void %s_free(void *p) {\n    %s *s = (%s *)p;\n    free(s->hot); s->hot = NULL;\n", name, name, name)
	if hasCold {
		sb.WriteString("    free(s->cold); s->cold = NULL;\n")
	}
	sb.WriteString("    s->cap = 0; s->live = 0;\n}\n")
	fmt.Fprintf(&sb, "static inline uint8_t %s_contains(const %s *s, KARSIS_SLOT_HANDLE h) {\n    return (h.instance_id == s->instance_id && h.idx < s->cap && s->hot[h.idx >> 3].alive[h.idx & 7u] && s->hot[h.idx >> 3].gen[h.idx & 7u] == h.gen) ? 1u : 0u;\n}\n", name, name)
	fmt.Fprintf(&sb, "static inline KARSIS_SLOT_HANDLE %s_insert(%s *a, %s val) {\n", name, name, elemC)
	sb.WriteString("    for (size_t i = 0; i < a->cap; i++) {\n")
	sb.WriteString("        if (!a->hot[i >> 3].alive[i & 7u] && a->hot[i >> 3].gen[i & 7u] < UINT32_MAX) {\n")
	sb.WriteString("            size_t idx = i;\n")
	sb.WriteString(scatter.String())
	sb.WriteString("            a->hot[i >> 3].alive[i & 7u] = 1u; a->live++;\n")
	sb.WriteString("            return (KARSIS_SLOT_HANDLE){(uint32_t)i, a->hot[i >> 3].gen[i & 7u], a->instance_id};\n        }\n    }\n")
	sb.WriteString("    size_t nc = a->cap ? a->cap * 2u : 8u;\n")
	sb.WriteString("    size_t chunks = (nc + 7u) >> 3; nc = chunks << 3;\n")
	fmt.Fprintf(&sb, "    %s_CHUNK *nh = (%s_CHUNK *)realloc(a->hot, chunks * sizeof(%s_CHUNK));\n", name, name, name)
	sb.WriteString("    if (!nh) KARSIS_FAULT_UNWIND();\n    a->hot = nh;\n")
	if hasCold {
		fmt.Fprintf(&sb, "    %s_COLD *ncold = (%s_COLD *)realloc(a->cold, nc * sizeof(%s_COLD));\n", name, name, name)
		sb.WriteString("    if (!ncold) KARSIS_FAULT_UNWIND();\n    a->cold = ncold;\n")
	}
	sb.WriteString("    for (size_t i = a->cap; i < nc; i++) { a->hot[i >> 3].alive[i & 7u] = 0u; a->hot[i >> 3].gen[i & 7u] = 1u; }\n")
	sb.WriteString("    size_t idx = a->cap; a->cap = nc;\n")
	sb.WriteString(scatter.String())
	sb.WriteString("    a->hot[idx >> 3].alive[idx & 7u] = 1u; a->live++;\n")
	sb.WriteString("    return (KARSIS_SLOT_HANDLE){(uint32_t)idx, a->hot[idx >> 3].gen[idx & 7u], a->instance_id};\n}\n")
	fmt.Fprintf(&sb, "static inline %s %s_get(const %s *a, KARSIS_SLOT_HANDLE h) {\n    if (!%s_contains(a, h)) KARSIS_FAULT_UNWIND();\n    size_t idx = h.idx;\n    %s\n}\n", elemC, name, name, name, gather.String())
	fmt.Fprintf(&sb, "static inline %s %s_tryGet(const %s *a, KARSIS_SLOT_HANDLE h) {\n    if (!%s_contains(a, h)) return (%s)KARSIS_ZERO_DECL;\n    return (%s){ .value = %s_get(a, h), .valid = 1u };\n}\n", optC, name, name, name, optC, optC, name)
	fmt.Fprintf(&sb, "static inline void %s_set(%s *a, KARSIS_SLOT_HANDLE h, %s val) {\n    if (!%s_contains(a, h)) KARSIS_FAULT_UNWIND();\n    size_t idx = h.idx;\n%s}\n", name, name, elemC, name, scatter.String())
	fmt.Fprintf(&sb, "static inline uint8_t %s_remove(%s *a, KARSIS_SLOT_HANDLE h) {\n    if (!%s_contains(a, h)) return 0u;\n    a->hot[h.idx >> 3].alive[h.idx & 7u] = 0u; if (a->hot[h.idx >> 3].gen[h.idx & 7u] < UINT32_MAX) a->hot[h.idx >> 3].gen[h.idx & 7u]++; a->live--; return 1u;\n}\n", name, name, name)
	fmt.Fprintf(&sb, "static inline void %s_clear(%s *a) {\n    for (size_t i = 0; i < a->cap; i++) { if (a->hot[i >> 3].alive[i & 7u]) { a->hot[i >> 3].alive[i & 7u] = 0u; if (a->hot[i >> 3].gen[i & 7u] < UINT32_MAX) a->hot[i >> 3].gen[i & 7u]++; } }\n    a->live = 0;\n}\n", name, name)
	sb.WriteString("#endif\n")
	dst.WriteString(sb.String())
}

func isExprLvalue(ex ir.Expr) bool {
	switch e := ex.(type) {
	case *ir.IdentExpr, *ir.DerefExpr, *ir.IndexExpr:
		return true
	case *ir.MemberExpr:
		return isExprLvalue(e.Base) || e.AutoDeref
	default:
		return false
	}
}

// emitTiledFieldAccess emits a direct hot-chunk or cold-array field expression
// for `arr[idx].field` (both read and write lvalue!).
func (g *generator) emitTiledFieldAccess(b *strings.Builder, ie *ir.IndexExpr, fieldName string) string {
	tt := ie.Target.Type()
	isPtr := tt.Kind == sema.Pointer
	baseT := tt
	if isPtr {
		baseT = tt.Elem
	}
	tC := g.emitExprC(b, ie.Target, nil)
	if _, isIdent := ie.Target.(*ir.IdentExpr); !isIdent {
		tTmp := g.nextTmp("TOBJ")
		if isPtr {
			g.line(b, "%s *%s = (%s);", g.cType(baseT), tTmp, tC)
		} else if isExprLvalue(ie.Target) {
			g.line(b, "%s *%s = &(%s);", g.cType(baseT), tTmp, tC)
			isPtr = true
		} else {
			vTmp := g.nextTmp("TVAL")
			g.line(b, "%s %s = (%s);", g.cType(baseT), vTmp, tC)
			g.line(b, "%s *%s = &%s;", g.cType(baseT), tTmp, vTmp)
			isPtr = true
		}
		tC = tTmp
	}
	iC := g.emitExprC(b, ie.Index, sema.TSizeT)
	tIdx := g.nextTmp("TIDX")
	g.line(b, "size_t %s = (size_t)(%s);", tIdx, iC)
	op := "."
	if isPtr {
		op = "->"
	}
	if g.opts.Hardened && baseT.Kind == sema.Array {
		g.line(b, "if (KARSIS_UNLIKELY(%s >= %dULL)) KARSIS_FAULT_UNWIND();", tIdx, baseT.Len)
	} else if baseT.Kind == sema.Vec {
		g.line(b, "if (KARSIS_UNLIKELY(%s >= (%s)%slen)) KARSIS_FAULT_UNWIND();", tIdx, tC, op)
	}
	fn := mangleField(fieldName)
	if isColdField(baseT.Elem, fieldName) {
		return fmt.Sprintf("(%s)%scold[%s].%s", tC, op, tIdx, fn)
	}
	return fmt.Sprintf("(%s)%shot[%s >> 3].%s[%s & 7u]", tC, op, tIdx, fn, tIdx)
}
