package c17_test

import (
	"strings"
	"testing"

	"karsis/internal/testkit"
)

func emitAllC(t *testing.T, src string, opts ...testkit.Opt) string {
	t.Helper()
	res := testkit.CheckOK(t, src, opts...)
	var sb strings.Builder
	for _, f := range res.Artifacts.Files {
		if strings.HasSuffix(f.RelPath, ".c") {
			sb.WriteString(f.Content)
			sb.WriteByte('\n')
		}
	}
	if sb.Len() == 0 {
		t.Fatalf("no .c artifacts found")
	}
	return sb.String()
}

func TestC17CovCallsMath(t *testing.T) {
	src := `package main
import math

int main() {
    float xf = 1.5
    float yf = 2.5
    double xd = 1.5
    double yd = 2.5

    _ = math.sqrt[float](xf)
    _ = math.floor[float](xf)
    _ = math.ceil[float](xf)
    _ = math.round[float](xf)
    _ = math.abs[float](xf)
    _ = math.sin[float](xf)
    _ = math.cos[float](xf)
    _ = math.tan[float](xf)
    _ = math.log[float](xf)
    _ = math.exp[float](xf)
    _ = math.pow[float](xf, yf)
    _ = math.atan2[float](xf, yf)
    _ = math.fmin[float](xf, yf)
    _ = math.fmax[float](xf, yf)
    _ = math.fclamp[float](xf, 0.0, 2.0)

    _ = math.sqrt[double](xd)
    _ = math.floor[double](xd)
    _ = math.ceil[double](xd)
    _ = math.round[double](xd)
    _ = math.abs[double](xd)
    _ = math.sin[double](xd)
    _ = math.cos[double](xd)
    _ = math.tan[double](xd)
    _ = math.log[double](xd)
    _ = math.exp[double](xd)
    _ = math.pow[double](xd, yd)
    _ = math.atan2[double](xd, yd)
    _ = math.fmin[double](xd, yd)
    _ = math.fmax[double](xd, yd)
    _ = math.fclamp[double](xd, 0.0, 2.0)

    _ = math.isNan[double](xd)
    _ = math.isInf[double](xd)
    _ = math.isFinite[double](xd)

    i8 a8 = -1
    i16 a16 = -2
    i32 a32 = -3
    i64 a64 = -4
    ui32 u32 = 5
    _ = math.absInt[i8](a8)
    _ = math.absInt[i16](a16)
    _ = math.absInt[i32](a32)
    _ = math.absInt[i64](a64)
    _ = math.absInt[ui32](u32)

    _ = math.min[i32](a32, 10)
    _ = math.max[i32](a32, 10)
    _ = math.clamp[i32](a32, -5, 5)
    return 0
}
`
	c := emitAllC(t, src)
	for _, want := range []string{
		"sqrtf(", "floorf(", "ceilf(", "roundf(", "fabsf(",
		"sinf(", "cosf(", "tanf(", "logf(", "expf(",
		"powf(", "atan2f(", "fminf(", "fmaxf(",
		"sqrt(", "floor(", "ceil(", "round(", "fabs(",
		"sin(", "cos(", "tan(", "log(", "exp(",
		"pow(", "atan2(", "fmin(", "fmax(",
		"isnan(", "isinf(", "isfinite(",
		"INT8_MIN", "INT16_MIN", "INT32_MIN", "INT64_MIN",
		"FCLX", "MINA", "MAXA", "CLX",
	} {
		if !strings.Contains(c, want) {
			t.Errorf("math emitted C missing %q", want)
		}
	}
}

func TestC17CovCallsCt(t *testing.T) {
	src := `package main
import ct

secret ui64 runCt() {
    secret ui64 a = secret(ui64(10))
    secret ui64 b = secret(ui64(20))
    secret ui32 a32 = secret(ui32(7))
    secret ui32 b32 = secret(ui32(3))
    secret bool cond = secret(true)

    _ = ct.and[ui64](a, b)
    _ = ct.or[ui64](a, b)
    _ = ct.xor[ui64](a, b)
    _ = ct.wrapAdd[ui64](a, b)
    _ = ct.wrapSub[ui64](a, b)
    _ = ct.wrapMul[ui64](a, b)
    _ = ct.not[ui64](a)

    _ = ct.shl[ui64](a, ui8(2))
    _ = ct.shr[ui64](a, ui8(1))
    _ = ct.rotl[ui64](a, ui8(3))
    _ = ct.rotr[ui64](a, ui8(3))
    _ = ct.rotl[ui32](a32, ui8(2))
    _ = ct.rotr[ui32](b32, ui8(2))

    _ = ct.select[ui64](cond, a, b)
    secret ui64 p = a
    secret ui64 q = b
    ct.cswap[ui64](cond, &p, &q)

    [4](secret ui8) bufA = [4](secret ui8){secret(ui8(1)), secret(ui8(2)), secret(ui8(3)), secret(ui8(4))}
    [4](secret ui8) bufB = [4](secret ui8){secret(ui8(1)), secret(ui8(2)), secret(ui8(3)), secret(ui8(4))}
    [4](secret ui8) dst = [4](secret ui8){}
    [4]ui8 pubDst = [4]ui8{}

    _ = ct.eq[ui8](bufA[0:4], bufB[0:4])
    _ = ct.isZero[ui8](bufA[0:4])
    ct.wipe[ui8](dst[0:4])
    ct.xorSlice[ui8](dst[0:4], bufA[0:4], bufB[0:4])
    ct.selectSlice[ui8](cond, dst[0:4], bufA[0:4], bufB[0:4])
    ct.declassifySlice[ui8](pubDst[0:4], dst[0:4])

    _, _ = ct.addCarry[ui64](a, b, cond)
    _, _ = ct.subBorrow[ui64](a, b, cond)
    _, _ = ct.wideningMul[ui64](a, b)
    _ = ct.trunc[ui32, ui64](a)

    _ = ct.maskToBitset[16, ui32](a32)
    _ = ct.maskToBitset[48, ui64](a)
    _ = ct.maskToBitset[64, ui64](a)

    [8](secret ui8) leBuf = [8](secret ui8){}
    [8](secret ui8) beBuf = [8](secret ui8){}
    ct.toBytes[ct.Endian.LE, ui64](leBuf[0:8], a)
    ct.toBytes[ct.Endian.BE, ui64](beBuf[0:8], a)
    _ = ct.fromBytes[ui64, ct.Endian.LE](leBuf[0:8])
    _ = ct.fromBytes[ui64, ct.Endian.BE](beBuf[0:8])
    return secret(ui64(0))
}

int main() {
    _ = declassify(runCt())
    return 0
}
`
	c := emitAllC(t, src)
	for _, want := range []string{
		"KARSIS_CT_SHL_U64",
		"KARSIS_CT_SHR_U64",
		"KARSIS_CT_SELECT_U64",
		"karsis_ct_eq_bytes",
		"karsis_ct_is_zero_bytes",
		"KARSIS_WIPE_BYTES",
		"KARSIS_XD",
		"karsis_ct_select_bytes",
		"karsis_ct_declassify_bytes",
		"KARSIS_SECRET_BARRIER_U32",
		"KARSIS_SECRET_BARRIER_U64",
		"CTBD",
		"CTFB",
	} {
		if !strings.Contains(c, want) {
			t.Errorf("ct emitted C missing %q", want)
		}
	}
}

func TestC17CovCallsSlice(t *testing.T) {
	src := `package main
import slice

secret ui64 secretSliceOps() {
    secret ui8 sx = secret(ui8(1))
    secret ui8 sy = secret(ui8(2))
    slice.swap[secret ui8](&sx, &sy)

    [4](secret ui8) sbuf = [4](secret ui8){}
    [4](secret ui8) ssrc = [4](secret ui8){}
    slice.fill[secret ui8](sbuf[0:4], secret(ui8(9)))
    slice.copy[secret ui8](sbuf[0:4], ssrc[0:4])
    slice.shiftLeft[secret ui8](sbuf[0:4], 1)
    return secret(ui64(0))
}

int main() {
    _ = slice.cstrLen("hello")

    ui32 x = 1
    ui32 y = 2
    slice.swap[ui32](&x, &y)

    [4]ui32 buf = [4]ui32{1, 2, 3, 4}
    [4]ui32 src = [4]ui32{4, 3, 2, 1}
    slice.fill[ui32](buf[0:4], 7)
    slice.copy[ui32](buf[0:4], src[0:4])
    _ = slice.eq[ui32](buf[0:4], src[0:4])
    _ = slice.find[ui32](buf[0:4], 3)

    [2]bitset[128] bsArr = [2]bitset[128]{bitset[128](0), bitset[128](1)}
    _ = slice.find[bitset[128]](bsArr[0:2], bitset[128](1))

    [8]ui8 leBytes = [8]ui8{}
    [8]ui8 beBytes = [8]ui8{}
    slice.toBytes[slice.Endian.LE, ui64](leBytes[0:8], ui64(42))
    slice.toBytes[slice.Endian.BE, ui64](beBytes[0:8], ui64(42))
    _ = slice.fromBytes[ui64, slice.Endian.LE](leBytes[0:8])
    _ = slice.fromBytes[ui64, slice.Endian.BE](beBytes[0:8])

    _ = slice.startsWith[char]("hello", "he")
    _ = slice.endsWith[char]("hello", "lo")
    slice.shiftLeft[ui32](buf[0:4], 1)
    _ = slice.findSub[char]("hello", "ell")

    _ = declassify(secretSliceOps())
    return 0
}
`
	c := emitAllC(t, src)
	for _, want := range []string{
		"KARSIS_STD_slice_cstrLen",
		"karsis_slice_copy",
		"karsis_slice_shift_left",
		"karsis_slice_find_sub",
		"KARSIS_SB",
		"KARSIS_FP",
		"memcmp(",
		"TBD",
		"FBS",
		"SSW",
		"SEW",
	} {
		if !strings.Contains(c, want) {
			t.Errorf("slice emitted C missing %q", want)
		}
	}
}

func TestC17CovCallsCtorConvUserMethod(t *testing.T) {
	src := `package main
import atomic

struct Box {
    i32 val
    Box(i32 v) {
        this.val = v
    }
    i32 get() immut {
        return this.val
    }
    i32 doubleVal() immut {
        return this.get()
    }
}

i32 sumVar(i32 base, i32... rest) {
    if rest.len > 0 {
        return rest[0]
    }
    return base
}

secret ui64 secretHelper(secret ui64 x) {
    return x
}

int main() {
    Box b = Box(10)
    _ = b.get()
    _ = b.doubleVal()
    _ = Box(5).get()

    _ = sumVar(1)
    _ = sumVar(1, 2, 3)

    i32? optN = 7
    if optN != NIL {
        _ = i32(optN)
    }
    bitset[128] bsA = bitset[128](2)
    _ = bitset[128](bsA)
    atomic.Bool ab = atomic.Bool(true)
    _ = ab.load()
    ab.store(false)
    _ = ab.swap(true)

    _ = declassify(secretHelper(secret(ui64(3))))
    return 0
}
`
	c := emitAllC(t, src, testkit.Hardened())
	for _, want := range []string{
		"_CTOR(",
		"VARGS",
		"KARSIS_ATOMIC_BOOL",
		"KARSIS_SCRUB_STACK_AND_RESET()",
		"KARSIS_SCRUB_REGS()",
	} {
		if !strings.Contains(c, want) {
			t.Errorf("ctor/conv/method emitted C missing %q", want)
		}
	}
}

func TestC17CovCallsMetal(t *testing.T) {
	src := `package main
import metal

int main() {
    metal.irqDisable()
    bool prev = metal.irqSave()
    _ = metal.irqEnabled()
    metal.fence(metal.BarrierKind.FULL)
    metal.pause()
    _ = metal.cpuId()
    _ = metal.hwCpuId()
    metal.VirtAddr va = metal.VirtAddr(0x1000)
    metal.tlbFlushPage(va)
    metal.tlbFlushAsid(ui16(1))
    metal.tlbFlushAll()
    metal.PageFrame pf = metal.PageFrame(0x2000)
    metal.physZeroPage(pf)
    metal.irqRestore(prev)
    metal.irqEnable()
    metal.waitForInterrupt()
    metal.halt()
    return 0
}
`
	c := emitAllC(t, src, testkit.Metal())
	for _, want := range []string{
		"KARSIS_STD_metal_irqDisable()",
		"KARSIS_STD_metal_irqSave()",
		"KARSIS_STD_metal_irqEnabled()",
		"KARSIS_STD_metal_fence(",
		"KARSIS_STD_metal_pause()",
		"KARSIS_STD_metal_cpuId()",
		"KARSIS_STD_metal_hwCpuId()",
		"KARSIS_STD_metal_tlbFlushPage(",
		"KARSIS_STD_metal_tlbFlushAsid(",
		"KARSIS_STD_metal_tlbFlushAll()",
		"KARSIS_WIPE_BYTES(",
		"KARSIS_STD_metal_irqRestore(",
		"KARSIS_STD_metal_irqEnable()",
		"KARSIS_STD_metal_waitForInterrupt()",
		"KARSIS_STD_metal_halt()",
	} {
		if !strings.Contains(c, want) {
			t.Errorf("metal emitted C missing %q", want)
		}
	}
}
