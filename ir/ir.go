package ir

import (
	"karsis/sema"
	"karsis/syntax"
)

// Program is the backend-facing intermediate representation of a checked package.
// Backends consume lowered Funcs, Methods, and Ctors rather than raw AST nodes.
type Program struct {
	PkgName   string
	PkgPath   string
	LibPrefix string
	HasSecret bool

	// Checked holds the source semantic program during incremental migration to full IR lowering.
	Checked *sema.CheckedProgram

	// Lowered monomorphized containers populated by Lower.
	Funcs   []*Func
	Methods []*Func
	Ctors   []*Func
}

// FuncKind distinguishes free functions, struct/box methods, and constructors.
type FuncKind int

const (
	FuncFree FuncKind = iota
	FuncMethod
	FuncCtor
)

// ContractKind distinguishes function/method/constructor contract clauses.
type ContractKind int

const (
	ContractRequire ContractKind = iota
	ContractEnsure
	ContractConstRequire
)

// ContractClause represents a lowered contract clause (require, ensure, or const require).
type ContractClause struct {
	SrcPos     syntax.Pos
	Kind       ContractKind
	Predicates []Expr
}

// Func represents a lowered, monomorphized function, method, or constructor.
type Func struct {
	Name       string
	Symbol     string
	Kind       FuncKind
	Owner      *sema.StructInstance
	Params     []sema.ParamInfo
	Returns    []sema.ReturnInfo
	IsService  bool
	IsProducer bool
	IsAsync    bool
	HasDefer   bool
	HasSecret  bool
	Contracts  []ContractClause
	Body       []Stmt

	// Optional transition links back to source semantic instances.
	Raw       *sema.FuncInstance
	RawMethod *sema.MethodInstance
}

// Stmt is a lowered structured statement node.
type Stmt interface {
	irStmt()
	Pos() syntax.Pos
}

type baseStmt struct {
	SrcPos syntax.Pos
}

func (b baseStmt) irStmt()         {}
func (b baseStmt) Pos() syntax.Pos { return b.SrcPos }

// VarDeclStmt represents a variable, constant, or immutable short declaration.
type VarDeclStmt struct {
	baseStmt
	Names   []string
	Types   []*sema.Type
	Init    Expr
	IsConst bool
	IsImmut bool
}

// AssignStmt represents an assignment (including desugared ++/--).
type AssignStmt struct {
	baseStmt
	Op  syntax.Kind
	LHS []Expr
	RHS Expr
}

// ExprStmt evaluates an expression for its side effects.
type ExprStmt struct {
	baseStmt
	Expr Expr
}

// IfStmt represents a conditional branch.
type IfStmt struct {
	baseStmt
	Cond Expr
	Then []Stmt
	Else []Stmt
}

// SwitchCase represents a single case clause in a SwitchStmt.
type SwitchCase struct {
	SrcPos syntax.Pos
	Exprs  []Expr
	Body   []Stmt
}

// SwitchStmt represents a switch statement.
type SwitchStmt struct {
	baseStmt
	Tag     Expr
	Cases   []SwitchCase
	Default []Stmt
}

// ForStmt represents a C-style for loop.
type ForStmt struct {
	baseStmt
	Label string
	Init  Stmt
	Cond  Expr
	Post  Stmt
	Body  []Stmt
}

// RangeKind identifies what a ForRangeStmt iterates over.
type RangeKind int

const (
	RangeInt RangeKind = iota
	RangeArray
	RangeView
	RangeVec
	RangeSlot
	RangeStream
)

// ForRangeStmt represents a range loop over integers, collections, or streams.
type ForRangeStmt struct {
	baseStmt
	Label      string
	RangeKind  RangeKind
	KeyName    string
	ValName    string
	KeyType    *sema.Type
	ValType    *sema.Type
	Iter       Expr
	Low        Expr
	High       Expr
	Descending bool
	Body       []Stmt
}

// LoopStmt represents an unconditional loop.
type LoopStmt struct {
	baseStmt
	Label string
	Body  []Stmt
}

// JumpKind distinguishes break and continue jumps.
type JumpKind int

const (
	JumpBreak JumpKind = iota
	JumpContinue
)

// JumpStmt represents a break or continue statement.
type JumpStmt struct {
	baseStmt
	Kind  JumpKind
	Label string
}

// ReturnStmt represents a return statement with zero, one, or multiple values.
type ReturnStmt struct {
	baseStmt
	Values []Expr
}

// DeferStmt represents a deferred statement block.
type DeferStmt struct {
	baseStmt
	Body []Stmt
}

// WithStmt represents a scoped slot/resource borrow statement.
type WithStmt struct {
	baseStmt
	Receiver Expr
	Handle   Expr
	VarName  string
	VarType  *sema.Type
	Body     []Stmt
}

// TryWithStmt represents a conditional scoped borrow statement.
type TryWithStmt struct {
	baseStmt
	Receiver Expr
	VarName  string
	VarType  *sema.Type
	Body     []Stmt
	Else     []Stmt
}

// StreamSendStmt represents sending a value into a stream (`s <- v`).
type StreamSendStmt struct {
	baseStmt
	Stream Expr
	Value  Expr
}

// BlockStmt groups a sequence of lowered statements.
type BlockStmt struct {
	baseStmt
	Stmts []Stmt
}

// RawStmt is a lossless fallback wrapping rare/unlowered syntax statements.
type RawStmt struct {
	baseStmt
	Raw syntax.Stmt
}

// Expr is a lowered typed expression node.
type Expr interface {
	irExpr()
	Pos() syntax.Pos
	Type() *sema.Type
}

type baseExpr struct {
	SrcPos syntax.Pos
	Typ    *sema.Type
}

func (b baseExpr) irExpr()          {}
func (b baseExpr) Pos() syntax.Pos  { return b.SrcPos }
func (b baseExpr) Type() *sema.Type { return b.Typ }

// IdentExpr represents a variable, constant, or identifier reference.
type IdentExpr struct {
	baseExpr
	Name     string
	IsConst  bool
	IsSecret bool
}

// LitKind classifies literal expression values.
type LitKind int

const (
	LitInt LitKind = iota
	LitFloat
	LitBool
	LitChar
	LitString
	LitNil
)

// LitExpr represents a primitive literal expression.
type LitExpr struct {
	baseExpr
	Kind    LitKind
	Lexeme  string
	BoolVal bool
}

// UnaryExpr represents a unary operator expression.
type UnaryExpr struct {
	baseExpr
	Op      syntax.Kind
	Operand Expr
}

// BinaryExpr represents a binary operator expression.
type BinaryExpr struct {
	baseExpr
	Op    syntax.Kind
	Left  Expr
	Right Expr
}

// LetExpr binds Value to Name for the evaluation of Body.
// Used to preserve single-evaluation semantics for desugared ChainedCmpExpr.
type LetExpr struct {
	baseExpr
	Name  string
	Value Expr
	Body  Expr
}

// CallExpr represents a resolved function, method, constructor, builtin, or stdlib call.
type CallExpr struct {
	baseExpr
	Callee        Expr
	Args          []Expr
	Target        *sema.CallTarget
	ReturnTypes   []*sema.Type
	StdPkg        string
	StdName       string
	IsBigEndian   bool
	TimeUnitNanos int64
	HasTimeUnit   bool
	IsTry         bool
	OkValue       int64
	HasOkValue    bool
}

// MemberExpr represents a field or method access, with AutoDeref resolved once.
type MemberExpr struct {
	baseExpr
	Base      Expr
	Name      string
	AutoDeref bool
}

// IndexExpr represents an array/view/vec/bitset index access.
type IndexExpr struct {
	baseExpr
	Target   Expr
	Index    Expr
	IsBitset bool
}

// SliceExpr represents a slicing expression (`target[low..high]`).
type SliceExpr struct {
	baseExpr
	Target Expr
	Low    Expr
	High   Expr
}

// ConvExpr represents an explicit type conversion.
type ConvExpr struct {
	baseExpr
	To      *sema.Type
	Operand Expr
}

// DerefExpr represents a pointer dereference.
type DerefExpr struct {
	baseExpr
	Operand Expr
}

// CompositeLitExpr represents an array/struct/box composite literal.
type CompositeLitExpr struct {
	baseExpr
	TypeName string
	Elems    []Expr
}

// DeclassifyExpr represents `declassify(expr)`.
type DeclassifyExpr struct {
	baseExpr
	Operand Expr
}

// TryExpr represents `try call(...)` with resolved enum OK value when applicable.
type TryExpr struct {
	baseExpr
	Call       *CallExpr
	OkValue    int64
	HasOkValue bool
}

// RangeExpr represents a `low..high` range expression.
type RangeExpr struct {
	baseExpr
	Low  Expr
	High Expr
}

// SizeAlignExpr represents `sizeof(T)` or `alignof(T)`.
type SizeAlignExpr struct {
	baseExpr
	Query      string
	TargetType *sema.Type
}

// TypeBoundExpr represents `T.min` or `T.max`.
type TypeBoundExpr struct {
	baseExpr
	Kind  syntax.Kind
	Bound string
}

// RawExpr is a lossless fallback wrapping rare/unlowered syntax expressions.
type RawExpr struct {
	baseExpr
	Raw syntax.Expr
}
