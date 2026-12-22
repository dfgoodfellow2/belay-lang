# CLI

The verbs, the flag-ordering rule, the source-positional rule, and the refusal shapes.

This block is the **driver** block: `cmd/belay/main.go` and its per-verb files are the single entry point, parameterized on streams so tests exercise the real wiring. Diagnostics are structured JSON on stderr; exit codes are 0 (success), 1 (I/O or a failing test record), 2 (program error), 3 (a proof the gate cannot decide), 4 (a runtime failure in the gym) — distinct by design, so "unknown" is never reported as "proven" and "stopped" is never reported as "wrong".

## The verbs

`fmt`, `parse`, `check`, `proof`, `run`, `pin`, `serve`, `test`, `build`, `migrate`, `new`, `packs`, `verbs`, `refs`, `map`, `diagnostics`, `telemetry`, `secrets`, `help`. The dispatch is one `switch` in `run()`.

## Load-bearing facts

- **The flag-ordering rule (F4).** Go's flag package stops parsing at the first non-flag argument, so a `--`-flag written *after* the first source is silently dropped. The source-taking subcommands **refuse the mis-ordering honestly** — they print the dropped flag and the corrected invocation, exit 2 — instead of running a mis-read program. Flags come before the sources; `belay run prog.belay --events e.jsonl` is refused with the correction. The name-taking `new` is covered too: `belay new demoapp --seed` is refused with `corrected: belay new --seed demoapp` (exit 2) instead of silently dropping the seed.
- **`belay new` owns its schema and its seed.** `belay new <name>` emits the declared-table skeleton (`rows Notes` + the `foreign trusted go.sqlite … engine: go.sqlite` declaration), the manifest, README, agent cards, the zero-grant policy, ONE `.belay-audit` grant for the engine declaration the scaffold itself emitted (hashed from the emitted source — a drifted grant fails the scaffolder's own check), then generates the pin and checks its own output in-process. `--seed` appends the demo seed route: seed inserts as the app's own Belay source, run through the real identity/write path (demo values only, never a credential).
- **The source-positional rule (no stdin-wait).** A source-taking command names its sources explicitly; the argument `-` names standard input. Stdin is **never read implicitly**: an invocation with no source is refused with exit 2 rather than a silent wait on a terminal (`05ba1eb`). `fmt -w` requires at least one named file; `belay test` with no sources runs the default red-team corpus.
- **`belay test` = laws + corpus.** Laws-as-tests (bounded deterministic concrete sampling), contract claims, and the red-team corpus; structured JSON verdicts on stdout, exit 1 on any failure. A named-file run does not silently pull in the corpus.
- **`belay serve` is governed.** `--listen` requires a `.belay-policy` grant; loopback only in v1; sessions are per-process, in memory (restart = re-login). The program never receives a socket (D-NET).
- **`belay build` / `belay pin` / `belay refs` / `belay map` / `belay diagnostics`.** Build lowers to C and compiles with cc/gcc/clang (`-o out`); pin regenerates a runloop's committed replay record (`pin --update`); refs and diagnostics regenerate the two generated docs (see the gates block for the diagnostics-then-refs order); map regenerates the third — the ranked, door-seeded repo map (see the map block).

## The refusal shapes

Every rejection is local, cheap, and names the next move (A1): a structured diagnostic with a line/col, a code, and hints that form an explicit repair path — `E_TAINT` names source and sink, `E_TYPE` names the operator and the alternative (`+` vs `++`), the flag-ordering refusal prints the corrected command. A rejection that does not name the next move is a rejection an agent cannot use.

## House patterns

- **`run()` is the whole driver.** `run(args, stdin, stdout, stderr) int` is parameterized so tests call the real dispatch; add a verb by extending the `switch` and the `usage` string together (they drift otherwise).
- **The M32 shim dispatches first.** Before any CLI parsing, the foreign-filesystem sandbox argument re-execs the binary as a shim (`interp.ForeignSandboxArg`), so the long-lived interpreter never confines itself.
- **`secrets` is the human's.** The `secrets` verb is the one agents must never invoke — the standing rule is in the help text.
- **Stale-binary trap.** A `belay` on `PATH` shadows HEAD; verify against the repo-built binary before trusting a verdict (see discipline).

**Maintained by:** the lane that lands work in this area updates this block in the same commit (the REFERENCES-drift-pin rule).
