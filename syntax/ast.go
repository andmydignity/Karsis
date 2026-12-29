package syntax

// Comment represents a preserved source comment for readable C output.
type Comment struct {
	File string
	Line int
	Text string
}

// File represents a parsed translation unit (Annex C.1).
type File struct {
	Path     string
	Package  string // "" if omitted
	PkgPos   Pos
	Imports  []ImportDecl
	Decls    []Decl
	Comments []Comment
}

// ImportDecl represents an import directive.
type ImportDecl struct {
	Pos   Pos
	Path  string // identifier or string literal contents
	IsStr bool
	Alias string // optional `as alias`
}

// Visibility represents public/private modifiers.
type Visibility int

const (
	VisDefault Visibility = iota // package-private
	VisPrivate
	VisPublic
)

// Decl is a top-level declaration.
type Decl interface {
	declNode()
	GetPos() Pos
}

type TypeAliasDecl struct {
	Pos  Pos
	Vis  Visibility
	Type TypeExpr
	Name string
}

type ConstRequireDecl struct {
	Pos     Pos
	Clauses []Expr
}

type GlobalDecl struct {
	Pos     Pos
	Vis     Visibility
	IsConst bool     // true for const, false for immut
	Type    TypeExpr // nil for :=
	Name    string
	Init    Expr
}

type TypeParam struct {
	Pos    Pos
	IsType bool // true for `type T`, false for `unqual_type N`
	Type   TypeExpr
	Name   string
}

type FieldDecl struct {
	Pos        Pos
	Vis        Visibility
	Cold       bool
	Type       TypeExpr
	Name       string
	Invariants []Expr // only for private fields
}

type Param struct {
	Pos        Pos
	Type       TypeExpr
	Name       string
	IsVariadic bool // T... name
}

type ReturnItem struct {
	Pos  Pos
	Type TypeExpr
	Name string // "" if unnamed
}

type ContractClause struct {
	Pos     Pos
	Kind    Kind // REQUIRE or ENSURE
	Clauses []Expr
}

type FnBlock struct {
	Pos           Pos
	ConstRequires []ConstRequireDecl
	Contracts     []ContractClause
	Stmts         []Stmt
}

type CtorDecl struct {
	Pos    Pos
	Vis    Visibility
	Name   string
	Params []Param
	Body   FnBlock
}

type MethodDecl struct {
	Pos        Pos
	Vis        Visibility
	Returns    []ReturnItem
	Name       string
	TypeParams []TypeParam
	Params     []Param
	IsImmut    bool
	Body       FnBlock
}

type StructDecl struct {
	Pos           Pos
	Vis           Visibility
	IsBox         bool
	Name          string
	TypeParams    []TypeParam
	ConstRequires []ConstRequireDecl
	Fields        []FieldDecl
	Ctor          *CtorDecl
	Methods       []MethodDecl
}

type EnumMember struct {
	Pos   Pos
	Name  string
	Value Expr // nil if implicit
}

type EnumDecl struct {
	Pos     Pos
	Vis     Visibility
	Name    string
	Members []EnumMember
}

type IfaceMethod struct {
	Pos       Pos
	Returns   []ReturnItem
	Name      string
	Params    []Param
	IsImmut   bool
	Contracts []ContractClause
}

type InterfaceDecl struct {
	Pos     Pos
	Vis     Visibility
	Name    string
	Methods []IfaceMethod
}

type FuncDecl struct {
	Pos        Pos
	Vis        Visibility
	IsService  bool
	Returns    []ReturnItem
	Name       string
	TypeParams []TypeParam
	Params     []Param
	Body       FnBlock
}

func (*TypeAliasDecl) declNode()    {}
func (*ConstRequireDecl) declNode() {}
func (*GlobalDecl) declNode()       {}
func (*StructDecl) declNode()       {}
func (*EnumDecl) declNode()         {}
func (*InterfaceDecl) declNode()    {}
func (*FuncDecl) declNode()         {}

func (d *TypeAliasDecl) GetPos() Pos    { return d.Pos }
func (d *ConstRequireDecl) GetPos() Pos { return d.Pos }
func (d *GlobalDecl) GetPos() Pos       { return d.Pos }
func (d *StructDecl) GetPos() Pos       { return d.Pos }
func (d *EnumDecl) GetPos() Pos         { return d.Pos }
func (d *InterfaceDecl) GetPos() Pos    { return d.Pos }
func (d *FuncDecl) GetPos() Pos         { return d.Pos }

// TypeExpr represents a syntactic type expression (Annex C.4).
type TypeExpr interface {
	typeNode()
	GetPos() Pos
}

type NamedType struct {
	Pos      Pos
	Pkg      string // optional package qualifier
	Name     string
	TypeArgs []TypeArg // nil if non-generic
}

type FundamentalType struct {
	Pos  Pos
	Kind Kind
}

type ArrayType struct {
	Pos   Pos
	Len   Expr
	Elem  TypeExpr
	Tiled bool
}

type PointerType struct {
	Pos  Pos
	Elem TypeExpr
}

type NullableType struct {
	Pos  Pos
	Elem TypeExpr
}

type SecretType struct {
	Pos  Pos
	Elem TypeExpr
}

type ImmutType struct {
	Pos  Pos
	Elem TypeExpr
}

type BitsetType struct {
	Pos Pos
	Len Expr
}

type ViewType struct {
	Pos  Pos
	Elem TypeExpr
}

type StreamType struct {
	Pos  Pos
	Elem TypeExpr
	Len  Expr
}

type VecType struct {
	Pos   Pos
	Elem  TypeExpr
	Tiled bool
}

type SlotType struct {
	Pos   Pos
	Elem  TypeExpr
	Tiled bool
}

type SlotHandleType struct {
	Pos Pos
}

// TypeArg is either a TypeExpr or a const_arg_expr (Expr).
type TypeArg struct {
	Type TypeExpr // non-nil if definitely a type arg
	Expr Expr     // non-nil if const expr arg
}

func (*NamedType) typeNode()       {}
func (*FundamentalType) typeNode() {}
func (*ArrayType) typeNode()       {}
func (*PointerType) typeNode()     {}
func (*NullableType) typeNode()    {}
func (*SecretType) typeNode()      {}
func (*ImmutType) typeNode()       {}
func (*BitsetType) typeNode()      {}
func (*ViewType) typeNode()        {}
func (*StreamType) typeNode()      {}
func (*VecType) typeNode()         {}
func (*SlotType) typeNode()        {}
func (*SlotHandleType) typeNode()  {}

func (t *NamedType) GetPos() Pos       { return t.Pos }
func (t *FundamentalType) GetPos() Pos { return t.Pos }
func (t *ArrayType) GetPos() Pos       { return t.Pos }
func (t *PointerType) GetPos() Pos     { return t.Pos }
func (t *NullableType) GetPos() Pos    { return t.Pos }
func (t *SecretType) GetPos() Pos      { return t.Pos }
func (t *ImmutType) GetPos() Pos       { return t.Pos }
func (t *BitsetType) GetPos() Pos      { return t.Pos }
func (t *ViewType) GetPos() Pos        { return t.Pos }
func (t *StreamType) GetPos() Pos      { return t.Pos }
func (t *VecType) GetPos() Pos         { return t.Pos }
func (t *SlotType) GetPos() Pos        { return t.Pos }
func (t *SlotHandleType) GetPos() Pos  { return t.Pos }

// Stmt represents a statement (Annex C.5).
type Stmt interface {
	stmtNode()
	GetPos() Pos
}

type BlockStmt struct {
	Pos   Pos
	Stmts []Stmt
}

type LocalTypeAliasStmt struct {
	Pos  Pos
	Type TypeExpr
	Name string
}

type ConstRequireStmt struct {
	Pos     Pos
	Clauses []Expr
}

type VarDeclStmt struct {
	Pos     Pos
	IsConst bool
	Type    TypeExpr
	Name    string
	Init    Expr
}

type ShortDeclStmt struct {
	Pos     Pos
	IsConst bool
	IsImmut bool
	Names   []string
	Init    Expr
}

type AssignStmt struct {
	Pos Pos
	LHS []Expr // IdentExpr("_") for blank identifier
	Op  Kind
	RHS Expr
}

type IncDecStmt struct {
	Pos    Pos
	Target Expr
	Op     Kind // INC or DEC
}

type StreamSendStmt struct {
	Pos    Pos
	Stream Expr
	Value  Expr
}

type IfStmt struct {
	Pos  Pos
	Cond Expr
	Then *BlockStmt
	Else Stmt // *IfStmt or *BlockStmt or nil
}

type CaseClause struct {
	Pos   Pos
	Exprs []Expr // empty for default
	Stmts []Stmt
}

type SwitchStmt struct {
	Pos     Pos
	Tag     Expr
	Cases   []CaseClause
	Default *CaseClause
}

type ForStmt struct {
	Pos   Pos
	Label string
	Init  Stmt
	Cond  Expr
	Post  Stmt
	Body  *BlockStmt
}

type ForRangeStmt struct {
	Pos     Pos
	Label   string
	KeyType TypeExpr // optional explicit integer type (e.g. `for size_t i := range 0..10`)
	Key     string   // "_" or ident
	Val     string   // "" if single var
	Iter    Expr     // RangeExpr or collection/stream
	Body    *BlockStmt
}

type LoopStmt struct {
	Pos   Pos
	Label string
	Body  *BlockStmt
}

type WithStmt struct {
	Pos      Pos
	Receiver Expr
	Handle   Expr     // optional (for slot.with(h, elem))
	VarType  TypeExpr // optional
	VarName  string
	Body     *BlockStmt
}

type TryWithStmt struct {
	Pos      Pos
	Receiver Expr
	VarType  TypeExpr // optional
	VarName  string
	Body     *BlockStmt
	Else     *BlockStmt
}

type DeferStmt struct {
	Pos  Pos
	Body Stmt // AssignStmt, IncDecStmt, ExprStmt, BlockStmt
}

type ReturnStmt struct {
	Pos    Pos
	Values []Expr // 0 for bare return, 1 for single expr, >=2 for return {a, b}
	Braced bool
}

type BreakStmt struct {
	Pos   Pos
	Label string
}
type ContinueStmt struct {
	Pos   Pos
	Label string
}

type ExprStmt struct {
	Pos  Pos
	Expr Expr
}

func (*BlockStmt) stmtNode()          {}
func (*LocalTypeAliasStmt) stmtNode() {}
func (*ConstRequireStmt) stmtNode()   {}
func (*VarDeclStmt) stmtNode()        {}
func (*ShortDeclStmt) stmtNode()      {}
func (*AssignStmt) stmtNode()         {}
func (*IncDecStmt) stmtNode()         {}
func (*StreamSendStmt) stmtNode()     {}
func (*IfStmt) stmtNode()             {}
func (*SwitchStmt) stmtNode()         {}
func (*ForStmt) stmtNode()            {}
func (*ForRangeStmt) stmtNode()       {}
func (*LoopStmt) stmtNode()           {}
func (*WithStmt) stmtNode()           {}
func (*TryWithStmt) stmtNode()        {}
func (*DeferStmt) stmtNode()          {}
func (*ReturnStmt) stmtNode()         {}
func (*BreakStmt) stmtNode()          {}
func (*ContinueStmt) stmtNode()       {}
func (*ExprStmt) stmtNode()           {}

func (s *BlockStmt) GetPos() Pos          { return s.Pos }
func (s *LocalTypeAliasStmt) GetPos() Pos { return s.Pos }
func (s *ConstRequireStmt) GetPos() Pos   { return s.Pos }
func (s *VarDeclStmt) GetPos() Pos        { return s.Pos }
func (s *ShortDeclStmt) GetPos() Pos      { return s.Pos }
func (s *AssignStmt) GetPos() Pos         { return s.Pos }
func (s *IncDecStmt) GetPos() Pos         { return s.Pos }
func (s *StreamSendStmt) GetPos() Pos     { return s.Pos }
func (s *IfStmt) GetPos() Pos             { return s.Pos }
func (s *SwitchStmt) GetPos() Pos         { return s.Pos }
func (s *ForStmt) GetPos() Pos            { return s.Pos }
func (s *ForRangeStmt) GetPos() Pos       { return s.Pos }
func (s *LoopStmt) GetPos() Pos           { return s.Pos }
func (s *WithStmt) GetPos() Pos           { return s.Pos }
func (s *TryWithStmt) GetPos() Pos        { return s.Pos }
func (s *DeferStmt) GetPos() Pos          { return s.Pos }
func (s *ReturnStmt) GetPos() Pos         { return s.Pos }
func (s *BreakStmt) GetPos() Pos          { return s.Pos }
func (s *ContinueStmt) GetPos() Pos       { return s.Pos }
func (s *ExprStmt) GetPos() Pos           { return s.Pos }

// Expr represents an expression (Annex C.6).
type Expr interface {
	exprNode()
	GetPos() Pos
}

type IdentExpr struct {
	Pos  Pos
	Name string
}

type ThisExpr struct {
	Pos Pos
}

type NilExpr struct {
	Pos Pos
}

type BoolLitExpr struct {
	Pos   Pos
	Value bool
}

type IntLitExpr struct {
	Pos    Pos
	Lexeme string
}

type FloatLitExpr struct {
	Pos     Pos
	Lexeme  string
	IsFloat bool // true if f/F suffix
}

type CharLitExpr struct {
	Pos    Pos
	Lexeme string
}

type StringLitExpr struct {
	Pos    Pos
	Lexeme string
}

type TypeBoundExpr struct {
	Pos   Pos
	Kind  Kind   // fundamental type token
	Bound string // "min" or "max"
}

type SizeAlignExpr struct {
	Pos  Pos
	Op   Kind // SIZEOF or ALIGNOF
	Type TypeExpr
}

type DeclassifyExpr struct {
	Pos  Pos
	Expr Expr
}

type TryExpr struct {
	Pos  Pos
	Expr Expr
}

type ConversionExpr struct {
	Pos      Pos
	IsSecret bool     // secret(expr) or secret T(expr)
	Type     TypeExpr // nil for bare secret(expr)
	Expr     Expr
}

type CompositeLitExpr struct {
	Pos   Pos
	Type  TypeExpr
	Elems []Expr // either expressions or single RangeExpr
}

type RangeExpr struct {
	Pos  Pos
	Low  Expr
	High Expr
}

type UnaryExpr struct {
	Pos     Pos
	Op      Kind
	Operand Expr
}

type BinaryExpr struct {
	Pos   Pos
	Op    Kind
	Left  Expr
	Right Expr
}

type ChainedCmpExpr struct {
	Pos      Pos
	Operands []Expr
	Ops      []Kind // len == len(Operands)-1
}

type CallExpr struct {
	Pos      Pos
	Callee   Expr
	TypeArgs []TypeArg
	Args     []CallArg
}

type CallArg struct {
	Expr     Expr
	Ellipsis bool // slice...
}

type IndexExpr struct {
	Pos    Pos
	Target Expr
	Index  Expr
}

type SliceExpr struct {
	Pos    Pos
	Target Expr
	Low    Expr // nil if omitted
	High   Expr // nil if omitted
}

type MemberExpr struct {
	Pos    Pos
	Target Expr
	Name   string
}

func (*IdentExpr) exprNode()        {}
func (*ThisExpr) exprNode()         {}
func (*NilExpr) exprNode()          {}
func (*BoolLitExpr) exprNode()      {}
func (*IntLitExpr) exprNode()       {}
func (*FloatLitExpr) exprNode()     {}
func (*CharLitExpr) exprNode()      {}
func (*StringLitExpr) exprNode()    {}
func (*TypeBoundExpr) exprNode()    {}
func (*SizeAlignExpr) exprNode()    {}
func (*DeclassifyExpr) exprNode()   {}
func (*TryExpr) exprNode()          {}
func (*ConversionExpr) exprNode()   {}
func (*CompositeLitExpr) exprNode() {}
func (*RangeExpr) exprNode()        {}
func (*UnaryExpr) exprNode()        {}
func (*BinaryExpr) exprNode()       {}
func (*ChainedCmpExpr) exprNode()   {}
func (*CallExpr) exprNode()         {}
func (*IndexExpr) exprNode()        {}
func (*SliceExpr) exprNode()        {}
func (*MemberExpr) exprNode()       {}

func (e *IdentExpr) GetPos() Pos        { return e.Pos }
func (e *ThisExpr) GetPos() Pos         { return e.Pos }
func (e *NilExpr) GetPos() Pos          { return e.Pos }
func (e *BoolLitExpr) GetPos() Pos      { return e.Pos }
func (e *IntLitExpr) GetPos() Pos       { return e.Pos }
func (e *FloatLitExpr) GetPos() Pos     { return e.Pos }
func (e *CharLitExpr) GetPos() Pos      { return e.Pos }
func (e *StringLitExpr) GetPos() Pos    { return e.Pos }
func (e *TypeBoundExpr) GetPos() Pos    { return e.Pos }
func (e *SizeAlignExpr) GetPos() Pos    { return e.Pos }
func (e *DeclassifyExpr) GetPos() Pos   { return e.Pos }
func (e *TryExpr) GetPos() Pos          { return e.Pos }
func (e *ConversionExpr) GetPos() Pos   { return e.Pos }
func (e *CompositeLitExpr) GetPos() Pos { return e.Pos }
func (e *RangeExpr) GetPos() Pos        { return e.Pos }
func (e *UnaryExpr) GetPos() Pos        { return e.Pos }
func (e *BinaryExpr) GetPos() Pos       { return e.Pos }
func (e *ChainedCmpExpr) GetPos() Pos   { return e.Pos }
func (e *CallExpr) GetPos() Pos         { return e.Pos }
func (e *IndexExpr) GetPos() Pos        { return e.Pos }
func (e *SliceExpr) GetPos() Pos        { return e.Pos }
func (e *MemberExpr) GetPos() Pos       { return e.Pos }
