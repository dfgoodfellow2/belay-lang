/* C2-3-ii fold harness.
 *
 * It is compiled as one translation unit with the EMITTED program: rename the
 * emitted entry so the harness owns main, include the generated C, then drive
 * the same per-transition function the parity fixture exercises. The caller
 * owns `state` (parameters are borrowed), so the harness issues the proven
 * drop itself: stash the old Desk's fields block with bel_rc_reuse, then the
 * next fn_step construction drains it.
 *
 * Fuel is raised after init: this measures a memory mechanism, and 10^6
 * transitions are far past the default program budget (100000 ticks). The
 * parity fixture keeps the default budget; only this benchmark raises it.
 */

#define main belay_program_main
#include "fold_program.c"
#undef main

#include <inttypes.h>
#include <stdio.h>
#include <stdlib.h>
#include <sys/resource.h>

int main(int argc, char **argv) {
    long n = 1000000;
    long i;
    bel_val state;
    bel_val next;
    const char *names[2];
    bel_val vals[2];
    struct rusage ru;

    if (argc > 1) {
        n = strtol(argv[1], NULL, 10);
    }

    bel_gym g;
    bel_gym_init(&g, INT64_C(1));
    g.fuel = INT64_C(0x7fffffffffffffff);

    names[0] = "open";
    names[1] = "served";
    vals[0] = bel_int(NULL, 0);
    vals[1] = bel_int(NULL, 0);
    state = bel_record(NULL, "Desk", names, vals, 2);

    for (i = 0; i < n; i++) {
        next = fn_step(&g, 4, 1, state);
        (void)bel_rc_reuse(state);
        state = next;
    }

    fputs("state: ", stdout);
    bel_render_value(stdout, state);
    fputc('\n', stdout);
    printf("stats allocs=%" PRIu64 " mallocs=%" PRIu64
           " stashes=%" PRIu64 " hits=%" PRIu64 "\n",
           bel_rc_stat_allocs(), bel_rc_stat_mallocs(),
           bel_rc_stat_stashes(), bel_rc_stat_reuse_hits());

    if (getrusage(RUSAGE_SELF, &ru) != 0) {
        fputs("harness: getrusage failed\n", stderr);
        return 1;
    }
    printf("maxrss_kb=%ld\n", ru.ru_maxrss);
    return 0;
}
