package syntax

// Type parsing (Annex C.4)
func (p *Parser) parseType() TypeExpr {
	if p.cur().Kind == IMMUT {
		pos := p.advance().Pos
		return &ImmutType{Pos: pos, Elem: p.parseUnqualType()}
	}
	return p.parseUnqualType()
}

func (p *Parser) parseUnqualType() TypeExpr {
	pos := p.cur().Pos
	// Optional `tiled` layout modifier for `[N]T`, `vec[T]`, `slot[T]`.
	isTiled := false
	if p.cur().Kind == TILED {
		isTiled = true
		p.advance()
	}
	// Array prefixes: [expr]...
	if p.cur().Kind == LBRACK {
		var lens []Expr
		for p.cur().Kind == LBRACK {
			p.advance()
			lens = append(lens, p.parseExpr())
			p.expect(RBRACK)
		}
		core := p.parseUnqualCore()
		var t TypeExpr = core
		for i := len(lens) - 1; i >= 0; i-- {
			t = &ArrayType{Pos: pos, Len: lens[i], Elem: t, Tiled: isTiled && i == 0}
		}
		return t
	}
	if p.cur().Kind == SECRET {
		if isTiled {
			p.err(pos, "'tiled' is only valid on [N]T, vec[T], or slot[T]")
		}
		sPos := p.advance().Pos
		core := p.parseUnqualCore()
		var t TypeExpr = &SecretType{Pos: sPos, Elem: core}
		if p.match(STAR) {
			t = &PointerType{Pos: sPos, Elem: t}
		}
		return t
	}
	core := p.parseUnqualCore()
	if isTiled {
		switch ct := core.(type) {
		case *VecType:
			ct.Tiled = true
		case *SlotType:
			ct.Tiled = true
		default:
			p.err(pos, "'tiled' is only valid on [N]T, vec[T], or slot[T]")
		}
	}
	for {
		if p.match(QUESTION) {
			core = &NullableType{Pos: pos, Elem: core}
		} else if p.match(STAR) {
			core = &PointerType{Pos: pos, Elem: core}
		} else {
			break
		}
	}
	return core
}

func (p *Parser) parseUnqualCore() TypeExpr {
	if p.match(LPAREN) {
		inner := p.parseUnqualType()
		p.expect(RPAREN)
		return inner
	}
	return p.parseBaseType()
}

func (p *Parser) parseBaseType() TypeExpr {
	tok := p.cur()
	if tok.Kind.IsFundamentalType() {
		p.advance()
		return &FundamentalType{Pos: tok.Pos, Kind: tok.Kind}
	}
	switch tok.Kind {
	case BITSET:
		p.advance()
		p.expect(LBRACK)
		n := p.parseExpr()
		p.expect(RBRACK)
		return &BitsetType{Pos: tok.Pos, Len: n}
	case VIEW:
		p.advance()
		p.expect(LBRACK)
		elem := p.parseUnqualType()
		p.expect(RBRACK)
		return &ViewType{Pos: tok.Pos, Elem: elem}
	case STREAM:
		p.advance()
		p.expect(LBRACK)
		elem := p.parseUnqualType()
		p.expect(COMMA)
		n := p.parseExpr()
		p.expect(RBRACK)
		return &StreamType{Pos: tok.Pos, Elem: elem, Len: n}
	case VEC:
		p.advance()
		p.expect(LBRACK)
		elem := p.parseUnqualType()
		p.expect(RBRACK)
		return &VecType{Pos: tok.Pos, Elem: elem}
	case SLOT:
		p.advance()
		if p.match(DOT) {
			h := p.expect(IDENT)
			if h.Lexeme != "Handle" {
				p.err(h.Pos, "expected 'Handle' after 'slot.', got %q", h.Lexeme)
			}
			return &SlotHandleType{Pos: tok.Pos}
		}
		p.expect(LBRACK)
		elem := p.parseUnqualType()
		p.expect(RBRACK)
		return &SlotType{Pos: tok.Pos, Elem: elem}
	case IDENT:
		p.advance()
		nt := &NamedType{Pos: tok.Pos, Name: tok.Lexeme}
		if p.match(DOT) {
			nt.Pkg = nt.Name
			nt.Name = p.expect(IDENT).Lexeme
		}
		if p.cur().Kind == LBRACK {
			nt.TypeArgs = p.parseTypeArgs()
		}
		return nt
	default:
		p.err(tok.Pos, "expected type, got %s (%q)", tok.Kind, tok.Lexeme)
		p.advance()
		return &NamedType{Pos: tok.Pos, Name: "_invalid"}
	}
}

func (p *Parser) parseTypeArgs() []TypeArg {
	p.expect(LBRACK)
	var args []TypeArg
	for p.cur().Kind != RBRACK && p.cur().Kind != EOF {
		if p.looksLikeTypeArg() {
			t := p.parseUnqualType()
			args = append(args, TypeArg{Type: t})
		} else {
			e := p.parseExpr()
			args = append(args, TypeArg{Expr: e})
		}
		if !p.match(COMMA) {
			break
		}
	}
	p.expect(RBRACK)
	return args
}

func (p *Parser) looksLikeTypeArg() bool {
	k := p.cur().Kind
	if k.IsFundamentalType() {
		// Distinguish type arg `ui64` from type bound expression `ui64.max` / `i32.min`.
		if p.peek(1).Kind == DOT {
			return false
		}
		return true
	}
	if k == BITSET || k == VIEW ||
		k == STREAM || k == VEC || k == SLOT ||
		k == SECRET || k == LBRACK {
		return true
	}
	if k == IDENT {
		name := p.cur().Lexeme
		if p.typeNames[name] {
			return true
		}
		if p.pkgNames[name] && p.peek(1).Kind == DOT && p.peek(2).Kind == IDENT {
			// Check if pkg.Type or pkg.Enum.Member
			if p.peek(3).Kind != DOT {
				// Heuristic: uppercase start or known type
				n2 := p.peek(2).Lexeme
				if len(n2) > 0 && n2[0] >= 'A' && n2[0] <= 'Z' {
					return true
				}
			}
		}
		if p.peek(1).Kind == QUESTION {
			return true
		}
		if p.peek(1).Kind == STAR {
			// Distinguish pointer type arg (e.g. `T*`, `T*, U`, `T**`, `T*?`)
			// from multiplication expression (e.g. `N * 2`).
			k2 := p.peek(2).Kind
			if k2 == RBRACK || k2 == COMMA || k2 == STAR || k2 == QUESTION {
				return true
			}
		}
	}
	return false
}

func (p *Parser) skipBalancedAt(i int, open, closeTok Kind) int {
	if i >= len(p.toks) || p.toks[i].Kind != open {
		return -1
	}
	depth := 0
	for ; i < len(p.toks); i++ {
		k := p.toks[i].Kind
		if k == EOF {
			return -1
		}
		if k == open {
			depth++
		} else if k == closeTok {
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

func (p *Parser) skipBalanced(open, closeTok Kind) bool {
	j := p.skipBalancedAt(p.pos, open, closeTok)
	if j < 0 {
		return false
	}
	p.pos = j + 1
	return true
}

func (p *Parser) tryParse(fn func() TypeExpr) bool {
	savedPos := p.pos
	savedErrs := len(p.errors)
	fn()
	ok := len(p.errors) == savedErrs
	p.errors = p.errors[:savedErrs]
	if !ok {
		p.pos = savedPos
	}
	return ok
}

// Expressions (Annex C.6)
func (p *Parser) parseRangeOrExpr() Expr {
	saved := p.pos
	savedErrs := len(p.errors)
	e := p.parseAdditive()
	if p.match(DOTDOT) {
		hi := p.parseAdditive()
		return &RangeExpr{Pos: e.GetPos(), Low: e, High: hi}
	}
	p.pos = saved
	p.errors = p.errors[:savedErrs]
	return p.parseExpr()
}

func (p *Parser) parseExpr() Expr           { return p.parseLogicOr() }
func (p *Parser) parseLogicOr() Expr        { return p.parseBinary(p.parseLogicAnd, LOR) }
func (p *Parser) parseLogicAnd() Expr       { return p.parseBinary(p.parseBitOr, LAND) }
func (p *Parser) parseBitOr() Expr          { return p.parseBinary(p.parseBitXor, PIPE) }
func (p *Parser) parseBitXor() Expr         { return p.parseBinary(p.parseBitAnd, CARET) }
func (p *Parser) parseBitAnd() Expr         { return p.parseBinary(p.parseEquality, AMP) }
func (p *Parser) parseEquality() Expr       { return p.parseBinary(p.parseRelational, EQ, NE) }
func (p *Parser) parseShift() Expr          { return p.parseBinary(p.parseAdditive, SHL, SHR) }
func (p *Parser) parseAdditive() Expr       { return p.parseBinary(p.parseMultiplicative, PLUS, MINUS) }
func (p *Parser) parseMultiplicative() Expr { return p.parseBinary(p.parseUnary, STAR, SLASH, PERCENT) }

func (p *Parser) parseBinary(next func() Expr, ops ...Kind) Expr {
	left := next()
	for {
		k := p.cur().Kind
		matched := false
		for _, op := range ops {
			if k == op {
				matched = true
				break
			}
		}
		if !matched {
			return left
		}
		op := p.advance()
		left = &BinaryExpr{Pos: op.Pos, Op: op.Kind, Left: left, Right: next()}
	}
}

func isAscRel(k Kind) bool  { return k == LT || k == LE }
func isDescRel(k Kind) bool { return k == GT || k == GE }

func (p *Parser) parseRelational() Expr {
	first := p.parseShift()
	k := p.cur().Kind
	if !isAscRel(k) && !isDescRel(k) {
		return first
	}
	asc := isAscRel(k)
	op1 := p.advance()
	second := p.parseShift()

	if isAscRel(p.cur().Kind) || isDescRel(p.cur().Kind) {
		ops := []Kind{op1.Kind}
		operands := []Expr{first, second}
		for isAscRel(p.cur().Kind) || isDescRel(p.cur().Kind) {
			nextOp := p.advance()
			if asc && !isAscRel(nextOp.Kind) {
				p.err(nextOp.Pos, "cannot mix ascending and descending operators in chained comparison")
			}
			if !asc && !isDescRel(nextOp.Kind) {
				p.err(nextOp.Pos, "cannot mix ascending and descending operators in chained comparison")
			}
			ops = append(ops, nextOp.Kind)
			operands = append(operands, p.parseShift())
		}
		return &ChainedCmpExpr{Pos: op1.Pos, Operands: operands, Ops: ops}
	}
	return &BinaryExpr{Pos: op1.Pos, Op: op1.Kind, Left: first, Right: second}
}

func (p *Parser) parseUnary() Expr {
	switch p.cur().Kind {
	case PLUS, MINUS, AMP, BANG, TILDE:
		op := p.advance()
		return &UnaryExpr{Pos: op.Pos, Op: op.Kind, Operand: p.parseUnary()}
	case TRY:
		pos := p.advance().Pos
		return &TryExpr{Pos: pos, Expr: p.parseUnary()}
	}
	return p.parsePostfix()
}

func (p *Parser) parsePostfix() Expr {
	expr := p.parsePrimary()
	for {
		switch p.cur().Kind {
		case LPAREN:
			pos := p.cur().Pos
			args := p.parseArgList()
			expr = &CallExpr{Pos: pos, Callee: expr, Args: args}
		case LBRACK:
			if p.looksLikeGenericCall() {
				pos := p.cur().Pos
				targs := p.parseTypeArgs()
				args := p.parseArgList()
				expr = &CallExpr{Pos: pos, Callee: expr, TypeArgs: targs, Args: args}
			} else {
				pos := p.advance().Pos
				prev := p.inHeader
				p.inHeader = false
				var lo Expr
				if p.cur().Kind != COLON {
					lo = p.parseExpr()
				}
				if p.match(COLON) {
					var hi Expr
					if p.cur().Kind != RBRACK {
						hi = p.parseExpr()
					}
					p.inHeader = prev
					p.expect(RBRACK)
					expr = &SliceExpr{Pos: pos, Target: expr, Low: lo, High: hi}
				} else {
					p.inHeader = prev
					p.expect(RBRACK)
					expr = &IndexExpr{Pos: pos, Target: expr, Index: lo}
				}
			}
		case DOT:
			// Stop before `.with(` and `.try with(` (Annex C.5)
			if (p.peek(1).Kind == WITH && p.peek(2).Kind == LPAREN) ||
				(p.peek(1).Kind == TRY && p.peek(2).Kind == WITH && p.peek(3).Kind == LPAREN) {
				return expr
			}
			pos := p.advance().Pos
			name := p.expect(IDENT).Lexeme
			expr = &MemberExpr{Pos: pos, Target: expr, Name: name}
		default:
			return expr
		}
	}
}

func (p *Parser) looksLikeGenericCall() bool {
	saved := p.pos
	defer func() { p.pos = saved }()
	if !p.skipBalanced(LBRACK, RBRACK) {
		return false
	}
	return p.cur().Kind == LPAREN
}

func (p *Parser) parseArgList() []CallArg {
	p.expect(LPAREN)
	prev := p.inHeader
	p.inHeader = false
	var args []CallArg
	for p.cur().Kind != RPAREN && p.cur().Kind != EOF {
		e := p.parseExpr()
		ell := p.match(ELLIPSIS)
		args = append(args, CallArg{Expr: e, Ellipsis: ell})
		if !p.match(COMMA) {
			break
		}
	}
	p.inHeader = prev
	p.expect(RPAREN)
	return args
}

func (p *Parser) parsePrimary() Expr {
	tok := p.cur()
	switch tok.Kind {
	case INT:
		p.advance()
		return &IntLitExpr{Pos: tok.Pos, Lexeme: tok.Lexeme}
	case FLOAT:
		p.advance()
		isF := len(tok.Lexeme) > 0 && (tok.Lexeme[len(tok.Lexeme)-1] == 'f' || tok.Lexeme[len(tok.Lexeme)-1] == 'F')
		return &FloatLitExpr{Pos: tok.Pos, Lexeme: tok.Lexeme, IsFloat: isF}
	case CHAR:
		p.advance()
		return &CharLitExpr{Pos: tok.Pos, Lexeme: tok.Lexeme}
	case STRING:
		p.advance()
		return &StringLitExpr{Pos: tok.Pos, Lexeme: tok.Lexeme}
	case TRUE:
		p.advance()
		return &BoolLitExpr{Pos: tok.Pos, Value: true}
	case FALSE:
		p.advance()
		return &BoolLitExpr{Pos: tok.Pos, Value: false}
	case NIL:
		p.advance()
		return &NilExpr{Pos: tok.Pos}
	case THIS:
		p.advance()
		return &ThisExpr{Pos: tok.Pos}
	case SIZEOF, ALIGNOF:
		op := p.advance().Kind
		p.expect(LPAREN)
		ty := p.parseUnqualType()
		p.expect(RPAREN)
		return &SizeAlignExpr{Pos: tok.Pos, Op: op, Type: ty}
	case DECLASSIFY:
		p.advance()
		p.expect(LPAREN)
		e := p.parseExpr()
		p.expect(RPAREN)
		return &DeclassifyExpr{Pos: tok.Pos, Expr: e}
	case TILED:
		ty := p.parseUnqualType()
		if p.cur().Kind == LBRACE {
			if p.inHeader {
				p.err(p.cur().Pos, "unparenthesized composite literal in control-flow header")
			}
			return p.parseCompositeLitBody(tok.Pos, ty)
		}
		p.err(p.cur().Pos, "expected '{' for composite literal")
		return &CompositeLitExpr{Pos: tok.Pos, Type: ty}
	case SECRET:
		sPos := p.advance().Pos
		if p.match(LPAREN) {
			e := p.parseExpr()
			p.expect(RPAREN)
			return &ConversionExpr{Pos: sPos, IsSecret: true, Expr: e}
		}
		bt := p.parseBaseType()
		if p.cur().Kind == LBRACE && !p.inHeader {
			return p.parseCompositeLitBody(sPos, &SecretType{Pos: sPos, Elem: bt})
		}
		p.expect(LPAREN)
		e := p.parseExpr()
		p.expect(RPAREN)
		return &ConversionExpr{Pos: sPos, IsSecret: true, Type: bt, Expr: e}
	case LPAREN:
		p.advance()
		prev := p.inHeader
		p.inHeader = false
		e := p.parseExpr()
		p.inHeader = prev
		p.expect(RPAREN)
		return e
	case LBRACK:
		// Array composite literal: [N]T{...} or [N][M](secret T?){...}
		pos := p.cur().Pos
		ty := p.parseUnqualType()
		if p.cur().Kind == LBRACE {
			if p.inHeader {
				p.err(p.cur().Pos, "unparenthesized composite literal in control-flow header")
			}
			return p.parseCompositeLitBody(pos, ty)
		}
		p.err(p.cur().Pos, "expected '{' for composite literal")
		return &CompositeLitExpr{Pos: pos, Type: ty}
	case BITSET, VIEW, STREAM, VEC, SLOT:
		return p.parseTypeLitOrConv(tok.Pos, p.parseBaseType())
	case IDENT:
		// Check if it's a composite literal: `TypeName{...}` or `pkg.TypeName{...}` or `TypeName[...]{...}`
		if !p.inHeader && p.looksLikeCompositeLit() {
			pos := p.cur().Pos
			bt := p.parseBaseType()
			if p.match(QUESTION) {
				bt = &NullableType{Pos: pos, Elem: bt}
			}
			return p.parseCompositeLitBody(pos, bt)
		}
		p.advance()
		return &IdentExpr{Pos: tok.Pos, Name: tok.Lexeme}
	default:
		if tok.Kind.IsFundamentalType() {
			p.advance()
			// `T.min` or `T.max`
			if p.match(DOT) {
				b := p.expect(IDENT).Lexeme
				return &TypeBoundExpr{Pos: tok.Pos, Kind: tok.Kind, Bound: b}
			}
			return p.parseTypeLitOrConv(tok.Pos, &FundamentalType{Pos: tok.Pos, Kind: tok.Kind})
		}
		p.err(tok.Pos, "unexpected token %s (%q) in expression", tok.Kind, tok.Lexeme)
		p.advance()
		return &IdentExpr{Pos: tok.Pos, Name: "_invalid"}
	}
}

func (p *Parser) looksLikeCompositeLit() bool {
	if p.cur().Kind != IDENT {
		return false
	}
	name := p.cur().Lexeme
	isKnown := p.typeNames[name] || p.pkgNames[name]
	if !isKnown {
		return false
	}
	saved := p.pos
	defer func() { p.pos = saved }()
	p.advance()
	if p.match(DOT) {
		if p.cur().Kind != IDENT {
			return false
		}
		p.advance()
	}
	if p.cur().Kind == LBRACK {
		if !p.skipBalanced(LBRACK, RBRACK) {
			return false
		}
	}
	p.match(QUESTION)
	return p.cur().Kind == LBRACE
}

func (p *Parser) parseTypeLitOrConv(pos Pos, bt TypeExpr) Expr {
	if p.cur().Kind == QUESTION && p.peek(1).Kind == LBRACE && !p.inHeader {
		p.advance()
		return p.parseCompositeLitBody(pos, &NullableType{Pos: pos, Elem: bt})
	}
	if p.cur().Kind == LBRACE && !p.inHeader {
		return p.parseCompositeLitBody(pos, bt)
	}
	p.expect(LPAREN)
	e := p.parseExpr()
	p.expect(RPAREN)
	return &ConversionExpr{Pos: pos, Type: bt, Expr: e}
}

func (p *Parser) parseCompositeLitBody(pos Pos, ty TypeExpr) *CompositeLitExpr {
	p.expect(LBRACE)
	cl := &CompositeLitExpr{Pos: pos, Type: ty}
	p.skipSemis()
	if p.cur().Kind != RBRACE {
		first := p.parseRangeOrExpr()
		_, isRange := first.(*RangeExpr)
		cl.Elems = append(cl.Elems, first)
		for p.match(COMMA) {
			p.skipSemis()
			if p.cur().Kind == RBRACE {
				break
			}
			if isRange {
				p.err(p.cur().Pos, "range initializer cannot be combined with additional elements in composite literal")
			}
			cl.Elems = append(cl.Elems, p.parseExpr())
		}
	}
	p.skipSemis()
	p.expect(RBRACE)
	return cl
}
