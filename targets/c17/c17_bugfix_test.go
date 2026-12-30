package c17_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"karsis/internal/testkit"
	"karsis/targets/c17"
)

func TestC17SecretEarlyReturnPublicScalarScrubsRegs(t *testing.T) {
	src := `package main

fn earlyPub(secret u64 k) i32 {
    if declassify(k) == 0 {
        return 42
    }
    return 7
}

fn main() i32 {
    secret u64 k = 0
    return earlyPub(k) - 42
}
`
	res := testkit.CheckOK(t, src)
	var secretC string
	for _, f := range res.Artifacts.Files {
		if strings.Contains(f.RelPath, "secret") && strings.HasSuffix(f.RelPath, ".c") {
			secretC += f.Content
		}
	}
	if n := strings.Count(secretC, "KARSIS_SCRUB_REGS()"); n < 2 {
		t.Fatalf("expected KARSIS_SCRUB_REGS() on both early and final returns (got %d):\n%s", n, secretC)
	}
}

func TestC17WSGlobalShutdownNoDeadlock(t *testing.T) {
	dir := t.TempDir()
	mustWrite := func(name, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	mustWrite("karsis_runtime.h", c17.RuntimeHeader)
	mustWrite("karsis_runtime.c", c17.RuntimeSource)
	ctName, ctSrc := c17.RuntimeCTForTarget("")
	mustWrite(ctName, ctSrc)
	mustWrite("driver.c", `#include <assert.h>
#include "karsis_runtime.h"

static int ran = 0;
static int resubmit_ok = -1;

static void noop(void *arg) { (void)arg; }

static void reentrant_task(void *arg) {
    (void)arg;
    /* Calling global_submit from inside a running task during shutdown must not deadlock. */
    resubmit_ok = karsis_ws_global_submit(noop, NULL);
    __atomic_store_n(&ran, 1, __ATOMIC_RELEASE);
}

int main(void) {
    assert(karsis_ws_global_submit(reentrant_task, NULL) == 1);
    karsis_ws_global_shutdown();
    assert(__atomic_load_n(&ran, __ATOMIC_ACQUIRE) == 1);
    (void)resubmit_ok;
    return 0;
}
`)
	bin := filepath.Join(dir, "ws_shutdown_test")
	cmd := exec.Command("gcc", "-std=gnu17", "-O2", "-pthread",
		"-I"+dir,
		filepath.Join(dir, "driver.c"),
		filepath.Join(dir, "karsis_runtime.c"),
		filepath.Join(dir, ctName),
		"-o", bin,
	)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("gcc failed: %v\n%s", err, out)
	}
	if out, err := exec.Command(bin).CombinedOutput(); err != nil {
		t.Fatalf("ws_shutdown_test failed: %v\n%s", err, out)
	}
}
