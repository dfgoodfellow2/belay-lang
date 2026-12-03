/* foreign.c — the Belay C runtime's foreign harness unit (C1-2a-i).
 *
 * This is the third translation unit. Its reason to exist separately from
 * runtime.c is that the subprocess harness needs process control, pipes, and
 * isolation probes that the value runtime does not, and keeping them in their
 * own unit lets the harness grow without widening runtime.c's includes.
 *
 * C1-2a-i stages the unit and the declaration ABI (bel_foreign_decl and the
 * bel_rt_foreign_* entry points in belay_rt.h, with honest stubs in runtime.c).
 * The real bodies — fork/exec, the sandbox wrapper, the framing protocol, and
 * the preamble recording — are C1-2a-ii and land in this file. Leaving the unit
 * empty but present means the build door and the compiler command already have
 * the third TU, so that increment is a body edit, not a build-plumbing change.
 */
