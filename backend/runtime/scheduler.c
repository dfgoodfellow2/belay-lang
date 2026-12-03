/* scheduler.c — CS-1: the compiled scheduler substrate (the runloop's C port,
 * part 1).
 *
 * This translation unit is the C counterpart of interp/sched.go's task table
 * and interp/loopinbox.go's live inbox. It is the substrate the runloop
 * lowering (CS-2) will emit against; it is deliberately NOT the lowering. No
 * derived dispatch table, no state thread, no stream reader, and no serve loop
 * live here. A program that names no runloop compiles and runs exactly as
 * before because nothing in the emitter calls these symbols yet.
 *
 * WHAT IS PORTED, AND FROM WHERE:
 *
 *   interp/sched.go taskState.owner        -> bel_task.owner (copied by spawn)
 *   interp/sched.go newTaskOwnedBy         -> bel_rt_sched_spawn_owned
 *   interp/sched.go withLoop               -> with_loop / restore_loop
 *   interp/sched.go childrenOf             -> bel_rt_sched_children_of
 *   interp/sched.go childrenSettled        -> bel_rt_sched_children_settled
 *   interp/sched.go settleChildren         -> bel_rt_sched_settle
 *   interp/sched.go runTask/in.enqueue     -> run_task / push_ready
 *   interp/loopinbox.go push/pop/popReady  -> bel_inbox_push/pop/pop_ready
 *   interp/loopinbox.go close              -> bel_inbox_close
 *   interp/runloopHandleEvent fuel reset   -> fuel_begin / fuel_end
 *
 * THE THREE INVARIANTS THAT MAKE IT A SUBSTRATE AND NOT A HANG:
 *
 *   1. Spawn does not preempt. It appends the id to the ready queue and
 *      returns. The body starts at the next step.
 *   2. A task stays in the table for the scheduler's lifetime. Its id is the
 *      table index + 1 and is never reused, so a handle cannot alias a later
 *      task. The table may realloc; ids are indices, never pointers.
 *   3. The settle is bounded. It pumps at most `budget` tasks, and an empty
 *      ready queue with live children is a deadlock. Both exits are the
 *      structured E_DEADLOCK (JSON on stderr, exit 4), never a spin.
 *
 * SINGLE-THREADED, DELIBERATELY. C2 §10 rules RC single-threaded and assigns
 * threads/atomics to the concurrency arc. The inbox's blocking pop therefore
 * parks the *loop* on the scheduler pump (IT-5 §3.2: a scheduler operation, not
 * a busy loop); a real OS-blocking wait belongs to the compiled serve harness
 * (CS-3), which can add it without changing the deterministic substrate here.
 */

#include "belay_rt.h"

#include <stdio.h>
#include <stdlib.h>
#include <string.h>

/* The task row is private to this TU; the header exposes only ids and the
 * owner/tag readers, so no other unit can reach into the table. */
typedef struct bel_task bel_task;

/* ------------------------------------------------------------------ */
/* The task table                                                     */
/* ------------------------------------------------------------------ */

struct bel_task {
    int64_t id;              /* 1-based; table index + 1, never reused */
    const char *name;        /* the spawned fn's name, for diagnostics */
    bel_task_body body;      /* the emitted named fn */
    void *ctx;               /* the already-evaluated arguments; caller-owned */
    int line, col;           /* the spawn site, for diagnostics */
    bel_task_status status;  /* running -> ok, or running -> crashed */
    int started;             /* the body has begun (parked tasks stay started) */
    int has_owner;           /* 0 for main/top-level spawns */
    bel_loop_id owner;       /* copied by value; name points at a literal */
};

struct bel_sched {
    bel_gym *gym;            /* borrowed; the fuel/steps fields live here */
    bel_task *tasks;         /* creation order; id = index + 1 */
    int ntasks, captasks;
    int64_t *ready;          /* FIFO of task ids */
    int nready, capready;
    int64_t current_id;      /* the task running, or 0 outside a body */
    int has_loop;            /* the dynamic owner tag (withLoop) */
    bel_loop_id loop;
};

bel_sched *bel_rt_sched_new(bel_gym *g) {
    bel_sched *s = calloc(1, sizeof *s);
    if (s == NULL) {
        return NULL;
    }
    s->gym = g;
    return s;
}

void bel_rt_sched_free(bel_sched *s) {
    if (s == NULL) {
        return;
    }
    free(s->tasks);
    free(s->ready);
    free(s);
}

/* grow_tasks doubles the table. A realloc move is harmless: every reference to
 * a task outside run_task is an id or a freshly resolved row. */
static int grow_tasks(bel_sched *s) {
    int cap = s->captasks ? s->captasks * 2 : 8;
    bel_task *next = realloc(s->tasks, (size_t)cap * sizeof *next);
    if (next == NULL) {
        return 0;
    }
    s->tasks = next;
    s->captasks = cap;
    return 1;
}

static int push_ready(bel_sched *s, int64_t id) {
    if (s->nready == s->capready) {
        int cap = s->capready ? s->capready * 2 : 8;
        int64_t *next = realloc(s->ready, (size_t)cap * sizeof *next);
        if (next == NULL) {
            return 0;
        }
        s->ready = next;
        s->capready = cap;
    }
    s->ready[s->nready++] = id;
    return 1;
}

/* next_ready removes the oldest ready id (FIFO). The compiled tier's pick is
 * creation order; there is no seeded draw on this tier. */
static int64_t next_ready(bel_sched *s) {
    int64_t id;
    if (s->nready == 0) {
        return 0;
    }
    id = s->ready[0];
    s->nready--;
    if (s->nready > 0) {
        memmove(s->ready, s->ready + 1, (size_t)s->nready * sizeof *s->ready);
    }
    return id;
}

int64_t bel_rt_sched_spawn_owned(bel_sched *s, const bel_loop_id *owner,
                                 const char *name, bel_task_body body,
                                 void *ctx, int line, int col) {
    bel_task *t;
    int64_t id;

    if (s == NULL || body == NULL) {
        return 0;
    }
    if (s->ntasks == s->captasks && !grow_tasks(s)) {
        bel_rt_die_at("E_RUNTIME", line, col,
                      "scheduler: cannot grow the task table");
    }
    t = &s->tasks[s->ntasks];
    memset(t, 0, sizeof *t);
    t->id = (int64_t)s->ntasks + 1;
    t->name = name != NULL ? name : "";
    t->body = body;
    t->ctx = ctx;
    t->line = line;
    t->col = col;
    t->status = BEL_TASK_RUNNING;
    if (owner != NULL) {
        /* Copy the tag, never the caller's pointer: a later mutation of the
         * caller's bel_loop_id cannot retag an attributed task. */
        t->has_owner = 1;
        t->owner = *owner;
    }
    s->ntasks++;
    id = t->id;
    if (!push_ready(s, id)) {
        bel_rt_die_at("E_RUNTIME", line, col,
                      "scheduler: cannot grow the ready queue");
    }
    return id;
}

int64_t bel_rt_sched_spawn(bel_sched *s, const char *name, bel_task_body body,
                           void *ctx, int line, int col) {
    if (s == NULL) {
        return 0;
    }
    return bel_rt_sched_spawn_owned(s, s->has_loop ? &s->loop : NULL, name,
                                    body, ctx, line, col);
}

void bel_rt_sched_with_loop(bel_sched *s, const bel_loop_id *loop,
                            bel_loop_mark *mark) {
    if (s == NULL || mark == NULL) {
        return;
    }
    mark->has_loop = s->has_loop;
    mark->loop = s->loop;
    if (loop != NULL) {
        s->has_loop = 1;
        s->loop = *loop;
    } else {
        s->has_loop = 0;
        memset(&s->loop, 0, sizeof s->loop);
    }
}

void bel_rt_sched_restore_loop(bel_sched *s, const bel_loop_mark *mark) {
    if (s == NULL || mark == NULL) {
        return;
    }
    s->has_loop = mark->has_loop;
    s->loop = mark->loop;
}

/* run_task executes one task to its outcome. The body may spawn, which can
 * realloc the table, so every access to the row after the body re-resolves the
 * index. The owner tag is installed for the body's duration: a spawn inside
 * the body therefore inherits the tag, which is the transitive attribution the
 * drain's join depends on (interp/sched.go runTask does the same). */
static void run_task(bel_sched *s, int64_t id) {
    bel_task saved;
    int prev_has_loop;
    bel_loop_id prev_loop;
    bel_task_result result;

    if (id < 1 || id > (int64_t)s->ntasks) {
        return;
    }
    saved = s->tasks[id - 1];
    s->tasks[id - 1].started = 1;

    s->current_id = id;
    prev_has_loop = s->has_loop;
    prev_loop = s->loop;
    s->has_loop = saved.has_owner;
    s->loop = saved.owner;

    result = saved.body(s->gym, s, saved.ctx);

    s->has_loop = prev_has_loop;
    s->loop = prev_loop;
    s->current_id = 0;

    /* Re-resolve: the body may have grown (and moved) the table. */
    if (id >= 1 && id <= (int64_t)s->ntasks) {
        bel_task *row = &s->tasks[id - 1];
        switch (result) {
        case BEL_TASK_DONE:
            row->status = BEL_TASK_OK;
            break;
        case BEL_TASK_PARKED:
            /* Still RUNNING and no longer ready: only an explicit wake can
             * unblock it. A settle that finds it live with nothing ready is
             * the deterministic deadlock. */
            break;
        case BEL_TASK_FAILED:
            row->status = BEL_TASK_CRASHED;
            break;
        }
    }
}

int64_t bel_rt_sched_step(bel_sched *s) {
    int64_t id;
    if (s == NULL) {
        return 0;
    }
    id = next_ready(s);
    if (id == 0) {
        return 0;
    }
    run_task(s, id);
    return id;
}

int bel_rt_sched_task_owner(bel_sched *s, int64_t id, bel_loop_id *out) {
    bel_task *t;
    if (s == NULL || id < 1 || id > (int64_t)s->ntasks) {
        return 0;
    }
    t = &s->tasks[id - 1];
    if (!t->has_owner) {
        return 0;
    }
    if (out != NULL) {
        *out = t->owner;
    }
    return 1;
}

int bel_rt_sched_task_status(bel_sched *s, int64_t id) {
    if (s == NULL || id < 1 || id > (int64_t)s->ntasks) {
        return -1;
    }
    return (int)s->tasks[id - 1].status;
}

/* loop_matches is the child-closure membership test. Loops are compared by
 * name (the partition key), exactly as interp/sched.go compares
 * taskState.owner.Name. A NULL loop owns nothing. */
static int loop_matches(const bel_task *t, const bel_loop_id *loop) {
    return loop != NULL && loop->name != NULL && t->has_owner &&
           t->owner.name != NULL && strcmp(t->owner.name, loop->name) == 0;
}

int bel_rt_sched_children_count(bel_sched *s, const bel_loop_id *loop) {
    int i, n = 0;
    if (s == NULL || loop == NULL) {
        return 0;
    }
    for (i = 0; i < s->ntasks; i++) {
        if (loop_matches(&s->tasks[i], loop)) {
            n++;
        }
    }
    return n;
}

int bel_rt_sched_children_of(bel_sched *s, const bel_loop_id *loop,
                             int64_t *ids, int cap) {
    int i, n = 0;
    if (s == NULL || loop == NULL) {
        return 0;
    }
    for (i = 0; i < s->ntasks; i++) {
        if (!loop_matches(&s->tasks[i], loop)) {
            continue;
        }
        if (ids != NULL && n < cap) {
            ids[n] = s->tasks[i].id;
        }
        n++;
    }
    return n;
}

int bel_rt_sched_children_settled(bel_sched *s, const bel_loop_id *loop) {
    int i;
    if (s == NULL || loop == NULL) {
        return 1;
    }
    for (i = 0; i < s->ntasks; i++) {
        if (loop_matches(&s->tasks[i], loop) &&
            s->tasks[i].status == BEL_TASK_RUNNING) {
            return 0;
        }
    }
    return 1;
}

/* settle pumps until children_settled. The budget counts scheduled tasks, not
 * fuel: a loop's shutdown must not consume the program's budget, and a settle
 * that cannot reach its done-predicate exits honestly instead of running
 * forever (IT-5 §3.3; interp/sched.go pumpUntilBudget). */
int bel_rt_sched_settle(bel_sched *s, const bel_loop_id *loop, int budget,
                        int line, int col) {
    char msg[320];
    const char *name;
    int i;

    if (s == NULL || loop == NULL) {
        return 0;
    }
    name = loop->name != NULL ? loop->name : "";
    for (i = 0; !bel_rt_sched_children_settled(s, loop); i++) {
        int64_t id;
        if (budget > 0 && i >= budget) {
            snprintf(msg, sizeof msg,
                     "deadlock: runloop `%s` children to settle exceeded its "
                     "settle budget of %d scheduled tasks",
                     name, budget);
            bel_rt_die_at("E_DEADLOCK", line, col, msg);
        }
        id = next_ready(s);
        if (id == 0) {
            snprintf(msg, sizeof msg,
                     "deadlock: runloop `%s` children are not settled and no "
                     "task can run",
                     name);
            bel_rt_die_at("E_DEADLOCK", line, col, msg);
        }
        run_task(s, id);
    }
    return 0;
}

/* ------------------------------------------------------------------ */
/* Per-handler fuel discipline                                        */
/* ------------------------------------------------------------------ */

void bel_rt_sched_fuel_begin(bel_sched *s, bel_fuel_mark *mark) {
    if (s == NULL || s->gym == NULL || mark == NULL) {
        return;
    }
    mark->fuel = s->gym->fuel;
    mark->steps = s->gym->steps;
    /* Zero the used count, keep the configured budget: the interpreter's
     * `in.steps = 0` with `in.fuel` intact (interp/runloop.go). */
    s->gym->steps = 0;
}

int64_t bel_rt_sched_fuel_end(bel_sched *s, const bel_fuel_mark *mark) {
    int64_t used;
    if (s == NULL || s->gym == NULL || mark == NULL) {
        return 0;
    }
    used = s->gym->steps;
    s->gym->fuel = mark->fuel;
    s->gym->steps = mark->steps;
    return used;
}

/* ------------------------------------------------------------------ */
/* The inbox (the LoopInbox port)                                     */
/* ------------------------------------------------------------------ */

struct bel_inbox {
    bel_loop_event *events; /* ring of `capacity` slots */
    int capacity;
    int head;   /* index of the oldest event */
    int count;  /* queued events, 0..capacity */
    int stopped; /* a popped Shutdown marker stopped admission */
    int closed;  /* close() was called */
};

bel_inbox *bel_inbox_new(int capacity) {
    bel_inbox *b;
    if (capacity < 0) {
        capacity = 0;
    }
    b = calloc(1, sizeof *b);
    if (b == NULL) {
        return NULL;
    }
    b->capacity = capacity;
    if (capacity > 0) {
        b->events = calloc((size_t)capacity, sizeof *b->events);
        if (b->events == NULL) {
            free(b);
            return NULL;
        }
    }
    return b;
}

void bel_inbox_free(bel_inbox *b) {
    if (b == NULL) {
        return;
    }
    free(b->events);
    free(b);
}

bel_admission bel_inbox_push(bel_inbox *b, bel_loop_event ev) {
    int tail;
    if (b == NULL) {
        return BEL_INBOX_STOPPED;
    }
    if (b->stopped || b->closed) {
        return BEL_INBOX_STOPPED;
    }
    if (b->count >= b->capacity) {
        return BEL_INBOX_FULL;
    }
    tail = (b->head + b->count) % b->capacity;
    b->events[tail] = ev;
    b->count++;
    return BEL_ADMITTED;
}

/* dequeue pops the oldest event. The Shutdown marker stops admission as it
 * leaves the queue (interp/loopinbox.go pop/popReady), so a producer that
 * raced the marker gets STOPPED rather than a silent enqueue. */
static bel_loop_event dequeue(bel_inbox *b) {
    bel_loop_event ev = b->events[b->head];
    b->head = (b->head + 1) % b->capacity;
    b->count--;
    if (ev.variant != NULL && strcmp(ev.variant, "Shutdown") == 0) {
        b->stopped = 1;
    }
    return ev;
}

bel_pop_status bel_inbox_pop(bel_inbox *b, bel_loop_event *out) {
    if (b == NULL) {
        return BEL_POP_CLOSED;
    }
    /* close() wins over queued work for the blocking path: the caller takes the
     * drain, which serves the remaining FIFO through pop_ready (the Go
     * LoopInbox.pop rule). */
    if (b->closed) {
        return BEL_POP_CLOSED;
    }
    if (b->count == 0) {
        return BEL_POP_EMPTY;
    }
    if (out != NULL) {
        *out = dequeue(b);
    } else {
        (void)dequeue(b);
    }
    return BEL_POP_EVENT;
}

bel_pop_status bel_inbox_pop_ready(bel_inbox *b, bel_loop_event *out) {
    if (b == NULL || b->count == 0) {
        return (b != NULL && b->closed) ? BEL_POP_CLOSED : BEL_POP_EMPTY;
    }
    if (out != NULL) {
        *out = dequeue(b);
    } else {
        (void)dequeue(b);
    }
    return BEL_POP_EVENT;
}

void bel_inbox_close(bel_inbox *b) {
    if (b == NULL) {
        return;
    }
    /* Idempotent: the harness's stop call and a queued Shutdown marker cannot
     * conflict. Admitted events stay for the drain. */
    b->closed = 1;
    b->stopped = 1;
}

int bel_inbox_closed(const bel_inbox *b) { return b != NULL && b->closed; }
int bel_inbox_stopped(const bel_inbox *b) { return b != NULL && b->stopped; }
int bel_inbox_len(const bel_inbox *b) { return b != NULL ? b->count : 0; }
int bel_inbox_capacity(const bel_inbox *b) { return b != NULL ? b->capacity : 0; }

/* The blocking pop as a scheduler operation. It is the single-threaded port of
 * LoopInbox.pop: instead of parking an OS thread on a condition variable, it
 * runs ready tasks (the pump that would satisfy a rendezvous) and retries. If
 * the queue is open and empty and nothing is ready, no program task can ever
 * push an event, so waiting is a deterministic deadlock, never a busy spin. */
bel_pop_status bel_inbox_pop_blocking(bel_sched *s, bel_inbox *b,
                                      bel_loop_event *out, int line, int col) {
    char msg[256];
    for (;;) {
        bel_pop_status st = bel_inbox_pop(b, out);
        if (st != BEL_POP_EMPTY) {
            return st;
        }
        if (bel_rt_sched_step(s) == 0) {
            snprintf(msg, sizeof msg,
                     "deadlock: the loop inbox is empty and no task can run "
                     "to produce an event");
            bel_rt_die_at("E_DEADLOCK", line, col, msg);
        }
    }
}
