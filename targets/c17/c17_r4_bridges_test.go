package c17_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"karsis/targets/c17"
)

func TestC17R4BridgesFixes(t *testing.T) {
	dir := t.TempDir()
	rtDir := filepath.Join("runtime")

	driver := `#include <assert.h>
#include <errno.h>
#include <fcntl.h>
#include <pthread.h>
#include <stdarg.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <unistd.h>
#include <arpa/inet.h>
#include <sys/socket.h>

static int fail_setfl_once = 0;
static int fail_setfl_errno = EIO;
static int fail_getfl_once = 0;
static int fail_getfl_errno = EBADF;

static int test_fcntl(int fd, int cmd, ...) {
    if (cmd == F_GETFL && fail_getfl_once) {
        fail_getfl_once = 0;
        errno = fail_getfl_errno;
        return -1;
    }
    if (cmd == F_SETFL && fail_setfl_once) {
        fail_setfl_once = 0;
        errno = fail_setfl_errno;
        return -1;
    }
    va_list ap;
    va_start(ap, cmd);
    int arg = va_arg(ap, int);
    va_end(ap);
    return fcntl(fd, cmd, arg);
}

#include "karsis_runtime.h"
#include "karsis_runtime.c"
#define fcntl test_fcntl
#include "karsis_bridges.c"
#undef fcntl

static void test_nb_acquire_fcntl_failures(void) {
    KARSIS_NET_IP ip = KARSIS_STD_net_ipv4(127, 0, 0, 1);
    KARSIS_NET_SOCKADDR addr = KARSIS_ZERO_DECL;
    addr.ip = ip;
    addr.port = 0;

    KARSIS_OPT_TCP_LISTENER ln;
    int32_t err = 0;
    KARSIS_STD_net_tcpListen(&ln, &err, addr);
    assert(err == KARSIS_IO_ERR_OK && ln.valid);

    uint64_t lh = ln.value.handle;
    uint32_t idx = karsis_handle_idx(lh);
    int lfd = KARSIS_FD_TABLE[idx].fd;
    assert(lfd >= 0);

    /* Ensure initial state is clean. */
    assert(KARSIS_FD_TABLE[idx].nb_waiters == 0);
    assert(KARSIS_FD_TABLE[idx].orig_fl == -1);
    assert((fcntl(lfd, F_GETFL, 0) & O_NONBLOCK) == 0);

    /* 1. F_GETFL failure: must return -1, preserve errno, and not mutate slot. */
    fail_getfl_once = 1;
    fail_getfl_errno = EBADF;
    errno = 0;
    assert(karsis_fd_nb_acquire(lh) == -1);
    assert(errno == EBADF);
    assert(KARSIS_FD_TABLE[idx].nb_waiters == 0);
    assert(KARSIS_FD_TABLE[idx].orig_fl == -1);

    /* 2. F_SETFL failure: must return -1, preserve errno, and not mutate slot. */
    fail_setfl_once = 1;
    fail_setfl_errno = EPERM;
    errno = 0;
    assert(karsis_fd_nb_acquire(lh) == -1);
    assert(errno == EPERM);
    assert(KARSIS_FD_TABLE[idx].nb_waiters == 0);
    assert(KARSIS_FD_TABLE[idx].orig_fl == -1);

    /* 3. Caller (producer accept) propagates the failure via *out_err. */
    int p[2];
    assert(pipe(p) == 0);
    KARSIS_ENV_T env = KARSIS_ZERO_DECL;
    env.is_producer = 1;
    env.cancel_fd = p[0];
    KARSIS_ACTIVE_ENV = &env;

    fail_setfl_once = 1;
    fail_setfl_errno = EPERM;
    KARSIS_OPT_TCP_CONN conn;
    KARSIS_NET_SOCKADDR peer;
    err = KARSIS_IO_ERR_OK;
    KARSIS_STD_net_ln_accept(&conn, &peer, &err, &ln.value);
    KARSIS_ACTIVE_ENV = NULL;
    assert(!conn.valid);
    assert(err == karsis_errno_to_io(EPERM));
    assert(KARSIS_FD_TABLE[idx].nb_waiters == 0);
    assert(KARSIS_FD_TABLE[idx].orig_fl == -1);
    assert(KARSIS_FD_TABLE[idx].in_flight == 0);

    close(p[0]);
    close(p[1]);
    assert(KARSIS_STD_net_ln_close(&ln.value) == KARSIS_IO_ERR_OK);
}

typedef struct {
    KARSIS_NET_TCP_LISTENER *ln;
    volatile int started;
    int32_t err;
    int valid;
} blocking_accept_arg;

static void *blocking_accept_thread(void *p) {
    blocking_accept_arg *a = (blocking_accept_arg *)p;
    KARSIS_ACTIVE_ENV = NULL; /* non-producer blocking path */
    KARSIS_OPT_TCP_CONN conn;
    KARSIS_NET_SOCKADDR peer;
    __atomic_store_n(&a->started, 1, __ATOMIC_RELEASE);
    KARSIS_STD_net_ln_accept(&conn, &peer, &a->err, a->ln);
    a->valid = conn.valid;
    if (conn.valid) {
        KARSIS_FS_FILE tmp = { conn.value.handle };
        KARSIS_STD_fs_file_close(&tmp);
    }
    return NULL;
}

static void test_blocking_accept_retries_eagain(void) {
    KARSIS_NET_IP ip = KARSIS_STD_net_ipv4(127, 0, 0, 1);
    KARSIS_NET_SOCKADDR addr = KARSIS_ZERO_DECL;
    addr.ip = ip;
    addr.port = 0;

    KARSIS_OPT_TCP_LISTENER ln;
    int32_t err = 0;
    KARSIS_STD_net_tcpListen(&ln, &err, addr);
    assert(err == KARSIS_IO_ERR_OK && ln.valid);

    KARSIS_NET_SOCKADDR local;
    KARSIS_STD_net_ln_localAddr(&local, &err, &ln.value);
    assert(err == KARSIS_IO_ERR_OK && local.port > 0);

    /* Simulate a concurrent producer having set O_NONBLOCK on the listener fd. */
    uint32_t idx = karsis_handle_idx(ln.value.handle);
    int lfd = KARSIS_FD_TABLE[idx].fd;
    int orig_fl = fcntl(lfd, F_GETFL, 0);
    assert(orig_fl >= 0);
    assert(fcntl(lfd, F_SETFL, orig_fl | O_NONBLOCK) == 0);

    blocking_accept_arg a = { &ln.value, 0, -1, 0 };
    pthread_t th;
    assert(pthread_create(&th, NULL, blocking_accept_thread, &a) == 0);
    while (!__atomic_load_n(&a.started, __ATOMIC_ACQUIRE)) {
        usleep(1000);
    }
    /* Give accept() time to hit EAGAIN and enter poll(). */
    usleep(50000);

    /* Now connect a client; accept() must succeed instead of returning TIMED_OUT. */
    int cfd = socket(AF_INET, SOCK_STREAM, 0);
    assert(cfd >= 0);
    struct sockaddr_in sin;
    memset(&sin, 0, sizeof(sin));
    sin.sin_family = AF_INET;
    sin.sin_addr.s_addr = htonl(INADDR_LOOPBACK);
    sin.sin_port = htons((uint16_t)local.port);
    assert(connect(cfd, (struct sockaddr *)&sin, sizeof(sin)) == 0);

    pthread_join(th, NULL);
    close(cfd);
    assert(a.err == KARSIS_IO_ERR_OK);
    assert(a.valid == 1);

    assert(fcntl(lfd, F_SETFL, orig_fl) == 0);
    assert(KARSIS_STD_net_ln_close(&ln.value) == KARSIS_IO_ERR_OK);
}

int main(void) {
    test_nb_acquire_fcntl_failures();
    test_blocking_accept_retries_eagain();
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
	bin := filepath.Join(dir, "r4_bridges_test")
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
