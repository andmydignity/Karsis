package syntax

// WalkExpr traverses e and its child expressions depth-first, calling fn for each visited Expr.
// If fn returns false, WalkExpr does not descend into that expression's children.
func WalkExpr(e Expr, fn func(Expr) bool) {
	if e == nil || !fn(e) {
		return
	}
	switch n := e.(type) {
	case *IdentExpr, *ThisExpr, *NilExpr,
		*BoolLitExpr, *IntLitExpr, *FloatLitExpr,
		*CharLitExpr, *StringLitExpr, *TypeBoundExpr:
	case *SizeAlignExpr:
		walkTypeExpr(n.Type, fn)
	case *DeclassifyExpr:
		WalkExpr(n.Expr, fn)
	case *TryExpr:
		WalkExpr(n.Expr, fn)
	case *ConversionExpr:
		walkTypeExpr(n.Type, fn)
		WalkExpr(n.Expr, fn)
	case *CompositeLitExpr:
		walkTypeExpr(n.Type, fn)
		for _, elem := range n.Elems {
			WalkExpr(elem, fn)
		}
	case *RangeExpr:
		WalkExpr(n.Low, fn)
		WalkExpr(n.High, fn)
	case *UnaryExpr:
		WalkExpr(n.Operand, fn)
	case *BinaryExpr:
		WalkExpr(n.Left, fn)
		WalkExpr(n.Right, fn)
	case *ChainedCmpExpr:
		for _, op := range n.Operands {
			WalkExpr(op, fn)
		}
	case *CallExpr:
		WalkExpr(n.Callee, fn)
		for _, ta := range n.TypeArgs {
			walkTypeExpr(ta.Type, fn)
			WalkExpr(ta.Expr, fn)
		}
		for _, a := range n.Args {
			WalkExpr(a.Expr, fn)
		}
	case *IndexExpr:
		WalkExpr(n.Target, fn)
		WalkExpr(n.Index, fn)
	case *SliceExpr:
		WalkExpr(n.Target, fn)
		WalkExpr(n.Low, fn)
		WalkExpr(n.High, fn)
	case *MemberExpr:
		WalkExpr(n.Target, fn)
	}
}

func walkTypeExpr(te TypeExpr, fn func(Expr) bool) {
	if te == nil {
		return
	}
	switch t := te.(type) {
	case *NamedType:
		for _, ta := range t.TypeArgs {
			walkTypeExpr(ta.Type, fn)
			WalkExpr(ta.Expr, fn)
		}
	case *ArrayType:
		WalkExpr(t.Len, fn)
		walkTypeExpr(t.Elem, fn)
	case *PointerType:
		walkTypeExpr(t.Elem, fn)
	case *NullableType:
		walkTypeExpr(t.Elem, fn)
	case *SecretType:
		walkTypeExpr(t.Elem, fn)
	case *ImmutType:
		walkTypeExpr(t.Elem, fn)
	case *BitsetType:
		WalkExpr(t.Len, fn)
	case *ViewType:
		walkTypeExpr(t.Elem, fn)
	case *StreamType:
		walkTypeExpr(t.Elem, fn)
		WalkExpr(t.Len, fn)
	case *VecType:
		walkTypeExpr(t.Elem, fn)
	case *SlotType:
		walkTypeExpr(t.Elem, fn)
	case *FundamentalType, *SlotHandleType:
	}
}

// WalkStmt traverses s and its nested statements depth-first, calling fn for each visited Stmt.
// If fn returns false, WalkStmt does not descend into that statement's children.
func WalkStmt(s Stmt, fn func(Stmt) bool) {
	if s == nil || !fn(s) {
		return
	}
	switch n := s.(type) {
	case *BlockStmt:
		for _, st := range n.Stmts {
			WalkStmt(st, fn)
		}
	case *IfStmt:
		if n.Then != nil {
			WalkStmt(n.Then, fn)
		}
		if n.Else != nil {
			WalkStmt(n.Else, fn)
		}
	case *SwitchStmt:
		for _, c := range n.Cases {
			for _, st := range c.Stmts {
				WalkStmt(st, fn)
			}
		}
		if n.Default != nil {
			for _, st := range n.Default.Stmts {
				WalkStmt(st, fn)
			}
		}
	case *ForStmt:
		WalkStmt(n.Init, fn)
		WalkStmt(n.Post, fn)
		if n.Body != nil {
			WalkStmt(n.Body, fn)
		}
	case *ForRangeStmt:
		if n.Body != nil {
			WalkStmt(n.Body, fn)
		}
	case *LoopStmt:
		if n.Body != nil {
			WalkStmt(n.Body, fn)
		}
	case *WithStmt:
		if n.Body != nil {
			WalkStmt(n.Body, fn)
		}
	case *TryWithStmt:
		if n.Body != nil {
			WalkStmt(n.Body, fn)
		}
		if n.Else != nil {
			WalkStmt(n.Else, fn)
		}
	case *DeferStmt:
		WalkStmt(n.Body, fn)
	case *LocalTypeAliasStmt, *ConstRequireStmt, *VarDeclStmt, *ShortDeclStmt,
		*AssignStmt, *IncDecStmt, *StreamSendStmt, *ReturnStmt,
		*BreakStmt, *ContinueStmt, *ExprStmt:
	}
}

// RewriteExpr applies fn recursively to e and its child expressions, returning the rewritten tree.
func RewriteExpr(e Expr, fn func(Expr) Expr) Expr {
	if e == nil {
		return nil
	}
	e = fn(e)
	if e == nil {
		return nil
	}
	switch n := e.(type) {
	case *IdentExpr, *ThisExpr, *NilExpr,
		*BoolLitExpr, *IntLitExpr, *FloatLitExpr,
		*CharLitExpr, *StringLitExpr, *TypeBoundExpr:
	case *SizeAlignExpr:
		rewriteTypeExpr(n.Type, fn)
	case *DeclassifyExpr:
		n.Expr = RewriteExpr(n.Expr, fn)
	case *TryExpr:
		n.Expr = RewriteExpr(n.Expr, fn)
	case *ConversionExpr:
		rewriteTypeExpr(n.Type, fn)
		n.Expr = RewriteExpr(n.Expr, fn)
	case *CompositeLitExpr:
		rewriteTypeExpr(n.Type, fn)
		for i := range n.Elems {
			n.Elems[i] = RewriteExpr(n.Elems[i], fn)
		}
	case *RangeExpr:
		n.Low = RewriteExpr(n.Low, fn)
		n.High = RewriteExpr(n.High, fn)
	case *UnaryExpr:
		n.Operand = RewriteExpr(n.Operand, fn)
	case *BinaryExpr:
		n.Left = RewriteExpr(n.Left, fn)
		n.Right = RewriteExpr(n.Right, fn)
	case *ChainedCmpExpr:
		for i := range n.Operands {
			n.Operands[i] = RewriteExpr(n.Operands[i], fn)
		}
	case *CallExpr:
		n.Callee = RewriteExpr(n.Callee, fn)
		for i := range n.TypeArgs {
			rewriteTypeExpr(n.TypeArgs[i].Type, fn)
			n.TypeArgs[i].Expr = RewriteExpr(n.TypeArgs[i].Expr, fn)
		}
		for i := range n.Args {
			n.Args[i].Expr = RewriteExpr(n.Args[i].Expr, fn)
		}
	case *IndexExpr:
		n.Target = RewriteExpr(n.Target, fn)
		n.Index = RewriteExpr(n.Index, fn)
	case *SliceExpr:
		n.Target = RewriteExpr(n.Target, fn)
		n.Low = RewriteExpr(n.Low, fn)
		n.High = RewriteExpr(n.High, fn)
	case *MemberExpr:
		n.Target = RewriteExpr(n.Target, fn)
	}
	return e
}

func rewriteTypeExpr(te TypeExpr, fn func(Expr) Expr) {
	if te == nil {
		return
	}
	switch t := te.(type) {
	case *NamedType:
		for i := range t.TypeArgs {
			rewriteTypeExpr(t.TypeArgs[i].Type, fn)
			t.TypeArgs[i].Expr = RewriteExpr(t.TypeArgs[i].Expr, fn)
		}
	case *ArrayType:
		t.Len = RewriteExpr(t.Len, fn)
		rewriteTypeExpr(t.Elem, fn)
	case *PointerType:
		rewriteTypeExpr(t.Elem, fn)
	case *NullableType:
		rewriteTypeExpr(t.Elem, fn)
	case *SecretType:
		rewriteTypeExpr(t.Elem, fn)
	case *ImmutType:
		rewriteTypeExpr(t.Elem, fn)
	case *BitsetType:
		t.Len = RewriteExpr(t.Len, fn)
	case *ViewType:
		rewriteTypeExpr(t.Elem, fn)
	case *StreamType:
		rewriteTypeExpr(t.Elem, fn)
		t.Len = RewriteExpr(t.Len, fn)
	case *VecType:
		rewriteTypeExpr(t.Elem, fn)
	case *SlotType:
		rewriteTypeExpr(t.Elem, fn)
	case *FundamentalType, *SlotHandleType:
	}
}
