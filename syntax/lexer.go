package syntax

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Error represents a lexical error with source position.
type LexError struct {
	Pos Pos
	Msg string
}

func (e LexError) Error() string {
	return fmt.Sprintf("%s:%d:%d: lexer error: %s", e.Pos.File, e.Pos.Line, e.Pos.Column, e.Msg)
}

// Lexer tokenizes Karsis source code according to .
type Lexer struct {
	file       string
	src        string
	offset     int
	line       int
	col        int
	insert     bool // whether a newline should insert a semicolon
	parenDepth int  // active '(' nesting depth (suppresses ASI inside (...))
	lastKind   Kind // previous emitted token kind (for qualified member names after '.')
	errors     []LexError
	Comments   []Comment
}

// New creates a new Lexer for the given source text.
func NewLexer(file, src string) *Lexer {
	return &Lexer{
		file: file,
		src:  src,
		line: 1,
		col:  1,
	}
}

// Tokenize lexes the entire input into a slice of tokens ending with EOF.
func (l *Lexer) Tokenize() ([]Token, []LexError) {
	var toks []Token
	for {
		t := l.Next()
		toks = append(toks, t)
		if t.Kind == EOF {
			break
		}
	}
	return toks, l.errors
}

func (l *Lexer) err(pos Pos, format string, args ...any) {
	l.errors = append(l.errors, LexError{Pos: pos, Msg: fmt.Sprintf(format, args...)})
}

func (l *Lexer) pos() Pos {
	return Pos{File: l.file, Line: l.line, Column: l.col, Offset: l.offset}
}

func (l *Lexer) eof() bool {
	return l.offset >= len(l.src)
}

func (l *Lexer) peek() byte {
	if l.offset >= len(l.src) {
		return 0
	}
	return l.src[l.offset]
}

func (l *Lexer) peekAt(d int) byte {
	i := l.offset + d
	if i < 0 || i >= len(l.src) {
		return 0
	}
	return l.src[i]
}

func (l *Lexer) advance() byte {
	if l.offset >= len(l.src) {
		return 0
	}
	ch := l.src[l.offset]
	l.offset++
	if ch == '\n' {
		l.line++
		l.col = 1
	} else {
		l.col++
	}
	return ch
}

// skipWhitespaceAndComments skips spaces, tabs, CR, comments, and handles ASI on newlines.
// Returns true if an ASI semicolon was inserted.
func (l *Lexer) skipWhitespaceAndComments() (Token, bool) {
	for !l.eof() {
		ch := l.peek()
		switch ch {
		case ' ', '\t', '\r':
			l.advance()
		case '\n':
			pos := l.pos()
			l.advance()
			if l.insert && l.parenDepth == 0 {
				l.insert = false
				return Token{Kind: SEMI, Lexeme: ";", Pos: pos, Inserted: true}, true
			}
		case '/':
			next := l.peekAt(1)
			if next == '/' {
				startLine := l.line
				startOff := l.offset
				l.advance()
				l.advance()
				for !l.eof() && l.peek() != '\n' {
					l.advance()
				}
				l.Comments = append(l.Comments, Comment{File: l.file, Line: startLine, Text: l.src[startOff:l.offset]})
			} else if next == '*' {
				start := l.pos()
				startOff := l.offset
				l.advance()
				l.advance()
				closed := false
				sawNewline := false
				for !l.eof() {
					if l.peek() == '\n' {
						sawNewline = true
					}
					if l.peek() == '*' && l.peekAt(1) == '/' {
						l.advance()
						l.advance()
						closed = true
						break
					}
					l.advance()
				}
				if !closed {
					l.err(start, "unterminated block comment")
				} else {
					l.Comments = append(l.Comments, Comment{File: l.file, Line: start.Line, Text: l.src[startOff:l.offset]})
					if sawNewline && l.insert && l.parenDepth == 0 {
						l.insert = false
						return Token{Kind: SEMI, Lexeme: ";", Pos: start, Inserted: true}, true
					}
				}
			} else {
				return Token{}, false
			}
		default:
			return Token{}, false
		}
	}
	return Token{}, false
}

// Next returns the next
func (l *Lexer) Next() Token {
	if semi, ok := l.skipWhitespaceAndComments(); ok {
		return semi
	}
	if l.eof() {
		if l.insert {
			l.insert = false
			return Token{Kind: SEMI, Lexeme: ";", Pos: l.pos(), Inserted: true}
		}
		return Token{Kind: EOF, Pos: l.pos()}
	}

	pos := l.pos()
	ch := l.peek()

	// Identifiers & keywords
	if isIdentStart(ch) {
		tok := l.scanIdent(pos)
		l.insert = tok.Kind.TriggersASI()
		l.lastKind = tok.Kind
		return tok
	}

	// Numbers
	if ch >= '0' && ch <= '9' {
		tok := l.scanNumber(pos)
		l.insert = tok.Kind.TriggersASI()
		l.lastKind = tok.Kind
		return tok
	}

	// Char literal
	if ch == '\'' {
		tok := l.scanChar(pos)
		l.insert = true
		l.lastKind = tok.Kind
		return tok
	}

	// String literal
	if ch == '"' {
		tok := l.scanString(pos)
		l.insert = true
		l.lastKind = tok.Kind
		return tok
	}

	// Punctuators and operators
	tok := l.scanPunct(pos)
	if tok.Kind == LPAREN {
		l.parenDepth++
	} else if tok.Kind == RPAREN && l.parenDepth > 0 {
		l.parenDepth--
	}
	l.insert = tok.Kind.TriggersASI()
	l.lastKind = tok.Kind
	return tok
}

func isIdentStart(ch byte) bool {
	return (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || ch == '_'
}

func isIdentCont(ch byte) bool {
	return isIdentStart(ch) || (ch >= '0' && ch <= '9')
}

func isDigit(ch byte) bool {
	return ch >= '0' && ch <= '9'
}

func isHexDigit(ch byte) bool {
	return isDigit(ch) || (ch >= 'a' && ch <= 'f') || (ch >= 'A' && ch <= 'F')
}

func checkIdentRules(s string) string {
	if s == "" {
		return "identifier shall not be empty"
	}
	if strings.HasPrefix(s, "_") {
		return fmt.Sprintf("identifier %q shall not begin with '_'", s)
	}
	if strings.HasSuffix(s, "_") {
		return fmt.Sprintf("identifier %q shall not end with '_'", s)
	}
	if strings.Contains(s, "__") {
		return fmt.Sprintf("identifier %q shall not contain '__'", s)
	}
	if strings.Contains(s, "KARSIS") {
		return fmt.Sprintf("identifier %q shall not contain reserved substring 'KARSIS'", s)
	}
	return ""
}

// IsValidIdent validates a Karsis identifier per (banning all-uppercase KARSIS).
func IsValidIdent(s string) bool {
	if checkIdentRules(s) != "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		ch := s[i]
		if i == 0 && !isIdentStart(ch) {
			return false
		}
		if !isIdentCont(ch) {
			return false
		}
	}
	return true
}

func (l *Lexer) scanRadixInt(pos Pos, base string, isValid func(byte) bool) {
	l.advance()
	l.advance()
	hasDigits := false
	for !l.eof() && isValid(l.peek()) {
		hasDigits = true
		l.advance()
	}
	if !l.eof() && isDigit(l.peek()) {
		l.err(pos, "invalid digit %q in %s literal", string(l.peek()), base)
		for !l.eof() && isDigit(l.peek()) {
			l.advance()
		}
	} else if !hasDigits {
		l.err(pos, "invalid %s literal", base)
	}
}

func (l *Lexer) scanExponent(pos Pos, lo, hi byte, label string) bool {
	if l.peek() != lo && l.peek() != hi {
		return false
	}
	l.advance()
	if l.peek() == '+' || l.peek() == '-' {
		l.advance()
	}
	if !isDigit(l.peek()) {
		l.err(pos, "invalid %s exponent", label)
	}
	for !l.eof() && isDigit(l.peek()) {
		l.advance()
	}
	return true
}

func (l *Lexer) scanIdent(pos Pos) Token {
	start := l.offset
	for !l.eof() && isIdentCont(l.peek()) {
		l.advance()
	}
	lex := l.src[start:l.offset]
	kind := LookupKeyword(lex)

	// validation for user identifiers (not keywords)
	if kind == IDENT && lex != "_" {
		if msg := checkIdentRules(lex); msg != "" {
			l.err(pos, "%s", msg)
		}
	}
	// Reject C encoding prefixes u8, u, U, L before string or char literals (even though u8 is now KW_U8)
	if (lex == "u8" || lex == "u" || lex == "U" || lex == "L") && (l.peek() == '"' || l.peek() == '\'') {
		l.err(pos, "C encoding prefix %q is excluded", lex)
	}

	return Token{Kind: kind, Lexeme: lex, Pos: pos}
}

func (l *Lexer) scanNumber(pos Pos) Token {
	start := l.offset
	isFloat := false

	if l.peek() == '0' && (l.peekAt(1) == 'x' || l.peekAt(1) == 'X') {
		l.advance()
		l.advance()
		hasHexDigits := false
		for !l.eof() && isHexDigit(l.peek()) {
			hasHexDigits = true
			l.advance()
		}
		if l.peek() == '.' && (isHexDigit(l.peekAt(1)) || l.peekAt(1) == 'p' || l.peekAt(1) == 'P') {
			isFloat = true
			l.advance()
			for !l.eof() && isHexDigit(l.peek()) {
				hasHexDigits = true
				l.advance()
			}
		}
		if !hasHexDigits {
			l.err(pos, "invalid hexadecimal literal")
		}
		if l.scanExponent(pos, 'p', 'P', "hexadecimal floating-point") {
			isFloat = true
		} else if isFloat {
			l.err(pos, "hexadecimal floating-point literal requires a binary exponent (p/P)")
		}
	} else if l.peek() == '0' && (l.peekAt(1) == 'b' || l.peekAt(1) == 'B') {
		l.scanRadixInt(pos, "binary", func(b byte) bool { return b == '0' || b == '1' })
	} else if l.peek() == '0' && (l.peekAt(1) == 'o' || l.peekAt(1) == 'O') {
		l.scanRadixInt(pos, "octal", func(b byte) bool { return b >= '0' && b <= '7' })
	} else {
		numStart := l.offset
		for !l.eof() && isDigit(l.peek()) {
			l.advance()
		}
		numLen := l.offset - numStart
		// '.' starts a fractional part ONLY when immediately followed by a decimal digit.
		// Thus 1..10 lexes as INT(1), DOTDOT(..), INT(10).
		if l.peek() == '.' && isDigit(l.peekAt(1)) {
			isFloat = true
			l.advance()
			for !l.eof() && isDigit(l.peek()) {
				l.advance()
			}
		}
		if l.scanExponent(pos, 'e', 'E', "floating-point") {
			isFloat = true
		}
		// multi-digit decimal integer literals shall not have a leading zero.
		if !isFloat && l.src[numStart] == '0' && numLen > 1 {
			l.err(pos, "leading zero in decimal integer literal; use 0o for octal")
		}
	}

	// Suffix checks: only f/F allowed on float literals; no C integer suffixes.
	if (l.peek() == 'f' || l.peek() == 'F') && !isIdentCont(l.peekAt(1)) {
		suf := l.advance()
		if !isFloat {
			l.err(pos, "floating-point suffix %q requires a decimal point or exponent", string(suf))
		}
	} else if isIdentStart(l.peek()) {
		sufStart := l.offset
		for !l.eof() && isIdentCont(l.peek()) {
			l.advance()
		}
		suf := l.src[sufStart:l.offset]
		l.err(pos, "numeric literal suffix %q is excluded in Karsis", suf)
	}

	kind := INT
	if isFloat {
		kind = FLOAT
	}
	return Token{Kind: kind, Lexeme: l.src[start:l.offset], Pos: pos}
}

func (l *Lexer) scanEscape(escPos Pos, kind string) {
	esc := l.advance()
	switch esc {
	case 'n', 'r', 't', '\\', '\'', '"', '?', 'a', 'b', 'f', 'v':
		// valid single-character escape
	case 'x':
		digits := 0
		for !l.eof() && isHexDigit(l.peek()) && digits < 2 {
			l.advance()
			digits++
		}
		if digits == 0 {
			l.err(escPos, "invalid hexadecimal escape sequence in %s literal", kind)
		}
	case '0', '1', '2', '3', '4', '5', '6', '7':
		val := int(esc - '0')
		digits := 1
		for !l.eof() && l.peek() >= '0' && l.peek() <= '7' && digits < 3 {
			val = val*8 + int(l.advance()-'0')
			digits++
		}
		if val > 0377 {
			l.err(escPos, "octal escape sequence out of range (max \\377) in %s literal", kind)
		}
	default:
		l.err(escPos, "invalid escape sequence '\\%c' in %s literal", esc, kind)
	}
}

func (l *Lexer) scanChar(pos Pos) Token {
	start := l.offset
	l.advance() // opening '
	if l.eof() || l.peek() == '\n' {
		l.err(pos, "unterminated character literal")
		return Token{Kind: CHAR, Lexeme: l.src[start:l.offset], Pos: pos}
	}
	if l.peek() == '\\' {
		l.advance()
		if l.eof() || l.peek() == '\n' {
			l.err(pos, "unterminated character literal")
			return Token{Kind: CHAR, Lexeme: l.src[start:l.offset], Pos: pos}
		}
		l.scanEscape(pos, "character")
		if !l.eof() && l.peek() != '\'' && l.peek() != '\n' {
			l.err(pos, "multi-character or invalid character literal")
			for !l.eof() && l.peek() != '\'' && l.peek() != '\n' {
				l.advance()
			}
		}
	} else if l.peek() == '\'' {
		l.err(pos, "empty character literal")
	} else {
		_, size := utf8.DecodeRuneInString(l.src[l.offset:])
		if size > 1 {
			l.err(pos, "multi-byte UTF-8 character literal is not representable as char (unsigned 8-bit)")
		}
		for i := 0; i < size; i++ {
			l.advance()
		}
	}
	if l.peek() != '\'' {
		l.err(pos, "unterminated character literal")
	} else {
		l.advance()
	}
	return Token{Kind: CHAR, Lexeme: l.src[start:l.offset], Pos: pos}
}

func (l *Lexer) scanString(pos Pos) Token {
	start := l.offset
	l.advance() // opening "
	closed := false
	for !l.eof() {
		ch := l.peek()
		if ch == '\\' {
			escPos := l.pos()
			l.advance()
			if l.eof() || l.peek() == '\n' {
				break
			}
			l.scanEscape(escPos, "string")
			continue
		}
		if ch == '"' {
			l.advance()
			closed = true
			break
		}
		if ch == '\n' {
			break
		}
		l.advance()
	}
	if !closed {
		l.err(pos, "unterminated string literal")
	}
	return Token{Kind: STRING, Lexeme: l.src[start:l.offset], Pos: pos}
}

var singlePunct = map[byte]Kind{
	'(': LPAREN, ')': RPAREN,
	'[': LBRACK, ']': RBRACK,
	'{': LBRACE, '}': RBRACE,
	',': COMMA, ';': SEMI,
	'?': QUESTION, '~': TILDE,
}

func (l *Lexer) assignOr(pos Pos, base, eq Kind, s string) Token {
	if l.peek() == '=' {
		l.advance()
		return Token{Kind: eq, Lexeme: s + "=", Pos: pos}
	}
	return Token{Kind: base, Lexeme: s, Pos: pos}
}

func (l *Lexer) scanPunct(pos Pos) Token {
	ch := l.advance()
	if k, ok := singlePunct[ch]; ok {
		return Token{Kind: k, Lexeme: string(ch), Pos: pos}
	}
	switch ch {
	case ':':
		return l.assignOr(pos, COLON, DEFINE, ":")
	case '.':
		if l.peek() == '.' {
			l.advance()
			if l.peek() == '.' {
				l.advance()
				return Token{Kind: ELLIPSIS, Lexeme: "...", Pos: pos}
			}
			return Token{Kind: DOTDOT, Lexeme: "..", Pos: pos}
		}
		return Token{Kind: DOT, Lexeme: ".", Pos: pos}
	case '=':
		return l.assignOr(pos, ASSIGN, EQ, "=")
	case '!':
		return l.assignOr(pos, BANG, NE, "!")
	case '+':
		if l.peek() == '+' {
			l.advance()
			return Token{Kind: INC, Lexeme: "++", Pos: pos}
		}
		return l.assignOr(pos, PLUS, PLUS_EQ, "+")
	case '-':
		if l.peek() == '-' {
			l.advance()
			return Token{Kind: DEC, Lexeme: "--", Pos: pos}
		}
		return l.assignOr(pos, MINUS, MINUS_EQ, "-")
	case '*':
		return l.assignOr(pos, STAR, STAR_EQ, "*")
	case '/':
		return l.assignOr(pos, SLASH, SLASH_EQ, "/")
	case '%':
		return l.assignOr(pos, PERCENT, PCT_EQ, "%")
	case '&':
		if l.peek() == '&' {
			l.advance()
			return Token{Kind: LAND, Lexeme: "&&", Pos: pos}
		}
		return l.assignOr(pos, AMP, AMP_EQ, "&")
	case '|':
		if l.peek() == '|' {
			l.advance()
			return Token{Kind: LOR, Lexeme: "||", Pos: pos}
		}
		return l.assignOr(pos, PIPE, PIPE_EQ, "|")
	case '^':
		return l.assignOr(pos, CARET, CARET_EQ, "^")
	case '<':
		if l.peek() == '-' {
			l.advance()
			return Token{Kind: LARROW, Lexeme: "<-", Pos: pos}
		}
		if l.peek() == '<' {
			l.advance()
			return l.assignOr(pos, SHL, SHL_EQ, "<<")
		}
		return l.assignOr(pos, LT, LE, "<")
	case '>':
		if l.peek() == '>' {
			l.advance()
			return l.assignOr(pos, SHR, SHR_EQ, ">>")
		}
		return l.assignOr(pos, GT, GE, ">")
	default:
		if unicode.IsPrint(rune(ch)) {
			l.err(pos, "unexpected character %q", ch)
		} else {
			l.err(pos, "unexpected byte 0x%02x", ch)
		}
		return Token{Kind: ILLEGAL, Lexeme: string(ch), Pos: pos}
	}
}
