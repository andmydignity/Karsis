package c17_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"karsis/internal/testkit"
	"karsis/ir"
	"karsis/sema"
	"karsis/target"
	"karsis/targets/c17"
)

func TestR2BackendDirect(t *testing.T) {
	var b c17.Backend
	sp := b.Stdlib()
	if !sp.SupportsModule("io") || !sp.SupportsModule("fs") || !sp.SupportsModule("net") {
		t.Fatalf("expected stdlib provider to support io/fs/net")
	}
	if sp.SupportsModule("nonexistent_std_mod") {
		t.Fatalf("unexpected support for nonexistent module")
	}
	if arts := sp.BridgeArtifacts([]string{"io"}, target.EmitOptions{}); arts != nil {
		t.Fatalf("expected nil BridgeArtifacts, got %v", arts)
	}

	cd := b.CoreDefs()
	if got := cd.TypeName(nil); got != "void" {
		t.Fatalf("TypeName(nil) = %q, want void", got)
	}
	for _, ty := range []*sema.Type{
		sema.TI8, sema.TI16, sema.TI32, sema.TI64,
		sema.TUI8, sema.TUI16, sema.TUI32, sema.TUI64,
		sema.TSizeT, sema.TFloat, sema.TDouble, sema.TBool, sema.TChar,
		sema.MakePointer(sema.TI32, true),
		sema.MakeView(sema.TChar, true),
		sema.MakeArray(sema.TUI8, 8),
		sema.MakeNullable(sema.TI32),
		sema.MakeBitset(16, false),
	} {
		if got := cd.TypeName(ty); got == "" {
			t.Fatalf("TypeName(%s) returned empty string", ty.Canonical())
		}
	}

	if arts := cd.RuntimeArtifacts(target.EmitOptions{Mode: "exe"}); arts != nil {
		t.Fatalf("expected nil RuntimeArtifacts for exe mode, got %d", len(arts))
	}
	if arts := cd.RuntimeArtifacts(target.EmitOptions{Mode: "lib"}); len(arts) != 3 {
		t.Fatalf("expected 3 RuntimeArtifacts for lib mode, got %d", len(arts))
	}
	if arts := cd.RuntimeArtifacts(target.EmitOptions{Mode: "app"}); len(arts) != 3 {
		t.Fatalf("expected 3 RuntimeArtifacts for app mode, got %d", len(arts))
	}

	if _, err := b.EmitSingle(nil, target.EmitOptions{}); err == nil {
		t.Fatalf("expected error from EmitSingle(nil)")
	}
	if _, err := b.EmitSingle(&ir.Program{}, target.EmitOptions{}); err == nil {
		t.Fatalf("expected error from EmitSingle with nil Checked")
	}
	if _, err := b.EmitPackage(nil, target.EmitOptions{}); err == nil {
		t.Fatalf("expected error from EmitPackage(nil)")
	}

	if diags := b.Validate(&ir.Program{}, target.EmitOptions{Target: "mips64-linux-gnu"}); len(diags) == 0 {
		t.Fatalf("expected diagnostic for unsupported target triple")
	}
	for _, triple := range []string{"x86_64-linux-gnu", "aarch64-linux-gnu", "riscv64-elf"} {
		if diags := b.Validate(&ir.Program{}, target.EmitOptions{Target: triple}); len(diags) != 0 {
			t.Fatalf("unexpected diagnostic for %s: %v", triple, diags)
		}
	}
}

func TestR2IOAndFSReadStream(t *testing.T) {
	t.Run("fs_dir_file_ops_and_readstream", func(t *testing.T) {
		tmp := t.TempDir()
		workDir := filepath.Join(tmp, "work")
		if err := os.MkdirAll(workDir, 0o755); err != nil {
			t.Fatal(err)
		}
		filePath := filepath.Join(workDir, "nums.txt")
		renamedPath := filepath.Join(workDir, "nums2.txt")
		subDir := filepath.Join(workDir, "sub")

		src := `package main
import std/io
import std/fs
import std/os

fn main() {
    if os.argc() < 1 { os.exit(1) }

    err := fs.mkdir("` + filepath.ToSlash(subDir) + `")
    if err != io.Err.OK { os.exit(2) }

    [5]u8 data = [5]u8{104, 101, 108, 108, 111}
    err = fs.writeFile("` + filepath.ToSlash(filePath) + `", data[0:5])
    if err != io.Err.OK { os.exit(3) }

    err = fs.rename("` + filepath.ToSlash(filePath) + `", "` + filepath.ToSlash(renamedPath) + `")
    if err != io.Err.OK { os.exit(4) }

    fopt, oerr := fs.open("` + filepath.ToSlash(renamedPath) + `", fs.OpenMode.READ)
    if oerr != io.Err.OK || fopt == nil { os.exit(5) }
    f := fs.File(fopt)
    _, serr := f.stat()
    if serr != io.Err.OK {
        _ = f.close()
        os.exit(6)
    }
    pos, skerr := f.seek(0, fs.SeekOrigin.START)
    if skerr != io.Err.OK || pos != 0 {
        _ = f.close()
        os.exit(7)
    }
    _ = f.flush()

    // fs.readStream[8](f)
    rs := fs.readStream[8](f)
    i32 chunks = 0
    for pkt := range rs {
        _ = pkt
        if chunks < 100 {
            chunks++
        }
    }
    if chunks < 1 {
        os.exit(9)
    }

    // openDir + next + close
    dopt, derr := fs.openDir("` + filepath.ToSlash(workDir) + `")
    if derr != io.Err.OK || dopt == nil { os.exit(10) }
    d := fs.Dir(dopt)
    [64]char nameBuf = [64]char{'\0','\0','\0','\0','\0','\0','\0','\0','\0','\0','\0','\0','\0','\0','\0','\0','\0','\0','\0','\0','\0','\0','\0','\0','\0','\0','\0','\0','\0','\0','\0','\0','\0','\0','\0','\0','\0','\0','\0','\0','\0','\0','\0','\0','\0','\0','\0','\0','\0','\0','\0','\0','\0','\0','\0','\0','\0','\0','\0','\0','\0','\0','\0','\0'}
    i32 entries = 0
    for i32 i = 0; i < 16; i++ {
        nlen, _, nerr := d.next(nameBuf[0:64])
        if nerr == io.Err.END_OF_DIR {
            break
        }
        if nerr != io.Err.OK {
            _ = d.close()
            os.exit(11)
        }
        if nlen > 0 && entries < 100 {
            entries++
        }
    }
    _ = d.close()
    if entries < 2 { os.exit(12) }

    // os.randomBytes + os.chdir
    [8]u8 rbuf = [8]u8{0,0,0,0,0,0,0,0}
    err = os.randomBytes(rbuf[0:8])
    if err != io.Err.OK { os.exit(13) }
    err = os.chdir("` + filepath.ToSlash(subDir) + `")
    if err != io.Err.OK { os.exit(14) }

    _ = fs.remove("` + filepath.ToSlash(renamedPath) + `")
    _ = io.eprint("")
    _ = io.eprintln("")
    _ = io.flush()
    return
}
`
		_, stderr, code, sig := testkit.CompileAndRunC(t, src)
		if sig || code != 0 {
			t.Fatalf("fs/io/os test failed: code=%d sig=%v stderr=%q", code, sig, stderr)
		}
	})

	t.Run("io_readStream_emit", func(t *testing.T) {
		src := `package main
import std/io

fn main() {
    rs := io.readStream[8]()
    for pkt := range rs {
        _ = pkt
        break
    }
    return
}
`
		res := testkit.CheckOK(t, src)
		byPath := make(map[string]string)
		for _, f := range res.Artifacts.Files {
			byPath[f.RelPath] = f.Content
		}
		mainC := artifactContent(t, byPath, "main.c")
		if !strings.Contains(mainC, "KARSIS_STD_io_readStream_8") {
			t.Fatalf("expected KARSIS_STD_io_readStream_8 in main.c")
		}
	})
}

func TestR2NetLoopbackTCPUDP(t *testing.T) {
	t.Run("udp_and_ipv6", func(t *testing.T) {
		src := `package main
import std/io
import std/net
import std/os

fn main() {
    net.IpAddr lo = net.ipv4(127, 0, 0, 1)
    net.SocketAddr bindAddr = net.SocketAddr{lo, 0}

    s1Opt, e1 := net.udpBind(bindAddr)
    if e1 != io.Err.OK || s1Opt == nil { os.exit(1) }
    s1 := net.UdpSocket(s1Opt)

    [16]u8 v6bytes = [16]u8{0,0,0,0,0,0,0,0,0,0,0,0,0,0,0,1}
    _ = net.ipv6(v6bytes)

    _ = s1.close()
    return
}
`
		_, stderr, code, sig := testkit.CompileAndRunC(t, src)
		if sig || code != 0 {
			t.Fatalf("udp loopback test failed: code=%d sig=%v stderr=%q", code, sig, stderr)
		}
	})

	t.Run("tcp_loopback_and_readstream", func(t *testing.T) {
		src := `package main
import std/io
import std/net
import std/time
import std/os

fn main() {
    net.IpAddr lo = net.ipv4(127, 0, 0, 1)
    net.SocketAddr bindAddr = net.SocketAddr{lo, 0}

    lnOpt, lerr := net.tcpListen(bindAddr)
    if lerr != io.Err.OK || lnOpt == nil { os.exit(1) }
    ln := net.TcpListener(lnOpt)

    addr, aerr := ln.localAddr()
    if aerr != io.Err.OK {
        _ = ln.close()
        os.exit(2)
    }

    cOpt, cerr := net.tcpConnect(addr, time.from[time.SEC](5))
    if cerr != io.Err.OK || cOpt == nil {
        _ = ln.close()
        os.exit(3)
    }
    client := net.TcpConn(cOpt)

    sOpt, _, acerr := ln.accept()
    if acerr != io.Err.OK || sOpt == nil {
        _ = client.close()
        _ = ln.close()
        os.exit(4)
    }
    server := net.TcpConn(sOpt)

    _, perr := server.peerAddr()
    if perr != io.Err.OK {
        _ = server.close()
        _ = client.close()
        _ = ln.close()
        os.exit(5)
    }

    [4]u8 msg = [4]u8{112, 105, 110, 103}
    nw, werr := client.write(msg[0:4])
    if werr != io.Err.OK || nw != 4 {
        _ = server.close()
        _ = client.close()
        _ = ln.close()
        os.exit(6)
    }
    _ = client.shutdownWrite()

    [8]u8 rbuf = [8]u8{0,0,0,0,0,0,0,0}
    nr, rerr := server.read(rbuf[0:8])
    if rerr != io.Err.OK || nr != 4 || rbuf[0] != 112 || rbuf[3] != 103 {
        _ = server.close()
        _ = client.close()
        _ = ln.close()
        os.exit(7)
    }

    // Exercise net.readStream EOF after shutdownWrite
    rs := net.readStream[8](server)
    for pkt := range rs {
        _ = pkt
    }

    _ = server.close()
    _ = client.close()
    _ = ln.close()
    return
}
`
		_, stderr, code, sig := testkit.CompileAndRunC(t, src)
		if sig || code != 0 {
			t.Fatalf("tcp loopback test failed: code=%d sig=%v stderr=%q", code, sig, stderr)
		}
	})
}

func TestR2MetalEmit(t *testing.T) {
	src := `package main
import std/metal

fn main() {
    metal.fence(metal.BarrierKind.FULL)
    bool saved = metal.irqSave()
    _ = metal.irqEnabled()
    metal.irqDisable()
    metal.irqEnable()
    metal.irqRestore(saved)
    metal.pause()
    _ = metal.cpuId()
    _ = metal.hwCpuId()
    metal.tlbFlushAll()
    metal.tlbFlushAsid(1)
    metal.waitForInterrupt()
    return
}
`
	res := testkit.CheckOK(t, src, testkit.Metal())
	byPath := make(map[string]string)
	for _, f := range res.Artifacts.Files {
		byPath[f.RelPath] = f.Content
	}
	mainC := artifactContent(t, byPath, "main.c")
	for _, needle := range []string{
		"KARSIS_STD_metal_fence",
		"KARSIS_STD_metal_irqSave",
		"KARSIS_STD_metal_irqEnabled",
		"KARSIS_STD_metal_irqDisable",
		"KARSIS_STD_metal_irqEnable",
		"KARSIS_STD_metal_irqRestore",
		"KARSIS_STD_metal_pause",
		"KARSIS_STD_metal_cpuId",
		"KARSIS_STD_metal_hwCpuId",
		"KARSIS_STD_metal_tlbFlushAll",
		"KARSIS_STD_metal_tlbFlushAsid",
		"KARSIS_STD_metal_waitForInterrupt",
	} {
		if !strings.Contains(mainC, needle) {
			t.Fatalf("expected %q in metal main.c", needle)
		}
	}
}

func TestR2MetalFreestandingCompile(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping GCC freestanding compile in -short mode")
	}
	if _, err := exec.LookPath("gcc"); err != nil {
		t.Skip("gcc not available")
	}
	src := `package main
import std/metal

fn main() {
    metal.fence(metal.BarrierKind.FULL)
    bool saved = metal.irqSave()
    metal.irqDisable()
    metal.pause()
    _ = metal.cpuId()
    _ = metal.hwCpuId()
    metal.tlbFlushAll()
    metal.tlbFlushAsid(u16(1))
    metal.irqRestore(saved)
    return
}
`
	res := testkit.CheckOK(t, src, testkit.Metal())
	dir := t.TempDir()
	var cFiles []string
	for _, f := range res.Artifacts.Files {
		out := filepath.Join(dir, filepath.FromSlash(f.RelPath))
		if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(out, []byte(f.Content), 0o644); err != nil {
			t.Fatal(err)
		}
		if strings.HasSuffix(out, ".c") {
			cFiles = append(cFiles, out)
		}
	}
	args := []string{"-std=gnu17", "-DKARSIS_METAL", "-ffreestanding", "-Wall", "-Wextra", "-c", "-I" + dir}
	if runtime.GOARCH == "amd64" {
		args = append(args, "-mno-red-zone")
	}
	args = append(args, cFiles...)
	cmd := exec.Command("gcc", args...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("gcc -ffreestanding failed: %v\n%s", err, string(out))
	}
}

func TestR2SecretAndCTBranches(t *testing.T) {
	src := `package main
import std/ct
import std/os

fn secPair(secret u64 x) (secret u64 a, i32 b) {
    return {x, 7}
}

fn secReturn(secret u64 x, bool early) secret u64 {
    secret u64 tmp = x
    if early {
        return tmp
    }
    return tmp
}

fn main() {
    secret u64 u = 10
    secret u64 u2 = 20
    secret bool c3 = u < u2
    secret bool c4 = u > u2
    secret bool c5 = u <= u2
    secret bool c6 = u >= u2
    _ = c3
    _ = c4
    _ = c5
    _ = c6

    // multi-return discard of secret slot
    _, tag := secPair(u)
    if tag != 7 { os.exit(1) }

    // secret out-param + early return wipe
    res := secReturn(u, true)
    _ = res

    // ct.select
    secret u32 sel = ct.select(c3, secret(u32(1)), secret(u32(2)))
    _ = sel

    return
}
`
	res := testkit.CheckOK(t, src)
	byPath := make(map[string]string)
	for _, f := range res.Artifacts.Files {
		byPath[f.RelPath] = f.Content
	}
	if _, ok := byPath["secret.c"]; !ok {
		t.Fatalf("expected secret.c to be emitted")
	}
	secC := byPath["secret.c"]
	mainC := artifactContent(t, byPath, "main.c")
	if !strings.Contains(mainC, "KARSIS_CT_LT_U64") {
		t.Fatalf("expected CT comparison macro KARSIS_CT_LT_U64 in main.c")
	}
	if !strings.Contains(secC, "KARSIS_SCRUB_REGS") || !strings.Contains(secC, "KARSIS_NOIPA") {
		t.Fatalf("expected KARSIS_NOIPA and KARSIS_SCRUB_REGS in secret.c:\n%s", secC)
	}
}

func TestR2RangeSlotVecAndConstExpr(t *testing.T) {
	src := `package main
import std/os

enum NegEnum {
    LO = -2147483648,
    MID = 0,
    HI = 1
}

struct Pair[type T, usize N] {
    pub [N]T arr
    pub T? maybe
    pub bitset[8] bits
    pub i8 a8
    pub i16 a16
    pub i64 a64
    pub u8 v8
    pub u16 v16
    pub u32 v32
    pub u64 v64
    pub f32 vf32
    pub f64 vf64
    pub bool flag
    pub char ch

    Pair([N]T arr, T? maybe, bitset[8] bits, i8 a8, i16 a16, i64 a64, u8 v8, u16 v16, u32 v32, u64 v64, f32 vf32, f64 vf64, bool flag, char ch) {
        this.arr = arr
        this.maybe = maybe
        this.bits = bits
        this.a8 = a8
        this.a16 = a16
        this.a64 = a64
        this.v8 = v8
        this.v16 = v16
        this.v32 = v32
        this.v64 = v64
        this.vf32 = vf32
        this.vf64 = vf64
        this.flag = flag
        this.ch = ch
    }
}

const [3]i32 CARRAY = [3]i32{1, 2, 3}
const NegEnum CENUM = NegEnum.LO
const bool CBOOL = true
const f64 CFLOAT = 3.5

fn main() {
    // Ascending constant range
    i32 sum = 0
    for i := range 1..5 {
        if sum >= 0 && sum < 1000 && i >= 0 && i < 100 {
            sum += i
        }
    }
    if sum != 15 { os.exit(1) }

    // Descending constant range
    i32 dsum = 0
    for i := range 5..1 {
        if dsum >= 0 && dsum < 1000 && i >= 0 && i < 100 {
            dsum += i
        }
    }
    if dsum != 15 { os.exit(2) }

    // Dynamic range
    i32 lo = 2
    i32 hi = 4
    i32 rsum = 0
    for i := range lo..hi {
        if rsum >= 0 && rsum < 1000 && i >= 0 && i < 100 {
            rsum += i
        }
    }
    if rsum != 9 { os.exit(3) }

    // Constant array/enum/bool/double usage
    if CARRAY[0] + CARRAY[2] != 4 { os.exit(4) }
    if CENUM != NegEnum.LO { os.exit(5) }
    if !CBOOL { os.exit(6) }
    if CFLOAT < 3.0 { os.exit(7) }

    // Slot iteration
    s := slot[i32]{}
    _ = s.insert(10)
    _ = s.insert(20)
    i32 ssum = 0
    for _, v := range s {
        i32 tmp = v
        if ssum >= 0 && ssum < 1000 && tmp >= 0 && tmp < 1000 {
            ssum += tmp
        }
    }
    if ssum != 30 { os.exit(8) }

    // Vec iteration
    v := vec[i32]{}
    _ = v.push(3)
    _ = v.push(7)
    i32 vsum = 0
    for _, x := range v {
        i32 tmp = x
        if vsum >= 0 && vsum < 1000 && tmp >= 0 && tmp < 1000 {
            vsum += tmp
        }
    }
    if vsum != 10 { os.exit(9) }

    // Generic struct ctor instantiation
    i32 dummy = 5
    [2]i32 arr2 = [2]i32{1, 2}
    bitset[8] bs = bitset[8]{}
    Pair[i32, 2] p = Pair[i32, 2](arr2, dummy, bs, 1, 2, 3, 4, 5, 6, 7, 1.5, 2.5, true, 'a')
    if p.arr[0] != 1 || p.v64 != 7 || !p.flag { os.exit(10) }

    return
}
`
	_, stderr, code, sig := testkit.CompileAndRunC(t, src, testkit.Karex())
	if sig || code != 0 {
		t.Fatalf("range/slot/vec/const test failed: code=%d sig=%v stderr=%q", code, sig, stderr)
	}
}

func TestR2LibBoundaryAndPointerTags(t *testing.T) {
	t.Run("lib_boundary_checks_valid_and_invalid", func(t *testing.T) {
		files := map[string]string{
			"karsis.mod": "name = \"bnd\"\nkarsis = \"0.6\"\n",
			"main.krs": `package bnd
pub enum Code {
    MIN = -2147483648,
    OK = 0,
    ERR = 1
}

pub struct Msg {
    pub bool active
    pub Code code
}

pub fn checkMsg(Msg m) i32 {
    if m.active && m.code == Code.OK {
        return 1
    }
    return 0
}

pub fn checkEnum(Code c) i32 {
    if c == Code.MIN {
        return 42
    }
    return 0
}
`,
		}
		res := testkit.CheckMultiOK(t, files, testkit.Mode("lib"), testkit.LibName("bnd"))
		var allSrc strings.Builder
		for _, f := range res.Artifacts.Files {
			allSrc.WriteString(f.Content)
		}
		if !strings.Contains(allSrc.String(), "KARSIS_BOUNDARY_FAIL") {
			t.Fatalf("expected KARSIS_BOUNDARY_FAIL checks in lib output")
		}
		if !strings.Contains(allSrc.String(), "KARSIS_UNTAGGED_ADDR") {
			t.Fatalf("expected KARSIS_UNTAGGED_ADDR in lib output")
		}
	})
}
