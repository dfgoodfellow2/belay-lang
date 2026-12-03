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

/* ------------------------------------------------------------------ */
/* CS-2: the loop runner and the fold                                 */
/* ------------------------------------------------------------------ */

/* fold_result is interp.splitResult verbatim. The checker guarantees the
 * handler returns Result<state, E>, so anything else here is an internal
 * seam failure: fail closed rather than fold a value the type system did not
 * promise. */
int bel_rt_loop_fold_result(bel_gym *g, bel_val res, bel_val *state, int line,
                            int col) {
    char msg[256];
    (void)g;

    if (res.tag != BEL_ENUM || res.type_name == NULL ||
        strcmp(res.type_name, "Result") != 0) {
        bel_rt_die_at("E_RUNTIME", line, col,
                      "internal: runloop handler returned a value that is not "
                      "Result<state, E> (checker-guaranteed)");
    }
    if (res.case_name != NULL && strcmp(res.case_name, "ok") == 0) {
        if (res.nitems == 0 || res.items == NULL) {
            bel_rt_die_at("E_RUNTIME", line, col,
                          "internal: Result.ok carried no payload "
                          "(checker-guaranteed)");
        }
        if (state != NULL) {
            *state = res.items[0];
        }
        return 1;
    }
    if (res.case_name != NULL && strcmp(res.case_name, "err") == 0) {
        /* A terminal rejection: the folded state is unchanged and the loop
         * continues (IT-5 §6). */
        return 0;
    }
    snprintf(msg, sizeof msg,
             "internal: Result carried case `%s` (checker-guaranteed)",
             res.case_name != NULL ? res.case_name : "");
    bel_rt_die_at("E_RUNTIME", line, col, msg);
    return 0; /* unreachable; keeps the compiler honest */
}

static const bel_loop_dispatch_entry *loop_find_arm(const bel_runloop_spec *spec,
                                                    const char *variant) {
    int i;
    for (i = 0; i < spec->narms; i++) {
        if (spec->arms[i].variant != NULL && variant != NULL &&
            strcmp(spec->arms[i].variant, variant) == 0) {
            return &spec->arms[i];
        }
    }
    return NULL;
}

/* loop_dispatch is interp.runloopHandleEvent in C form. Order matters:
 *   fuel snapshot/zero -> per-event pure mint -> arm call ->
 *   fuel restore + used delta -> fold.
 * WHY there is no call-entry tick here: interp.invoke charges exactly one tick
 * per fn call, and the emitted handler fn opens with bel_enter at body start —
 * that bel_enter IS the one tick. The runner must not add a second, or every
 * compiled event charges one step more than the interpreter and the fuel
 * column diverges. The mint is inside the fuel window but charges nothing,
 * exactly principalForRole. */
static void loop_dispatch(bel_gym *g, bel_sched *sched,
                          const bel_runloop_spec *spec,
                          const bel_loop_trace_event *tev, bel_val *state,
                          bel_loop_event_record *rec) {
    const bel_loop_dispatch_entry *arm;
    bel_fuel_mark mark;
    bel_val res;
    bel_val *args;
    int nargs;
    int64_t used;

    arm = loop_find_arm(spec, tev->variant);
    if (arm == NULL || arm->arm_fn == NULL) {
        char msg[256];
        snprintf(msg, sizeof msg,
                 "internal: runloop `%s` has no arm for variant `%s` "
                 "(checker-guaranteed)",
                 spec->name != NULL ? spec->name : "",
                 tev->variant != NULL ? tev->variant : "");
        bel_rt_die_at("E_RUNTIME", spec->line, spec->col, msg);
    }

    rec->variant = tev->variant;
    rec->principal_role = arm->principal_role;

    bel_rt_sched_fuel_begin(sched, &mark);
    /* No call-entry tick: the emitted handler fn's own bel_enter at body start
     * is interp.invoke's single tick. Adding one here double-charges the event. */

    args = tev->payloads;
    nargs = tev->np;
    if (arm->principal_role != NULL) {
        /* The per-event proof is minted by the runtime, never the arm, so the
         * mint is uniform across every handler shape. It is prepended to the
         * payload array; the emitted arm reads payloads[0] as the leading
         * Principal, exactly runloopHandleEvent's arg order. */
        bel_val principal = bel_rt_principal_mint_event(g, arm->principal_role, 0);
        int i;
        args = malloc((size_t)(nargs + 1) * sizeof *args);
        if (args == NULL) {
            bel_rt_die_at("E_RUNTIME", spec->line, spec->col,
                          "runloop: cannot allocate the per-event argument list");
        }
        args[0] = principal;
        for (i = 0; i < nargs; i++) {
            args[i + 1] = tev->payloads[i];
        }
        nargs++;
    }

    res = arm->arm_fn(g, *state, args, nargs, spec->line, spec->col);
    used = bel_rt_sched_fuel_end(sched, &mark);
    if (args != tev->payloads) {
        free(args);
    }
    rec->fuel = used;
    /* splitResult runs after the fuel restore, exactly interp.runloopHandleEvent. */
    rec->ok = bel_rt_loop_fold_result(g, res, state, spec->line, spec->col);
}

bel_loop_outcome bel_rt_loop_run(bel_gym *g, const bel_runloop_spec *spec,
                                 const bel_loop_trace_event *events, int nevents,
                                 FILE *out) {
    bel_loop_outcome result;
    bel_sched *sched;
    bel_inbox *inbox;
    bel_loop_id loop;
    bel_loop_mark mark;
    bel_val state;
    FILE *dst;
    int capacity, i, nrecords, drained;

    memset(&result, 0, sizeof result);
    dst = out != NULL ? out : stdout;
    if (spec == NULL || spec->init == NULL) {
        bel_rt_die("E_RUNTIME", "runloop: a loop run needs a spec and an init");
    }
    sched = bel_rt_sched_new(g);
    if (sched == NULL) {
        bel_rt_die("E_RUNTIME", "runloop: cannot allocate the scheduler");
    }
    loop.name = spec->name;
    /* withLoop: every task a handler spawns — and every task those spawn —
     * carries the loop tag, which is the drain/settle join key. */
    bel_rt_sched_with_loop(sched, &loop, &mark);

    /* Init runs once, through the normal fn path: one call-entry tick, then the
     * emitted init wrapper's body ticks, all on the run budget (no reset). */
    bel_tick(g, spec->line, spec->col);
    state = spec->init(g, spec->line, spec->col);

    capacity = spec->capacity;
    if (capacity < nevents) {
        capacity = nevents;
    }
    if (capacity < 0) {
        capacity = 0;
    }
    inbox = bel_inbox_new(capacity);
    if (inbox == NULL) {
        bel_rt_die("E_RUNTIME", "runloop: cannot allocate the inbox");
    }
    if (nevents > 0) {
        result.events = calloc((size_t)nevents, sizeof *result.events);
        if (result.events == NULL) {
            bel_rt_die("E_RUNTIME",
                       "runloop: cannot allocate the per-event outcome records");
        }
    }

    /* Push the whole trace. capacity >= nevents makes every push admissible;
     * a refusal would break that invariant, so it is an internal fault. The
     * payload pointer carries the trace entry so the pop recovers np. */
    for (i = 0; i < nevents; i++) {
        bel_loop_event ev;
        ev.variant = events[i].variant;
        ev.payload = (void *)&events[i];
        if (bel_inbox_push(inbox, ev) != BEL_ADMITTED) {
            bel_rt_die_at("E_RUNTIME", spec->line, spec->col,
                          "runloop: the trace did not fit the inbox "
                          "(internal capacity invariant)");
        }
    }

    /* The dispatch loop. A Shutdown marker (or a closed inbox) ends the wait;
     * the drain phase follows. */
    nrecords = 0;
    for (;;) {
        bel_loop_event ev;
        const bel_loop_trace_event *tev;
        bel_pop_status st = bel_inbox_pop(inbox, &ev);
        if (st != BEL_POP_EVENT) {
            break;
        }
        if (ev.variant != NULL && strcmp(ev.variant, "Shutdown") == 0) {
            break;
        }
        tev = (const bel_loop_trace_event *)ev.payload;
        loop_dispatch(g, sched, spec, tev, &state, &result.events[nrecords]);
        nrecords++;
    }

    /* The bounded drain: events queued at Shutdown are dispatched FIFO; one
     * beyond at_most(drain) is fail-closed, never a silent drop. A repeated
     * Shutdown marker is skipped and not counted (interp.RunLoop). */
    drained = 0;
    for (;;) {
        bel_loop_event ev;
        const bel_loop_trace_event *tev;
        bel_pop_status st = bel_inbox_pop_ready(inbox, &ev);
        if (st != BEL_POP_EVENT) {
            break;
        }
        if (ev.variant != NULL && strcmp(ev.variant, "Shutdown") == 0) {
            continue;
        }
        if (drained >= spec->drain) {
            char msg[320];
            snprintf(msg, sizeof msg,
                     "runloop `%s`: the bounded drain exceeded `at_most(%d)` "
                     "(%d drained)",
                     spec->name != NULL ? spec->name : "", spec->drain, drained);
            bel_rt_die_at("E_DRAIN_EXCEEDED", spec->line, spec->col, msg);
        }
        drained++;
        tev = (const bel_loop_trace_event *)ev.payload;
        loop_dispatch(g, sched, spec, tev, &state, &result.events[nrecords]);
        nrecords++;
    }
    result.nevents = nrecords;
    result.drained = drained;

    /* The shared settle tail: children terminal, bounded by the declared
     * capacity (the in-flight work bound), then the settled accounting. */
    bel_rt_sched_settle(sched, &loop, spec->capacity, spec->line, spec->col);
    result.settled = bel_rt_sched_children_count(sched, &loop);

    /* Buffer first, print last. renderRunloopOutcome emits the header, events,
     * drain and settle counts only after every handler effect, so the compiled
     * tier must too — this is the output-parity hinge. */
    fprintf(dst, "runloop: %s\n", spec->name != NULL ? spec->name : "");
    for (i = 0; i < nrecords; i++) {
        const bel_loop_event_record *r = &result.events[i];
        const char *role =
            (r->principal_role != NULL && r->principal_role[0] != '\0')
                ? r->principal_role
                : "-";
        fprintf(dst, "event: %s %s fuel %lld principal %s\n",
                r->variant != NULL ? r->variant : "", r->ok ? "ok" : "err",
                (long long)r->fuel, role);
    }
    fprintf(dst, "drained: %d\n", result.drained);
    fprintf(dst, "settled: %d\n", result.settled);
    fflush(dst);

    bel_rt_sched_restore_loop(sched, &mark);
    bel_inbox_free(inbox);
    bel_rt_sched_free(sched);
    return result;
}
