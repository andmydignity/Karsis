package syntax

// Walk traverses an AST node depth-first, calling f for each visited node.
// If f returns false, Walk does not descend into that node's children.
func Walk(node any, f func(any) bool) {
	if node == nil || !f(node) {
		return
	}
	walkType := func(te TypeExpr) {
		if te != nil {
			Walk(te, f)
		}
	}
	switch n := node.(type) {
	case *File:
		for _, d := range n.Decls {
			Walk(d, f)
		}
	case *TypeAliasDecl:
		walkType(n.Type)
	case *ConstRequireDecl:
		for _, cl := range n.Clauses {
			Walk(cl, f)
		}
	case *GlobalDecl:
		walkType(n.Type)
		Walk(n.Init, f)
	case *EnumDecl:
		for _, m := range n.Members {
			if m.Value != nil {
				Walk(m.Value, f)
			}
		}
	case *InterfaceDecl:
		for _, m := range n.Methods {
			for _, cc := range m.Contracts {
				for _, cl := range cc.Clauses {
					Walk(cl, f)
				}
			}
		}
	case *FuncDecl:
		Walk(&n.Body, f)
	case *StructDecl:
		for i := range n.ConstRequires {
			Walk(&n.ConstRequires[i], f)
		}
		for i := range n.Fields {
			walkType(n.Fields[i].Type)
			for _, inv := range n.Fields[i].Invariants {
				Walk(inv, f)
			}
		}
		if n.Ctor != nil {
			Walk(&n.Ctor.Body, f)
		}
		for i := range n.Methods {
			Walk(&n.Methods[i].Body, f)
		}
	case *FnBlock:
		for i := range n.ConstRequires {
			Walk(&n.ConstRequires[i], f)
		}
		for _, cc := range n.Contracts {
			for _, cl := range cc.Clauses {
				Walk(cl, f)
			}
		}
		for _, st := range n.Stmts {
			Walk(st, f)
		}
	case *BlockStmt:
		for _, st := range n.Stmts {
			Walk(st, f)
		}
	case *LocalTypeAliasStmt:
		walkType(n.Type)
	case *ConstRequireStmt:
		for _, cl := range n.Clauses {
			Walk(cl, f)
		}
	case *IfStmt:
		Walk(n.Cond, f)
		if n.Then != nil {
			Walk(n.Then, f)
		}
		if n.Else != nil {
			Walk(n.Else, f)
		}
	case *SwitchStmt:
		Walk(n.Tag, f)
		for _, c := range n.Cases {
			for _, ex := range c.Exprs {
				Walk(ex, f)
			}
			for _, st := range c.Stmts {
				Walk(st, f)
			}
		}
		if n.Default != nil {
			for _, st := range n.Default.Stmts {
				Walk(st, f)
			}
		}
	case *ForStmt:
		if n.Init != nil {
			Walk(n.Init, f)
		}
		if n.Cond != nil {
			Walk(n.Cond, f)
		}
		if n.Post != nil {
			Walk(n.Post, f)
		}
		if n.Body != nil {
			Walk(n.Body, f)
		}
	case *ForRangeStmt:
		walkType(n.KeyType)
		if n.Iter != nil {
			Walk(n.Iter, f)
		}
		if n.Body != nil {
			Walk(n.Body, f)
		}
	case *LoopStmt:
		if n.Body != nil {
			Walk(n.Body, f)
		}
	case *WithStmt:
		Walk(n.Receiver, f)
		if n.Handle != nil {
			Walk(n.Handle, f)
		}
		walkType(n.VarType)
		if n.Body != nil {
			Walk(n.Body, f)
		}
	case *TryWithStmt:
		Walk(n.Receiver, f)
		walkType(n.VarType)
		if n.Body != nil {
			Walk(n.Body, f)
		}
		if n.Else != nil {
			Walk(n.Else, f)
		}
	case *DeferStmt:
		if n.Body != nil {
			Walk(n.Body, f)
		}
	case *VarDeclStmt:
		walkType(n.Type)
		if n.Init != nil {
			Walk(n.Init, f)
		}
	case *ShortDeclStmt:
		if n.Init != nil {
			Walk(n.Init, f)
		}
	case *AssignStmt:
		for _, l := range n.LHS {
			Walk(l, f)
		}
		Walk(n.RHS, f)
	case *IncDecStmt:
		Walk(n.Target, f)
	case *StreamSendStmt:
		Walk(n.Stream, f)
		Walk(n.Value, f)
	case *ReturnStmt:
		for _, v := range n.Values {
			Walk(v, f)
		}
	case *ExprStmt:
		Walk(n.Expr, f)
	case *SizeAlignExpr:
		walkType(n.Type)
	case *UnaryExpr:
		Walk(n.Operand, f)
	case *BinaryExpr:
		Walk(n.Left, f)
		Walk(n.Right, f)
	case *ChainedCmpExpr:
		for _, op := range n.Operands {
			Walk(op, f)
		}
	case *CallExpr:
		Walk(n.Callee, f)
		for _, ta := range n.TypeArgs {
			walkType(ta.Type)
			if ta.Expr != nil {
				Walk(ta.Expr, f)
			}
		}
		for _, a := range n.Args {
			Walk(a.Expr, f)
		}
	case *IndexExpr:
		Walk(n.Target, f)
		Walk(n.Index, f)
	case *SliceExpr:
		Walk(n.Target, f)
		if n.Low != nil {
			Walk(n.Low, f)
		}
		if n.High != nil {
			Walk(n.High, f)
		}
	case *MemberExpr:
		Walk(n.Target, f)
	case *DeclassifyExpr:
		Walk(n.Expr, f)
	case *TryExpr:
		Walk(n.Expr, f)
	case *ConversionExpr:
		walkType(n.Type)
		Walk(n.Expr, f)
	case *CompositeLitExpr:
		walkType(n.Type)
		for _, e := range n.Elems {
			Walk(e, f)
		}
	case *RangeExpr:
		Walk(n.Low, f)
		Walk(n.High, f)
	case *NamedType:
		for _, ta := range n.TypeArgs {
			walkType(ta.Type)
			if ta.Expr != nil {
				Walk(ta.Expr, f)
			}
		}
	case *ArrayType:
		Walk(n.Len, f)
		walkType(n.Elem)
	case *PointerType:
		walkType(n.Elem)
	case *NullableType:
		walkType(n.Elem)
	case *SecretType:
		walkType(n.Elem)
	case *ImmutType:
		walkType(n.Elem)
	case *BitsetType:
		Walk(n.Len, f)
	case *ViewType:
		walkType(n.Elem)
	case *StreamType:
		walkType(n.Elem)
		Walk(n.Len, f)
	case *VecType:
		walkType(n.Elem)
	case *SlotType:
		walkType(n.Elem)
	}
}
