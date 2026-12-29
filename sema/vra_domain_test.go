package sema

import (
	"math"
	"math/big"
	"testing"

	"karsis/syntax"
)

func bi(v int64) *big.Int { return big.NewInt(v) }

func mustBig(s string) *big.Int {
	v, ok := new(big.Int).SetString(s, 10)
	if !ok {
		panic("bad big int: " + s)
	}
	return v
}

func assertIvEq(t *testing.T, label string, got, want Interval) {
	t.Helper()
	if !got.Equal(want) {
		t.Errorf("%s: got %s, want %s", label, got, want)
	}
}

func assertCongEq(t *testing.T, label string, got, want Congruence) {
	t.Helper()
	if !got.Equal(want) {
		t.Errorf("%s: got {Valid:%v Mod:%v Rem:%v}, want {Valid:%v Mod:%v Rem:%v}",
			label, got.Valid, got.Mod, got.Rem, want.Valid, want.Mod, want.Rem)
	}
}

// ---------------------------------------------------------------------------
// Interval tests
// ---------------------------------------------------------------------------

func TestIntervalConstructorsAndPredicates(t *testing.T) {
	bot := BotInterval()
	top := TopInterval()
	if !bot.Empty {
		t.Fatal("BotInterval should be empty")
	}
	if top.Empty || top.Lo != nil || top.Hi != nil {
		t.Fatalf("TopInterval unexpected: %s", top)
	}
	if !Int64Interval(5, 3).Equal(bot) {
		t.Error("Int64Interval(5, 3) should be bottom")
	}
	c := ConstInterval(bi(42))
	if v, ok := c.IsConst(); !ok || v.Cmp(bi(42)) != 0 {
		t.Errorf("IsConst on ConstInterval(42) = (%v, %v)", v, ok)
	}
	if _, ok := Int64Interval(1, 2).IsConst(); ok {
		t.Error("[1,2] should not be const")
	}
	if !Int64Interval(1, 5).Contains(bi(1)) || !Int64Interval(1, 5).Contains(bi(5)) {
		t.Error("Contains should be inclusive on endpoints")
	}
	if Int64Interval(1, 5).Contains(bi(0)) || Int64Interval(1, 5).Contains(bi(6)) {
		t.Error("Contains should reject outside values")
	}
	if bot.Contains(bi(0)) {
		t.Error("BotInterval should not contain any value")
	}
	if !top.Contains(mustBig("99999999999999999999999999")) {
		t.Error("TopInterval should contain arbitrary big ints")
	}
	assertIvEq(t, "TypeInterval(i8)", TypeInterval(TI8), Int64Interval(-128, 127))
	assertIvEq(t, "TypeInterval(ui8)", TypeInterval(TUI8), Int64Interval(0, 255))
	assertIvEq(t, "TypeInterval(bitset[4])", TypeInterval(MakeBitset(4, false)), Int64Interval(0, 15))
	assertIvEq(t, "TypeInterval(nil)", TypeInterval(nil), top)
	if !Int64Interval(-128, 127).FitsType(TI8) {
		t.Error("[-128,127] should fit i8")
	}
	if Int64Interval(-128, 128).FitsType(TI8) {
		t.Error("[-128,128] should not fit i8")
	}
	if !bot.FitsType(TI8) {
		t.Error("bot should fit any integer type")
	}
	if top.FitsType(TI8) {
		t.Error("top should not fit i8")
	}
	// Clone independence
	orig := Int64Interval(1, 10)
	cl := orig.Clone()
	cl.Lo.SetInt64(99)
	assertIvEq(t, "Clone independence", orig, Int64Interval(1, 10))
}

func TestIntervalAddSubNeg(t *testing.T) {
	bot := BotInterval()
	top := TopInterval()
	halfPos := Interval{Lo: bi(5), Hi: nil}
	halfNeg := Interval{Lo: nil, Hi: bi(-3)}

	// Add
	assertIvEq(t, "Add finite", Int64Interval(-2, 10).Add(Int64Interval(3, 4)), Int64Interval(1, 14))
	assertIvEq(t, "Add bot L", bot.Add(Int64Interval(1, 2)), bot)
	assertIvEq(t, "Add bot R", Int64Interval(1, 2).Add(bot), bot)
	assertIvEq(t, "Add halfPos+finite", halfPos.Add(Int64Interval(2, 10)), Interval{Lo: bi(7), Hi: nil})
	assertIvEq(t, "Add halfNeg+finite", halfNeg.Add(Int64Interval(-1, 2)), Interval{Lo: nil, Hi: bi(-1)})
	assertIvEq(t, "Add halfPos+halfNeg", halfPos.Add(halfNeg), top)

	// Sub
	assertIvEq(t, "Sub finite", Int64Interval(5, 10).Sub(Int64Interval(1, 4)), Int64Interval(1, 9))
	assertIvEq(t, "Sub bot L", bot.Sub(Int64Interval(1, 2)), bot)
	assertIvEq(t, "Sub bot R", Int64Interval(1, 2).Sub(bot), bot)
	assertIvEq(t, "Sub halfPos-finite", halfPos.Sub(Int64Interval(1, 2)), Interval{Lo: bi(3), Hi: nil})
	assertIvEq(t, "Sub finite-halfPos", Int64Interval(1, 2).Sub(halfPos), Interval{Lo: nil, Hi: bi(-3)})
	assertIvEq(t, "Sub halfPos-halfPos", halfPos.Sub(halfPos), top)

	// Neg
	assertIvEq(t, "Neg finite", Int64Interval(-5, 10).Neg(), Int64Interval(-10, 5))
	assertIvEq(t, "Neg i8 min", ConstInterval(bi(-128)).Neg(), ConstInterval(bi(128)))
	assertIvEq(t, "Neg bot", bot.Neg(), bot)
	assertIvEq(t, "Neg top", top.Neg(), top)
	assertIvEq(t, "Neg halfPos", halfPos.Neg(), Interval{Lo: nil, Hi: bi(-5)})
	assertIvEq(t, "Neg halfNeg", halfNeg.Neg(), Interval{Lo: bi(3), Hi: nil})
}

func TestIntervalMul(t *testing.T) {
	bot := BotInterval()
	top := TopInterval()
	cases := []struct {
		name string
		a, b Interval
		want Interval
	}{
		{"pos*pos", Int64Interval(2, 5), Int64Interval(3, 7), Int64Interval(6, 35)},
		{"neg*neg", Int64Interval(-5, -2), Int64Interval(-7, -3), Int64Interval(6, 35)},
		{"cross*cross", Int64Interval(-3, 4), Int64Interval(-5, 2), Int64Interval(-20, 15)},
		{"zero", Int64Interval(-10, 10), ConstInterval(bi(0)), ConstInterval(bi(0))},
		{"bot", bot, Int64Interval(1, 2), bot},
		{"unbounded", Interval{Lo: bi(1), Hi: nil}, Int64Interval(2, 3), top},
		{"i8 min*min", ConstInterval(bi(-128)), ConstInterval(bi(-128)), ConstInterval(bi(16384))},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assertIvEq(t, tc.name, tc.a.Mul(tc.b), tc.want)
		})
	}
}

func TestIntervalDiv(t *testing.T) {
	bot := BotInterval()
	top := TopInterval()
	cases := []struct {
		name string
		a, b Interval
		want Interval
	}{
		{"pos/pos", Int64Interval(10, 20), Int64Interval(2, 5), Int64Interval(2, 10)},
		{"neg/pos trunc0", Int64Interval(-7, -3), Int64Interval(2, 2), Int64Interval(-3, -1)},
		{"pos/neg trunc0", Int64Interval(3, 7), Int64Interval(-2, -2), Int64Interval(-3, -1)},
		{"neg/neg", Int64Interval(-20, -10), Int64Interval(-5, -2), Int64Interval(2, 10)},
		{"cross/pos", Int64Interval(-10, 10), Int64Interval(2, 4), Int64Interval(-5, 5)},
		{"cross/neg", Int64Interval(-10, 10), Int64Interval(-4, -2), Int64Interval(-5, 5)},
		{"div by zero const", Int64Interval(1, 5), ConstInterval(bi(0)), top},
		{"div spans zero", Int64Interval(1, 5), Int64Interval(-2, 2), top},
		{"div includes zero lo", Int64Interval(1, 5), Int64Interval(0, 3), top},
		{"div includes zero hi", Int64Interval(1, 5), Int64Interval(-3, 0), top},
		{"i8 MIN/-1 exact in Z", ConstInterval(bi(-128)), ConstInterval(bi(-1)), ConstInterval(bi(128))},
		{"i64 MIN/-1 exact in Z", ConstInterval(bi(math.MinInt64)), ConstInterval(bi(-1)), ConstInterval(mustBig("9223372036854775808"))},
		{"bot L", bot, Int64Interval(1, 2), bot},
		{"bot R", Int64Interval(1, 2), bot, bot},
		{"unbounded", Interval{Lo: bi(0), Hi: nil}, Int64Interval(2, 3), top},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assertIvEq(t, tc.name, tc.a.Div(tc.b), tc.want)
		})
	}
}

func TestIntervalMod(t *testing.T) {
	bot := BotInterval()
	top := TopInterval()
	cases := []struct {
		name string
		a, b Interval
		want Interval
	}{
		{"const pos", ConstInterval(bi(10)), ConstInterval(bi(3)), ConstInterval(bi(1))},
		{"const neg dividend", ConstInterval(bi(-10)), ConstInterval(bi(3)), ConstInterval(bi(-1))},
		{"const neg divisor", ConstInterval(bi(10)), ConstInterval(bi(-3)), ConstInterval(bi(1))},
		{"non-neg wide", Int64Interval(0, 100), ConstInterval(bi(4)), Int64Interval(0, 3)},
		{"non-neg narrow", Int64Interval(0, 2), ConstInterval(bi(10)), Int64Interval(0, 2)},
		{"non-pos wide", Int64Interval(-100, -1), ConstInterval(bi(4)), Int64Interval(-3, 0)},
		{"non-pos narrow", Int64Interval(-2, 0), ConstInterval(bi(10)), Int64Interval(-2, 0)},
		{"signed cross", Int64Interval(-10, 10), ConstInterval(bi(5)), Int64Interval(-4, 4)},
		{"neg divisor range", Int64Interval(0, 100), Int64Interval(-7, -3), Int64Interval(0, 6)},
		{"spans zero", Int64Interval(0, 10), Int64Interval(-2, 2), top},
		{"unbounded divisor", Int64Interval(0, 10), Interval{Lo: bi(2), Hi: nil}, top},
		{"bot", bot, ConstInterval(bi(3)), bot},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assertIvEq(t, tc.name, tc.a.Mod(tc.b), tc.want)
		})
	}
}

func TestIntervalShlShr(t *testing.T) {
	bot := BotInterval()
	top := TopInterval()

	// Shl
	assertIvEq(t, "Shl const", ConstInterval(bi(1)).Shl(ConstInterval(bi(4))), ConstInterval(bi(16)))
	assertIvEq(t, "Shl range", Int64Interval(1, 3).Shl(Int64Interval(1, 3)), Int64Interval(2, 24))
	assertIvEq(t, "Shl neg val", Int64Interval(-2, 1).Shl(Int64Interval(0, 2)), Int64Interval(-8, 4))
	assertIvEq(t, "Shl neg shift", ConstInterval(bi(1)).Shl(ConstInterval(bi(-1))), top)
	assertIvEq(t, "Shl too large shift", ConstInterval(bi(1)).Shl(ConstInterval(bi(129))), top)
	assertIvEq(t, "Shl unbounded shift", ConstInterval(bi(1)).Shl(Interval{Lo: bi(0), Hi: nil}), top)
	assertIvEq(t, "Shl bot", bot.Shl(ConstInterval(bi(1))), bot)

	// Shr
	assertIvEq(t, "Shr const pos", ConstInterval(bi(16)).Shr(ConstInterval(bi(2))), ConstInterval(bi(4)))
	assertIvEq(t, "Shr range pos", Int64Interval(8, 32).Shr(Int64Interval(1, 2)), Int64Interval(2, 16))
	assertIvEq(t, "Shr neg arith", Int64Interval(-8, -1).Shr(ConstInterval(bi(2))), Int64Interval(-2, -1))
	assertIvEq(t, "Shr neg shift", ConstInterval(bi(16)).Shr(ConstInterval(bi(-1))), top)
	assertIvEq(t, "Shr unbounded", Interval{Lo: bi(0), Hi: nil}.Shr(ConstInterval(bi(2))), top)
	assertIvEq(t, "Shr overshift non-neg", Int64Interval(0, 255).Shr(Int64Interval(4, 200)), Int64Interval(0, 15))
	assertIvEq(t, "Shr overshift non-neg huge sLo", Int64Interval(0, 255).Shr(Interval{Lo: bi(200), Hi: bi(500)}), Int64Interval(0, 0))
	assertIvEq(t, "Shr overshift neg", Int64Interval(-16, -1).Shr(Int64Interval(2, 200)), Int64Interval(-4, -1))
	assertIvEq(t, "Shr overshift neg huge sLo", Int64Interval(-16, -1).Shr(Interval{Lo: bi(200), Hi: bi(500)}), Int64Interval(-1, -1))
	assertIvEq(t, "Shr overshift cross", Int64Interval(-16, 16).Shr(Int64Interval(2, 200)), top)
	assertIvEq(t, "Shr bot", bot.Shr(ConstInterval(bi(1))), bot)
}

func TestIntervalJoinMeetWidenNarrow(t *testing.T) {
	bot := BotInterval()
	top := TopInterval()

	// Join
	assertIvEq(t, "Join disjoint", Int64Interval(1, 3).Join(Int64Interval(7, 9)), Int64Interval(1, 9))
	assertIvEq(t, "Join bot L", bot.Join(Int64Interval(1, 3)), Int64Interval(1, 3))
	assertIvEq(t, "Join bot R", Int64Interval(1, 3).Join(bot), Int64Interval(1, 3))
	assertIvEq(t, "Join half-unbounded", Interval{Lo: bi(0), Hi: nil}.Join(Int64Interval(-5, 10)), Interval{Lo: bi(-5), Hi: nil})

	// Meet
	assertIvEq(t, "Meet overlap", Int64Interval(1, 7).Meet(Int64Interval(4, 10)), Int64Interval(4, 7))
	assertIvEq(t, "Meet touch", Int64Interval(1, 4).Meet(Int64Interval(4, 10)), ConstInterval(bi(4)))
	assertIvEq(t, "Meet disjoint empty", Int64Interval(1, 3).Meet(Int64Interval(4, 6)), bot)
	assertIvEq(t, "Meet bot", bot.Meet(top), bot)
	assertIvEq(t, "Meet top", top.Meet(Int64Interval(2, 5)), Int64Interval(2, 5))

	// Widen
	assertIvEq(t, "Widen stable", Int64Interval(0, 10).Widen(Int64Interval(2, 8)), Int64Interval(0, 10))
	assertIvEq(t, "Widen grow hi", Int64Interval(0, 10).Widen(Int64Interval(0, 11)), Interval{Lo: bi(0), Hi: nil})
	assertIvEq(t, "Widen grow lo", Int64Interval(0, 10).Widen(Int64Interval(-1, 10)), Interval{Lo: nil, Hi: bi(10)})
	assertIvEq(t, "Widen grow both", Int64Interval(0, 10).Widen(Int64Interval(-1, 11)), top)
	assertIvEq(t, "Widen bot L", bot.Widen(Int64Interval(0, 5)), Int64Interval(0, 5))
	assertIvEq(t, "Widen bot R", Int64Interval(0, 5).Widen(bot), Int64Interval(0, 5))

	// Narrow
	assertIvEq(t, "Narrow inf hi", Interval{Lo: bi(0), Hi: nil}.Narrow(Int64Interval(0, 100)), Int64Interval(0, 100))
	assertIvEq(t, "Narrow inf lo", Interval{Lo: nil, Hi: bi(10)}.Narrow(Int64Interval(-5, 20)), Int64Interval(-5, 10))
	assertIvEq(t, "Narrow finite unchanged", Int64Interval(0, 10).Narrow(Int64Interval(2, 8)), Int64Interval(0, 10))
	assertIvEq(t, "Narrow conflict empty", Interval{Lo: bi(10), Hi: nil}.Narrow(Interval{Lo: nil, Hi: bi(5)}), bot)
	assertIvEq(t, "Narrow bot L", bot.Narrow(Int64Interval(0, 10)), bot)
	assertIvEq(t, "Narrow bot R", Int64Interval(0, 10).Narrow(bot), Int64Interval(0, 10))
}

// ---------------------------------------------------------------------------
// Congruence tests
// ---------------------------------------------------------------------------

func TestCongruenceNormalizationAndSatisfies(t *testing.T) {
	// Negative modulus and negative remainder normalize to Mod >= 0, 0 <= Rem < Mod
	c := MakeCong(bi(-4), bi(-1))
	assertCongEq(t, "MakeCong(-4,-1)", c, Congruence{Valid: true, Mod: bi(4), Rem: bi(3)})
	// Mod == 0 yields constant congruence
	assertCongEq(t, "MakeCong(0,7)", MakeCong(bi(0), bi(7)), ConstCong(bi(7)))
	// Satisfies
	c4_0 := MakeCong(bi(4), bi(0))
	if !c4_0.Satisfies(bi(2), bi(0)) {
		t.Error("0 mod 4 should satisfy 0 mod 2")
	}
	if !c4_0.Satisfies(bi(4), bi(4)) {
		t.Error("0 mod 4 should satisfy 4 mod 4 (normalized to 0)")
	}
	if c4_0.Satisfies(bi(4), bi(1)) {
		t.Error("0 mod 4 should not satisfy 1 mod 4")
	}
	if c4_0.Satisfies(bi(8), bi(0)) {
		t.Error("0 mod 4 should not satisfy 0 mod 8")
	}
	if !ConstCong(bi(12)).Satisfies(bi(4), bi(0)) {
		t.Error("const 12 should satisfy 0 mod 4")
	}
	if !ConstCong(bi(12)).Satisfies(bi(0), bi(12)) {
		t.Error("const 12 should satisfy const 12")
	}
	if !(Congruence{}).Satisfies(bi(7), bi(3)) {
		t.Error("bottom congruence should vacuously satisfy anything")
	}
}

func TestCongruenceArithmeticJoinMeet(t *testing.T) {
	bot := Congruence{}
	c4_0 := MakeCong(bi(4), bi(0))
	c6_2 := MakeCong(bi(6), bi(2))

	// Add / Sub
	assertCongEq(t, "Add gcd(4,6)=2", c4_0.Add(c6_2), MakeCong(bi(2), bi(0)))
	assertCongEq(t, "Add 1mod4 + 2mod4", MakeCong(bi(4), bi(1)).Add(MakeCong(bi(4), bi(2))), MakeCong(bi(4), bi(3)))
	assertCongEq(t, "Sub 1mod4 - 3mod4", MakeCong(bi(4), bi(1)).Sub(MakeCong(bi(4), bi(3))), MakeCong(bi(4), bi(2)))
	assertCongEq(t, "Add const+cong", ConstCong(bi(3)).Add(MakeCong(bi(4), bi(2))), MakeCong(bi(4), bi(1)))
	assertCongEq(t, "Add bot", bot.Add(c4_0), bot)

	// Mul
	assertCongEq(t, "Mul 0mod4 * 0mod6", c4_0.Mul(c6_2), MakeCong(bi(8), bi(0)))
	assertCongEq(t, "Mul const*cong", ConstCong(bi(3)).Mul(MakeCong(bi(4), bi(1))), MakeCong(bi(12), bi(3)))
	assertCongEq(t, "Mul const0*top", ConstCong(bi(0)).Mul(TopCong()), ConstCong(bi(0)))
	assertCongEq(t, "Mul bot", bot.Mul(c4_0), bot)

	// Join
	assertCongEq(t, "Join 2mod4 | 0mod4", MakeCong(bi(4), bi(2)).Join(c4_0), MakeCong(bi(2), bi(0)))
	assertCongEq(t, "Join const 4 | const 10", ConstCong(bi(4)).Join(ConstCong(bi(10))), MakeCong(bi(6), bi(4)))
	assertCongEq(t, "Join bot", bot.Join(c4_0), c4_0)

	// Meet: coprime (CRT)
	// x ≡ 2 (mod 3) ∧ x ≡ 3 (mod 5)  ==>  x ≡ 8 (mod 15)
	assertCongEq(t, "Meet CRT coprime", MakeCong(bi(3), bi(2)).Meet(MakeCong(bi(5), bi(3))), MakeCong(bi(15), bi(8)))
	// Meet: shared GCD, satisfiable
	// x ≡ 2 (mod 4) ∧ x ≡ 2 (mod 6)  ==>  x ≡ 2 (mod 12)
	assertCongEq(t, "Meet shared GCD sat", MakeCong(bi(4), bi(2)).Meet(MakeCong(bi(6), bi(2))), MakeCong(bi(12), bi(2)))
	// Meet: shared GCD, unsatisfiable
	// x ≡ 1 (mod 4) ∧ x ≡ 2 (mod 6)  ==>  ⊥ (1 ≢ 2 mod gcd(4,6)=2)
	assertCongEq(t, "Meet shared GCD unsat", MakeCong(bi(4), bi(1)).Meet(MakeCong(bi(6), bi(2))), bot)
	// Meet: const vs cong
	assertCongEq(t, "Meet const sat", ConstCong(bi(8)).Meet(MakeCong(bi(4), bi(0))), ConstCong(bi(8)))
	assertCongEq(t, "Meet const unsat", ConstCong(bi(7)).Meet(MakeCong(bi(4), bi(0))), bot)
	// Meet: const vs const
	assertCongEq(t, "Meet const==const", ConstCong(bi(5)).Meet(ConstCong(bi(5))), ConstCong(bi(5)))
	assertCongEq(t, "Meet const!=const", ConstCong(bi(5)).Meet(ConstCong(bi(6))), bot)
}

// ---------------------------------------------------------------------------
// State / DBM tests
// ---------------------------------------------------------------------------

func TestStateDBMTransitivityAndNegCycle(t *testing.T) {
	s := NewState()
	s.Vars["i"] = NewVarState(TI32)
	s.Vars["j"] = NewVarState(TI32)
	s.Vars["k"] = NewVarState(TI32)
	s.Vars["n"] = NewVarState(TI32)

	// i - j <= -1 (i < j), j - k <= -1 (j < k), k - n <= -1 (k < n)
	s.AddDiff("i", "j", bi(-1))
	s.AddDiff("j", "k", bi(-1))
	s.AddDiff("k", "n", bi(-1))
	if s.Bot {
		t.Fatal("consistent chain should not be Bot")
	}
	if d, ok := s.GetDiff("i", "n"); !ok || d.Cmp(bi(-3)) != 0 {
		t.Errorf("expected i - n <= -3 via transitivity, got (%v, %v)", d, ok)
	}
	// Adding redundant looser edge keeps tight bound
	s.AddDiff("i", "n", bi(0))
	if d, ok := s.GetDiff("i", "n"); !ok || d.Cmp(bi(-3)) != 0 {
		t.Errorf("looser edge must not weaken i - n <= -3, got (%v, %v)", d, ok)
	}
	// Self-edge >= 0 is a no-op; < 0 is Bot
	s.AddDiff("i", "i", bi(0))
	if s.Bot {
		t.Fatal("self-edge <= 0 must not trigger Bot")
	}
	sSelf := s.Clone()
	sSelf.AddDiff("i", "i", bi(-1))
	if !sSelf.Bot {
		t.Fatal("self-edge <= -1 must trigger Bot")
	}
	// Negative cycle: n - i <= 2 combined with i - n <= -3 gives 0 <= -1
	sNeg := s.Clone()
	sNeg.AddDiff("n", "i", bi(2))
	if !sNeg.Bot {
		t.Fatal("negative cycle (i - n <= -3 and n - i <= 2) must trigger Bot")
	}
}

func TestStateDBMPropagationAndClear(t *testing.T) {
	s := NewState()
	s.SetVar("n", VarState{Iv: Int64Interval(0, 10), Cong: TopCong()})
	s.SetVar("i", VarState{Iv: Int64Interval(0, 100), Cong: TopCong()})
	s.AddDiff("i", "n", bi(-1)) // i <= n - 1 <= 9
	assertIvEq(t, "propagated i upper bound", s.Vars["i"].Iv, Int64Interval(0, 9))

	// ClearDBM removes all edges mentioning variable
	s.SetVar("j", VarState{Iv: Int64Interval(0, 100), Cong: TopCong()})
	s.AddDiff("j", "i", bi(-1))
	s.ClearDBM("i")
	if _, ok := s.DBM[DBMKey{"i", "n"}]; ok {
		t.Error("ClearDBM(i) should remove (i, n)")
	}
	if _, ok := s.DBM[DBMKey{"j", "i"}]; ok {
		t.Error("ClearDBM(i) should remove (j, i)")
	}
	s.AddDiff("i", "n", bi(-1))
	s.SetVar("i", VarState{Iv: Int64Interval(0, 5), Cong: TopCong()})
	if _, ok := s.DBM[DBMKey{"i", "n"}]; ok {
		t.Error("SetVar(i) should clear DBM edges referencing i")
	}
}

func TestStateJoinWidenNarrow(t *testing.T) {
	// Join takes max of shared DBM edges and joins intervals
	a := NewState()
	a.SetVar("i", VarState{Iv: Int64Interval(0, 5), Cong: MakeCong(bi(4), bi(0))})
	a.SetVar("n", VarState{Iv: Int64Interval(10, 10), Cong: TopCong()})
	a.AddDiff("i", "n", bi(-5))

	b := NewState()
	b.SetVar("i", VarState{Iv: Int64Interval(2, 8), Cong: MakeCong(bi(4), bi(2))})
	b.SetVar("n", VarState{Iv: Int64Interval(10, 10), Cong: TopCong()})
	b.AddDiff("i", "n", bi(-2))

	j := a.Join(b)
	assertIvEq(t, "Join i", j.Vars["i"].Iv, Int64Interval(0, 8))
	assertCongEq(t, "Join i cong", j.Vars["i"].Cong, MakeCong(bi(2), bi(0)))
	if d, ok := j.DBM[DBMKey{"i", "n"}]; !ok || d.Cmp(bi(-2)) != 0 {
		t.Errorf("Join DBM(i,n): got (%v, %v), want -2", d, ok)
	}

	// Widen drops growing DBM edge and widens growing interval endpoint
	w := a.Widen(b)
	assertIvEq(t, "Widen i", w.Vars["i"].Iv, Interval{Lo: bi(0), Hi: nil})
	if _, ok := w.DBM[DBMKey{"i", "n"}]; ok {
		t.Error("Widen should drop growing DBM edge (i,n): -5 -> -2")
	}

	// Narrow: normal tightening on infinite interval bound
	s1 := NewState()
	s1.Vars["i"] = VarState{Iv: Interval{Lo: bi(0), Hi: nil}, Cong: TopCong()}
	s2 := NewState()
	s2.Vars["i"] = VarState{Iv: Int64Interval(0, 9), Cong: TopCong()}
	n := s1.Narrow(s2)
	assertIvEq(t, "Narrow inf hi", n.Vars["i"].Iv, Int64Interval(0, 9))

	// Narrow: MUST NOT perform unsound DBM tightening when opposite edge conflicts
	p := NewState()
	p.Vars["x"] = VarState{Iv: Int64Interval(0, 10), Cong: TopCong()}
	p.Vars["y"] = VarState{Iv: Int64Interval(0, 10), Cong: TopCong()}
	p.DBM[DBMKey{"x", "y"}] = bi(5)
	p.DBM[DBMKey{"y", "x"}] = bi(2) // x - y >= -2

	q := NewState()
	q.Vars["x"] = VarState{Iv: Int64Interval(0, 10), Cong: TopCong()}
	q.Vars["y"] = VarState{Iv: Int64Interval(0, 10), Cong: TopCong()}
	q.DBM[DBMKey{"x", "y"}] = bi(-3) // conflicts with y - x <= 2 since 2 + (-3) = -1 < 0

	pn := p.Narrow(q)
	if pn.Bot {
		t.Fatal("Narrow with conflicting opposite DBM edge must not turn state into Bot")
	}
	if d, ok := pn.DBM[DBMKey{"x", "y"}]; !ok || d.Cmp(bi(5)) != 0 {
		t.Errorf("Narrow must skip conflicting tightening on (x,y): got (%v, %v), want 5", d, ok)
	}

	// Equal & Clone
	pClone := p.Clone()
	if !p.Equal(pClone) {
		t.Error("Clone should Equal original")
	}
	pClone.DBM[DBMKey{"x", "y"}] = bi(4)
	if p.Equal(pClone) {
		t.Error("modified Clone should not Equal original")
	}
}

// ---------------------------------------------------------------------------
// SubstExprVars, exprRefsVar, parseBorrowPath, ClearGuardPredsReferencing
// ---------------------------------------------------------------------------

func TestSubstExprVarsAndExprRefsVar(t *testing.T) {
	idX := &syntax.IdentExpr{Name: "x"}
	idY := &syntax.IdentExpr{Name: "y"}
	lit1 := &syntax.IntLitExpr{Lexeme: "1"}

	nodes := []struct {
		name string
		expr syntax.Expr
		hasX bool
		hasZ bool
	}{
		{"nil", nil, false, false},
		{"ident_x", idX, true, false},
		{"ident_y", idY, false, false},
		{"binary", &syntax.BinaryExpr{Op: syntax.PLUS, Left: idX, Right: lit1}, true, false},
		{"unary", &syntax.UnaryExpr{Op: syntax.MINUS, Operand: idX}, true, false},
		{"chained", &syntax.ChainedCmpExpr{Operands: []syntax.Expr{lit1, idX, idY}}, true, false},
		{"conv", &syntax.ConversionExpr{Expr: idX}, true, false},
		{"member", &syntax.MemberExpr{Target: idX, Name: "f"}, true, false},
		{"index", &syntax.IndexExpr{Target: idY, Index: idX}, true, false},
		{"slice", &syntax.SliceExpr{Target: idY, Low: lit1, High: idX}, true, false},
		{"composite", &syntax.CompositeLitExpr{Elems: []syntax.Expr{lit1, idX}}, true, false},
		{"range", &syntax.RangeExpr{Low: lit1, High: idX}, true, false},
		{"call_arg", &syntax.CallExpr{Callee: idY, Args: []syntax.CallArg{{Expr: idX}}}, true, false},
		{"call_callee", &syntax.CallExpr{Callee: idX}, true, false},
		{"lit", lit1, false, false},
	}

	subst := map[string]string{"x": "z"}
	for _, tc := range nodes {
		if got := exprRefsVar(tc.expr, "x"); got != tc.hasX {
			t.Errorf("%s: exprRefsVar(x)=%v, want %v", tc.name, got, tc.hasX)
		}
		if got := exprRefsVar(tc.expr, "z"); got != tc.hasZ {
			t.Errorf("%s: exprRefsVar(z)=%v, want %v", tc.name, got, tc.hasZ)
		}
		out := SubstExprVars(tc.expr, subst)
		if tc.hasX {
			if exprRefsVar(out, "x") {
				t.Errorf("%s: substituted expr should no longer reference x", tc.name)
			}
			if !exprRefsVar(out, "z") {
				t.Errorf("%s: substituted expr should now reference z", tc.name)
			}
		}
	}
	if exprRefsVar(idX, "") {
		t.Error("exprRefsVar with empty name should be false")
	}
	if SubstExprVars(idX, nil) != idX {
		t.Error("SubstExprVars with empty map should return input")
	}

	// ClearGuardPredsReferencing
	st := NewState()
	st.SetVar("p", VarState{Iv: TopInterval(), Cong: TopCong(), GuardPred: &syntax.BinaryExpr{Op: syntax.GT, Left: idX, Right: lit1}})
	st.SetVar("q", VarState{Iv: TopInterval(), Cong: TopCong(), GuardPred: idY})
	ClearGuardPredsReferencing(st, "x")
	if st.Vars["p"].GuardPred != nil {
		t.Error("expected GuardPred referencing x to be cleared")
	}
	if st.Vars["q"].GuardPred == nil {
		t.Error("expected GuardPred referencing y to remain")
	}
	ClearGuardPredsReferencing(nil, "x")
}

// ---------------------------------------------------------------------------
// Type helpers: typeSizeAlign, IsFirstClass, GenArgEqual, IsCCompatible,
// findUninitBoxRef, unwrapSliceArg, escapes, parseBorrowPath, stepGoesWrongWay
// ---------------------------------------------------------------------------

func TestTypeHelpersUnit(t *testing.T) {
	// typeSizeAlign
	cases := []struct {
		name      string
		typ       *Type
		size, al  int64
		ok        bool
	}{
		{"nil", nil, 0, 0, false},
		{"i8", TI8, 1, 1, true},
		{"i32", TI32, 4, 4, true},
		{"i64", TI64, 8, 8, true},
		{"bitset4", MakeBitset(4, false), 1, 1, true},
		{"bitset16", MakeBitset(16, false), 2, 2, true},
		{"bitset32", MakeBitset(32, false), 4, 4, true},
		{"bitset64", MakeBitset(64, false), 8, 8, true},
		{"bitset80", MakeBitset(80, false), 10, 1, true},
		{"slotHandle", TSlotHandle, 16, 8, true},
		{"ptr", MakePointer(TI32, false), 8, 8, true},
		{"view", MakeView(TI32, false), 16, 8, true},
		{"nullable_i32", MakeNullable(TI32), 8, 4, true},
		{"nullable_void", MakeNullable(TVoid), 0, 0, false},
		{"array_i16", MakeArray(TI16, 5), 10, 2, true},
		{"array_void", MakeArray(TVoid, 3), 0, 0, false},
		{"empty_struct", &Type{Kind: Struct, Name: "E", StructInfo: &StructType{}}, 1, 1, true},
		{"nil_structinfo", &Type{Kind: Struct, Name: "N"}, 0, 0, false},
		{"struct_padded", &Type{Kind: Struct, Name: "S", StructInfo: &StructType{Fields: []StructField{
			{Name: "a", Type: TI8},
			{Name: "b", Type: TI32},
		}}}, 8, 4, true},
		{"struct_bad_field", &Type{Kind: Struct, Name: "B", StructInfo: &StructType{Fields: []StructField{
			{Name: "v", Type: TVoid},
		}}}, 0, 0, false},
		{"void", TVoid, 0, 0, false},
	}
	for _, tc := range cases {
		sz, al, ok := typeSizeAlign(tc.typ)
		if sz != tc.size || al != tc.al || ok != tc.ok {
			t.Errorf("typeSizeAlign(%s) = (%d,%d,%v), want (%d,%d,%v)", tc.name, sz, al, ok, tc.size, tc.al, tc.ok)
		}
	}

	// IsFirstClass
	if (*Type)(nil).IsFirstClass() {
		t.Error("nil must not be first-class")
	}
	for _, fc := range []*Type{TI32, TBool, TFloat, MakeArray(TI8, 4), MakeNullable(TI32)} {
		if !fc.IsFirstClass() {
			t.Errorf("%s should be first-class", fc)
		}
	}
	for _, nfc := range []*Type{TVoid, MakePointer(TI8, false), MakeView(TI8, false), &Type{Kind: Stream}, MakeNullable(MakeNullable(TI32))} {
		if nfc.IsFirstClass() {
			t.Errorf("%s should not be first-class", nfc)
		}
	}

	// GenArgEqual
	if GenArgEqual(GenArg{IsType: true, Type: TI32}, GenArg{IsType: false, HasInt: true, IntVal: bi(1)}) {
		t.Error("type vs int GenArg should differ")
	}
	if !GenArgEqual(GenArg{IsType: true, Type: TI32}, GenArg{IsType: true, Type: TI32}) {
		t.Error("same type GenArg should be equal")
	}
	if !GenArgEqual(GenArg{HasInt: true, IntVal: bi(7)}, GenArg{HasInt: true, IntVal: bi(7)}) {
		t.Error("same int GenArg should be equal")
	}
	if GenArgEqual(GenArg{HasInt: true, IntVal: bi(7)}, GenArg{HasB: true, BoolV: true}) {
		t.Error("int vs bool GenArg should differ")
	}
	if !GenArgEqual(GenArg{HasB: true, BoolV: true}, GenArg{HasB: true, BoolV: true}) {
		t.Error("same bool GenArg should be equal")
	}
	if GenArgEqual(GenArg{HasB: true, BoolV: true}, GenArg{EnumM: "A"}) {
		t.Error("bool vs enum GenArg should differ")
	}

	// IsCCompatible
	if (*Type)(nil).IsCCompatible() {
		t.Error("nil must not be C-compatible")
	}
	if MakeSecret(TI32).IsCCompatible() {
		t.Error("secret i32 must not be C-compatible")
	}
	if !TI32.IsCCompatible() || !MakePointer(TI32, false).IsCCompatible() || !MakeView(TUI8, true).IsCCompatible() {
		t.Error("primitives, scalar ptr, view should be C-compatible")
	}
	if MakePointer(MakePointer(TI32, false), false).IsCCompatible() {
		t.Error("double pointer must not be C-compatible")
	}
	if MakePointer(MakeNullable(TI32), false).IsCCompatible() {
		t.Error("pointer to nullable must not be C-compatible")
	}
	if (&Type{Kind: Struct, Name: "G", StructInfo: &StructType{}, GenArgs: []GenArg{{IsType: true, Type: TI32}}}).IsCCompatible() {
		t.Error("generic struct must not be C-compatible")
	}
	if (&Type{Kind: Struct, Name: "Bad", StructInfo: &StructType{Fields: []StructField{{Name: "s", Type: MakeSecret(TI32)}}}}).IsCCompatible() {
		t.Error("struct with secret field must not be C-compatible")
	}
	if !(&Type{Kind: Struct, Name: "OK", StructInfo: &StructType{Fields: []StructField{{Name: "x", Type: TI32}}}}).IsCCompatible() {
		t.Error("plain struct should be C-compatible")
	}

	// isOrContainsSecondClass
	if isOrContainsSecondClass(nil) || isOrContainsSecondClass(TI32) {
		t.Error("nil/i32 should not be second-class")
	}
	if !isOrContainsSecondClass(MakePointer(TI32, false)) || !isOrContainsSecondClass(MakeArray(MakeView(TI8, true), 2)) {
		t.Error("ptr and array-of-view should be second-class")
	}

	// findUninitBoxRef
	if _, _, has := findUninitBoxRef(nil, "x"); has {
		t.Error("nil should not have uninit box ref")
	}
	if _, name, has := findUninitBoxRef(MakeArray(&Type{Kind: Box, Name: "B", StructInfo: &StructType{
		Fields: []StructField{{Name: "p", Type: MakePointer(TI32, false)}},
	}}, 2), "arr"); !has || name != "arr[].p" {
		t.Errorf("findUninitBoxRef = (%q, %v), want (\"arr[].p\", true)", name, has)
	}

	// isInvariantEligibleType
	if !isInvariantEligibleType(nil) || !isInvariantEligibleType(TI32) || !isInvariantEligibleType(MakeNullable(TBool)) || !isInvariantEligibleType(MakeArray(TUI8, 4)) {
		t.Error("expected eligible types to pass isInvariantEligibleType")
	}
	if isInvariantEligibleType(TFloat) || isInvariantEligibleType(MakePointer(TI32, false)) {
		t.Error("float/ptr should not be invariant-eligible")
	}

	// unwrapSliceArg
	sl := &syntax.SliceExpr{}
	conv := &syntax.ConversionExpr{Expr: sl}
	if unwrapSliceArg(conv) != sl {
		t.Error("unwrapSliceArg should unwrap ConversionExpr")
	}
	if unwrapSliceArg(&syntax.IdentExpr{Name: "a"}) != nil {
		t.Error("unwrapSliceArg on IdentExpr should be nil")
	}

	// parseEscape / parseCharLiteral / unquoteString
	escTests := []struct {
		in   string
		want byte
	}{
		{"n", '\n'}, {"r", '\r'}, {"t", '\t'}, {"a", '\a'}, {"b", '\b'},
		{"f", '\f'}, {"v", '\v'}, {"?", '?'}, {"\\", '\\'}, {"'", '\''}, {"\"", '"'},
		{"x41", 0x41}, {"xaf", 0xaf}, {"xAF", 0xAF}, {"x", 'x'},
		{"0", 0}, {"101", 65}, {"z", 'z'}, {"", 0},
	}
	for _, tc := range escTests {
		got, _ := parseEscape(tc.in, 0)
		if got != tc.want {
			t.Errorf("parseEscape(%q) = %d, want %d", tc.in, got, tc.want)
		}
	}
	if got := parseCharLiteral("'A'"); got != 'A' {
		t.Errorf("parseCharLiteral('A') = %d, want %d", got, 'A')
	}
	if got := parseCharLiteral("'\\n'"); got != '\n' {
		t.Errorf("parseCharLiteral('\\n') = %d, want %d", got, '\n')
	}
	if got := parseCharLiteral("x"); got != 0 {
		t.Errorf("parseCharLiteral(short) = %d, want 0", got)
	}
	if got := unquoteString(`"a\nb\x43\104"`); got != "a\nbCD" {
		t.Errorf("unquoteString = %q, want %q", got, "a\nbCD")
	}
	if got := unquoteString("x"); got != "x" {
		t.Errorf("unquoteString(short) = %q, want \"x\"", got)
	}

	// parseBorrowPath
	segs := parseBorrowPath(".items[0].val[i]")
	if len(segs) != 4 || segs[0].isIndex || segs[0].text != "items" || !segs[1].isIndex || segs[1].text != "0" || segs[2].isIndex || segs[2].text != "val" || !segs[3].isIndex || segs[3].text != "i" {
		t.Errorf("parseBorrowPath unexpected: %+v", segs)
	}

	// flipCmpOp & stepGoesWrongWay
	if flipCmpOp(syntax.LT) != syntax.GT || flipCmpOp(syntax.LE) != syntax.GE || flipCmpOp(syntax.GT) != syntax.LT || flipCmpOp(syntax.GE) != syntax.LE || flipCmpOp(syntax.EQ) != syntax.EQ {
		t.Error("flipCmpOp unexpected mapping")
	}
	if !stepGoesWrongWay(syntax.LT, -1) || !stepGoesWrongWay(syntax.GT, 1) || stepGoesWrongWay(syntax.LT, 1) || stepGoesWrongWay(syntax.GT, -1) {
		t.Error("stepGoesWrongWay unexpected result")
	}
}
