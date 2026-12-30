package c17_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"karsis/targets/c17"
)

func TestC17R8RuntimeFixes(t *testing.T) {
	dir := t.TempDir()
	rtDir := filepath.Join("runtime")

	// Extract STREAM, HANDLE_READSTREAM, and PARSESTREAM templates and instantiate them
	// to test >= 12 concurrent readStream+parseStream chains (exceeding KARSIS_WS_DEFAULT_WORKERS=8).
	tmplBytes, err := os.ReadFile(filepath.Join(rtDir, "karsis_templates.c"))
	if err != nil {
		t.Fatalf("read karsis_templates.c: %v", err)
	}
	tmplSrc := string(tmplBytes)
	extractSection := func(name string) string {
		marker := "/* ===== " + name + " ===== */"
		idx := strings.Index(tmplSrc, marker)
		if idx < 0 {
			t.Fatalf("template section %q not found", name)
		}
		rest := tmplSrc[idx+len(marker):]
		if end := strings.Index(rest, "/* ====="); end >= 0 {
			return rest[:end]
		}
		return rest
	}

	rawCh := strings.NewReplacer(
		"{KEY}", "CH_RAW",
		"{NAME}", "TEST_RAW_CH",
		"{PKT}", "TEST_RAW_PKT",
	).Replace(extractSection("STREAM"))

	parsedCh := strings.NewReplacer(
		"{KEY}", "CH_PARSED",
		"{NAME}", "TEST_PARSED_CH",
		"{PKT}", "TEST_PARSED_PKT",
	).Replace(extractSection("STREAM"))

	handleRS := strings.NewReplacer(
		"{CH}", "TEST_RAW_CH",
		"{HANDLE}", "KARSIS_FS_FILE",
		"{CHUNK}", "TEST_RAW_CHUNK",
		"{UPPER}", "FS",
		"{PKG}", "fs",
		"{N}", "64",
		"{CLOSE}", "0",
	).Replace(extractSection("HANDLE_READSTREAM"))

	parseS := strings.NewReplacer(
		"{KEY}", "I64_64",
		"{VKEY}", "i64",
		"{N}", "64",
		"{OUT}", "TEST_PARSED_CH",
		"{IN}", "TEST_RAW_CH",
		"{PARSED}", "TEST_PARSED_VAL",
		"{PARSE}", "tok[tlen < 128 ? tlen : 127] = '\\0'; res.val = strtoll(tok, NULL, 10);",
	).Replace(extractSection("PARSESTREAM"))

	driver := `#define _GNU_SOURCE
#include <assert.h>
#include <dirent.h>
#include <errno.h>
#include <fcntl.h>
#include <poll.h>
#include <pthread.h>
#include <setjmp.h>
#include <signal.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/time.h>
#include <unistd.h>

#include "karsis_runtime.h"
#include "karsis_runtime.c"
#include "karsis_bridges.c"

typedef struct TEST_RAW_BYTES { uint8_t data[64]; } TEST_RAW_BYTES;
typedef struct TEST_RAW_CHUNK { TEST_RAW_BYTES data; size_t count; int32_t code; } TEST_RAW_CHUNK;
typedef struct TEST_RAW_PKT { TEST_RAW_CHUNK data[1]; } TEST_RAW_PKT;

typedef struct TEST_PARSED_VAL { int64_t val; int32_t err; int32_t ioErr; } TEST_PARSED_VAL;
typedef struct TEST_PARSED_PKT { TEST_PARSED_VAL data[1]; } TEST_PARSED_PKT;

` + rawCh + `
` + parsedCh + `
` + handleRS + `
` + parseS + `

static void test_concurrent_streams_no_starvation(void) {
    enum { N = 12 }; /* > KARSIS_WS_DEFAULT_WORKERS (8) */
    int pipes[N][2];
    TEST_PARSED_CH *streams[N];

    for (int i = 0; i < N; i++) {
        assert(pipe(pipes[i]) == 0);
        uint64_t h = 0;
        assert(karsis_fd_alloc(pipes[i][0], NULL, 0, 1, &h));
        KARSIS_FS_FILE f = { h };
        TEST_RAW_CH *raw = KARSIS_STD_fs_readStream_64(f);
        assert(raw != NULL);
        streams[i] = KARSIS_STD_io_parseStream_i64_64(raw, '\n');
        assert(streams[i] != NULL);
    }

    for (int i = 0; i < N; i++) {
        char msg[32];
        int len = snprintf(msg, sizeof(msg), "%d\n", 100 + i);
        assert(write(pipes[i][1], msg, (size_t)len) == len);
        close(pipes[i][1]);
    }

    for (int i = 0; i < N; i++) {
        TEST_PARSED_PKT pkt = {0};
        assert(TEST_PARSED_CH_recv(streams[i], &pkt) == 1u);
        assert(pkt.data[0].ioErr == KARSIS_IO_ERR_OK);
        assert(pkt.data[0].err == KARSIS_CONV_ERR_OK);
        assert(pkt.data[0].val == 100 + i);
        TEST_PARSED_CH_join(streams[i]);
    }
}

static void test_fmtfloat_large_buf(void) {
    char buf[1024];
    KARSIS_VIEW_char v = { (uint8_t *)buf, sizeof(buf) };
    size_t n = 0;
    int32_t err = KARSIS_CONV_ERR_OK;
    KARSIS_STD_conv_fmtFloat(&n, &err, 1.0, 200, v);
    assert(err == KARSIS_CONV_ERR_OK);
    assert(n == 202);
    assert(buf[0] == '1' && buf[1] == '.' && buf[201] == '0');

    /* Buffer > 640 bytes with > 640 byte formatted output (exact fit). */
    char exact[702];
    KARSIS_VIEW_char ve = { (uint8_t *)exact, sizeof(exact) };
    KARSIS_STD_conv_fmtFloat(&n, &err, 1.0, 250, ve);
    assert(err == KARSIS_CONV_ERR_OK);
    assert(n == 252);
    /* Exercise the malloc exact-size (> 640 byte output) path as well. */
    char big[702];
    KARSIS_VIEW_char vb = { (uint8_t *)big, 702 };
    KARSIS_STD_conv_fmtFloat(&n, &err, 1e300, 250, vb);
    assert(err == KARSIS_CONV_ERR_OK);
    assert(n == 552);
}

static void test_errno_ewouldblock(void) {
    assert(karsis_errno_to_io(EWOULDBLOCK) == 14);
}

static void reentrant_shutdown_task(void *arg) {
    (void)arg;
    karsis_ws_global_shutdown();
}

static void test_ws_reentrant_shutdown(void) {
    assert(karsis_ws_global_submit(reentrant_shutdown_task, NULL) == 1);
    karsis_ws_global_shutdown();
}

static volatile sig_atomic_t g_sig_hits = 0;
static void on_sigalrm(int sig) {
    (void)sig;
    g_sig_hits++;
}

static void test_sleep_producer_eintr_deadline(void) {
    struct sigaction sa, old_sa;
    memset(&sa, 0, sizeof(sa));
    sa.sa_handler = on_sigalrm;
    sigemptyset(&sa.sa_mask);
    assert(sigaction(SIGALRM, &sa, &old_sa) == 0);

    int cpipe[2];
    assert(pipe(cpipe) == 0);
    KARSIS_ENV_T env = {0};
    env.is_producer = 1;
    env.cancel_fd = cpipe[0];
    KARSIS_ENV_T *prev_env = KARSIS_ACTIVE_ENV;
    KARSIS_ACTIVE_ENV = &env;

    uint64_t t0 = KARSIS_STD_time_now();
    struct itimerval it;
    memset(&it, 0, sizeof(it));
    it.it_value.tv_usec = 2000;
    it.it_interval.tv_usec = 2000;
    assert(setitimer(ITIMER_REAL, &it, NULL) == 0);

    KARSIS_STD_time_sleep(25000000ULL); /* 25 ms */

    uint64_t elapsed = KARSIS_STD_time_now() - t0;
    memset(&it, 0, sizeof(it));
    setitimer(ITIMER_REAL, &it, NULL);
    sigaction(SIGALRM, &old_sa, NULL);
    KARSIS_ACTIVE_ENV = prev_env;
    close(cpipe[0]);
    close(cpipe[1]);

    assert(g_sig_hits >= 1);
    assert(elapsed < 200000000ULL); /* must finish well under 200 ms */
}

int main(void) {
    test_concurrent_streams_no_starvation();
    test_fmtfloat_large_buf();
    test_errno_ewouldblock();
    test_ws_reentrant_shutdown();
    test_sleep_producer_eintr_deadline();
    return 0;
}
`

	srcPath := filepath.Join(dir, "r8_test.c")
	binPath := filepath.Join(dir, "r8_test")
	if err := os.WriteFile(srcPath, []byte(driver), 0644); err != nil {
		t.Fatalf("write driver: %v", err)
	}
	ctName, ctSrc := c17.RuntimeCTForTarget("")
	ctPath := filepath.Join(dir, ctName)
	if err := os.WriteFile(ctPath, []byte(ctSrc), 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("cc", "-std=gnu17", "-Wall", "-Wextra", "-O2", "-I", rtDir, srcPath, ctPath, "-lpthread", "-lm", "-o", binPath)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("compile failed: %v\n%s", err, out)
	}
	run := exec.Command(binPath)
	if out, err := run.CombinedOutput(); err != nil {
		t.Fatalf("runtime test failed: %v\n%s", err, out)
	}
}
