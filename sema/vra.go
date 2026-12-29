package sema

import (
	"fmt"
	"math/big"

	"karsis/syntax"
)

// Interval represents a closed integer interval [Lo, Hi] over arbitrary-precision Z.
// If Empty is true, the interval is bottom (unreachable).
// nil Lo means -inf, nil Hi means +inf.
type Interval struct {
	Lo    *big.Int
	Hi    *big.Int
	Empty bool
}

var (
	Zero = big.NewInt(0)
	One  = big.NewInt(1)
	Neg1 = big.NewInt(-1)
)

func BotInterval() Interval {
	return Interval{Empty: true}
}

func TopInterval() Interval {
	return Interval{}
}

func ConstInterval(v *big.Int) Interval {
	c := new(big.Int).Set(v)
	return Interval{Lo: c, Hi: new(big.Int).Set(c)}
}

func Int64Interval(lo, hi int64) Interval {
	if lo > hi {
		return BotInterval()
	}
	return Interval{Lo: big.NewInt(lo), Hi: big.NewInt(hi)}
}

func TypeInterval(t *Type) Interval {
	if t == nil {
		return TopInterval()
	}
	if t.Kind == Bitset && t.Len <= 64 {
		max := new(big.Int).Lsh(big.NewInt(1), uint(t.Len))
		max.Sub(max, One)
		return Interval{Lo: big.NewInt(0), Hi: max}
	}
	lo, hi, ok := t.IntBounds()
	if !ok {
		return TopInterval()
	}
	return Interval{Lo: new(big.Int).Set(lo), Hi: new(big.Int).Set(hi)}
}

func (iv Interval) Clone() Interval {
	if iv.Empty {
		return BotInterval()
	}
	return Interval{Lo: bigClone(iv.Lo), Hi: bigClone(iv.Hi)}
}

func (iv Interval) IsConst() (*big.Int, bool) {
	if iv.Empty || iv.Lo == nil || iv.Hi == nil || iv.Lo.Cmp(iv.Hi) != 0 {
		return nil, false
	}
	return iv.Lo, true
}

func (iv Interval) Contains(v *big.Int) bool {
	return !iv.Empty &&
		(iv.Lo == nil || v.Cmp(iv.Lo) >= 0) &&
		(iv.Hi == nil || v.Cmp(iv.Hi) <= 0)
}

func (iv Interval) Meet(other Interval) Interval {
	if iv.Empty || other.Empty {
		return BotInterval()
	}
	lo := maxOpt(iv.Lo, other.Lo)
	hi := minOpt(iv.Hi, other.Hi)
	if lo != nil && hi != nil && lo.Cmp(hi) > 0 {
		return BotInterval()
	}
	return Interval{Lo: lo, Hi: hi}
}

func (iv Interval) Join(other Interval) Interval {
	if iv.Empty {
		return other.Clone()
	}
	if other.Empty {
		return iv.Clone()
	}
	var lo, hi *big.Int
	if iv.Lo != nil && other.Lo != nil {
		lo = minBig(iv.Lo, other.Lo)
	}
	if iv.Hi != nil && other.Hi != nil {
		hi = maxBig(iv.Hi, other.Hi)
	}
	return Interval{Lo: lo, Hi: hi}
}

func (iv Interval) Widen(other Interval) Interval {
	if iv.Empty {
		return other.Clone()
	}
	if other.Empty {
		return iv.Clone()
	}
	var lo, hi *big.Int
	if iv.Lo != nil && other.Lo != nil && other.Lo.Cmp(iv.Lo) >= 0 {
		lo = bigClone(iv.Lo)
	}
	if iv.Hi != nil && other.Hi != nil && other.Hi.Cmp(iv.Hi) <= 0 {
		hi = bigClone(iv.Hi)
	}
	return Interval{Lo: lo, Hi: hi}
}

func (iv Interval) Narrow(other Interval) Interval {
	if iv.Empty {
		return BotInterval()
	}
	if other.Empty {
		return iv.Clone()
	}
	lo, hi := bigClone(iv.Lo), bigClone(iv.Hi)
	if lo == nil {
		lo = bigClone(other.Lo)
	}
	if hi == nil {
		hi = bigClone(other.Hi)
	}
	if lo != nil && hi != nil && lo.Cmp(hi) > 0 {
		return BotInterval()
	}
	return Interval{Lo: lo, Hi: hi}
}

func (iv Interval) Equal(other Interval) bool {
	if iv.Empty != other.Empty {
		return false
	}
	return iv.Empty || (bigOptEq(iv.Lo, other.Lo) && bigOptEq(iv.Hi, other.Hi))
}

func (iv Interval) Add(other Interval) Interval {
	if iv.Empty || other.Empty {
		return BotInterval()
	}
	return Interval{Lo: bigAddOpt(iv.Lo, other.Lo), Hi: bigAddOpt(iv.Hi, other.Hi)}
}

func (iv Interval) Sub(other Interval) Interval {
	if iv.Empty || other.Empty {
		return BotInterval()
	}
	return Interval{Lo: bigSubOpt(iv.Lo, other.Hi), Hi: bigSubOpt(iv.Hi, other.Lo)}
}

func (iv Interval) Neg() Interval {
	if iv.Empty {
		return BotInterval()
	}
	var lo, hi *big.Int
	if iv.Hi != nil {
		lo = new(big.Int).Neg(iv.Hi)
	}
	if iv.Lo != nil {
		hi = new(big.Int).Neg(iv.Lo)
	}
	return Interval{Lo: lo, Hi: hi}
}

func (iv Interval) Mul(other Interval) Interval {
	if iv.Empty || other.Empty {
		return BotInterval()
	}
	if iv.Lo == nil || iv.Hi == nil || other.Lo == nil || other.Hi == nil {
		return TopInterval()
	}
	return fourCornerInterval(
		new(big.Int).Mul(iv.Lo, other.Lo),
		new(big.Int).Mul(iv.Lo, other.Hi),
		new(big.Int).Mul(iv.Hi, other.Lo),
		new(big.Int).Mul(iv.Hi, other.Hi),
	)
}

func (iv Interval) Div(other Interval) Interval {
	if iv.Empty || other.Empty {
		return BotInterval()
	}
	if iv.Lo == nil || iv.Hi == nil || other.Lo == nil || other.Hi == nil {
		return TopInterval()
	}
	if other.Contains(Zero) {
		return TopInterval()
	}
	// C23 truncated-toward-zero division
	return fourCornerInterval(
		new(big.Int).Quo(iv.Lo, other.Lo),
		new(big.Int).Quo(iv.Lo, other.Hi),
		new(big.Int).Quo(iv.Hi, other.Lo),
		new(big.Int).Quo(iv.Hi, other.Hi),
	)
}

func (iv Interval) Mod(other Interval) Interval {
	if iv.Empty || other.Empty {
		return BotInterval()
	}
	if other.Lo == nil || other.Hi == nil || other.Contains(Zero) {
		return TopInterval()
	}
	if c1, ok1 := iv.IsConst(); ok1 {
		if c2, ok2 := other.IsConst(); ok2 {
			return ConstInterval(new(big.Int).Rem(c1, c2))
		}
	}
	maxAbs := maxBig(new(big.Int).Abs(other.Lo), new(big.Int).Abs(other.Hi))
	bound := new(big.Int).Sub(maxAbs, One)
	negBound := new(big.Int).Neg(bound)
	if iv.Lo != nil && iv.Lo.Sign() >= 0 {
		return Interval{Lo: big.NewInt(0), Hi: minOpt(iv.Hi, bound)}
	}
	if iv.Hi != nil && iv.Hi.Sign() <= 0 {
		return Interval{Lo: maxOpt(iv.Lo, negBound), Hi: big.NewInt(0)}
	}
	return Interval{Lo: negBound, Hi: bound}
}

// maxSafeShift caps shift counts for arbitrary-precision interval evaluation
// to prevent unbounded memory allocation in big.Int.Lsh.
const maxSafeShift = 128

// Shl computes the sound arbitrary-precision left-shift interval `iv << other`
// for non-negative shift counts. Negative or unbounded shift counts yield Top.
func (iv Interval) Shl(other Interval) Interval {
	if iv.Empty || other.Empty {
		return BotInterval()
	}
	if iv.Lo == nil || iv.Hi == nil || other.Lo == nil || other.Hi == nil {
		return TopInterval()
	}
	if other.Lo.Sign() < 0 || !other.Hi.IsUint64() || other.Hi.Uint64() > maxSafeShift {
		return TopInterval()
	}
	sLo := uint(other.Lo.Uint64())
	sHi := uint(other.Hi.Uint64())
	return fourCornerInterval(
		new(big.Int).Lsh(iv.Lo, sLo),
		new(big.Int).Lsh(iv.Lo, sHi),
		new(big.Int).Lsh(iv.Hi, sLo),
		new(big.Int).Lsh(iv.Hi, sHi),
	)
}

// Shr computes the sound arithmetic right-shift interval `iv >> other`
// (equivalent to logical right-shift for non-negative intervals such as unsigned
// integers and bitsets). Negative or unbounded shift counts yield Top.
func (iv Interval) Shr(other Interval) Interval {
	if iv.Empty || other.Empty {
		return BotInterval()
	}
	if other.Lo == nil || other.Hi == nil || other.Lo.Sign() < 0 || iv.Lo == nil || iv.Hi == nil || !other.Lo.IsUint64() {
		return TopInterval()
	}
	sLo := other.Lo.Uint64()
	if !other.Hi.IsUint64() || other.Hi.Uint64() > maxSafeShift {
		// Overshifting: non-negative values collapse to 0; negative values collapse to -1
		// only when the bounded interval fits within sLo bits.
		if iv.Lo.Sign() >= 0 {
			hi := bigClone(iv.Hi)
			if sLo <= maxSafeShift {
				hi = new(big.Int).Rsh(iv.Hi, uint(sLo))
			} else if uint64(iv.Hi.BitLen()) <= sLo {
				hi = big.NewInt(0)
			}
			return Interval{Lo: big.NewInt(0), Hi: hi}
		}
		if iv.Hi.Sign() < 0 {
			lo := bigClone(iv.Lo)
			if sLo <= maxSafeShift {
				lo = new(big.Int).Rsh(iv.Lo, uint(sLo))
			} else if uint64(new(big.Int).Not(iv.Lo).BitLen()) <= sLo {
				lo = big.NewInt(-1)
			}
			return Interval{Lo: lo, Hi: big.NewInt(-1)}
		}
		return TopInterval()
	}
	sHi := other.Hi.Uint64()
	return fourCornerInterval(
		new(big.Int).Rsh(iv.Lo, uint(sLo)),
		new(big.Int).Rsh(iv.Lo, uint(sHi)),
		new(big.Int).Rsh(iv.Hi, uint(sLo)),
		new(big.Int).Rsh(iv.Hi, uint(sHi)),
	)
}

func (iv Interval) FitsType(t *Type) bool {
	if iv.Empty {
		return true
	}
	lo, hi, ok := t.IntBounds()
	return ok && iv.Lo != nil && iv.Hi != nil && iv.Lo.Cmp(lo) >= 0 && iv.Hi.Cmp(hi) <= 0
}

func (iv Interval) String() string {
	if iv.Empty {
		return "⊥"
	}
	lo := "-∞"
	hi := "+∞"
	if iv.Lo != nil {
		lo = iv.Lo.String()
	}
	if iv.Hi != nil {
		hi = iv.Hi.String()
	}
	return fmt.Sprintf("[%s, %s]", lo, hi)
}

// Congruence represents x ≡ Rem (mod Mod) with Mod >= 0.
// Mod == 0 means constant value Rem (when Valid is true).
// Valid == false means bottom; Mod == 1 means top (any integer).
type Congruence struct {
	Mod   *big.Int
	Rem   *big.Int
	Valid bool
}

func TopCong() Congruence {
	return Congruence{Mod: big.NewInt(1), Rem: big.NewInt(0), Valid: true}
}

func ConstCong(v *big.Int) Congruence {
	return Congruence{Mod: big.NewInt(0), Rem: new(big.Int).Set(v), Valid: true}
}

func MakeCong(mod, rem *big.Int) Congruence {
	m := new(big.Int).Abs(mod)
	if m.Sign() == 0 {
		return ConstCong(rem)
	}
	r := new(big.Int).Mod(rem, m) // non-negative Euclidean remainder
	return Congruence{Mod: m, Rem: r, Valid: true}
}

func (c Congruence) Clone() Congruence {
	if !c.Valid {
		return Congruence{}
	}
	return Congruence{Mod: new(big.Int).Set(c.Mod), Rem: new(big.Int).Set(c.Rem), Valid: true}
}

func (c Congruence) Satisfies(mod, rem *big.Int) bool {
	if !c.Valid {
		return true
	}
	m := new(big.Int).Abs(mod)
	if m.Sign() == 0 {
		return c.Mod.Sign() == 0 && c.Rem.Cmp(rem) == 0
	}
	target := new(big.Int).Mod(rem, m)
	if c.Mod.Sign() != 0 && new(big.Int).Mod(c.Mod, m).Sign() != 0 {
		return false
	}
	return new(big.Int).Mod(c.Rem, m).Cmp(target) == 0
}

func (c Congruence) Equal(other Congruence) bool {
	if c.Valid != other.Valid {
		return false
	}
	return !c.Valid || (c.Mod.Cmp(other.Mod) == 0 && c.Rem.Cmp(other.Rem) == 0)
}

func (c Congruence) Join(other Congruence) Congruence {
	if !c.Valid {
		return other.Clone()
	}
	if !other.Valid {
		return c.Clone()
	}
	g := new(big.Int).GCD(nil, nil, c.Mod, other.Mod)
	diff := new(big.Int).Abs(new(big.Int).Sub(c.Rem, other.Rem))
	m := new(big.Int).GCD(nil, nil, g, diff)
	return MakeCong(m, c.Rem)
}

func (c Congruence) Meet(other Congruence) Congruence {
	if !c.Valid || !other.Valid {
		return Congruence{}
	}
	if c.Mod.Sign() == 0 && other.Mod.Sign() == 0 {
		if c.Rem.Cmp(other.Rem) == 0 {
			return c.Clone()
		}
		return Congruence{}
	}
	if c.Mod.Sign() == 0 {
		c, other = other, c
	}
	if other.Mod.Sign() == 0 {
		if new(big.Int).Mod(other.Rem, c.Mod).Cmp(c.Rem) == 0 {
			return other.Clone()
		}
		return Congruence{}
	}
	x := new(big.Int)
	g := new(big.Int).GCD(x, nil, c.Mod, other.Mod)
	diff := new(big.Int).Sub(other.Rem, c.Rem)
	if new(big.Int).Mod(diff, g).Sign() != 0 {
		return Congruence{}
	}
	m2p := new(big.Int).Quo(other.Mod, g)
	lcm := new(big.Int).Mul(c.Mod, m2p)
	k := new(big.Int).Mul(new(big.Int).Quo(diff, g), x)
	k.Mod(k, m2p)
	r := new(big.Int).Add(c.Rem, new(big.Int).Mul(c.Mod, k))
	r.Mod(r, lcm)
	return Congruence{Valid: true, Mod: lcm, Rem: r}
}

func (c Congruence) addSub(other Congruence, sub bool) Congruence {
	if !c.Valid || !other.Valid {
		return Congruence{}
	}
	g := new(big.Int).GCD(nil, nil, c.Mod, other.Mod)
	rem := new(big.Int)
	if sub {
		rem.Sub(c.Rem, other.Rem)
	} else {
		rem.Add(c.Rem, other.Rem)
	}
	if g.Sign() > 0 {
		rem.Mod(rem, g)
	}
	return Congruence{Valid: true, Mod: g, Rem: rem}
}

// Add computes congruence addition: (a mod m1) + (b mod m2) = (a+b) mod gcd(m1, m2).
func (c Congruence) Add(other Congruence) Congruence { return c.addSub(other, false) }

// Sub computes congruence subtraction: (a mod m1) - (b mod m2) = (a-b) mod gcd(m1, m2).
func (c Congruence) Sub(other Congruence) Congruence { return c.addSub(other, true) }

// Mul computes congruence multiplication: (a mod m1) * (b mod m2).
func (c Congruence) Mul(other Congruence) Congruence {
	if !c.Valid || !other.Valid {
		return Congruence{}
	}
	t1 := new(big.Int).Mul(c.Mod, other.Mod)
	t2 := new(big.Int).Mul(c.Mod, new(big.Int).Abs(other.Rem))
	t3 := new(big.Int).Mul(other.Mod, new(big.Int).Abs(c.Rem))
	m := new(big.Int).GCD(nil, nil, t1, t2)
	m.GCD(nil, nil, m, t3)
	r := new(big.Int).Mul(c.Rem, other.Rem)
	if m.Sign() > 0 {
		r.Mod(r, m)
	}
	return Congruence{Valid: true, Mod: m, Rem: r}
}

// VarState stores the abstract state for a single variable.
type VarState struct {
	Iv        Interval
	Cong      Congruence
	MaybeNil  bool
	NotNil    bool // proved != NIL
	GuardPred any  // optional guarded-NIL payload predicate P(x) from `x == NIL || P(x)`
	ElemIv    Interval
	ElemCong  Congruence
}

func NewVarState(t *Type) VarState {
	vs := VarState{
		Iv:   TypeInterval(t),
		Cong: TopCong(),
	}
	if t != nil && t.Kind == Nullable {
		vs.MaybeNil = true
		vs.Iv = TypeInterval(t.Elem)
	}
	return vs
}

func (vs VarState) Clone() VarState {
	return VarState{
		Iv:        vs.Iv.Clone(),
		Cong:      vs.Cong.Clone(),
		MaybeNil:  vs.MaybeNil,
		NotNil:    vs.NotNil,
		GuardPred: vs.GuardPred,
		ElemIv:    vs.ElemIv.Clone(),
		ElemCong:  vs.ElemCong.Clone(),
	}
}

// DBMKey represents the difference constraint `A - B <= c`.
type DBMKey struct {
	A, B string
}

// State holds the full abstract environment at a program point.
type State struct {
	Bot  bool
	Vars map[string]VarState
	// Difference-Bound Matrix sparse map: (a, b) -> c representing a - b <= c
	DBM map[DBMKey]*big.Int
}

func NewState() *State {
	return &State{
		Vars: make(map[string]VarState),
		DBM:  make(map[DBMKey]*big.Int),
	}
}

func (s *State) Clone() *State {
	if s.Bot {
		return &State{Bot: true, Vars: make(map[string]VarState), DBM: make(map[DBMKey]*big.Int)}
	}
	c := &State{
		Vars: make(map[string]VarState, len(s.Vars)),
		DBM:  make(map[DBMKey]*big.Int, len(s.DBM)),
	}
	for k, v := range s.Vars {
		c.Vars[k] = v.Clone()
	}
	for k, v := range s.DBM {
		c.DBM[k] = new(big.Int).Set(v)
	}
	return c
}

// SetVar assigns a variable's abstract state and clears stale DBM entries involving it.
func (s *State) SetVar(name string, vs VarState) {
	if s.Bot {
		return
	}
	s.Vars[name] = vs
	s.ClearDBM(name)
	if vs.Iv.Empty && !vs.MaybeNil {
		s.Bot = true
	}
}

func (s *State) ClearDBM(name string) {
	for k := range s.DBM {
		if k.A == name || k.B == name {
			delete(s.DBM, k)
		}
	}
}

// ShiftDBM updates all DBM constraints referencing `name` for an exact,
// overflow-free assignment `name' = name + delta`, preserving transitive closure:
//
//	name - y <= c  ==>  name' - y <= c + delta
//	y - name <= c  ==>  y - name' <= c - delta
func (s *State) ShiftDBM(name string, delta *big.Int) {
	if s == nil || s.Bot || name == "" || delta == nil || delta.Sign() == 0 {
		return
	}
	for k, c := range s.DBM {
		if k.A == name && k.B == name {
			continue
		}
		if k.A == name {
			s.DBM[k] = new(big.Int).Add(c, delta)
		} else if k.B == name {
			s.DBM[k] = new(big.Int).Sub(c, delta)
		}
	}
}

// AddDiff records the constraint `a - b <= c` with incremental transitive closure.
func (s *State) AddDiff(a, b string, c *big.Int) {
	if s.Bot {
		return
	}
	if a == b {
		if c.Sign() < 0 {
			s.Bot = true
		}
		return
	}
	key := DBMKey{A: a, B: b}
	if old, ok := s.DBM[key]; ok {
		if c.Cmp(old) >= 0 {
			return // already as tight or tighter
		}
	}
	s.DBM[key] = new(big.Int).Set(c)

	// Collect transitive edges to add (avoids mutating map during iteration).
	type edge struct {
		a, b string
		c    *big.Int
	}
	var derived []edge
	var inEdges []edge  // x - a <= w (x != b)
	var outEdges []edge // b - y <= w (y != a)
	for k, w := range s.DBM {
		// Negative cycle check: b - a <= w and a - b <= c with w + c < 0
		if k.A == b && k.B == a {
			if new(big.Int).Add(w, c).Sign() < 0 {
				s.Bot = true
				return
			}
			continue
		}
		// x - a <= w  and  a - b <= c  ==>  x - b <= w + c
		if k.B == a && k.A != b {
			inEdges = append(inEdges, edge{k.A, a, w})
			nw := new(big.Int).Add(w, c)
			if old, ok := s.DBM[DBMKey{A: k.A, B: b}]; !ok || nw.Cmp(old) < 0 {
				derived = append(derived, edge{k.A, b, nw})
			}
		}
		// a - b <= c  and  b - y <= w  ==>  a - y <= c + w
		if k.A == b && k.B != a {
			outEdges = append(outEdges, edge{b, k.B, w})
			nw := new(big.Int).Add(c, w)
			if old, ok := s.DBM[DBMKey{A: a, B: k.B}]; !ok || nw.Cmp(old) < 0 {
				derived = append(derived, edge{a, k.B, nw})
			}
		}
	}
	// 2-hop transitivity: x - a <= w1  and  a - b <= c  and  b - y <= w2  ==>  x - y <= w1 + c + w2
	// Run exact closure when the DBM has <= 32 distinct nodes (or small pair count) to avoid silent precision loss.
	if len(inEdges)*len(outEdges) <= 256 || s.dbmNodeCount() <= 32 {
		for _, in := range inEdges {
			for _, out := range outEdges {
				nw := new(big.Int).Add(in.c, c)
				nw.Add(nw, out.c)
				if in.a == out.b {
					if nw.Sign() < 0 {
						s.Bot = true
						return
					}
					continue
				}
				if old, ok := s.DBM[DBMKey{A: in.a, B: out.b}]; !ok || nw.Cmp(old) < 0 {
					derived = append(derived, edge{in.a, out.b, nw})
				}
			}
		}
	}
	propagateInterval := func(ea, eb string, ec *big.Int) {
		va, okA := s.Vars[ea]
		vb, okB := s.Vars[eb]
		if !okA || !okB {
			return
		}
		meetBound := func(name string, v VarState, bound Interval) {
			v.Iv = v.Iv.Meet(bound)
			s.Vars[name] = v
			if v.Iv.Empty && !v.MaybeNil {
				s.Bot = true
			}
		}
		if vb.Iv.Hi != nil {
			meetBound(ea, va, Interval{Hi: new(big.Int).Add(vb.Iv.Hi, ec)})
		}
		if va.Iv.Lo != nil {
			meetBound(eb, vb, Interval{Lo: new(big.Int).Sub(va.Iv.Lo, ec)})
		}
	}

	// Propagate interval bounds from DBM (direct edge and each tightened derived edge)
	propagateInterval(a, b, c)
	if s.Bot {
		return
	}
	for _, e := range derived {
		if rev, ok := s.DBM[DBMKey{A: e.b, B: e.a}]; ok && new(big.Int).Add(rev, e.c).Sign() < 0 {
			s.Bot = true
			return
		}
		dk := DBMKey{A: e.a, B: e.b}
		if old, ok := s.DBM[dk]; !ok || e.c.Cmp(old) < 0 {
			s.DBM[dk] = e.c
			propagateInterval(e.a, e.b, e.c)
			if s.Bot {
				return
			}
		}
	}
}

// GetDiff returns the upper bound c on `a - b <= c` if known.
func (s *State) GetDiff(a, b string) (*big.Int, bool) {
	if a == b {
		return big.NewInt(0), true
	}
	if c, ok := s.DBM[DBMKey{A: a, B: b}]; ok {
		return c, true
	}
	// One-hop transitivity: a - k <= c1 and k - b <= c2 => a - b <= c1 + c2
	var best *big.Int
	for k1, c1 := range s.DBM {
		if k1.A == a {
			if c2, ok := s.DBM[DBMKey{A: k1.B, B: b}]; ok {
				sum := new(big.Int).Add(c1, c2)
				if best == nil || sum.Cmp(best) < 0 {
					best = sum
				}
			}
		}
	}
	if best != nil {
		return best, true
	}
	// Check interval difference
	va, okA := s.Vars[a]
	vb, okB := s.Vars[b]
	if okA && okB && va.Iv.Hi != nil && vb.Iv.Lo != nil {
		return new(big.Int).Sub(va.Iv.Hi, vb.Iv.Lo), true
	}
	return nil, false
}

func guardPredEqual(a, b any) bool {
	if a == nil || b == nil {
		return a == b
	}
	if ae, aOk := a.(syntax.Expr); aOk {
		if be, bOk := b.(syntax.Expr); bOk {
			return exprsStructurallyEqual(ae, be)
		}
		return false
	}
	return a == b
}

func mergeVarState(v1, v2 VarState, mergeIv func(Interval, Interval) Interval) VarState {
	var gp any
	if v1.GuardPred != nil && guardPredEqual(v1.GuardPred, v2.GuardPred) {
		gp = v1.GuardPred
	}
	return VarState{
		Iv:        mergeIv(v1.Iv, v2.Iv),
		Cong:      v1.Cong.Join(v2.Cong),
		MaybeNil:  v1.MaybeNil || v2.MaybeNil,
		NotNil:    v1.NotNil && v2.NotNil,
		GuardPred: gp,
		ElemIv:    mergeIv(v1.ElemIv, v2.ElemIv),
		ElemCong:  v1.ElemCong.Join(v2.ElemCong),
	}
}

func (s *State) mergeState(other *State, mergeIv func(Interval, Interval) Interval, mergeDBM func(c1, c2 *big.Int) *big.Int) *State {
	if s.Bot {
		return other.Clone()
	}
	if other.Bot {
		return s.Clone()
	}
	out := NewState()
	for k, v1 := range s.Vars {
		if v2, ok := other.Vars[k]; ok {
			out.Vars[k] = mergeVarState(v1, v2, mergeIv)
		}
	}
	for k, c1 := range s.DBM {
		if c2, ok := other.DBM[k]; ok {
			if c := mergeDBM(c1, c2); c != nil {
				out.DBM[k] = c
			}
		}
	}
	return out
}

// Join joins two abstract states (at control-flow merges).
func (s *State) Join(other *State) *State {
	return s.mergeState(other, Interval.Join, maxBig)
}

// WidenWithThresholds widens s toward other using sorted integer thresholds
// before falling back to +/-Inf, recovering guarded loop bounds like [0, 32].
func (s *State) WidenWithThresholds(other *State, thresholds []*big.Int) *State {
	if len(thresholds) == 0 {
		return s.Widen(other)
	}
	res := s.Widen(other)
	if res == nil || res.Bot || s == nil || s.Bot || other == nil || other.Bot {
		return res
	}
	for name, vo := range other.Vars {
		vs, ok := s.Vars[name]
		if !ok || vs.Iv.Empty || vo.Iv.Empty {
			continue
		}
		vr, ok := res.Vars[name]
		if !ok || vr.Iv.Empty {
			continue
		}
		if vr.Iv.Hi == nil && vs.Iv.Hi != nil && vo.Iv.Hi != nil && vo.Iv.Hi.Cmp(vs.Iv.Hi) > 0 {
			for _, t := range thresholds {
				if t.Cmp(vo.Iv.Hi) >= 0 {
					vr.Iv.Hi = new(big.Int).Set(t)
					break
				}
			}
		}
		if vr.Iv.Lo == nil && vs.Iv.Lo != nil && vo.Iv.Lo != nil && vo.Iv.Lo.Cmp(vs.Iv.Lo) < 0 {
			for i := len(thresholds) - 1; i >= 0; i-- {
				if thresholds[i].Cmp(vo.Iv.Lo) <= 0 {
					vr.Iv.Lo = new(big.Int).Set(thresholds[i])
					break
				}
			}
		}
		res.Vars[name] = vr
	}
	return res
}

// Widen widens s with other (at loop headers).
func (s *State) Widen(other *State) *State {
	return s.mergeState(other, Interval.Widen, func(c1, c2 *big.Int) *big.Int {
		if c2.Cmp(c1) <= 0 {
			return new(big.Int).Set(c1)
		}
		return nil
	})
}

// Narrow narrows s with other (post-widening fixpoint refinement).
func (s *State) Narrow(other *State) *State {
	if s.Bot || other.Bot {
		return s.Clone()
	}
	out := s.Clone()
	for k, v1 := range out.Vars {
		if v2, ok := other.Vars[k]; ok {
			merged := mergeVarState(v1, v2, Interval.Narrow)
			out.Vars[k] = merged
			if merged.Iv.Empty && !merged.MaybeNil {
				out.Bot = true
			}
		}
	}
	for k, c1 := range out.DBM {
		if c2, ok := other.DBM[k]; ok && c2 != nil && (c1 == nil || c2.Cmp(c1) < 0) {
			if opp, hasOpp := out.DBM[DBMKey{A: k.B, B: k.A}]; hasOpp && opp != nil && new(big.Int).Add(opp, c2).Sign() < 0 {
				continue
			}
			out.DBM[k] = new(big.Int).Set(c2)
		}
	}
	return out
}

// Equal reports whether two abstract states are identical.
func (s *State) Equal(other *State) bool {
	if s.Bot != other.Bot {
		return false
	}
	if s.Bot {
		return true
	}
	if len(s.Vars) != len(other.Vars) || len(s.DBM) != len(other.DBM) {
		return false
	}
	for k, v1 := range s.Vars {
		v2, ok := other.Vars[k]
		if !ok || !v1.Iv.Equal(v2.Iv) || !v1.Cong.Equal(v2.Cong) ||
			!v1.ElemIv.Equal(v2.ElemIv) || !v1.ElemCong.Equal(v2.ElemCong) ||
			v1.MaybeNil != v2.MaybeNil || v1.NotNil != v2.NotNil ||
			!guardPredEqual(v1.GuardPred, v2.GuardPred) {
			return false
		}
	}
	for k, c1 := range s.DBM {
		c2, ok := other.DBM[k]
		if !ok || c1.Cmp(c2) != 0 {
			return false
		}
	}
	return true
}

func (s *State) dbmNodeCount() int {
	if s == nil || len(s.DBM) == 0 {
		return 0
	}
	nodes := make(map[string]struct{}, 16)
	for k := range s.DBM {
		nodes[k.A] = struct{}{}
		nodes[k.B] = struct{}{}
		if len(nodes) > 32 {
			return len(nodes)
		}
	}
	return len(nodes)
}

func (s *State) diffLe(a, b string, maxDiff *big.Int) bool {
	if s == nil {
		return false
	}
	d, ok := s.GetDiff(a, b)
	return ok && d.Cmp(maxDiff) <= 0
}

func bigClone(v *big.Int) *big.Int {
	if v == nil {
		return nil
	}
	return new(big.Int).Set(v)
}

func bigOptEq(a, b *big.Int) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.Cmp(b) == 0
}

func bigAddOpt(a, b *big.Int) *big.Int {
	if a == nil || b == nil {
		return nil
	}
	return new(big.Int).Add(a, b)
}

func bigSubOpt(a, b *big.Int) *big.Int {
	if a == nil || b == nil {
		return nil
	}
	return new(big.Int).Sub(a, b)
}

func minBig(a, b *big.Int) *big.Int {
	if a.Cmp(b) <= 0 {
		return new(big.Int).Set(a)
	}
	return new(big.Int).Set(b)
}

func maxBig(a, b *big.Int) *big.Int {
	if a.Cmp(b) >= 0 {
		return new(big.Int).Set(a)
	}
	return new(big.Int).Set(b)
}

func fourCornerInterval(a, b, c, d *big.Int) Interval {
	return Interval{
		Lo: minBig(minBig(a, b), minBig(c, d)),
		Hi: maxBig(maxBig(a, b), maxBig(c, d)),
	}
}

func optBig(a, b *big.Int, cmp func(*big.Int, *big.Int) *big.Int) *big.Int {
	if a == nil && b == nil {
		return nil
	}
	if a == nil {
		return new(big.Int).Set(b)
	}
	if b == nil {
		return new(big.Int).Set(a)
	}
	return cmp(a, b)
}

func minOpt(a, b *big.Int) *big.Int { return optBig(a, b, minBig) }
func maxOpt(a, b *big.Int) *big.Int { return optBig(a, b, maxBig) }
