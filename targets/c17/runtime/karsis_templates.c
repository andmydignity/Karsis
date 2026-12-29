/* ===== VEC ===== */
#ifndef KARSIS_DEF_{KEY}
#define KARSIS_DEF_{KEY}
typedef struct {NAME} { {ELEM} *data; size_t len; size_t cap; } {NAME};
static inline void {NAME}_free(void *p) { {NAME} *v = ({NAME} *)p; free(v->data); v->data = NULL; v->len = 0; v->cap = 0; }
static inline void {NAME}_reserve({NAME} *v, size_t n) {
    if (n <= v->cap) return;
    if (n > SIZE_MAX / sizeof({ELEM})) KARSIS_FAULT_UNWIND();
    {ELEM} *nd = ({ELEM} *)realloc(v->data, n * sizeof({ELEM}));
    if (!nd) KARSIS_FAULT_UNWIND();
    v->data = nd; v->cap = n;
}
static inline size_t {NAME}_push({NAME} *v, {ELEM} val) {
    if (v->len == v->cap) {
        if (v->cap > SIZE_MAX / 2u) KARSIS_FAULT_UNWIND();
        {NAME}_reserve(v, v->cap ? v->cap * 2u : 8u);
    }
    size_t idx = v->len++; v->data[idx] = val; return idx;
}
static inline {OPT} {NAME}_pop({NAME} *v) {
    if (v->len == 0) return ({OPT})KARSIS_ZERO_DECL;
    return ({OPT}){ .value = v->data[--v->len], .valid = 1u };
}
static inline {ELEM} {NAME}_get(const {NAME} *v, size_t idx) { if (idx >= v->len) KARSIS_FAULT_UNWIND(); return v->data[idx]; }
static inline {OPT} {NAME}_tryGet(const {NAME} *v, size_t idx) {
    if (idx >= v->len) return ({OPT})KARSIS_ZERO_DECL;
    return ({OPT}){ .value = v->data[idx], .valid = 1u };
}
static inline void {NAME}_set({NAME} *v, size_t idx, {ELEM} val) { if (idx >= v->len) KARSIS_FAULT_UNWIND(); v->data[idx] = val; }
#endif
/* ===== SLOT ===== */
#ifndef KARSIS_DEF_{KEY}
#define KARSIS_DEF_{KEY}
typedef struct {NAME}_ENTRY { {ELEM} val; uint32_t gen; uint8_t alive; } {NAME}_ENTRY;
typedef struct {NAME} { {NAME}_ENTRY *data; size_t cap; size_t live; uint64_t instance_id; } {NAME};
static inline void {NAME}_free(void *p) { {NAME} *s = ({NAME} *)p; free(s->data); s->data = NULL; s->cap = 0; s->live = 0; }
static inline KARSIS_SLOT_HANDLE {NAME}_insert({NAME} *s, {ELEM} val) {
    for (size_t i = 0; i < s->cap; i++) {
        if (!s->data[i].alive && s->data[i].gen < UINT32_MAX) {
            s->data[i].val = val; s->data[i].alive = 1; s->live++;
            return (KARSIS_SLOT_HANDLE){(uint32_t)i, s->data[i].gen, s->instance_id};
        }
    }
    size_t nc = s->cap ? s->cap * 2 : 8;
    if (s->cap > (size_t)UINT32_MAX / 2u) { if (s->cap >= (size_t)UINT32_MAX) KARSIS_FAULT_UNWIND(); nc = (size_t)UINT32_MAX; }
    if (nc > (size_t)UINT32_MAX || nc > SIZE_MAX / sizeof({NAME}_ENTRY)) KARSIS_FAULT_UNWIND();
    {NAME}_ENTRY *nd = ({NAME}_ENTRY *)realloc(s->data, nc * sizeof({NAME}_ENTRY));
    if (!nd) KARSIS_FAULT_UNWIND();
    for (size_t i = s->cap; i < nc; i++) { nd[i].alive = 0; nd[i].gen = 1; }
    size_t idx = s->cap; s->data = nd; s->cap = nc;
    s->data[idx].val = val; s->data[idx].alive = 1; s->live++;
    return (KARSIS_SLOT_HANDLE){(uint32_t)idx, s->data[idx].gen, s->instance_id};
}
static inline uint8_t {NAME}_contains(const {NAME} *s, KARSIS_SLOT_HANDLE h) {
    return (h.instance_id == s->instance_id && h.idx < s->cap && s->data[h.idx].alive && s->data[h.idx].gen == h.gen) ? 1u : 0u;
}
static inline {ELEM} {NAME}_get(const {NAME} *s, KARSIS_SLOT_HANDLE h) { if (!{NAME}_contains(s, h)) KARSIS_FAULT_UNWIND(); return s->data[h.idx].val; }
static inline {OPT} {NAME}_tryGet(const {NAME} *s, KARSIS_SLOT_HANDLE h) {
    if (!{NAME}_contains(s, h)) return ({OPT})KARSIS_ZERO_DECL;
    return ({OPT}){ .value = s->data[h.idx].val, .valid = 1u };
}
static inline void {NAME}_set({NAME} *s, KARSIS_SLOT_HANDLE h, {ELEM} val) { if (!{NAME}_contains(s, h)) KARSIS_FAULT_UNWIND(); s->data[h.idx].val = val; }
static inline uint8_t {NAME}_remove({NAME} *s, KARSIS_SLOT_HANDLE h) {
    if (!{NAME}_contains(s, h)) return 0u;
    s->data[h.idx].alive = 0; if (s->data[h.idx].gen < UINT32_MAX) s->data[h.idx].gen++; s->live--; return 1u;
}
static inline void {NAME}_clear({NAME} *s) {
    for (size_t i = 0; i < s->cap; i++) { if (s->data[i].alive) { s->data[i].alive = 0; if (s->data[i].gen < UINT32_MAX) s->data[i].gen++; } }
    s->live = 0;
}
#endif
/* ===== STREAM ===== */
#ifndef KARSIS_DEF_{KEY}
#define KARSIS_DEF_{KEY}
typedef struct {NAME} {
    pthread_mutex_t mtx; pthread_cond_t cond; pthread_t th;
    int cancel_pipe[2]; void (*upstream_wake)(void *); void *upstream_ctx;
    {PKT} slot;
    uint8_t has_item, write_closed, read_closed, fault_cancelled, started, joined, pooled, task_done;
} {NAME};
static inline void {NAME}_wake(void *p) {
    {NAME} *ch = ({NAME} *)p; if (!ch) return;
    pthread_mutex_lock(&ch->mtx);
    __atomic_store_n(&ch->read_closed, 1, __ATOMIC_RELEASE);
    pthread_cond_broadcast(&ch->cond);
    if (ch->cancel_pipe[1] >= 0) { uint8_t b = 1; (void)write(ch->cancel_pipe[1], &b, 1); }
    void (*uw)(void *) = ch->upstream_wake; void *uc = ch->upstream_ctx;
    if (uw) uw(uc);
    pthread_mutex_unlock(&ch->mtx);
}
static inline void {NAME}_send({NAME} *ch, {PKT} pkt) {
    pthread_mutex_lock(&ch->mtx);
    while (ch->has_item && !ch->read_closed) pthread_cond_wait(&ch->cond, &ch->mtx);
    if (!ch->read_closed) { ch->slot = pkt; ch->has_item = 1; pthread_cond_broadcast(&ch->cond); }
    pthread_mutex_unlock(&ch->mtx);
}
static inline uint8_t {NAME}_recv({NAME} *ch, {PKT} *out) {
    pthread_mutex_lock(&ch->mtx);
    while (!ch->has_item && !ch->write_closed && !ch->read_closed) pthread_cond_wait(&ch->cond, &ch->mtx);
    if (ch->has_item) { *out = ch->slot; ch->has_item = 0; pthread_cond_broadcast(&ch->cond); pthread_mutex_unlock(&ch->mtx); return 1u; }
    pthread_mutex_unlock(&ch->mtx); return 0u;
}
static inline void {NAME}_close_write({NAME} *ch) {
    pthread_mutex_lock(&ch->mtx); ch->write_closed = 1; pthread_cond_broadcast(&ch->cond); pthread_mutex_unlock(&ch->mtx);
}
static inline void {NAME}_task_finish({NAME} *ch) {
    pthread_mutex_lock(&ch->mtx); ch->task_done = 1; pthread_cond_broadcast(&ch->cond); pthread_mutex_unlock(&ch->mtx);
}
static inline void {NAME}_close_read({NAME} *ch) {
    {NAME}_wake(ch);
    pthread_mutex_lock(&ch->mtx);
    uint8_t do_join = (ch->started && !ch->joined);
    uint8_t is_pooled = ch->pooled;
    ch->joined = 1;
    if (do_join && is_pooled) { while (!ch->task_done) pthread_cond_wait(&ch->cond, &ch->mtx); }
    pthread_mutex_unlock(&ch->mtx);
    if (do_join && !is_pooled) pthread_join(ch->th, NULL);
}
static inline void {NAME}_join(void *p) {
    {NAME} *ch = ({NAME} *)p; if (!ch) return;
    {NAME}_close_read(ch);
    if (ch->cancel_pipe[0] >= 0) close(ch->cancel_pipe[0]);
    if (ch->cancel_pipe[1] >= 0) close(ch->cancel_pipe[1]);
    pthread_mutex_destroy(&ch->mtx); pthread_cond_destroy(&ch->cond); free(ch);
}
static inline void {NAME}_fault_join(void *p) {
    {NAME} *ch = ({NAME} *)p; if (!ch) return;
    pthread_mutex_lock(&ch->mtx); ch->fault_cancelled = 1; pthread_mutex_unlock(&ch->mtx);
    {NAME}_join(ch);
}
#endif
/* ===== IO_READSTREAM ===== */
static void *KARSIS_STD_io_readStream_{N}_TH(void *p) {
    {CH} *ch = ({CH} *)p;
    for (;;) {
        pthread_mutex_lock(&ch->mtx); uint8_t stop = ch->read_closed; pthread_mutex_unlock(&ch->mtx);
        if (stop) break;
        {CHUNK} c = {0};
        size_t pb = karsis_stdin_drain_pb(c.data.data, {N}u, 0);
        if (pb > 0) {
            c.count = pb; c.code = KARSIS_IO_ERR_OK;
            if (pb < {N}u) memset(c.data.data + pb, 0, {N}u - pb);
            {CH}_send(ch, (typeof(ch->slot)){{ c }}); continue;
        }
        struct pollfd pfds[2] = { { 0, POLLIN, 0 }, { ch->cancel_pipe[0], POLLIN, 0 } };
        int pr = poll(pfds, (ch->cancel_pipe[0] >= 0) ? 2 : 1, 50);
        if (pr == 0) continue;
        if (pr < 0) { if (errno == EINTR) continue; break; }
        if (ch->cancel_pipe[0] >= 0 && (pfds[1].revents & POLLIN)) break;
        ssize_t r; do { r = read(0, c.data.data, {N}u); } while (r < 0 && errno == EINTR);
        if (r > 0) {
            c.count = (size_t)r; c.code = KARSIS_IO_ERR_OK;
            if ((size_t)r < {N}u) memset(c.data.data + r, 0, {N}u - (size_t)r);
            {CH}_send(ch, (typeof(ch->slot)){{ c }});
        } else if (r == 0) { break; }
        else { c.code = KARSIS_IO_ERR_IO_FAIL; {CH}_send(ch, (typeof(ch->slot)){{ c }}); break; }
    }
    {CH}_close_write(ch); {CH}_task_finish(ch); return NULL;
}
static void KARSIS_STD_io_readStream_{N}_TASK(void *p) { (void)KARSIS_STD_io_readStream_{N}_TH(p); }
static inline {CH} *KARSIS_STD_io_readStream_{N}(void) {
    {CH} *ch = ({CH} *)calloc(1, sizeof({CH})); if (!ch) KARSIS_FAULT_UNWIND();
    pthread_mutex_init(&ch->mtx, NULL); pthread_cond_init(&ch->cond, NULL);
    ch->cancel_pipe[0] = -1; ch->cancel_pipe[1] = -1;
    if (pipe(ch->cancel_pipe) == 0) { fcntl(ch->cancel_pipe[0], F_SETFL, O_NONBLOCK); fcntl(ch->cancel_pipe[1], F_SETFL, O_NONBLOCK); }
    if (karsis_ws_global_submit(KARSIS_STD_io_readStream_{N}_TASK, ch)) { ch->pooled = 1; }
    else if (pthread_create(&ch->th, NULL, KARSIS_STD_io_readStream_{N}_TH, ch) != 0) { if (ch->cancel_pipe[0] >= 0) close(ch->cancel_pipe[0]); if (ch->cancel_pipe[1] >= 0) close(ch->cancel_pipe[1]); pthread_cond_destroy(&ch->cond); pthread_mutex_destroy(&ch->mtx); free(ch); KARSIS_FAULT_UNWIND(); }
    ch->started = 1; return ch;
}
/* ===== HANDLE_READSTREAM ===== */
typedef struct { {CH} *ch; {HANDLE} h; uint64_t orig_epoch; int fd; } KARSIS_{UPPER}_RS_ARGS_{N};
static void *KARSIS_STD_{PKG}_readStream_{N}_TH(void *p) {
    KARSIS_{UPPER}_RS_ARGS_{N} *a = (KARSIS_{UPPER}_RS_ARGS_{N} *)p;
    {CH} *ch = a->ch; {HANDLE} h = a->h; uint64_t orig_epoch = a->orig_epoch; int fd = a->fd; free(a);
    int close_on_err = 0;
    for (;;) {
        pthread_mutex_lock(&ch->mtx); uint8_t stop = ch->read_closed, fc = ch->fault_cancelled; pthread_mutex_unlock(&ch->mtx);
        if (stop) { if (fc) close_on_err = 1; break; }
        struct pollfd pfds[2] = { { fd, POLLIN, 0 }, { ch->cancel_pipe[0], POLLIN, 0 } };
        int pr = poll(pfds, (ch->cancel_pipe[0] >= 0) ? 2 : 1, 50);
        if (pr == 0) continue;
        if (pr < 0) { if (errno == EINTR) continue; break; }
        if (ch->cancel_pipe[0] >= 0 && (pfds[1].revents & POLLIN)) {
            pthread_mutex_lock(&ch->mtx); if (ch->fault_cancelled) close_on_err = 1; pthread_mutex_unlock(&ch->mtx); break;
        }
        {CHUNK} c = {0}; uint8_t tmp[{N}u];
        ssize_t r; do { r = read(fd, tmp, {N}u); } while (r < 0 && errno == EINTR);
        if (r > 0) { memcpy(c.data.data, tmp, (size_t)r); c.count = (size_t)r; c.code = KARSIS_IO_ERR_OK; {CH}_send(ch, (typeof(ch->slot)){{ c }}); }
        else if (r == 0) { break; }
        else { memset(&c, 0, sizeof(c)); c.code = karsis_errno_to_io(errno); {CH}_send(ch, (typeof(ch->slot)){{ c }}); close_on_err = 1; break; }
    }
    karsis_fd_release_stream(h.handle, orig_epoch, {CLOSE});
    {CH}_close_write(ch); {CH}_task_finish(ch); return NULL;
}
static void KARSIS_STD_{PKG}_readStream_{N}_TASK(void *p) { (void)KARSIS_STD_{PKG}_readStream_{N}_TH(p); }
static inline {CH} *KARSIS_STD_{PKG}_readStream_{N}({HANDLE} h) {
    {CH} *ch = ({CH} *)calloc(1, sizeof({CH})); if (!ch) KARSIS_FAULT_UNWIND();
    pthread_mutex_init(&ch->mtx, NULL); pthread_cond_init(&ch->cond, NULL);
    ch->cancel_pipe[0] = -1; ch->cancel_pipe[1] = -1;
    uint64_t orig_epoch = 0; int32_t acq_err = KARSIS_IO_ERR_OK; int raw_fd = -1;
    if (!karsis_fd_acquire_stream(h.handle, &orig_epoch, &acq_err, &raw_fd)) {
        {CHUNK} c = {0}; c.code = acq_err; {CH}_send(ch, (typeof(ch->slot)){{ c }}); {CH}_close_write(ch); return ch;
    }
    KARSIS_{UPPER}_RS_ARGS_{N} *a = (KARSIS_{UPPER}_RS_ARGS_{N} *)calloc(1, sizeof(KARSIS_{UPPER}_RS_ARGS_{N}));
    if (!a) { karsis_fd_release_stream(h.handle, orig_epoch, 1); pthread_cond_destroy(&ch->cond); pthread_mutex_destroy(&ch->mtx); free(ch); KARSIS_FAULT_UNWIND(); }
    if (pipe(ch->cancel_pipe) == 0) { fcntl(ch->cancel_pipe[0], F_SETFL, O_NONBLOCK); fcntl(ch->cancel_pipe[1], F_SETFL, O_NONBLOCK); }
    a->ch = ch; a->h = h; a->orig_epoch = orig_epoch; a->fd = raw_fd;
    if (karsis_ws_global_submit(KARSIS_STD_{PKG}_readStream_{N}_TASK, a)) { ch->pooled = 1; }
    else if (pthread_create(&ch->th, NULL, KARSIS_STD_{PKG}_readStream_{N}_TH, a) != 0) { karsis_fd_release_stream(h.handle, orig_epoch, 1); if (ch->cancel_pipe[0] >= 0) close(ch->cancel_pipe[0]); if (ch->cancel_pipe[1] >= 0) close(ch->cancel_pipe[1]); pthread_cond_destroy(&ch->cond); pthread_mutex_destroy(&ch->mtx); free(a); free(ch); KARSIS_FAULT_UNWIND(); }
    ch->started = 1; return ch;
}
/* ===== PARSESTREAM ===== */
typedef struct { {OUT} *out; {IN} *in; char delim; } KARSIS_PS_ARGS_{KEY};
static void *KARSIS_STD_io_parseStream_{VKEY}_{N}_TH(void *p) {
    KARSIS_PS_ARGS_{KEY} *a = (KARSIS_PS_ARGS_{KEY} *)p;
    {OUT} *out = a->out; {IN} *in = a->in; char delim = a->delim; free(a);
    char tok[128]; size_t tlen = 0; uint8_t overflow = 0; int saw_err = 0;
    typeof(in->slot) pkt = {0};
    while ({IN}_recv(in, &pkt)) {
        if (pkt.data[0].code != KARSIS_IO_ERR_OK) {
            {PARSED} res = {0}; res.ioErr = pkt.data[0].code;
            {OUT}_send(out, (typeof(out->slot)){{ res }}); saw_err = 1; break;
        }
        for (size_t i = 0; i < pkt.data[0].count; i++) {
            char c = (char)pkt.data[0].data.data[i];
            if (c == delim) {
                {PARSED} res = {0};
                if (overflow) { res.err = KARSIS_CONV_ERR_BUFFER_TOO_SMALL; overflow = 0; }
                else if (tlen == 0) { res.err = KARSIS_CONV_ERR_EMPTY; }
                else { {PARSE} }
                tlen = 0; {OUT}_send(out, (typeof(out->slot)){{ res }});
            } else if (!overflow) { if (tlen < 128) tok[tlen++] = c; else overflow = 1; }
        }
    }
    if (!saw_err && (tlen > 0 || overflow)) {
        {PARSED} res = {0};
        if (overflow) { res.err = KARSIS_CONV_ERR_BUFFER_TOO_SMALL; } else { {PARSE} }
        {OUT}_send(out, (typeof(out->slot)){{ res }});
    }
    pthread_mutex_lock(&out->mtx); out->upstream_wake = NULL; out->upstream_ctx = NULL; pthread_mutex_unlock(&out->mtx);
    {IN}_join(in); {OUT}_close_write(out); {OUT}_task_finish(out); return NULL;
}
static void KARSIS_STD_io_parseStream_{VKEY}_{N}_TASK(void *p) { (void)KARSIS_STD_io_parseStream_{VKEY}_{N}_TH(p); }
static inline {OUT} *KARSIS_STD_io_parseStream_{VKEY}_{N}({IN} *in, char delim) {
    {OUT} *out = ({OUT} *)calloc(1, sizeof({OUT}));
    KARSIS_PS_ARGS_{KEY} *a = (KARSIS_PS_ARGS_{KEY} *)calloc(1, sizeof(KARSIS_PS_ARGS_{KEY}));
    if (!out || !a) { free(a); free(out); {IN}_join(in); KARSIS_FAULT_UNWIND(); }
    pthread_mutex_init(&out->mtx, NULL); pthread_cond_init(&out->cond, NULL);
    out->cancel_pipe[0] = -1; out->cancel_pipe[1] = -1;
    if (pipe(out->cancel_pipe) == 0) { fcntl(out->cancel_pipe[0], F_SETFL, O_NONBLOCK); fcntl(out->cancel_pipe[1], F_SETFL, O_NONBLOCK); }
    a->out = out; a->in = in; a->delim = delim;
    out->upstream_wake = {IN}_wake; out->upstream_ctx = in;
    if (karsis_ws_global_submit(KARSIS_STD_io_parseStream_{VKEY}_{N}_TASK, a)) { out->pooled = 1; }
    else if (pthread_create(&out->th, NULL, KARSIS_STD_io_parseStream_{VKEY}_{N}_TH, a) != 0) {
        out->upstream_wake = NULL; out->upstream_ctx = NULL; {IN}_join(in);
        if (out->cancel_pipe[0] >= 0) close(out->cancel_pipe[0]);
        if (out->cancel_pipe[1] >= 0) close(out->cancel_pipe[1]);
        pthread_cond_destroy(&out->cond); pthread_mutex_destroy(&out->mtx);
        free(a); free(out); KARSIS_FAULT_UNWIND();
    }
    out->started = 1; return out;
}

