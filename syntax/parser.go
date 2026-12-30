package syntax

import (
	"fmt"
	"strings"
)

// Error represents a syntax error.
type ParseError struct {
	Pos Pos
	Msg string
}

func (e ParseError) Error() string {
	return fmt.Sprintf("%s:%d:%d: parse error: %s", e.Pos.File, e.Pos.Line, e.Pos.Column, e.Msg)
}

// Parser is a recursive-descent parser for Karsis (Annex C).
type Parser struct {
	file   string
	toks   []Token
	pos    int
	errors []ParseError

	// Shallow type-name sets for disambiguating Go-style conversions/literals/var decls.
	typeNames map[string]bool
	typeUndo  []string
	pkgNames  map[string]bool
	inHeader  bool // inside if/for/switch condition header
}

// New creates a parser for tokens produced by lexer.
func NewParser(file string, toks []Token, extraTypes ...string) *Parser {
	p := &Parser{
		file:      file,
		toks:      toks,
		typeNames: make(map[string]bool),
		pkgNames:  make(map[string]bool),
	}
	for _, t := range extraTypes {
		p.typeNames[t] = true
	}
	// Pre-scan this file's imports and top-level type declarations.
	p.prescan()
	return p
}

func lastPathSeg(s string) string {
	if i := strings.LastIndexByte(s, '/'); i >= 0 {
		return s[i+1:]
	}
	return s
}

// PrescanFile returns top-level type names declared in a token stream.
func PrescanFile(toks []Token) (types []string, pkgs []string) {
	depth := 0
	for i := 0; i < len(toks); i++ {
		t := toks[i]
		if t.Kind == LBRACE {
			depth++
			continue
		}
		if t.Kind == RBRACE {
			if depth > 0 {
				depth--
			}
			continue
		}
		if depth != 0 {
			continue
		}
		switch t.Kind {
		case STRUCT, BOX, ENUM, INTERFACE, TYPE:
			if i+1 < len(toks) && toks[i+1].Kind == IDENT {
				types = append(types, toks[i+1].Lexeme)
			}
		case IMPORT:
			if i+1 < len(toks) {
				next := toks[i+1]
				alias := ""
				j := i + 2
				if next.Kind == IDENT {
					alias = next.Lexeme
					for j+1 < len(toks) && toks[j].Kind == SLASH && toks[j+1].Kind == IDENT {
						alias = toks[j+1].Lexeme
						j += 2
					}
				} else if next.Kind == STRING && len(next.Lexeme) >= 2 {
					alias = lastPathSeg(next.Lexeme[1 : len(next.Lexeme)-1])
				}
				if j+1 < len(toks) && toks[j].Kind == AS && toks[j+1].Kind == IDENT {
					alias = toks[j+1].Lexeme
					i = j + 1
				} else {
					i = j - 1
				}
				if alias != "" {
					pkgs = append(pkgs, alias)
				}
			}
		}
	}
	return types, pkgs
}

func (p *Parser) prescan() {
	types, pkgs := PrescanFile(p.toks)
	for _, n := range types {
		p.typeNames[n] = true
	}
	for _, n := range pkgs {
		p.pkgNames[n] = true
	}
}

func (p *Parser) cur() Token {
	if p.pos >= len(p.toks) {
		return p.toks[len(p.toks)-1]
	}
	return p.toks[p.pos]
}

func (p *Parser) peek(d int) Token {
	i := p.pos + d
	if i < 0 {
		i = 0
	}
	if i >= len(p.toks) {
		return p.toks[len(p.toks)-1]
	}
	return p.toks[i]
}

func (p *Parser) advance() Token {
	t := p.cur()
	if p.pos < len(p.toks)-1 {
		p.pos++
	}
	return t
}

func (p *Parser) err(pos Pos, format string, args ...any) {
	p.errors = append(p.errors, ParseError{Pos: pos, Msg: fmt.Sprintf(format, args...)})
}

func (p *Parser) expect(kind Kind) Token {
	t := p.cur()
	if t.Kind != kind {
		p.err(t.Pos, "expected %s, got %s (%q)", kind, t.Kind, t.Lexeme)
		return t
	}
	return p.advance()
}

func (p *Parser) match(kind Kind) bool {
	if p.cur().Kind == kind {
		p.advance()
		return true
	}
	return false
}

func (p *Parser) skipSemis() {
	for p.cur().Kind == SEMI {
		p.advance()
	}
}

func (p *Parser) expectSemi() {
	if p.cur().Kind == SEMI {
		p.advance()
		return
	}
	if p.cur().Kind == RBRACE || p.cur().Kind == EOF {
		return
	}
	p.err(p.cur().Pos, "expected ';', got %s (%q)", p.cur().Kind, p.cur().Lexeme)
}

func (p *Parser) syncDecl() {
	for p.cur().Kind != EOF {
		switch p.cur().Kind {
		case STRUCT, BOX, ENUM, INTERFACE,
			PUB, CONST, IMMUT, FN, TYPE, SERVICE:
			return
		}
		p.advance()
	}
}

// ParseFile parses a full Karsis translation unit.
func (p *Parser) ParseFile() (*File, []ParseError) {
	f := &File{Path: p.file}
	p.skipSemis()

	if p.cur().Kind == PACKAGE {
		pt := p.advance()
		name := p.expect(IDENT)
		f.Package = name.Lexeme
		f.PkgPos = pt.Pos
		p.expectSemi()
		p.skipSemis()
	}

	for p.cur().Kind == IMPORT {
		f.Imports = append(f.Imports, p.parseImport())
		p.skipSemis()
	}

	for p.cur().Kind != EOF {
		d := p.parseTopLevelDecl()
		if d != nil {
			f.Decls = append(f.Decls, d)
		}
		p.skipSemis()
	}

	return f, p.errors
}

func (p *Parser) parseImport() ImportDecl {
	tok := p.expect(IMPORT)
	imp := ImportDecl{Pos: tok.Pos}
	if p.cur().Kind == STRING {
		s := p.advance().Lexeme
		if len(s) >= 2 {
			imp.Path = s[1 : len(s)-1]
		}
		imp.IsStr = true
	} else {
		path := p.expect(IDENT).Lexeme
		for p.match(SLASH) {
			path += "/" + p.expect(IDENT).Lexeme
		}
		imp.Path = path
	}
	if p.match(AS) {
		imp.Alias = p.expect(IDENT).Lexeme
		p.pkgNames[imp.Alias] = true
	} else {
		p.pkgNames[lastPathSeg(imp.Path)] = true
	}
	p.expectSemi()
	return imp
}

func (p *Parser) parseTopLevelDecl() Decl {
	pos := p.cur().Pos
	vis := VisDefault
	if p.match(PUB) {
		vis = VisPublic
	}

	switch p.cur().Kind {
	case CONST:
		if p.peek(1).Kind == REQUIRE {
			if vis != VisDefault {
				p.err(pos, "const require cannot have visibility modifier")
			}
			cr := p.parseConstRequire()
			return &ConstRequireDecl{Pos: cr.Pos, Clauses: cr.Clauses}
		}
		return p.parseGlobalDecl(pos, vis, true)
	case IMMUT:
		return p.parseGlobalDecl(pos, vis, false)
	case TYPE:
		return p.parseTypeAliasDecl(pos, vis)
	case STRUCT:
		return p.parseStructDecl(pos, vis, false)
	case BOX:
		return p.parseStructDecl(pos, vis, true)
	case ENUM:
		return p.parseEnumDecl(pos, vis)
	case INTERFACE:
		return p.parseInterfaceDecl(pos, vis)
	case SERVICE:
		return p.parseFuncDecl(pos, vis, true)
	case FN:
		return p.parseFuncDecl(pos, vis, false)
	default:
		p.err(p.cur().Pos, "unexpected token %s (%q) at top level", p.cur().Kind, p.cur().Lexeme)
		p.advance()
		p.syncDecl()
		return nil
	}
}

func (p *Parser) parseTypeAlias() (TypeExpr, string) {
	p.expect(TYPE)
	name := p.expect(IDENT).Lexeme
	p.expect(ASSIGN)
	ty := p.parseType()
	p.addTypeName(name)
	p.expectSemi()
	return ty, name
}

func (p *Parser) parseTypeAliasDecl(pos Pos, vis Visibility) *TypeAliasDecl {
	ty, name := p.parseTypeAlias()
	return &TypeAliasDecl{Pos: pos, Vis: vis, Type: ty, Name: name}
}

func (p *Parser) parseGlobalDecl(pos Pos, vis Visibility, isConst bool) *GlobalDecl {
	p.advance() // const or immut
	// Check for `ident := expr`
	if p.cur().Kind == IDENT && p.peek(1).Kind == DEFINE {
		name := p.advance().Lexeme
		p.advance() // :=
		init := p.parseExpr()
		p.expectSemi()
		return &GlobalDecl{Pos: pos, Vis: vis, IsConst: isConst, Name: name, Init: init}
	}
	ty := p.parseUnqualType()
	name := p.expect(IDENT).Lexeme
	p.expect(ASSIGN)
	init := p.parseExpr()
	p.expectSemi()
	return &GlobalDecl{Pos: pos, Vis: vis, IsConst: isConst, Type: ty, Name: name, Init: init}
}

func (p *Parser) addTypeName(name string) {
	if p.typeNames[name] {
		return
	}
	p.typeNames[name] = true
	p.typeUndo = append(p.typeUndo, name)
}

func (p *Parser) pushTypeScope() func() {
	mark := len(p.typeUndo)
	return func() {
		for i := len(p.typeUndo) - 1; i >= mark; i-- {
			delete(p.typeNames, p.typeUndo[i])
		}
		p.typeUndo = p.typeUndo[:mark]
	}
}

func (p *Parser) parseCommaExprs() []Expr {
	exprs := []Expr{p.parseExpr()}
	for p.match(COMMA) {
		exprs = append(exprs, p.parseExpr())
	}
	return exprs
}

func (p *Parser) parseBraceList(ctx string, item func()) {
	p.expect(LBRACE)
	p.skipSemis()
	for p.cur().Kind != RBRACE && p.cur().Kind != EOF {
		item()
		if p.cur().Kind == COMMA || p.cur().Kind == SEMI {
			p.advance()
			p.skipSemis()
		} else if p.cur().Kind != RBRACE {
			p.err(p.cur().Pos, "expected ',' or ';' or '}' in %s, got %s", ctx, p.cur().Kind)
			break
		}
	}
	p.expect(RBRACE)
}

func (p *Parser) parseStructDecl(pos Pos, vis Visibility, isBox bool) *StructDecl {
	p.advance() // struct or box
	name := p.expect(IDENT).Lexeme
	p.addTypeName(name)
	sd := &StructDecl{Pos: pos, Vis: vis, IsBox: isBox, Name: name}
	if p.cur().Kind == LBRACK {
		defer p.pushTypeScope()()
		sd.TypeParams = p.parseTypeParams()
	}
	p.expect(LBRACE)
	p.skipSemis()

	for p.cur().Kind != RBRACE && p.cur().Kind != EOF {
		if p.cur().Kind == CONST && p.peek(1).Kind == REQUIRE {
			cr := p.parseConstRequire()
			sd.ConstRequires = append(sd.ConstRequires, ConstRequireDecl{Pos: cr.Pos, Clauses: cr.Clauses})
			p.skipSemis()
			continue
		}
		memberVis := VisPrivate
		if p.match(PUB) {
			memberVis = VisPublic
		}
		// Constructor: `[pub] StructName(...) { ... }`
		if !isBox && p.cur().Kind == IDENT && p.cur().Lexeme == name && p.peek(1).Kind == LPAREN {
			ctorPos := p.advance().Pos
			params := p.parseParamList()
			body := p.parseFnBlock()
			p.match(SEMI)
			if sd.Ctor != nil {
				p.err(ctorPos, "duplicate constructor for struct %q", name)
			}
			if memberVis == VisDefault || memberVis == VisPrivate {
				memberVis = VisPublic
			}
			sd.Ctor = &CtorDecl{Pos: ctorPos, Vis: memberVis, Name: name, Params: params, Body: body}
			p.skipSemis()
			continue
		}
		// Method: `[pub] fn name[...](...) [ret] [immut] { ... }`
		if p.cur().Kind == FN {
			mPos := p.advance().Pos
			mName := p.expect(IDENT).Lexeme
			var tparams []TypeParam
			var popMethodTypes func()
			if p.cur().Kind == LBRACK {
				popMethodTypes = p.pushTypeScope()
				tparams = p.parseTypeParams()
			}
			params := p.parseParamList()
			rets := p.parseOptionalReturnSpec()
			isImmut := p.match(IMMUT)
			body := p.parseFnBlock()
			p.match(SEMI)
			if popMethodTypes != nil {
				popMethodTypes()
			}
			sd.Methods = append(sd.Methods, MethodDecl{
				Pos:        mPos,
				Vis:        memberVis,
				Returns:    rets,
				Name:       mName,
				TypeParams: tparams,
				Params:     params,
				IsImmut:    isImmut,
				Body:       body,
			})
			p.skipSemis()
			continue
		}
		// Field declaration
		fPos := p.cur().Pos
		isCold := p.match(COLD)
		fType := p.parseType()
		fName := p.expect(IDENT).Lexeme
		var invs []Expr
		if p.match(COLON) {
			invs = p.parseCommaExprs()
		}
		p.expectSemi()
		sd.Fields = append(sd.Fields, FieldDecl{
			Pos:        fPos,
			Vis:        memberVis,
			Cold:       isCold,
			Type:       fType,
			Name:       fName,
			Invariants: invs,
		})
		p.skipSemis()
	}
	p.expect(RBRACE)
	p.match(SEMI)
	return sd
}

func (p *Parser) parseEnumDecl(pos Pos, vis Visibility) *EnumDecl {
	p.expect(ENUM)
	name := p.expect(IDENT).Lexeme
	p.addTypeName(name)
	ed := &EnumDecl{Pos: pos, Vis: vis, Name: name}
	p.parseBraceList("enum", func() {
		mPos := p.cur().Pos
		mName := p.expect(IDENT).Lexeme
		var val Expr
		if p.match(ASSIGN) {
			val = p.parseExpr()
		}
		ed.Members = append(ed.Members, EnumMember{Pos: mPos, Name: mName, Value: val})
	})
	p.match(SEMI)
	if len(ed.Members) == 0 {
		p.err(pos, "enum %q shall contain at least one enumerator", name)
	}
	return ed
}

func (p *Parser) parseInterfaceDecl(pos Pos, vis Visibility) *InterfaceDecl {
	p.expect(INTERFACE)
	name := p.expect(IDENT).Lexeme
	p.addTypeName(name)
	id := &InterfaceDecl{Pos: pos, Vis: vis, Name: name}
	p.expect(LBRACE)
	p.skipSemis()
	for p.cur().Kind != RBRACE && p.cur().Kind != EOF {
		mPos := p.expect(FN).Pos
		mName := p.expect(IDENT).Lexeme
		params := p.parseParamList()
		rets := p.parseOptionalReturnSpec()
		isImmut := p.match(IMMUT)
		var contracts []ContractClause
		if p.match(LBRACE) {
			p.skipSemis()
			for p.cur().Kind != RBRACE && p.cur().Kind != EOF {
				if p.cur().Kind == REQUIRE || p.cur().Kind == ENSURE {
					contracts = append(contracts, p.parseContractClause())
				} else {
					p.err(p.cur().Pos, "expected require or ensure in interface method")
					break
				}
			}
			p.expect(RBRACE)
			p.match(SEMI)
		} else {
			p.expectSemi()
		}
		id.Methods = append(id.Methods, IfaceMethod{
			Pos:       mPos,
			Returns:   rets,
			Name:      mName,
			Params:    params,
			IsImmut:   isImmut,
			Contracts: contracts,
		})
		p.skipSemis()
	}
	p.expect(RBRACE)
	p.match(SEMI)
	return id
}

func (p *Parser) parseFuncDecl(pos Pos, vis Visibility, isService bool) *FuncDecl {
	if isService {
		p.expect(SERVICE)
	}
	p.expect(FN)
	name := p.expect(IDENT).Lexeme
	var tparams []TypeParam
	if p.cur().Kind == LBRACK {
		defer p.pushTypeScope()()
		tparams = p.parseTypeParams()
	}
	params := p.parseParamList()
	rets := p.parseOptionalReturnSpec()
	body := p.parseFnBlock()
	p.match(SEMI)
	return &FuncDecl{
		Pos:        pos,
		Vis:        vis,
		IsService:  isService,
		Returns:    rets,
		Name:       name,
		TypeParams: tparams,
		Params:     params,
		Body:       body,
	}
}

func (p *Parser) parseOptionalReturnSpec() []ReturnItem {
	switch p.cur().Kind {
	case LBRACE, SEMI, IMMUT, EOF:
		return []ReturnItem{{Pos: p.cur().Pos, Type: &FundamentalType{Pos: p.cur().Pos, Kind: KW_VOID}}}
	}
	return p.parseReturnSpec()
}

func (p *Parser) parseReturnSpec() []ReturnItem {
	if !p.match(LPAREN) {
		t := p.parseUnqualType()
		return []ReturnItem{{Pos: t.GetPos(), Type: t}}
	}
	var items []ReturnItem
	for p.cur().Kind != RPAREN && p.cur().Kind != EOF {
		t := p.parseUnqualType()
		if ft, ok := t.(*FundamentalType); ok && ft.Kind == KW_VOID {
			p.err(t.GetPos(), "void cannot be used inside a tuple return type")
		}
		name := ""
		if p.cur().Kind == IDENT {
			name = p.advance().Lexeme
		}
		items = append(items, ReturnItem{Pos: t.GetPos(), Type: t, Name: name})
		if !p.match(COMMA) {
			break
		}
	}
	p.expect(RPAREN)
	if len(items) == 0 {
		p.err(p.cur().Pos, "empty return type tuple '()' is ill-formed; use 'void'")
	}
	if len(items) == 1 && items[0].Name == "" {
		p.err(items[0].Pos, "single unnamed parenthesized return type '(T)' is ill-formed; use 'T'")
	}
	return items
}

func (p *Parser) parseTypeParams() []TypeParam {
	p.expect(LBRACK)
	var params []TypeParam
	for p.cur().Kind != RBRACK && p.cur().Kind != EOF {
		tp := TypeParam{Pos: p.cur().Pos}
		if p.match(TYPE) {
			tp.IsType = true
			tp.Name = p.expect(IDENT).Lexeme
			p.addTypeName(tp.Name)
		} else {
			tp.Type = p.parseUnqualType()
			tp.Name = p.expect(IDENT).Lexeme
		}
		params = append(params, tp)
		if !p.match(COMMA) {
			break
		}
	}
	p.expect(RBRACK)
	return params
}

func (p *Parser) parseParamList() []Param {
	p.expect(LPAREN)
	var params []Param
	for p.cur().Kind != RPAREN && p.cur().Kind != EOF {
		pPos := p.cur().Pos
		ty := p.parseType()
		isVar := p.match(ELLIPSIS)
		name := p.expect(IDENT).Lexeme
		params = append(params, Param{Pos: pPos, Type: ty, Name: name, IsVariadic: isVar})
		if !p.match(COMMA) {
			break
		}
	}
	p.expect(RPAREN)
	return params
}
