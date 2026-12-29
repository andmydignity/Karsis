package syntax

import "karsis/diag"

// Kind identifies the lexical token category.
type Kind int

const (
	ILLEGAL Kind = iota
	EOF

	// Identifiers and literals
	IDENT
	INT
	FLOAT
	CHAR
	STRING

	// Punctuators & Operators
	LPAREN   // (
	RPAREN   // )
	LBRACK   // [
	RBRACK   // ]
	LBRACE   // {
	RBRACE   // }
	COMMA    // ,
	SEMI     // ;
	COLON    // :
	DOT      // .
	DOTDOT   // ..
	ELLIPSIS // ...
	QUESTION // ?
	ASSIGN   // =
	DEFINE   // :=
	LARROW   // <-
	PLUS     // +
	MINUS    // -
	STAR     // *
	SLASH    // /
	PERCENT  // %
	AMP      // &
	PIPE     // |
	CARET    // ^
	TILDE    // ~
	BANG     // !
	LT       // <
	GT       // >
	LE       // <=
	GE       // >=
	EQ       // ==
	NE       // !=
	LAND     // &&
	LOR      // ||
	SHL      // <<
	SHR      // >>
	PLUS_EQ  // +=
	MINUS_EQ // -=
	STAR_EQ  // *=
	SLASH_EQ // /=
	PCT_EQ   // %=
	AMP_EQ   // &=
	PIPE_EQ  // |=
	CARET_EQ // ^=
	SHL_EQ   // <<=
	SHR_EQ   // >>=
	INC      // ++
	DEC      // --

	// Keywords
	// Control Flow
	IF
	ELSE
	FOR
	RANGE
	LOOP
	SWITCH
	CASE
	DEFAULT
	BREAK
	CONTINUE
	DEFER
	WITH
	TRYWITH
	TRY
	RETURN
	REQUIRE
	ENSURE

	// Modifiers
	CONST
	IMMUT
	SECRET
	TILED
	COLD
	PRIVATE
	PUBLIC
	SERVICE

	// User-Defined Types
	STRUCT
	ENUM
	INTERFACE
	BOX

	// Fundamental and Built-in Types
	KW_INT
	KW_FLOAT
	KW_DOUBLE
	KW_BOOL
	KW_CHAR
	KW_I8
	KW_I16
	KW_I32
	KW_I64
	KW_UI8
	KW_UI16
	KW_UI32
	KW_UI64
	KW_SIZE_T
	KW_VOID
	BITSET
	VIEW
	STREAM
	VEC
	SLOT

	// Compile-Time Type Parameter
	TYPE

	// Special Values, Queries, and Directives
	NIL
	TRUE
	FALSE
	THIS
	SIZEOF
	ALIGNOF
	DECLASSIFY
	PACKAGE
	IMPORT
	AS
)

var names = map[Kind]string{
	ILLEGAL: "ILLEGAL",
	EOF: "EOF",

	IDENT: "IDENT",
	INT: "INT",
	FLOAT: "FLOAT",
	CHAR: "CHAR",
	STRING: "STRING",

	LPAREN: "(",
	RPAREN: ")",
	LBRACK: "[",
	RBRACK: "]",
	LBRACE: "{",
	RBRACE: "}",
	COMMA: ",",
	SEMI: ";",
	COLON: ":",
	DOT: ".",
	DOTDOT: "..",
	ELLIPSIS: "...",
	QUESTION: "?",
	ASSIGN: "=",
	DEFINE: ":=",
	LARROW: "<-",
	PLUS: "+",
	MINUS: "-",
	STAR: "*",
	SLASH: "/",
	PERCENT: "%",
	AMP: "&",
	PIPE: "|",
	CARET: "^",
	TILDE: "~",
	BANG: "!",
	LT: "<",
	GT: ">",
	LE: "<=",
	GE: ">=",
	EQ: "==",
	NE: "!=",
	LAND: "&&",
	LOR: "||",
	SHL: "<<",
	SHR: ">>",
	PLUS_EQ: "+=",
	MINUS_EQ: "-=",
	STAR_EQ: "*=",
	SLASH_EQ: "/=",
	PCT_EQ: "%=",
	AMP_EQ: "&=",
	PIPE_EQ: "|=",
	CARET_EQ: "^=",
	SHL_EQ: "<<=",
	SHR_EQ: ">>=",
	INC: "++",
	DEC: "--",

	IF: "if",
	ELSE: "else",
	FOR: "for",
	RANGE: "range",
	LOOP: "loop",
	SWITCH: "switch",
	CASE: "case",
	DEFAULT: "default",
	BREAK: "break",
	CONTINUE: "continue",
	DEFER: "defer",
	WITH: "with",
	TRYWITH: "tryWith",
	TRY: "try",
	RETURN: "return",
	REQUIRE: "require",
	ENSURE: "ensure",
	CONST: "const",
	IMMUT: "immut",
	SECRET: "secret",
	TILED: "tiled",
	COLD: "cold",
	PRIVATE: "private",
	PUBLIC: "public",
	SERVICE: "service",
	STRUCT: "struct",
	ENUM: "enum",
	INTERFACE: "interface",
	BOX: "box",
	KW_INT: "int",
	KW_FLOAT: "float",
	KW_DOUBLE: "double",
	KW_BOOL: "bool",
	KW_CHAR: "char",
	KW_I8: "i8",
	KW_I16: "i16",
	KW_I32: "i32",
	KW_I64: "i64",
	KW_UI8: "ui8",
	KW_UI16: "ui16",
	KW_UI32: "ui32",
	KW_UI64: "ui64",
	KW_SIZE_T: "size_t",
	KW_VOID: "void",
	BITSET: "bitset",
	VIEW: "view",
	STREAM: "stream",
	VEC: "vec",
	SLOT: "slot",
	TYPE: "type",
	NIL: "NIL",
	TRUE: "true",
	FALSE: "false",
	THIS: "this",
	SIZEOF: "sizeof",
	ALIGNOF: "alignof",
	DECLASSIFY: "declassify",
	PACKAGE: "package",
	IMPORT: "import",
	AS: "as",
}

func (k Kind) String() string {
	if s, ok := names[k]; ok {
		return s
	}
	return "UNKNOWN"
}

var keywords = make(map[string]Kind, AS-IF+1)

func init() {
	for k := IF; k <= AS; k++ {
		keywords[names[k]] = k
	}
}

// LookupKeyword returns the keyword Kind if ident is a Karsis keyword, or IDENT.
func LookupKeyword(ident string) Kind {
	if k, ok := keywords[ident]; ok {
		return k
	}
	return IDENT
}

// Keywords returns all Karsis keyword spellings derived from the token table.
func Keywords() []string {
	out := make([]string, 0, AS-IF+1)
	for k := IF; k <= AS; k++ {
		if s, ok := names[k]; ok {
			out = append(out, s)
		}
	}
	return out
}

// FundamentalTypes returns all fundamental type keyword spellings derived from the token table.
func FundamentalTypes() []string {
	var out []string
	for k := IF; k <= AS; k++ {
		if k.IsFundamentalType() {
			out = append(out, names[k])
		}
	}
	return out
}

// TriggersASI reports whether k triggers Automatic Semicolon Insertion at line end.
func (k Kind) TriggersASI() bool {
	switch k {
	case IDENT, INT, FLOAT, CHAR, STRING,
		TRUE, FALSE, NIL, THIS, IMMUT,
		BREAK, CONTINUE, RETURN,
		INC, DEC, RPAREN, RBRACK, RBRACE:
		return true
	}
	return false
}

// IsFundamentalType reports whether k is a fundamental_type keyword (Annex C.4).
func (k Kind) IsFundamentalType() bool {
	switch k {
	case KW_INT, KW_FLOAT, KW_DOUBLE, KW_BOOL, KW_CHAR,
		KW_I8, KW_I16, KW_I32, KW_I64,
		KW_UI8, KW_UI16, KW_UI32, KW_UI64,
		KW_SIZE_T, KW_VOID:
		return true
	}
	return false
}

// IsIntegerType reports whether k is a fundamental integer type keyword.
func (k Kind) IsIntegerType() bool {
	switch k {
	case KW_INT, KW_I8, KW_I16, KW_I32, KW_I64,
		KW_UI8, KW_UI16, KW_UI32, KW_UI64,
		KW_SIZE_T:
		return true
	}
	return false
}

// ReservedCCPP contains ISO C and C++20 keywords that are NOT Karsis keywords).
var ReservedCCPP = map[string]bool{
	// C keywords
	"auto": true, "do": true, "extern": true, "goto": true, "inline": true,
	"long": true, "register": true, "restrict": true, "short": true, "signed": true,
	"static": true, "typedef": true, "union": true, "unsigned": true, "volatile": true,
	"while": true, "nullptr": true, "constexpr": true, "thread_local": true,
	"static_assert": true, "typeof": true, "typeof_unqual": true,
	// C++ keywords
	"alignas": true, "and": true, "and_eq": true, "asm": true, "bitand": true,
	"bitor": true, "catch": true, "char8_t": true, "char16_t": true, "char32_t": true,
	"class": true, "compl": true, "concept": true, "consteval": true, "constinit": true,
	"const_cast": true, "co_await": true, "co_return": true, "co_yield": true,
	"decltype": true, "delete": true, "dynamic_cast": true, "explicit": true,
	"export": true, "friend": true, "mutable": true, "namespace": true, "new": true,
	"noexcept": true, "not": true, "not_eq": true, "operator": true, "or": true,
	"or_eq": true, "protected": true, "reinterpret_cast": true, "requires": true,
	"static_cast": true, "template": true, "throw": true, "typeid": true,
	"typename": true, "using": true, "virtual": true, "wchar_t": true, "xor": true,
	"xor_eq": true,
}

// Pos represents a source location.
type Pos = diag.Pos

// Token represents a single lexed token.
type Token struct {
	Kind     Kind
	Lexeme   string
	Pos      Pos
	Inserted bool // true for ASI-inserted semicolons
}
