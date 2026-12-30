package syntax

func (p *Parser) parseConstRequire() ConstRequireStmt {
	pos := p.expect(CONST).Pos
	p.expect(REQUIRE)
	clauses := p.parseContractBody()
	return ConstRequireStmt{Pos: pos, Clauses: clauses}
}

func (p *Parser) parseContractClause() ContractClause {
	ck := p.advance().Kind
	cPos := p.cur().Pos
	clauses := p.parseContractBody()
	p.skipSemis()
	return ContractClause{Pos: cPos, Kind: ck, Clauses: clauses}
}

func (p *Parser) parseContractBody() []Expr {
	var clauses []Expr
	if p.cur().Kind == LBRACE {
		p.parseBraceList("contract block", func() {
			clauses = append(clauses, p.parseExpr())
		})
		p.match(SEMI)
		return clauses
	}
	clauses = p.parseCommaExprs()
	p.expectSemi()
	return clauses
}

func (p *Parser) parseStmtList() []Stmt {
	var stmts []Stmt
	for p.cur().Kind != RBRACE && p.cur().Kind != EOF {
		if s := p.parseStmt(); s != nil {
			stmts = append(stmts, s)
		}
		p.skipSemis()
	}
	return stmts
}

func (p *Parser) parseFnBlock() FnBlock {
	defer p.pushTypeScope()()
	pos := p.expect(LBRACE).Pos
	fb := FnBlock{Pos: pos}
	p.skipSemis()
	for {
		if p.cur().Kind == REQUIRE || p.cur().Kind == ENSURE {
			fb.Contracts = append(fb.Contracts, p.parseContractClause())
			continue
		}
		if p.cur().Kind == CONST && p.peek(1).Kind == REQUIRE {
			cr := p.parseConstRequire()
			fb.ConstRequires = append(fb.ConstRequires, ConstRequireDecl{Pos: cr.Pos, Clauses: cr.Clauses})
			p.skipSemis()
			continue
		}
		break
	}
	fb.Stmts = p.parseStmtList()
	p.expect(RBRACE)
	return fb
}

func (p *Parser) parseBlock() *BlockStmt {
	defer p.pushTypeScope()()
	pos := p.expect(LBRACE).Pos
	b := &BlockStmt{Pos: pos}
	p.skipSemis()
	b.Stmts = p.parseStmtList()
	p.expect(RBRACE)
	return b
}

func (p *Parser) looksLikeVarDecl() bool {
	saved := p.pos
	defer func() { p.pos = saved }()
	if p.cur().Kind == CONST {
		p.advance()
		if p.cur().Kind == IDENT && p.peek(1).Kind == DEFINE {
			return false
		}
		return p.tryParse(p.parseUnqualType) && p.cur().Kind == IDENT && p.peek(1).Kind == ASSIGN
	}
	if p.cur().Kind == IMMUT {
		p.advance()
		if p.cur().Kind == IDENT && (p.peek(1).Kind == DEFINE || p.peek(1).Kind == COMMA) {
			return false
		}
		return p.tryParse(p.parseUnqualType) && p.cur().Kind == IDENT && p.peek(1).Kind == ASSIGN
	}
	// If it starts with IDENT, check if it's a known type name or package.Type
	if p.cur().Kind == IDENT {
		name := p.cur().Lexeme
		if !p.typeNames[name] && !p.pkgNames[name] {
			return false
		}
	}
	if !p.tryParse(p.parseType) {
		return false
	}
	return p.cur().Kind == IDENT && p.peek(1).Kind == ASSIGN
}

func (p *Parser) isAssignOp(k Kind) bool {
	switch k {
	case ASSIGN, PLUS_EQ, MINUS_EQ, STAR_EQ,
		SLASH_EQ, PCT_EQ, AMP_EQ, PIPE_EQ,
		CARET_EQ, SHL_EQ, SHR_EQ:
		return true
	}
	return false
}

func (p *Parser) parseHeaderExpr(fn func() Expr) Expr {
	prev := p.inHeader
	p.inHeader = true
	e := fn()
	p.inHeader = prev
	return e
}

func (p *Parser) parseLocalTypeAlias(pos Pos) *LocalTypeAliasStmt {
	ty, name := p.parseTypeAlias()
	return &LocalTypeAliasStmt{Pos: pos, Type: ty, Name: name}
}

func (p *Parser) parseDeclOrShort(pos Pos) Stmt {
	var s Stmt
	if p.looksLikeVarDecl() {
		s = p.parseVarDeclBody()
	} else {
		s = p.parseShortDeclBody()
	}
	p.expectSemi()
	return s
}

// Statements (Annex C.5)
func (p *Parser) parseStmt() Stmt {
	pos := p.cur().Pos
	switch p.cur().Kind {
	case LBRACE:
		b := p.parseBlock()
		p.match(SEMI)
		return b
	case CONST:
		if p.peek(1).Kind == REQUIRE {
			cr := p.parseConstRequire()
			return &cr
		}
		return p.parseDeclOrShort(pos)
	case IMMUT:
		return p.parseDeclOrShort(pos)
	case TYPE:
		return p.parseLocalTypeAlias(pos)
	case IF:
		return p.parseIfStmt()
	case SWITCH:
		return p.parseSwitchStmt()
	case FOR:
		return p.parseForStmt()
	case LOOP:
		p.advance()
		body := p.parseBlock()
		p.match(SEMI)
		return &LoopStmt{Pos: pos, Body: body}
	case DEFER:
		return p.parseDeferStmt()
	case RETURN:
		return p.parseReturnStmt()
	case BREAK:
		p.advance()
		var label string
		if p.cur().Kind == IDENT {
			label = p.advance().Lexeme
		}
		p.expectSemi()
		return &BreakStmt{Pos: pos, Label: label}
	case CONTINUE:
		p.advance()
		var label string
		if p.cur().Kind == IDENT {
			label = p.advance().Lexeme
		}
		p.expectSemi()
		return &ContinueStmt{Pos: pos, Label: label}
	case IDENT:
		if p.peek(1).Kind == COLON && (p.peek(2).Kind == FOR || p.peek(2).Kind == LOOP) {
			label := p.advance().Lexeme
			p.advance() // ':'
			lPos := p.cur().Pos
			if p.cur().Kind == FOR {
				fs := p.parseForStmt()
				switch s := fs.(type) {
				case *ForStmt:
					s.Label = label
				case *ForRangeStmt:
					s.Label = label
				}
				return fs
			}
			p.advance() // 'loop'
			body := p.parseBlock()
			p.match(SEMI)
			return &LoopStmt{Pos: lPos, Label: label, Body: body}
		}
	}

	if p.looksLikeVarDecl() || p.looksLikeShortDecl() {
		return p.parseDeclOrShort(pos)
	}

	s := p.parseSimpleExprOrAssign()
	if s != nil {
		switch s.(type) {
		case *WithStmt, *TryWithStmt:
			p.match(SEMI)
			return s
		}
	}
	p.expectSemi()
	return s
}

func (p *Parser) looksLikeShortDecl() bool {
	saved := p.pos
	defer func() { p.pos = saved }()
	if p.cur().Kind == CONST || p.cur().Kind == IMMUT {
		p.advance()
	}
	if p.cur().Kind != IDENT {
		return false
	}
	p.advance()
	for p.match(COMMA) {
		if p.cur().Kind != IDENT {
			return false
		}
		p.advance()
	}
	return p.cur().Kind == DEFINE
}

func (p *Parser) parseVarDeclBody() *VarDeclStmt {
	pos := p.cur().Pos
	isConst := p.match(CONST)
	var ty TypeExpr
	if isConst {
		ty = p.parseUnqualType()
	} else {
		ty = p.parseType()
	}
	name := p.expect(IDENT).Lexeme
	p.expect(ASSIGN)
	init := p.parseExpr()
	return &VarDeclStmt{Pos: pos, IsConst: isConst, Type: ty, Name: name, Init: init}
}

func (p *Parser) parseShortDeclBody() *ShortDeclStmt {
	pos := p.cur().Pos
	isConst := p.match(CONST)
	isImmut := false
	if !isConst {
		isImmut = p.match(IMMUT)
	}
	var names []string
	names = append(names, p.expect(IDENT).Lexeme)
	for p.match(COMMA) {
		names = append(names, p.expect(IDENT).Lexeme)
	}
	p.expect(DEFINE)
	init := p.parseExpr()
	return &ShortDeclStmt{Pos: pos, IsConst: isConst, IsImmut: isImmut, Names: names, Init: init}
}

func (p *Parser) parseSimpleExprOrAssign() Stmt {
	pos := p.cur().Pos
	expr := p.parseExpr()

	// Check for `.with(...) { ... }` or `.try with(...) { ... }`
	if p.cur().Kind == DOT && (p.peek(1).Kind == WITH || (p.peek(1).Kind == TRY && p.peek(2).Kind == WITH)) {
		p.advance() // .
		isTry := false
		if p.cur().Kind == TRY {
			isTry = true
			p.advance() // try
			p.expect(WITH)
		} else {
			p.advance() // with
		}
		p.expect(LPAREN)
		var handle Expr
		var varType TypeExpr
		var varName string
		if !isTry {
			// Check for optional `expr,` before `[type] ident`
			if p.hasCommaBeforeRParen() {
				handle = p.parseExpr()
				p.expect(COMMA)
			}
		}
		if p.looksLikeWithVarType() {
			varType = p.parseType()
		}
		varName = p.expect(IDENT).Lexeme
		p.expect(RPAREN)
		body := p.parseBlock()
		if isTry {
			var elseBlk *BlockStmt
			if p.match(ELSE) {
				elseBlk = p.parseBlock()
			}
			return &TryWithStmt{Pos: pos, Receiver: expr, VarType: varType, VarName: varName, Body: body, Else: elseBlk}
		}
		return &WithStmt{Pos: pos, Receiver: expr, Handle: handle, VarType: varType, VarName: varName, Body: body}
	}

	if p.cur().Kind == INC || p.cur().Kind == DEC {
		op := p.advance().Kind
		return &IncDecStmt{Pos: pos, Target: expr, Op: op}
	}
	if p.match(LARROW) {
		val := p.parseExpr()
		return &StreamSendStmt{Pos: pos, Stream: expr, Value: val}
	}
	if p.cur().Kind == COMMA {
		lhs := []Expr{expr}
		for p.match(COMMA) {
			lhs = append(lhs, p.parseExpr())
		}
		op := p.expect(ASSIGN).Kind
		rhs := p.parseExpr()
		return &AssignStmt{Pos: pos, LHS: lhs, Op: op, RHS: rhs}
	}
	if p.isAssignOp(p.cur().Kind) {
		op := p.advance().Kind
		rhs := p.parseExpr()
		return &AssignStmt{Pos: pos, LHS: []Expr{expr}, Op: op, RHS: rhs}
	}
	return &ExprStmt{Pos: pos, Expr: expr}
}

func (p *Parser) hasCommaBeforeRParen() bool {
	depth := 0
	for i := p.pos; i < len(p.toks); i++ {
		switch p.toks[i].Kind {
		case LPAREN, LBRACK, LBRACE:
			depth++
		case RPAREN:
			if depth == 0 {
				return false
			}
			depth--
		case RBRACK, RBRACE:
			if depth > 0 {
				depth--
			}
		case COMMA:
			if depth == 0 {
				return true
			}
		case EOF:
			return false
		}
	}
	return false
}

func (p *Parser) looksLikeWithVarType() bool {
	saved := p.pos
	defer func() { p.pos = saved }()
	if !p.tryParse(p.parseType) {
		return false
	}
	return p.cur().Kind == IDENT
}

func (p *Parser) parseIfStmt() *IfStmt {
	pos := p.expect(IF).Pos
	cond := p.parseHeaderExpr(p.parseExpr)
	thenBlk := p.parseBlock()
	var elseStmt Stmt
	if p.match(ELSE) {
		if p.cur().Kind == IF {
			elseStmt = p.parseIfStmt()
		} else {
			elseStmt = p.parseBlock()
		}
	}
	p.match(SEMI)
	return &IfStmt{Pos: pos, Cond: cond, Then: thenBlk, Else: elseStmt}
}

func (p *Parser) parseCaseStmts() []Stmt {
	var stmts []Stmt
	for p.cur().Kind != CASE && p.cur().Kind != DEFAULT && p.cur().Kind != RBRACE && p.cur().Kind != EOF {
		if s := p.parseStmt(); s != nil {
			stmts = append(stmts, s)
		}
		p.skipSemis()
	}
	return stmts
}

func (p *Parser) parseSwitchStmt() *SwitchStmt {
	pos := p.expect(SWITCH).Pos
	tag := p.parseHeaderExpr(p.parseExpr)
	sw := &SwitchStmt{Pos: pos, Tag: tag}
	p.expect(LBRACE)
	p.skipSemis()
	for p.cur().Kind != RBRACE && p.cur().Kind != EOF {
		if p.cur().Kind == CASE {
			if sw.Default != nil {
				p.err(p.cur().Pos, "'default' clause must be the last clause in switch")
			}
			cPos := p.advance().Pos
			prevHdr := p.inHeader
			p.inHeader = true
			exprs := p.parseCommaExprs()
			p.inHeader = prevHdr
			blk := p.parseBlock()
			p.match(SEMI)
			sw.Cases = append(sw.Cases, CaseClause{Pos: cPos, Exprs: exprs, Stmts: blk.Stmts})
		} else if p.cur().Kind == DEFAULT {
			dPos := p.advance().Pos
			if sw.Default != nil {
				p.err(dPos, "duplicate 'default' clause in switch")
			}
			blk := p.parseBlock()
			p.match(SEMI)
			dc := &CaseClause{Pos: dPos, Stmts: blk.Stmts}
			if sw.Default == nil {
				sw.Default = dc
			}
		} else {
			p.err(p.cur().Pos, "expected 'case' or 'default' in switch, got %s", p.cur().Kind)
			p.advance()
		}
	}
	p.expect(RBRACE)
	p.match(SEMI)
	return sw
}

func (p *Parser) finishForRange(pos Pos, keyType TypeExpr, key, val string, requireRange bool) *ForRangeStmt {
	iter := p.parseHeaderExpr(p.parseRangeOrExpr)
	if requireRange {
		if _, ok := iter.(*RangeExpr); !ok {
			p.err(iter.GetPos(), "bare 'for range' requires a range expression 'lo..hi'")
		}
	}
	body := p.parseBlock()
	p.match(SEMI)
	return &ForRangeStmt{Pos: pos, KeyType: keyType, Key: key, Val: val, Iter: iter, Body: body}
}

func (p *Parser) parseForStmt() Stmt {
	pos := p.expect(FOR).Pos

	// Check bare range form: `for range expr { ... }` (equivalent to `for _ := range expr { ... }`)
	if p.match(RANGE) {
		return p.finishForRange(pos, nil, "_", "", true)
	}

	// Check range form: `ident [, ident] := range expr`
	if p.looksLikeForRange() {
		k := p.advance().Lexeme
		v := ""
		if p.match(COMMA) {
			v = p.advance().Lexeme
		}
		p.expect(DEFINE)
		p.expect(RANGE)
		return p.finishForRange(pos, nil, k, v, false)
	}

	// Check typed range form: `<Type> ident := range expr` (e.g. `for size_t i := range 0..127`)
	if p.looksLikeTypedForRange() {
		kt := p.parseType()
		k := p.expect(IDENT).Lexeme
		p.expect(DEFINE)
		p.expect(RANGE)
		return p.finishForRange(pos, kt, k, "", false)
	}

	// Check 3-clause form vs condition-only
	if p.looksLike3ClauseFor() {
		var init Stmt
		if p.cur().Kind != SEMI {
			init = p.parseSimpleStmtNoSemi()
		}
		p.expect(SEMI)
		var cond Expr
		if p.cur().Kind != SEMI {
			cond = p.parseHeaderExpr(p.parseExpr)
		}
		p.expect(SEMI)
		var post Stmt
		if p.cur().Kind != LBRACE {
			post = p.parseSimpleStmtNoSemi()
			switch post.(type) {
			case *AssignStmt, *IncDecStmt:
			case *VarDeclStmt, *ShortDeclStmt:
				p.err(post.GetPos(), "for loop post clause cannot be a declaration")
			default:
				p.err(post.GetPos(), "for loop post clause must be an assignment or increment/decrement statement")
			}
		}
		body := p.parseBlock()
		p.match(SEMI)
		return &ForStmt{Pos: pos, Init: init, Cond: cond, Post: post, Body: body}
	}

	// Condition-only for
	cond := p.parseHeaderExpr(p.parseExpr)
	body := p.parseBlock()
	p.match(SEMI)
	return &ForStmt{Pos: pos, Cond: cond, Body: body}
}

func (p *Parser) looksLikeForRange() bool {
	if p.cur().Kind != IDENT {
		return false
	}
	if p.peek(1).Kind == DEFINE && p.peek(2).Kind == RANGE {
		return true
	}
	if p.peek(1).Kind == COMMA && p.peek(2).Kind == IDENT &&
		p.peek(3).Kind == DEFINE && p.peek(4).Kind == RANGE {
		return true
	}
	return false
}

func (p *Parser) looksLikeTypedForRange() bool {
	if !p.cur().Kind.IsIntegerType() && p.cur().Kind != IDENT {
		return false
	}
	if p.peek(1).Kind == IDENT && p.peek(2).Kind == DEFINE && p.peek(3).Kind == RANGE {
		return true
	}
	if p.cur().Kind == IDENT && p.peek(1).Kind == DOT && p.peek(2).Kind == IDENT &&
		p.peek(3).Kind == IDENT && p.peek(4).Kind == DEFINE && p.peek(5).Kind == RANGE {
		return true
	}
	return false
}

func (p *Parser) looksLike3ClauseFor() bool {
	depth := 0
	for i := p.pos; i < len(p.toks); i++ {
		switch p.toks[i].Kind {
		case LPAREN, LBRACK:
			depth++
		case RPAREN, RBRACK:
			if depth > 0 {
				depth--
			}
		case SEMI:
			if depth == 0 {
				return true
			}
		case LBRACE:
			if depth == 0 {
				// Distinguish a composite literal inside the for-header (e.g. `for s := S{0}; ...`)
				// from the loop body opener (`for cond { ... }`).
				j := p.skipBalancedAt(i, LBRACE, RBRACE)
				if j < 0 {
					return false
				}
				if j+1 < len(p.toks) {
					next := p.toks[j+1]
					if next.Kind == SEMI && next.Inserted {
						return false
					}
					switch next.Kind {
					case SEMI, COMMA, RPAREN, RBRACK, DOT,
						EQ, NE, LT, LE, GT, GE,
						LAND, LOR, PLUS, MINUS, STAR,
						SLASH, PERCENT:
						i = j
						continue
					}
				}
				return false
			}
		case EOF:
			return false
		}
	}
	return false
}

func (p *Parser) parseSimpleStmtNoSemi() Stmt {
	if p.looksLikeVarDecl() {
		return p.parseVarDeclBody()
	}
	if p.looksLikeShortDecl() {
		return p.parseShortDeclBody()
	}
	return p.parseSimpleExprOrAssign()
}

func (p *Parser) parseDeferStmt() *DeferStmt {
	pos := p.expect(DEFER).Pos
	var body Stmt
	if p.cur().Kind == LBRACE {
		body = p.parseBlock()
		p.match(SEMI)
	} else {
		body = p.parseSimpleExprOrAssign()
		switch body.(type) {
		case *WithStmt, *TryWithStmt:
			p.err(pos, "defer statement cannot wrap .with or .tryWith")
		}
		p.expectSemi()
	}
	return &DeferStmt{Pos: pos, Body: body}
}

func (p *Parser) parseReturnStmt() *ReturnStmt {
	pos := p.expect(RETURN).Pos
	rs := &ReturnStmt{Pos: pos}
	if p.cur().Kind == SEMI || p.cur().Kind == RBRACE || p.cur().Kind == EOF {
		p.match(SEMI)
		return rs
	}
	if p.cur().Kind == LBRACE {
		rs.Braced = true
		p.parseBraceList("return list", func() {
			rs.Values = append(rs.Values, p.parseExpr())
		})
		p.expectSemi()
		return rs
	}
	rs.Values = append(rs.Values, p.parseExpr())
	p.expectSemi()
	return rs
}
