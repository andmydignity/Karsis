package c17_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"karsis/targets/c17"
)

func TestC17R3BridgesFixes(t *testing.T) {
	dir := t.TempDir()
	rtDir := filepath.Join("runtime")

	driver := `#include <assert.h>
#include <errno.h>
#include <fcntl.h>
#include <pthread.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <unistd.h>

#include "karsis_runtime.h"
#include "karsis_runtime.c"
#include "karsis_bridges.c"

typedef struct {
    KARSIS_NET_TCP_LISTENER *ln;
    int cancel_fd;
    volatile int started;
    volatile int done;
    int32_t err;
} accept_arg;

static void *accept_thread(void *p) {
    accept_arg *a = (accept_arg *)p;
    KARSIS_ENV_T env = KARSIS_ZERO_DECL;
    env.is_producer = 1;
    env.cancel_fd = a->cancel_fd;
    KARSIS_ACTIVE_ENV = &env;

    KARSIS_OPT_TCP_CONN conn;
    KARSIS_NET_SOCKADDR peer;
    __atomic_store_n(&a->started, 1, __ATOMIC_RELEASE);
    KARSIS_STD_net_ln_accept(&conn, &peer, &a->err, a->ln);
    KARSIS_ACTIVE_ENV = NULL;
    __atomic_store_n(&a->done, 1, __ATOMIC_RELEASE);
    return NULL;
}

static void test_concurrent_accept_nonblock(void) {
    KARSIS_NET_IP ip = KARSIS_STD_net_ipv4(127, 0, 0, 1);
    KARSIS_NET_SOCKADDR addr = KARSIS_ZERO_DECL;
    addr.ip = ip;
    addr.port = 0;

    KARSIS_OPT_TCP_LISTENER ln;
    int32_t err = 0;
    KARSIS_STD_net_tcpListen(&ln, &err, addr);
    assert(err == KARSIS_IO_ERR_OK && ln.valid);

    uint32_t idx = karsis_handle_idx(ln.value.handle);
    int lfd = KARSIS_FD_TABLE[idx].fd;
    assert(lfd >= 0);

    /* Ensure listener starts in blocking mode. */
    int orig_fl = fcntl(lfd, F_GETFL, 0);
    assert(orig_fl >= 0 && !(orig_fl & O_NONBLOCK));

    int p1[2], p2[2];
    assert(pipe(p1) == 0 && pipe(p2) == 0);

    accept_arg a1 = { &ln.value, p1[0], 0, 0, 0 };
    accept_arg a2 = { &ln.value, p2[0], 0, 0, 0 };

    pthread_t t1, t2;
    assert(pthread_create(&t1, NULL, accept_thread, &a1) == 0);
    assert(pthread_create(&t2, NULL, accept_thread, &a2) == 0);

    while (!__atomic_load_n(&a1.started, __ATOMIC_ACQUIRE) ||
           !__atomic_load_n(&a2.started, __ATOMIC_ACQUIRE)) {
        usleep(1000);
    }
    /* Wait until both threads have entered karsis_fd_nb_acquire. */
    for (int i = 0; i < 1000; i++) {
        pthread_mutex_lock(&KARSIS_FD_MTX);
        uint32_t w = KARSIS_FD_TABLE[idx].nb_waiters;
        pthread_mutex_unlock(&KARSIS_FD_MTX);
        if (w == 2) break;
        usleep(1000);
    }
    pthread_mutex_lock(&KARSIS_FD_MTX);
    assert(KARSIS_FD_TABLE[idx].nb_waiters == 2);
    pthread_mutex_unlock(&KARSIS_FD_MTX);
    assert((fcntl(lfd, F_GETFL, 0) & O_NONBLOCK) != 0);

    /* Cancel thread 1 only; O_NONBLOCK must stay set while thread 2 is waiting. */
    char b = 1;
    assert(write(p1[1], &b, 1) == 1);
    pthread_join(t1, NULL);
    assert(a1.err == KARSIS_IO_ERR_IO_FAIL);

    pthread_mutex_lock(&KARSIS_FD_MTX);
    assert(KARSIS_FD_TABLE[idx].nb_waiters == 1);
    pthread_mutex_unlock(&KARSIS_FD_MTX);
    assert((fcntl(lfd, F_GETFL, 0) & O_NONBLOCK) != 0);

    /* Cancel thread 2; O_NONBLOCK must now be restored to cleared. */
    assert(write(p2[1], &b, 1) == 1);
    pthread_join(t2, NULL);
    assert(a2.err == KARSIS_IO_ERR_IO_FAIL);

    pthread_mutex_lock(&KARSIS_FD_MTX);
    assert(KARSIS_FD_TABLE[idx].nb_waiters == 0);
    pthread_mutex_unlock(&KARSIS_FD_MTX);
    assert((fcntl(lfd, F_GETFL, 0) & O_NONBLOCK) == 0);

    close(p1[0]); close(p1[1]);
    close(p2[0]); close(p2[1]);
    assert(KARSIS_STD_net_ln_close(&ln.value) == KARSIS_IO_ERR_OK);
}

static void test_readfile_errno_preserved(const char *dirpath) {
    KARSIS_IMVIEW_char path = { (const uint8_t *)dirpath, strlen(dirpath) };

    /* Path 1: read() error inside loop (buf.len > 0). */
    uint8_t buf[16];
    KARSIS_VIEW_ui8 v = { buf, sizeof(buf) };
    size_t n = 99;
    int32_t err = 0;
    KARSIS_STD_fs_readFile(&n, &err, path, v);
    assert(n == 0);
    assert(err == KARSIS_IO_ERR_IS_DIR);

    /* Path 2: probe read() error after loop (buf.len == 0). */
    KARSIS_VIEW_ui8 empty = { buf, 0 };
    n = 99;
    err = 0;
    KARSIS_STD_fs_readFile(&n, &err, path, empty);
    assert(n == 0);
    assert(err == KARSIS_IO_ERR_IS_DIR);
}

int main(int argc, char **argv) {
    assert(argc == 2);
    test_concurrent_accept_nonblock();
    test_readfile_errno_preserved(argv[1]);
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
	bin := filepath.Join(dir, "r3_bridges_test")
	cmd := exec.Command("clang", "-std=c17", "-D_GNU_SOURCE", "-Wall", "-Wextra", "-O2", "-pthread",
		"-I"+rtDir, driverPath, ctPath, "-o", bin)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("compile failed: %v\n%s", err, string(out))
	}
	run := exec.Command(bin, dir)
	if out, err := run.CombinedOutput(); err != nil {
		t.Fatalf("test binary failed: %v\n%s", err, string(out))
	}
}
