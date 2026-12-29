package ts_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestR3CloneValueDataView(t *testing.T) {
	rtPath := filepath.Join("runtime", "karsis_runtime.ts")
	raw, err := os.ReadFile(rtPath)
	if err != nil {
		t.Fatalf("read %s: %v", rtPath, err)
	}
	src := string(raw)
	want := "new DataView(v.buffer.slice(v.byteOffset, v.byteOffset + v.byteLength))"
	if !strings.Contains(src, want) {
		t.Fatalf("expected karsisCloneValue to clone DataView via %q", want)
	}

	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node not available in PATH")
	}

	// Execute the karsisCloneValue logic directly in Node (stripped of TS annotations)
	// to verify [[DataView]] slot preservation, byteOffset/byteLength slicing, and isolation.
	script := `
function karsisCloneValue(v) {
  if (Array.isArray(v)) {
    return v.map((x) => karsisCloneValue(x));
  }
  if (v instanceof DataView) {
    return new DataView(v.buffer.slice(v.byteOffset, v.byteOffset + v.byteLength));
  }
  if (ArrayBuffer.isView(v)) {
    return v.slice();
  }
  if (v !== null && typeof v === "object") {
    const out = Object.create(Object.getPrototypeOf(v));
    for (const k of Object.keys(v)) {
      out[k] = karsisCloneValue(v[k]);
    }
    return out;
  }
  return v;
}

const ab = new ArrayBuffer(8);
const full = new Uint8Array(ab);
full.set([10, 20, 30, 40, 50, 60, 70, 80]);
const dv = new DataView(ab, 2, 4);
const cloned = karsisCloneValue(dv);
if (!(cloned instanceof DataView)) {
  throw new Error("cloned value is not a DataView");
}
if (cloned.byteOffset !== 0 || cloned.byteLength !== 4) {
  throw new Error("unexpected slice: offset=" + cloned.byteOffset + " len=" + cloned.byteLength);
}
if (cloned.getUint8(0) !== 30 || cloned.getUint8(3) !== 60) {
  throw new Error("unexpected cloned bytes");
}
cloned.setUint8(0, 99);
if (dv.getUint8(0) !== 30) {
  throw new Error("mutating clone mutated original DataView");
}
`
	cmd := exec.Command("node", "-e", script)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("node DataView clone check failed: %v\n%s", err, string(out))
	}
}
