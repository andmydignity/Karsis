package c17_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"karsis/targets/c17"
)

func TestChaseLevWorkStealingDeque(t *testing.T) {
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
#include <stdio.h>
#include "karsis_runtime.h"

static int executed = 0;

static void work(void *arg) {
    (void)arg;
    __atomic_fetch_add(&executed, 1, __ATOMIC_RELAXED);
}

int main(void) {
    /* Verify empty pop never underflows */
    KARSIS_WS_DEQUE empty;
    KARSIS_WS_TASK out;
    karsis_ws_init(&empty);
    assert(karsis_ws_pop(&empty, &out) == 0);
    assert(karsis_ws_steal(&empty, &out) == 0);

    /* Multi-threaded stress test: 3 thieves + owner push/pop/drain */
    const int TOTAL = 50000;
    KARSIS_WS_POOL pool;
    assert(karsis_ws_pool_start(&pool, 3) == 1);
    for (int i = 0; i < TOTAL; i++) {
        while (!karsis_ws_pool_submit(&pool, work, NULL)) {
            KARSIS_WS_TASK local;
            if (karsis_ws_pop(&pool.dq, &local)) {
                local.fn(local.arg);
            }
        }
        if (i % 3 == 0) {
            KARSIS_WS_TASK local;
            if (karsis_ws_pop(&pool.dq, &local)) {
                local.fn(local.arg);
            }
        }
    }
    karsis_ws_pool_drain_and_join(&pool);
    assert(__atomic_load_n(&executed, __ATOMIC_RELAXED) == TOTAL);
    return 0;
}
`)

	bin := filepath.Join(dir, "ws_test")
	cmd := exec.Command("gcc", "-std=gnu17", "-O2", "-pthread",
		"-DKARSIS_MAX_CPUS=4", "-DKARSIS_MAX_FDS=64",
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
		t.Fatalf("ws_test failed: %v\n%s", err, out)
	}
}
