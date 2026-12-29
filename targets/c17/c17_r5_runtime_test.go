package c17_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"karsis/targets/c17"
)

func TestC17R5RuntimeFixes(t *testing.T) {
	dir := t.TempDir()
	rtDir := filepath.Join("runtime")

	driver := `#include <assert.h>
#include <dirent.h>
#include <errno.h>
#include <fcntl.h>
#include <setjmp.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <unistd.h>

#include "karsis_runtime.h"
#include "karsis_runtime.c"
#include "karsis_bridges.c"

static void test_udp_null_buf_rejected(void) {
    KARSIS_NET_IP ip = KARSIS_STD_net_ipv4(127, 0, 0, 1);
    KARSIS_NET_SOCKADDR addr = KARSIS_ZERO_DECL;
    addr.ip = ip;
    addr.port = 0;

    KARSIS_OPT_UDP_SOCK sock;
    int32_t err = KARSIS_IO_ERR_OK;
    KARSIS_STD_net_udpBind(&sock, &err, addr);
    assert(err == KARSIS_IO_ERR_OK && sock.valid);

    uint32_t idx = karsis_handle_idx(sock.value.handle);

    size_t n = 123;
    KARSIS_NET_SOCKADDR peer;
    KARSIS_VIEW_ui8 bad_rx = { NULL, 64 };
    err = KARSIS_IO_ERR_OK;
    KARSIS_STD_net_udp_recvFrom(&n, &peer, &err, &sock.value, bad_rx);
    assert(err == KARSIS_IO_ERR_INVALID_ARG);
    assert(n == 0);
    assert(KARSIS_FD_TABLE[idx].in_flight == 0);

    n = 123;
    KARSIS_IMVIEW_ui8 bad_tx = { NULL, 64 };
    err = KARSIS_IO_ERR_OK;
    KARSIS_STD_net_udp_sendTo(&n, &err, &sock.value, bad_tx, addr);
    assert(err == KARSIS_IO_ERR_INVALID_ARG);
    assert(n == 0);
    assert(KARSIS_FD_TABLE[idx].in_flight == 0);

    assert(KARSIS_STD_net_udp_close(&sock.value) == KARSIS_IO_ERR_OK);
}

static void test_io_read_locked_eof_wipe(void) {
    int p[2];
    assert(pipe(p) == 0);
    close(p[1]); /* EOF immediately */
    int saved_stdin = dup(STDIN_FILENO);
    assert(saved_stdin >= 0);
    assert(dup2(p[0], STDIN_FILENO) >= 0);
    close(p[0]);

    uint8_t secret[16];
    memset(secret, 0xAA, sizeof(secret));
    size_t n = 99;
    int32_t err = KARSIS_IO_ERR_OK;
    karsis_io_read_locked(&n, &err, secret, sizeof(secret), 1);
    assert(n == 0);
    assert(err == KARSIS_IO_ERR_END_OF_FILE);
    for (size_t i = 0; i < sizeof(secret); i++) {
        assert(secret[i] == 0);
    }

    uint8_t plain[16];
    memset(plain, 0x5A, sizeof(plain));
    n = 99;
    err = KARSIS_IO_ERR_OK;
    karsis_io_read_locked(&n, &err, plain, sizeof(plain), 0);
    assert(n == 0);
    assert(err == KARSIS_IO_ERR_END_OF_FILE);
    for (size_t i = 0; i < sizeof(plain); i++) {
        assert(plain[i] == 0x5A);
    }

    assert(dup2(saved_stdin, STDIN_FILENO) >= 0);
    close(saved_stdin);
}

static void test_fault_unwind_restores_prev_env_and_mark(void) {
    uint8_t caller_buf[8];
    uint8_t prod_buf[8];
    memset(caller_buf, 0x11, sizeof(caller_buf));
    memset(prod_buf, 0x22, sizeof(prod_buf));

    KARSIS_CLEANUP_LIST = NULL;
    KARSIS_CLEANUP_NODE_T caller_node;
    KARSIS_CLEANUP_NODE_INIT_WIPE(&caller_node, caller_buf, sizeof(caller_buf));
    KARSIS_CLEANUP_PUSH(&caller_node);

    KARSIS_ENV_T outer = KARSIS_ZERO_DECL;
    outer.is_producer = 0;
    KARSIS_ACTIVE_ENV = &outer;

    KARSIS_ENV_T inner = KARSIS_ZERO_DECL;
    inner.is_producer = 1;
    inner.prev_env = &outer;
    inner.cleanup_mark = KARSIS_CLEANUP_LIST;
    KARSIS_ACTIVE_ENV = &inner;

    KARSIS_CLEANUP_NODE_T prod_node;
    KARSIS_CLEANUP_NODE_INIT_WIPE(&prod_node, prod_buf, sizeof(prod_buf));
    KARSIS_CLEANUP_PUSH(&prod_node);

    if (setjmp(inner.buf) == 0) {
        KARSIS_FAULT_UNWIND();
    }

    assert(KARSIS_ACTIVE_ENV == &outer);
    assert(KARSIS_CLEANUP_LIST == &caller_node);
    for (size_t i = 0; i < sizeof(prod_buf); i++) {
        assert(prod_buf[i] == 0);
    }
    for (size_t i = 0; i < sizeof(caller_buf); i++) {
        assert(caller_buf[i] == 0x11);
    }

    KARSIS_CLEANUP_ALL();
    for (size_t i = 0; i < sizeof(caller_buf); i++) {
        assert(caller_buf[i] == 0);
    }
    KARSIS_ACTIVE_ENV = NULL;
}

int main(void) {
    test_udp_null_buf_rejected();
    test_io_read_locked_eof_wipe();
    test_fault_unwind_restores_prev_env_and_mark();
    return 0;
}
`
	driverPath := filepath.Join(dir, "driver.c")
	if err := os.WriteFile(driverPath, []byte(driver), 0o644); err != nil {
		t.Fatal(err)
	}
	ctName, ctSrc := c17.RuntimeCTForTarget("")
	ctPath := filepath.Join(dir, ctName)
	if err := os.WriteFile(ctPath, []byte(ctSrc), 0o644); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(dir, "r5_runtime_test")
	cmd := exec.Command("clang", "-std=c17", "-D_GNU_SOURCE", "-Wall", "-Wextra", "-O2", "-pthread",
		"-I"+rtDir, driverPath, ctPath, "-o", bin)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("compile failed: %v\n%s", err, string(out))
	}
	run := exec.Command(bin)
	if out, err := run.CombinedOutput(); err != nil {
		t.Fatalf("test binary failed: %v\n%s", err, string(out))
	}
}
