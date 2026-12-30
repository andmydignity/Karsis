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
import std/math

fn main() i32 {
    f32 xf = 1.5
    f32 yf = 2.5
    f64 xd = 1.5
    f64 yd = 2.5

    _ = math.sqrt[f32](xf)
    _ = math.floor[f32](xf)
    _ = math.ceil[f32](xf)
    _ = math.round[f32](xf)
    _ = math.abs[f32](xf)
    _ = math.sin[f32](xf)
    _ = math.cos[f32](xf)
    _ = math.tan[f32](xf)
    _ = math.log[f32](xf)
    _ = math.exp[f32](xf)
    _ = math.pow[f32](xf, yf)
    _ = math.atan2[f32](xf, yf)
    _ = math.min[f32](xf, yf)
    _ = math.max[f32](xf, yf)
    _ = math.clamp[f32](xf, 0.0, 2.0)

    _ = math.sqrt[f64](xd)
    _ = math.floor[f64](xd)
    _ = math.ceil[f64](xd)
    _ = math.round[f64](xd)
    _ = math.abs[f64](xd)
    _ = math.sin[f64](xd)
    _ = math.cos[f64](xd)
    _ = math.tan[f64](xd)
    _ = math.log[f64](xd)
    _ = math.exp[f64](xd)
    _ = math.pow[f64](xd, yd)
    _ = math.atan2[f64](xd, yd)
    _ = math.min[f64](xd, yd)
    _ = math.max[f64](xd, yd)
    _ = math.clamp[f64](xd, 0.0, 2.0)

    _ = math.isNan[f64](xd)
    _ = math.isInf[f64](xd)
    _ = math.isFinite[f64](xd)

    i8 a8 = -1
    i16 a16 = -2
    i32 a32 = -3
    i64 a64 = -4
    u32 v32 = 5
    _ = math.abs[i8](a8)
    _ = math.abs[i16](a16)
    _ = math.abs[i32](a32)
    _ = math.abs[i64](a64)
    _ = math.abs[u32](v32)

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
import std/ct

fn runCt() secret u64 {
    secret u64 a = secret(u64(10))
    secret u64 b = secret(u64(20))
    secret u32 a32 = secret(u32(7))
    secret u32 b32 = secret(u32(3))
    secret bool cond = secret(true)

    _ = ct.and[u64](a, b)
    _ = ct.or[u64](a, b)
    _ = ct.xor[u64](a, b)
    _ = ct.wrapAdd[u64](a, b)
    _ = ct.wrapSub[u64](a, b)
    _ = ct.wrapMul[u64](a, b)
    _ = ct.not[u64](a)

    _ = ct.shl[u64](a, u8(2))
    _ = ct.shr[u64](a, u8(1))
    _ = ct.rotl[u64](a, u8(3))
    _ = ct.rotr[u64](a, u8(3))
    _ = ct.rotl[u32](a32, u8(2))
    _ = ct.rotr[u32](b32, u8(2))

    _ = ct.select[u64](cond, a, b)
    secret u64 p = a
    secret u64 q = b
    ct.cswap[u64](cond, &p, &q)

    [4](secret u8) bufA = [4](secret u8){secret(u8(1)), secret(u8(2)), secret(u8(3)), secret(u8(4))}
    [4](secret u8) bufB = [4](secret u8){secret(u8(1)), secret(u8(2)), secret(u8(3)), secret(u8(4))}
    [4](secret u8) dst = [4](secret u8){}
    [4]u8 pubDst = [4]u8{}

    _ = ct.eq[u8](bufA[0:4], bufB[0:4])
    _ = ct.isZero[u8](bufA[0:4])
    ct.wipe[u8](dst[0:4])
    ct.xorSlice[u8](dst[0:4], bufA[0:4], bufB[0:4])
    ct.selectSlice[u8](cond, dst[0:4], bufA[0:4], bufB[0:4])
    ct.declassifySlice[u8](pubDst[0:4], dst[0:4])

    _, _ = ct.addCarry[u64](a, b, cond)
    _, _ = ct.subBorrow[u64](a, b, cond)
    _, _ = ct.wideningMul[u64](a, b)
    _ = ct.trunc[u32, u64](a)

    _ = ct.maskToBitset[16, u32](a32)
    _ = ct.maskToBitset[48, u64](a)
    _ = ct.maskToBitset[64, u64](a)

    [8](secret u8) leBuf = [8](secret u8){}
    [8](secret u8) beBuf = [8](secret u8){}
    ct.toBytes[ct.Endian.LE, u64](leBuf[0:8], a)
    ct.toBytes[ct.Endian.BE, u64](beBuf[0:8], a)
    _ = ct.fromBytes[u64, ct.Endian.LE](leBuf[0:8])
    _ = ct.fromBytes[u64, ct.Endian.BE](beBuf[0:8])
    return secret(u64(0))
}

fn main() i32 {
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
import std/slice
import std/binary

fn secretSliceOps() secret u64 {
    secret u8 sx = secret(u8(1))
    secret u8 sy = secret(u8(2))
    slice.swap[secret u8](&sx, &sy)

    [4](secret u8) sbuf = [4](secret u8){}
    [4](secret u8) ssrc = [4](secret u8){}
    slice.fill[secret u8](sbuf[0:4], secret(u8(9)))
    slice.copy[secret u8](sbuf[0:4], ssrc[0:4])
    slice.shiftLeft[secret u8](sbuf[0:4], 1)
    return secret(u64(0))
}

fn main() i32 {
    _ = slice.cstrLen("hello")

    u32 x = 1
    u32 y = 2
    slice.swap[u32](&x, &y)

    [4]u32 buf = [4]u32{1, 2, 3, 4}
    [4]u32 src = [4]u32{4, 3, 2, 1}
    slice.fill[u32](buf[0:4], 7)
    slice.copy[u32](buf[0:4], src[0:4])
    _ = slice.eq[u32](buf[0:4], src[0:4])
    _ = slice.find[u32](buf[0:4], 3)

    [2]bitset[128] bsArr = [2]bitset[128]{bitset[128](0), bitset[128](1)}
    _ = slice.find[bitset[128]](bsArr[0:2], bitset[128](1))

    [8]u8 leBytes = [8]u8{}
    [8]u8 beBytes = [8]u8{}
    binary.toBytes[binary.Endian.LE, u64](leBytes[0:8], u64(42))
    binary.toBytes[binary.Endian.BE, u64](beBytes[0:8], u64(42))
    _ = binary.fromBytes[u64, binary.Endian.LE](leBytes[0:8])
    _ = binary.fromBytes[u64, binary.Endian.BE](beBytes[0:8])

    _ = slice.startsWith[char]("hello", "he")
    _ = slice.endsWith[char]("hello", "lo")
    slice.shiftLeft[u32](buf[0:4], 1)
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
import std/atomic

struct Box {
    i32 val
    Box(i32 v) {
        this.val = v
    }
    fn get() i32 immut {
        return this.val
    }
    fn doubleVal() i32 immut {
        return this.get()
    }
}

fn sumVar(i32 base, i32... rest) i32 {
    if rest.len > 0 {
        return rest[0]
    }
    return base
}

fn secretHelper(secret u64 x) secret u64 {
    return x
}

fn main() i32 {
    Box b = Box(10)
    _ = b.get()
    _ = b.doubleVal()
    _ = Box(5).get()

    _ = sumVar(1)
    _ = sumVar(1, 2, 3)

    i32? optN = 7
    if optN != nil {
        _ = i32(optN)
    }
    bitset[128] bsA = bitset[128](2)
    _ = bitset[128](bsA)
    atomic.Bool ab = atomic.Bool(true)
    _ = ab.load()
    ab.store(false)
    _ = ab.swap(true)

    _ = declassify(secretHelper(secret(u64(3))))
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
import std/metal

fn main() i32 {
    metal.irqDisable()
    bool prev = metal.irqSave()
    _ = metal.irqEnabled()
    metal.fence(metal.BarrierKind.FULL)
    metal.pause()
    _ = metal.cpuId()
    _ = metal.hwCpuId()
    metal.VirtAddr va = metal.VirtAddr(0x1000)
    metal.tlbFlushPage(va)
    metal.tlbFlushAsid(u16(1))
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
