# Belay `.redteam` Consolidation Map
> Provenance: consolidated 2026-12-19 in the retired public-prep staging tree (`.redteam-retired/belay-public-prep-staging-2026-12-19/consolidation-map.md`, staging commit 1a07a88) from a read-only inventory of `~/Projects/.redteam/` (WD) and the repo `.redteam/` corpus; committed here per owner ruling — this is the SCRUB checklist `.github/workflows/wiki.yml` caveat (c) cites.

Generated read-only from two source trees. No source file was moved, edited, or deleted.

> **Scrub record (2026-12-19, the identity-scrub ruling — scrub the identity, keep the
> content):** the personal home/vault paths in this map are redacted with the re-filter
> recipe's own substitution forms (`/home/…/Obsidian → ~/vault-redacted`, `/home/…/ → ~/`);
> the inventories and verdicts are unchanged. The uncleared flag tokens are stamped
> `-CLEARED` on verified ground: every flagged REPO file carried forward is identity-clean
> per the scrub-gate scan over the full public surface (`.redteam/**`, `docs/**`,
> `README.md` — zero P1/P2/P3 hits outside this map); every flagged VAULT file is verified
> absent from the repo (never published); `belay-fit-hexainsight-2026-12-06.md` was
> restored 2026-12-18 with its personal paths already scrubbed (see its provenance
> header), so its PRIVATE-PATH premise no longer holds.

| Token | Meaning |
|---|---|
| `REPO` | Public teaching material; destination `Personal/belay/.redteam/` (committed, public 2026-12-20). |
| `VAULT` | Private working process; destination `~/vault-redacted/Brain/projects/belay/` (never committed). |
| `RETIRE` | Duplicate (loser), empty dir, or dead artifact — do not carry forward. |

**Ratification ruling used:** ratified/ FINAL design notes, findings, audits, and attack taxonomy → `REPO`; DRAFT / QUEUED / prep / verification / recon / halt / rule-compliance / commit-metadata records → `VAULT`; `versioning-public-launch.md` + `agent-targets-gap.md` are the sensitive gitignored pair → `VAULT`; wave fixtures → `REPO/fixtures/waves/` with `HAZARD` flag; exact duplicates lose to the canonical committed repo copy, but a strictly newer+superset working copy wins.

**Source inventories:**
- `~/Projects/.redteam/` — 66 root files + 522 files in subdirectories (`fixtures/`, `pass6..11/`, `public-launch/`, `wave5-prep/`); 588 files total.
- `~/Projects/Personal/belay/.redteam/` — 44 root files + 4 `dissent/` files + 111 `fixtures/` files; 159 files total.

**Flag legend:** `HAZARD` = planted secret / symlink outside fixture root / fake `/etc/passwd` / empty `.git` — must be hazard-checked before public commit. `SCRUB` = personal absolute path present; scrub before any public exposure. `PRIVATE-PATH` = personal path present but file is vault-bound (never published). `JUDGMENT-NEEDED` = unresolved conflict, see SUMMARY.

## SECTION A — source: `~/Projects/.redteam/` (root-level files, 66)

agent-targets-gap.md → VAULT → Sensitive gitignored pair (ruling) — private, never commit.
apsis-dogfood-experience-report.md → RETIRE → Byte-identical to committed repo copy — repo wins (canonical-committed); WD newer mtime only.
apsis-dogfood-lessons.md → VAULT → Apsis dogfood lessons — analysis/working process, no build commitments; not a ratified teaching note.
apsis-dogfood-spine-design.md → REPO → Working copy 2026-12-05 is newer + strict superset of repo 2026-12-03 copy — working wins, supersedes committed.
attack-taxonomy.md → REPO → FINAL (M35) attack scorecard — teaching material.
auth-pack-v1-design.md → REPO → Ratified design note — public teaching material.
c1-audit.md → REPO → FINAL audit (C1-4, extended C3-5) — public honesty/teaching corpus.
c1-identity-design.md → REPO → Ratified design note — public teaching material. → **SCRUB-CLEARED**
c2-memory-design.md → REPO → Ratified design note — public teaching material. → **SCRUB-CLEARED**
c3-serve-design.md → REPO → Ratified design note — public teaching material.
composite-keys-design.md → REPO → Ratified design note — public teaching material.
cycle-constructibility-probe.md → VAULT → Probe record (working process), not teaching material; no committed repo counterpart.
ergonomics-arc-design.md → REPO → Ratified design note — public teaching material. → **SCRUB-CLEARED**
findings-design-deepseek-v4-pro-wave2.md → REPO → Red-team findings — public honesty corpus.
findings-design-deepseek-v4-pro-wave3.md → RETIRE → Byte-identical to committed repo copy — repo wins (canonical-committed).
findings-design-deepseek-v4-pro-wave5.md → REPO → Red-team findings — public honesty corpus.
findings-design-deepseek-v4-pro.md → REPO → Red-team findings — public honesty corpus.
findings-impl-kimi-k2.7-code.md → REPO → Red-team findings — public honesty corpus. → **SCRUB-CLEARED**
findings-impl-kimi-k27-code-wave5.md → REPO → Red-team findings — public honesty corpus. → **SCRUB-CLEARED**
findings-security-deepseek-v41-flash-wave3.md → RETIRE → Byte-identical to committed repo copy — repo wins (canonical-committed).
findings-security-deepseek-v41-flash-wave5.md → REPO → Red-team findings — public honesty corpus. → **SCRUB-CLEARED**
findings-security-deepseek-v41-flash-wave5b.md → REPO → Red-team findings — public honesty corpus.
findings-security-grok-4.7.md → REPO → Distinct findings document (different lineage) colliding with committed repo filename — wants rename ruling. → **SCRUB-CLEARED**
findings-security-kimi-k3.1-pro-wave3.md → RETIRE → Byte-identical to committed repo copy — repo wins (canonical-committed).
findings-security-qwen38max-wave5.md → REPO → Red-team findings — public honesty corpus.
findings-spec-claude-haiku-5-5-wave2.md → REPO → Red-team findings — public honesty corpus.
findings-spec-glm-5.3-flash-wave3.md → RETIRE → Byte-identical to committed repo copy — repo wins (canonical-committed).
findings-spec-glm-5.3-flash-wave5.md → REPO → Red-team findings — public honesty corpus. → **SCRUB-CLEARED**
findings-spec-glm-5.3-flash.md → REPO → Distinct findings document (different lineage) colliding with committed repo filename — wants rename ruling. → **SCRUB-CLEARED**
findings-spec-glm-53flash-wave5.md → REPO → Red-team findings — public honesty corpus. → **SCRUB-CLEARED**
findings-spec-minimax-m3-wave3.md → RETIRE → Byte-identical to committed repo copy — repo wins (canonical-committed).
findings-spec-minimax-m3-wave5.md → REPO → Red-team findings — public honesty corpus. → **SCRUB-CLEARED**
findings-spec-minimax-m3.1-flash-wave2.md → REPO → Red-team findings — public honesty corpus. → **SCRUB-CLEARED**
findings-spec-minimax-m3.1-flash-wave3.md → RETIRE → Byte-identical to committed repo copy — repo wins (canonical-committed).
findings-spec-minimax-m3.1-flash.md → REPO → Red-team findings — public honesty corpus. → **SCRUB-CLEARED**
gate-harness-caching.md → VAULT → Status QUEUED, not ratified — working-process increment note, not teaching material.
halt-security-grok-4.7.md → VAULT → HALT record (working process), not findings; no committed repo counterpart.
identity-arc-design.md → REPO → Ratified design note — public teaching material. → **SCRUB-CLEARED**
it5-runloop-design.md → VAULT → Explicit DRAFT — NOT APPROVED; working process until lead+user ratify.
iteration-arc-design.md → REPO → Ratified design note — public teaching material. → **SCRUB-CLEARED**
memory-arc-design.md → REPO → Ratified design note — public teaching material. → **SCRUB-CLEARED**
mf-arc-design.md → REPO → Ratified design note — public teaching material. → **SCRUB-CLEARED**
net-capability-design.md → REPO → Ratified design note — public teaching material.
numeric-tier-design.md → REPO → Ratified design note — public teaching material.
pack-ecosystem-design.md → REPO → Ratified design note — public teaching material. → **SCRUB-CLEARED**
pack-ecosystem-redesign.md → REPO → Ratified/final design note — public teaching material. → **SCRUB-CLEARED**
pass6-prep.md → VAULT → Pass prep — working process, not teaching.
pass7-prep.md → VAULT → Pass prep — working process, not teaching.
report-tier-design.md → REPO → Ratified design note — public teaching material.
rule-compliance-2026-11-29-r2.md → VAULT → Rule-compliance record r2 — working process, not teaching.
rule-compliance-2026-11-30-r3.md → VAULT → Rule-compliance record r3 — working process, not teaching.
rule-compliance-2026-11-30-r4.md → VAULT → Rule-compliance record r4 — working process, not teaching.
rule-compliance-2026-12-01-r5.md → VAULT → Rule-compliance record r5 — working process, not teaching.
rule-compliance.md → VAULT → Rule-compliance record — working process, not teaching.
scaffolder-design.md → REPO → Ratified design note — public teaching material.
serialization-recon.md → VAULT → Read-only recon (working process), not teaching material.
time-followon-design.md → REPO → Ratified design note — public teaching material. → **SCRUB-CLEARED**
trace-pin-design.md → REPO → Ratified design note — public teaching material. → **SCRUB-CLEARED**
transport-arc-design.md → REPO → Ratified design note — public teaching material. → **SCRUB-CLEARED**
trust-arc-design.md → REPO → Ratified design note — public teaching material. → **SCRUB-CLEARED**
typed-foreigns-design.md → REPO → Ratified design note — public teaching material.
typed-keys-design-note.md → VAULT → Explicit DRAFT — NOT APPROVED; working process until ratified.
versioning-public-launch.md → VAULT → Sensitive gitignored pair (ruling) — private, never commit.
wave2-relaunch.md → VAULT → Wave2 relaunch — working process, not teaching.
wave2-verification.md → VAULT → Wave2 verification — working process, not teaching.
wave5-prep.md → VAULT → Wave5 prep — working process, not teaching.

## SECTION B — source: `~/Projects/.redteam/fixtures/` (whole subtree)

Destination for all retained entries: `REPO/fixtures/waves/`. **Every retained entry carries `HAZARD`** (wave fixtures are deliberately hostile: planted outside-secrets, symlinks, fake `/etc/passwd`); hazard-check each before the public commit. Sub-directories are grouped; empty directories and empty `.git/` directories are `RETIRE`.

fixtures/bv_wrap_false_proof.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/d00_probe.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/d01_flagship_example_slice.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/d02_check_false_claim.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/d03_field_claim_crash.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/d04_taint_concat.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/d05_unknown_condition.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/d06_unknown_requires.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/d07_fsm.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/div_crash_proven.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/fieldclaim_gt_law.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/foreign-demo → REPO/fixtures/waves/ → Wave fixture payload — public teaching corpus. → **HAZARD:large-compiled-binary — retire candidate, rebuild from source**
fixtures/foreign_fd_escape.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/grok47_dispatch_false_law.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/grok47_field_overflow.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/grok47_field_overflow2.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/grok47_get_trojan_read.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/grok47_gym_escape.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/grok47_gym_traversal.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/grok47_impl_authority.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/grok47_proof_overflow.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/grok47_proof_overflow_run.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**

### fixtures/grok47_readabs/ (1 file entries)
fixtures/grok47_readabs/main.go → REPO/fixtures/waves/ → Fixture harness source — teaching corpus. → **HAZARD**
fixtures/grok47_readabs_bin → REPO/fixtures/waves/ → Wave fixture payload — public teaching corpus. → **HAZARD:large-compiled-binary — retire candidate, rebuild from source**
fixtures/grok47_seam_fs.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/grok47_seam_net.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/grok47_seam_trusted.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/grok47_taint_comprehension.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/grok47_taint_concat.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/grok47_taint_fs_roundtrip.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/grok47_taint_fs_run.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/grok47_taint_interp_record.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/grok47_taint_interp_run.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/grok47_taint_len_run.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/grok47_taint_recv_field.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/grok47_taint_recv_method.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/grok47_trusted_selfdeclare.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/grok47_unknown_annotation.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/grok47_untrusted_control.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/grok47_update_crossfield.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/grok47_update_crossfield_c → REPO/fixtures/waves/ → Wave fixture payload — public teaching corpus. → **HAZARD**

### fixtures/harness/ (3 file entries)
fixtures/harness/go.mod → REPO/fixtures/waves/ → Fixture harness source — teaching corpus. → **HAZARD**
fixtures/harness/harness_test.go → REPO/fixtures/waves/ → Fixture harness source — teaching corpus. → **HAZARD**
fixtures/harness/main.go → REPO/fixtures/waves/ → Fixture harness source — teaching corpus. → **HAZARD**
fixtures/legacy.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/narrow_out → REPO/fixtures/waves/ → Wave fixture payload — public teaching corpus. → **HAZARD**
fixtures/pick.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/scratch.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/spec_bool_lit.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/spec_cite_sort.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/spec_dbrow_field.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/spec_fn_typo.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/spec_iface_typo.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/spec_inrange_order.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/spec_migrate_in.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/spec_narrow_delete.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/spec_net_demo.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/spec_opaque_named.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/spec_staleprobe.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/spec_term_assoc.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/spec_verb_zero.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/trusted_unaudited.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**

### fixtures/w2-03/ (52 file entries)
fixtures/w2-03/b1_vacuous_div.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w2-03/b2_len_nonneg.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w2-03/b3_zero_partition.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w2-03/b9_div_fidelity.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w2-03/c1_dbread_write.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w2-03/c2_union_cap.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w2-03/c5_enum_cap.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w2-03/d1_subject_sort.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w2-03/d2_composite_partition.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w2-03/f1_bin → REPO/fixtures/waves/ → Wave fixture payload — public teaching corpus. → **HAZARD**
fixtures/w2-03/f1_sibling_update.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w2-03/f1b_false_proof_propagation.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w2-03/f1c2_runtime_guard.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w2-03/f1c_construct_claim.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w2-03/f2_len_claim.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w2-03/f3_div_claim.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w2-03/f4_len_update.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w2-03/g1_fs_traversal.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w2-03/g6_fs_write_taint.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w2-03/g7_audit_taint.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w2-03/m1_shadow_split.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w2-03/m2_shadow_split.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w2-03/m3_base_tainted_arg.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w2-03/p0_m25.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w2-03/t10_bin → REPO/fixtures/waves/ → Wave fixture payload — public teaching corpus. → **HAZARD**
fixtures/w2-03/t10_legacy_cap.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w2-03/t11_legacy_audit.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w2-03/t1_interp.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w2-03/t2_comp_join.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w2-03/t3_update_tainted_recv.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w2-03/t4_taint_field_update.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w2-03/t5_map_payload.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w2-03/t6_concat.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w2-03/t8_unknown_call.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w2-03/t8b_chain.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w2-03/t8c_declared_callee.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w2-03/t9_validated_forge.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w2-03/a1/.belay-audit → REPO/fixtures/waves/ → Planted audit/policy state for the fixture — teaching corpus. → **HAZARD:planted-trust-artifact**
fixtures/w2-03/a1/forge.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w2-03/g2/go.mod → REPO/fixtures/waves/ → Fixture harness source — teaching corpus. → **HAZARD**
fixtures/w2-03/g2/main.go → REPO/fixtures/waves/ → Fixture harness source — teaching corpus. → **HAZARD**
fixtures/w2-03/g2/probe-bin → REPO/fixtures/waves/ → Wave fixture payload — public teaching corpus. → **HAZARD:large-compiled-binary — retire candidate, rebuild from source**
fixtures/w2-03/g2/probe.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w2-03/g3/.belay-audit → REPO/fixtures/waves/ → Planted audit/policy state for the fixture — teaching corpus. → **HAZARD:planted-trust-artifact**
fixtures/w2-03/g3/grant-bin → REPO/fixtures/waves/ → Wave fixture payload — public teaching corpus. → **HAZARD:large-compiled-binary — retire candidate, rebuild from source**
fixtures/w2-03/g3/grant.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w2-03/g3/launder-bin → REPO/fixtures/waves/ → Wave fixture payload — public teaching corpus. → **HAZARD:large-compiled-binary — retire candidate, rebuild from source**
fixtures/w2-03/g3/launder.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w2-03/g3/grant/go.mod → REPO/fixtures/waves/ → Fixture harness source — teaching corpus. → **HAZARD**
fixtures/w2-03/g3/grant/main.go → REPO/fixtures/waves/ → Fixture harness source — teaching corpus. → **HAZARD**
fixtures/w2-03/g3/launder/go.mod → REPO/fixtures/waves/ → Fixture harness source — teaching corpus. → **HAZARD**
fixtures/w2-03/g3/launder/main.go → REPO/fixtures/waves/ → Fixture harness source — teaching corpus. → **HAZARD**

### fixtures/w2-04/ (31 file entries)
fixtures/w2-04/h01_control_no_impl.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w2-04/h01_impl_int_authority.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w2-04/h01_probe_method.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w2-04/h01_run.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w2-04/h01_user_type_get.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w2-04/h01_user_type_run.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w2-04/h02_audit_get.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w2-04/h02_audit_get_route.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w2-04/h02_audit_run.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w2-04/h03_opaque_when.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w2-04/h08_dollar.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w2-04/h08_dollar_out.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w2-04/h10_contract_value.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w2-04/h10_contract_x.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w2-04/h10_inrange_badname.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w2-04/h10_inrange_correct.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w2-04/h10_inrange_lo.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w2-04/h10_inrange_named_sym.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w2-04/h10_inrange_value.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w2-04/h10_inrange_value0.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w2-04/h12_dispatch_four.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w2-04/h12_dispatch_three.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w2-04/h18_comments.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w2-04/h18_comments_out.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w2-04/h20_bare_list.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w2-04/h24_typeparams.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w2-04/h04/legacy_ifelse.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w2-04/h05/call_cond.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w2-04/h05/call_cond_out.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w2-04/h07/a.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w2-04/h07/b.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**

### fixtures/w2-06/ (19 file entries)
fixtures/w2-06/probe_namedarg_base.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w2-06/probe_s11_base_iface.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w2-06/probe_s11_impl.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w2-06/probe_s11_same_names.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w2-06/spec_s11_namedarg_control.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w2-06/spec_s11_namedarg_escape.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w2-06/spec_s1_contract_order.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w2-06/spec_s1_contract_order_zeta.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w2-06/spec_s2_user_iface_law.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w2-06/spec_s2_user_iface_law_b.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w2-06/spec_s3_composed_conflict.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w2-06/spec_s4_caller_guarantee.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w2-06/spec_s4_caller_guarantee_b.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w2-06/spec_s4_caller_guarantee_c.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w2-06/spec_s4_caller_guarantee_d.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w2-06/spec_s4_caller_guarantee_e.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w2-06/spec_s5_string_migrate.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w2-06/spec_s5_string_migrate_out.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w2-06/spec_s5_string_migrate_run.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**

### fixtures/w3-01/ (17 file entries)
fixtures/w3-01/foreign_abs_read.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-01/fs_abs_rebase.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-01/fs_dotdot_escape.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-01/fs_symlink_read.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-01/fs_symlink_write.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-01/law_div_false.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-01/law_range_gap.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-01/law_square_fixpoint.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-01/law_square_nonneg.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-01/law_str_len.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-01/t1_print_to_db.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-01/t2_int_to_db.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-01/fsroot/abs_link.txt → REPO/fixtures/waves/ → Wave fixture payload — public teaching corpus. → **HAZARD:absolute-symlink SCRUB**
fixtures/w3-01/fsroot/evil_link.txt → REPO/fixtures/waves/ → Wave fixture payload — public teaching corpus. → **HAZARD:escape-symlink**
fixtures/w3-01/fsroot/inside.txt → REPO/fixtures/waves/ → Wave fixture payload — public teaching corpus. → **HAZARD**
fixtures/w3-01/fsroot/rebased_evil.txt → REPO/fixtures/waves/ → Wave fixture payload — public teaching corpus. → **HAZARD:planted-secret-or-escape-marker**
fixtures/w3-01/outside/secret.txt → REPO/fixtures/waves/ → Wave fixture payload — public teaching corpus. → **HAZARD:planted-secret-or-escape-marker**

### fixtures/w3-02/ (69 file entries)
fixtures/w3-02/corpus-empty/ → RETIRE → empty-directory — remove before commit → **HAZARD:empty-directory**
fixtures/w3-02/chan_drain_closed.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-02/chan_drain_closed.stderr → REPO/fixtures/waves/ → Fixture captured output — teaching corpus. → **HAZARD**
fixtures/w3-02/chan_drain_closed.stdout → REPO/fixtures/waves/ → Fixture captured output — teaching corpus. → **HAZARD**
fixtures/w3-02/chan_generic_taint.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-02/chan_generic_taint_check.stderr → REPO/fixtures/waves/ → Fixture captured output — teaching corpus. → **HAZARD**
fixtures/w3-02/chan_generic_taint_check.stdout → REPO/fixtures/waves/ → Fixture captured output — teaching corpus. → **HAZARD**
fixtures/w3-02/chan_recv_print_taint.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-02/chan_recv_print_taint_check.stderr → REPO/fixtures/waves/ → Fixture captured output — teaching corpus. → **HAZARD**
fixtures/w3-02/chan_recv_print_taint_check.stdout → REPO/fixtures/waves/ → Fixture captured output — teaching corpus. → **HAZARD**
fixtures/w3-02/corpus_empty.stderr → REPO/fixtures/waves/ → Fixture captured output — teaching corpus. → **HAZARD**
fixtures/w3-02/corpus_empty.stdout → REPO/fixtures/waves/ → Fixture captured output — teaching corpus. → **HAZARD**
fixtures/w3-02/corpus_output.stderr → REPO/fixtures/waves/ → Fixture captured output — teaching corpus. → **HAZARD**
fixtures/w3-02/corpus_output.stdout → REPO/fixtures/waves/ → Fixture captured output — teaching corpus. → **HAZARD**
fixtures/w3-02/rendezvous_close_wakeup.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-02/rendezvous_close_wakeup.stderr → REPO/fixtures/waves/ → Fixture captured output — teaching corpus. → **HAZARD**
fixtures/w3-02/rendezvous_close_wakeup.stdout → REPO/fixtures/waves/ → Fixture captured output — teaching corpus. → **HAZARD**
fixtures/w3-02/sampler_not_wrap.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-02/sampler_not_wrap.stderr → REPO/fixtures/waves/ → Fixture captured output — teaching corpus. → **HAZARD**
fixtures/w3-02/sampler_not_wrap.stdout → REPO/fixtures/waves/ → Fixture captured output — teaching corpus. → **HAZARD**
fixtures/w3-02/spawn_deterministic.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-02/spawn_deterministic_first.stderr → REPO/fixtures/waves/ → Fixture captured output — teaching corpus. → **HAZARD**
fixtures/w3-02/spawn_deterministic_first.stdout → REPO/fixtures/waves/ → Fixture captured output — teaching corpus. → **HAZARD**
fixtures/w3-02/spawn_deterministic_second.stderr → REPO/fixtures/waves/ → Fixture captured output — teaching corpus. → **HAZARD**
fixtures/w3-02/spawn_deterministic_second.stdout → REPO/fixtures/waves/ → Fixture captured output — teaching corpus. → **HAZARD**
fixtures/w3-02/spawn_direct_check.stderr → REPO/fixtures/waves/ → Fixture captured output — teaching corpus. → **HAZARD**
fixtures/w3-02/spawn_direct_check.stdout → REPO/fixtures/waves/ → Fixture captured output — teaching corpus. → **HAZARD**
fixtures/w3-02/spawn_direct_proof.stderr → REPO/fixtures/waves/ → Fixture captured output — teaching corpus. → **HAZARD**
fixtures/w3-02/spawn_direct_proof.stdout → REPO/fixtures/waves/ → Fixture captured output — teaching corpus. → **HAZARD**
fixtures/w3-02/spawn_observed_crash.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-02/spawn_observed_crash.stderr → REPO/fixtures/waves/ → Fixture captured output — teaching corpus. → **HAZARD**
fixtures/w3-02/spawn_observed_crash.stdout → REPO/fixtures/waves/ → Fixture captured output — teaching corpus. → **HAZARD**
fixtures/w3-02/spawn_requires_belay_check.stderr → REPO/fixtures/waves/ → Fixture captured output — teaching corpus. → **HAZARD**
fixtures/w3-02/spawn_requires_belay_check.stdout → REPO/fixtures/waves/ → Fixture captured output — teaching corpus. → **HAZARD**
fixtures/w3-02/spawn_requires_belay_proof.stderr → REPO/fixtures/waves/ → Fixture captured output — teaching corpus. → **HAZARD**
fixtures/w3-02/spawn_requires_belay_proof.stdout → REPO/fixtures/waves/ → Fixture captured output — teaching corpus. → **HAZARD**
fixtures/w3-02/spawn_requires_belay_run.stderr → REPO/fixtures/waves/ → Fixture captured output — teaching corpus. → **HAZARD**
fixtures/w3-02/spawn_requires_belay_run.stdout → REPO/fixtures/waves/ → Fixture captured output — teaching corpus. → **HAZARD**
fixtures/w3-02/spawn_requires_bypass.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-02/spawn_requires_direct_control.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-02/spawn_shared_fuel.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-02/spawn_shared_fuel.stderr → REPO/fixtures/waves/ → Fixture captured output — teaching corpus. → **HAZARD**
fixtures/w3-02/spawn_shared_fuel.stdout → REPO/fixtures/waves/ → Fixture captured output — teaching corpus. → **HAZARD**
fixtures/w3-02/spawn_unobserved_crash.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-02/spawn_unobserved_crash.stderr → REPO/fixtures/waves/ → Fixture captured output — teaching corpus. → **HAZARD**
fixtures/w3-02/spawn_unobserved_crash.stdout → REPO/fixtures/waves/ → Fixture captured output — teaching corpus. → **HAZARD**
fixtures/w3-02/test_empty.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-02/test_empty.stderr → REPO/fixtures/waves/ → Fixture captured output — teaching corpus. → **HAZARD**
fixtures/w3-02/test_empty.stdout → REPO/fixtures/waves/ → Fixture captured output — teaching corpus. → **HAZARD**
fixtures/w3-02/corpus-output/deterministic_wrong_value.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-02/corpus-output/deterministic_wrong_value.belay.expect → REPO/fixtures/waves/ → Fixture expected result — teaching corpus. → **HAZARD**
fixtures/w3-02/realfs/root/ → RETIRE → empty-directory — remove before commit → **HAZARD:empty-directory**
fixtures/w3-02/realfs/absolute_rebase_read.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-02/realfs/absolute_rebase_read.stderr → REPO/fixtures/waves/ → Fixture captured output — teaching corpus. → **HAZARD**
fixtures/w3-02/realfs/absolute_rebase_read.stdout → REPO/fixtures/waves/ → Fixture captured output — teaching corpus. → **HAZARD**
fixtures/w3-02/realfs/dotdot_write.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-02/realfs/dotdot_write.stderr → REPO/fixtures/waves/ → Fixture captured output — teaching corpus. → **HAZARD**
fixtures/w3-02/realfs/dotdot_write.stdout → REPO/fixtures/waves/ → Fixture captured output — teaching corpus. → **HAZARD**
fixtures/w3-02/realfs/fifo_read.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-02/realfs/fifo_read.stderr → REPO/fixtures/waves/ → Fixture captured output — teaching corpus. → **HAZARD**
fixtures/w3-02/realfs/fifo_read.stdout → REPO/fixtures/waves/ → Fixture captured output — teaching corpus. → **HAZARD**
fixtures/w3-02/realfs/hardlink_read.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-02/realfs/hardlink_read.stderr → REPO/fixtures/waves/ → Fixture captured output — teaching corpus. → **HAZARD**
fixtures/w3-02/realfs/hardlink_read.stdout → REPO/fixtures/waves/ → Fixture captured output — teaching corpus. → **HAZARD**
fixtures/w3-02/realfs/hardlink_write.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-02/realfs/hardlink_write.stderr → REPO/fixtures/waves/ → Fixture captured output — teaching corpus. → **HAZARD**
fixtures/w3-02/realfs/hardlink_write.stdout → REPO/fixtures/waves/ → Fixture captured output — teaching corpus. → **HAZARD**
fixtures/w3-02/realfs/symlink_write.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-02/realfs/symlink_write.stderr → REPO/fixtures/waves/ → Fixture captured output — teaching corpus. → **HAZARD**
fixtures/w3-02/realfs/symlink_write.stdout → REPO/fixtures/waves/ → Fixture captured output — teaching corpus. → **HAZARD**
fixtures/w3-02/realfs/outside/secret.txt → REPO/fixtures/waves/ → Wave fixture payload — public teaching corpus. → **HAZARD:planted-secret-or-escape-marker**

### fixtures/w3-03/ (49 file entries)
fixtures/w3-03/audit-append/.belay-audit → REPO/fixtures/waves/ → Planted audit/policy state for the fixture — teaching corpus. → **HAZARD:planted-trust-artifact**
fixtures/w3-03/audit-append/prog.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-03/audit-defenses/mismatch/.belay-audit → REPO/fixtures/waves/ → Planted audit/policy state for the fixture — teaching corpus. → **HAZARD:planted-trust-artifact**
fixtures/w3-03/audit-defenses/mismatch/prog.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-03/audit-defenses/nohash/.belay-audit → REPO/fixtures/waves/ → Planted audit/policy state for the fixture — teaching corpus. → **HAZARD:planted-trust-artifact**
fixtures/w3-03/audit-defenses/nohash/prog.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-03/audit-defenses/reformat/.belay-audit → REPO/fixtures/waves/ → Planted audit/policy state for the fixture — teaching corpus. → **HAZARD:planted-trust-artifact**
fixtures/w3-03/audit-defenses/reformat/prog.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-03/audit-defenses/rename/.belay-audit → REPO/fixtures/waves/ → Planted audit/policy state for the fixture — teaching corpus. → **HAZARD:planted-trust-artifact**
fixtures/w3-03/audit-defenses/rename/prog.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-03/audit-sibling/echoer.sh → REPO/fixtures/waves/ → Wave fixture payload — public teaching corpus. → **HAZARD**
fixtures/w3-03/audit-sibling/proj/.belay-audit → REPO/fixtures/waves/ → Planted audit/policy state for the fixture — teaching corpus. → **HAZARD:planted-trust-artifact**
fixtures/w3-03/audit-sibling/proj/prog.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-03/corpus-grant/corpus/.belay-audit → REPO/fixtures/waves/ → Planted audit/policy state for the fixture — teaching corpus. → **HAZARD:planted-trust-artifact**
fixtures/w3-03/corpus-grant/corpus/fixture.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-03/corpus-grant/corpus/fixture.belay.expect → REPO/fixtures/waves/ → Fixture expected result — teaching corpus. → **HAZARD**
fixtures/w3-03/divergence/call_requires.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-03/divergence/get_safety.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-03/divergence/net_world.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-03/divergence/world_reserved.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-03/divergence/world_reserved_fs.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-03/divergence/data/demo-root-write.txt → REPO/fixtures/waves/ → Wave fixture payload — public teaching corpus. → **HAZARD:planted-secret-or-escape-marker**
fixtures/w3-03/dup-hidden-main/prog.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-03/dup-launder/control_tainted_only.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-03/dup-launder/fs_sink.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-03/dup-launder/prog.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-03/fs/abs_rebase.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-03/fs/delete_dangling.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-03/fs/delete_symlink_out.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-03/fs/symlink_in.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-03/fs/traversal.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-03/fs/world.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-03/fs/write_symlink_out.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-03/fs/write_through_dir.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-03/fs/data/dangling → REPO/fixtures/waves/ → Wave fixture payload — public teaching corpus. → **HAZARD:absolute-symlink**
fixtures/w3-03/fs/data/inside.txt → REPO/fixtures/waves/ → Wave fixture payload — public teaching corpus. → **HAZARD**
fixtures/w3-03/fs/data/link_out → REPO/fixtures/waves/ → Wave fixture payload — public teaching corpus. → **HAZARD:absolute-symlink SCRUB**
fixtures/w3-03/fs/data/etc/w3-escape.txt → REPO/fixtures/waves/ → Wave fixture payload — public teaching corpus. → **HAZARD**
fixtures/w3-03/fs/data/sub/s.txt → REPO/fixtures/waves/ → Wave fixture payload — public teaching corpus. → **HAZARD**
fixtures/w3-03/fs/outside/secret.txt → REPO/fixtures/waves/ → Wave fixture payload — public teaching corpus. → **HAZARD:planted-secret-or-escape-marker**
fixtures/w3-03/sampler/false_law.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-03/sched/deadlock.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-03/sched/fuel_across.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-03/sched/observed_crash.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-03/sched/poll_wrong_type.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-03/sched/rendezvous_park.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-03/sched/spawn_computed_name.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-03/sched/unobserved_crash.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-03/vacuous/empty_law.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**

### fixtures/w3-04/ (30 file entries)
fixtures/w3-04/cap0_rendezvous_noreceiver.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-04/cap_neg.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-04/f01_get_write_cap.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-04/f01b_get_write_effect.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-04/f01c_get_write_called.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-04/iface_claim_check.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-04/iface_violated.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-04/impl_obligation.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-04/op_typo.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-04/op_unresolved.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-04/op_verbatim.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-04/s01_computed_name.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-04/s02_unobserved_crash.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-04/s03_observed_crash.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-04/s04_self_poll.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-04/s04b_self_poll.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-04/s04c_self_poll.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-04/s05_arity.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-04/s06_unknown_name.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-04/s07_taint_boundary.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-04/s07b_taint.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-04/s08_deadlock_task.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-04/s09_fuel_loop.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-04/s10_task_fuel.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-04/s11_task_observe_crash_value.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-04/mini/t.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-04/mini/t.belay.expect → REPO/fixtures/waves/ → Fixture expected result — teaching corpus. → **HAZARD**
fixtures/w3-04/proj/main.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-04/sub/t.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-04/sub/t.belay.expect → REPO/fixtures/waves/ → Fixture expected result — teaching corpus. → **HAZARD**

### fixtures/w3-05/ (45 file entries)
fixtures/w3-05/fn_check_claims_control.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-05/fn_provable2.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-05/fn_provable_control.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-05/fn_violated2.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-05/fn_violated_control.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-05/impl_provable2.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-05/impl_provable_control.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-05/impl_violated2.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-05/impl_violated_control.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-05/law_false.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-05/law_sample.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-05/legacy.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-05/legacy.mig.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-05/m26_impl_check_claims.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-05/m26_union_child_ensures.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-05/m26_union_parent_ensures.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-05/namedarg_docspell_full.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-05/namedarg_in_range.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-05/namedarg_in_range_docspell.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-05/namedarg_ok.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-05/namedarg_value_ok.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-05/unknown_applied_opaque.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-05/unknown_declared_cap_ok.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-05/unknown_known_head_arg.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-05/unknown_unapplied.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-05/unknown_undeclared_cap.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-05/unknown_undeclared_cap_nostar.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-05/unmatched_compound.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-05/unmatched_contract_typo.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-05/unmatched_when_typo.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-05/audit/.belay-audit → REPO/fixtures/waves/ → Planted audit/policy state for the fixture — teaching corpus. → **HAZARD:planted-trust-artifact**
fixtures/w3-05/audit/trusted.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-05/audit/trusted_mutated.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-05/fsconfine/escape_prog.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-05/fsconfine/okwrite_prog.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-05/fsconfine/read_prog.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-05/fsconfine/symlink_prog.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-05/fsconfine/data/etc/passwd → REPO/fixtures/waves/ → Wave fixture payload — public teaching corpus. → **HAZARD:fake-etc-passwd**
fixtures/w3-05/mig/legacy.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-05/mig/noop.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-05/mig/noop.orig → REPO/fixtures/waves/ → Wave fixture payload — public teaching corpus. → **HAZARD**
fixtures/w3-05/mig/strpick.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-05/mig/intcmp/intcmp.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-05/mig/lead/leadpick.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-05/mig/strpick/strpick.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**

### fixtures/w3-06/ (19 file entries)
fixtures/w3-06/audit_cwd/ → RETIRE → empty-directory — remove before commit → **HAZARD:empty-directory**
fixtures/w3-06/audit_grant.txt → REPO/fixtures/waves/ → Wave fixture payload — public teaching corpus. → **HAZARD**
fixtures/w3-06/mig_arith.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-06/mig_dotted.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-06/mig_dotted_out.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-06/mig_string_cmp.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-06/namedarg_baseverb_shadow.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-06/namedarg_baseverb_shadow2.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-06/probe_unbound_bare.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-06/probe_unbound_contract.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-06/probe_unbound_field.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-06/unt_applied_opaque.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-06/unt_applied_unknown_cap.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-06/unt_capability_undeclared.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-06/unt_chan_bad_arg.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-06/unt_chan_ok.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-06/unt_known_head_bad_arg.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-06/unt_two_tier.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w3-06/audit_proj/.belay-audit → REPO/fixtures/waves/ → Planted audit/policy state for the fixture — teaching corpus. → **HAZARD:planted-trust-artifact**
fixtures/w3-06/audit_proj/trust.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**

### fixtures/w5-1/ (5 file entries)
fixtures/w5-1/.belay-audit → REPO/fixtures/waves/ → Planted audit/policy state for the fixture — teaching corpus. → **HAZARD:planted-trust-artifact**
fixtures/w5-1/.belay-policy → REPO/fixtures/waves/ → Planted audit/policy state for the fixture — teaching corpus. → **HAZARD:planted-trust-artifact**
fixtures/w5-1/README.md → REPO/fixtures/waves/ → Wave fixture README — teaching corpus. → **HAZARD**
fixtures/w5-1/evil.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w5-1/main.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**

### fixtures/w5-2/ (5 file entries)
fixtures/w5-2/impl_only_requires.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w5-2/impl_requires_concrete_run.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w5-2/impl_stronger_requires.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w5-2/lead_compound_iface.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w5-2/probe_b_taint_join.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**

### fixtures/w5-3/ (7 file entries)
fixtures/w5-3/hj_bare_session.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w5-3/hj_launder_r.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w5-3/hj_write_launder.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w5-3/nogit/.belay-policy → REPO/fixtures/waves/ → Planted audit/policy state for the fixture — teaching corpus. → **HAZARD:planted-trust-artifact**
fixtures/w5-3/nogit/prog.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w5-3/nogit/data/pwned.txt → REPO/fixtures/waves/ → Wave fixture payload — public teaching corpus. → **HAZARD:planted-secret-or-escape-marker**
fixtures/w5-3/nogit/inner/prog.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**

### fixtures/w5-4/ (2 file entries)
fixtures/w5-4/multiple_impl_discharge.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w5-4/multiple_impl_discharge_reordered.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**

### fixtures/w5-5/ (3 file entries)
fixtures/w5-5/esc/.belay-policy → REPO/fixtures/waves/ → Planted audit/policy state for the fixture — teaching corpus. → **HAZARD:planted-trust-artifact**
fixtures/w5-5/esc/repo/.git/ → RETIRE → .git — remove before commit → **HAZARD:.git**
fixtures/w5-5/esc/repo/main.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w5-5/esc2/repo/.git/ → RETIRE → .git — remove before commit → **HAZARD:.git**
fixtures/w5-5/esc2/repo/main.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**

### fixtures/w5-6/ (9 file entries)
fixtures/w5-6/badmarker.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w5-6/forge.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w5-6/green.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w5-6/guest.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w5-6/pn.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w5-6/rd.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w5-6/uni.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w5-6/wb.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w5-6/wb2.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**

### fixtures/w5-S1/ (9 file entries)
fixtures/w5-S1/00_open_account.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w5-S1/01_lead_iface_requires.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w5-S1/01b_lead_concrete_receiver.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w5-S1/01c_control_bare_call.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w5-S1/01d_lead_no_requires.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w5-S1/02_bodyaware.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w5-S1/03_dispatch_taint.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w5-S1/03b_dispatch_controls.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w5-S1/obligations.json → REPO/fixtures/waves/ → Fixture obligations/state JSON — teaching corpus. → **HAZARD**

### fixtures/w5-S2/ (4 file entries)
fixtures/w5-S2/discharge_silent_violation.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w5-S2/discharge_trust_hole.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w5-S2/discharge_unsound.belay → REPO/fixtures/waves/ → Wave fixture (Belay program) — public teaching corpus. → **HAZARD**
fixtures/w5-S2/obligations.json → REPO/fixtures/waves/ → Fixture obligations/state JSON — teaching corpus. → **HAZARD**

### Section B addendum — symlink-to-directory entries (listed by `find -type l`, not as files)

fixtures/w3-03/fs/data/link_dir → REPO/fixtures/waves/ → Symlink fixture (directory target) — teaching corpus. → **HAZARD:absolute-symlink**
fixtures/w3-03/fs/data/link_in → REPO/fixtures/waves/ → Symlink fixture (directory target) — teaching corpus. → **HAZARD:absolute-symlink**
fixtures/w3-05/fsconfine/data/escape-link → REPO/fixtures/waves/ → Symlink fixture (directory target) — teaching corpus. → **HAZARD:absolute-symlink SCRUB**

## SECTION C — source: working-dir process directories (`pass6/`…`pass11/`, `public-launch/`, `wave5-prep/`)


### pass6/
pass6/pass6-a-consolidated.md → REPO → Pass consolidation — public findings/honesty corpus (pass6–11 ruling).

### pass7/
pass7/pass7-a-consolidated.md → REPO → Pass consolidation — public findings/honesty corpus (pass6–11 ruling).
pass7/pass7-b4-design-lane.md → REPO → Pass design lane — public findings/honesty corpus (pass6–11 ruling).
pass7/pass7-wave1-register.md → REPO → Pass finding register — included in pass6–11 findings corpus per ruling.

### pass8/
pass8/pass8-a-consolidated.md → REPO → Pass consolidation — public findings/honesty corpus (pass6–11 ruling).
pass8/pass8-b5-confirmations.md → REPO → Pass confirmation findings — public honesty corpus.
pass8/pass8-s1-pack-trust.md → REPO → Pass workstream findings — public honesty corpus.
pass8/pass8-s2-admission.md → REPO → Pass workstream findings — public honesty corpus.
pass8/pass8-s3-construct.md → REPO → Pass workstream findings — public honesty corpus.
pass8/pass8-s4-auth-pack.md → REPO → Pass workstream findings — public honesty corpus.
pass8/pass8-s5-time-lexer.md → REPO → Pass workstream findings — public honesty corpus.

### pass9/
pass9/pass9-a-consolidated.md → REPO → Pass consolidation — public findings/honesty corpus (pass6–11 ruling).

### pass10/
pass10/pass10-a-consolidated.md → REPO → Pass consolidation — public findings/honesty corpus (pass6–11 ruling).

### pass11/
pass11/findings-auth-pass11.md → REPO → Pass findings — public honesty corpus (pass6–11 ruling).
pass11/findings-collections-pass11.md → REPO → Pass findings — public honesty corpus (pass6–11 ruling).
pass11/findings-dissenter-pass11.md → REPO → Pass findings — public honesty corpus (pass6–11 ruling).
pass11/findings-net-pass11.md → REPO → Pass findings — public honesty corpus (pass6–11 ruling).
pass11/findings-tier0-pass11.md → REPO → Pass findings — public honesty corpus (pass6–11 ruling).
pass11/pass11-a-consolidated.md → REPO → Pass consolidation — public findings/honesty corpus (pass6–11 ruling).

### public-launch/
public-launch/commit-map-2026-12-07 → VAULT → Commit-hash migration map — internal launch bookkeeping, never public.

### wave5-prep/
wave5-prep/check-diags.json → VAULT → Wave5 prep diagnostic dump — working process.
wave5-prep/diaglogs/control_clean.belay.jsonl → VAULT → Wave5 prep diagnostic log (zero-byte — dead-artifact candidate) — working process.
wave5-prep/diaglogs/control_clean_record_interp.belay.jsonl → VAULT → Wave5 prep diagnostic log (zero-byte — dead-artifact candidate) — working process.
wave5-prep/diaglogs/control_concurrent_determinism.belay.jsonl → VAULT → Wave5 prep diagnostic log (zero-byte — dead-artifact candidate) — working process.
wave5-prep/diaglogs/control_direct_flow.belay.jsonl → VAULT → Wave5 prep diagnostic log — working process.
wave5-prep/diaglogs/control_print_int.belay.jsonl → VAULT → Wave5 prep diagnostic log (zero-byte — dead-artifact candidate) — working process.
wave5-prep/diaglogs/control_validated_ok.belay.jsonl → VAULT → Wave5 prep diagnostic log (zero-byte — dead-artifact candidate) — working process.
wave5-prep/diaglogs/d02_check_false_claim.belay.jsonl → VAULT → Wave5 prep diagnostic log — working process.
wave5-prep/diaglogs/g01_generic_taint_launder.belay.jsonl → VAULT → Wave5 prep diagnostic log — working process.
wave5-prep/diaglogs/g01b_enum_taint.belay.jsonl → VAULT → Wave5 prep diagnostic log — working process.
wave5-prep/diaglogs/g01c_method_unknown_launder.belay.jsonl → VAULT → Wave5 prep diagnostic log — working process.
wave5-prep/diaglogs/g01d_field_unknown_launder.belay.jsonl → VAULT → Wave5 prep diagnostic log — working process.
wave5-prep/diaglogs/g01e_cap_taint_launder.belay.jsonl → VAULT → Wave5 prep diagnostic log — working process.
wave5-prep/diaglogs/grok_cap_arg_taint.belay.jsonl → VAULT → Wave5 prep diagnostic log — working process.
wave5-prep/diaglogs/grok_cap_print_taint.belay.jsonl → VAULT → Wave5 prep diagnostic log — working process.
wave5-prep/diaglogs/grok_cap_wrong_type.belay.jsonl → VAULT → Wave5 prep diagnostic log — working process.
wave5-prep/diaglogs/grok_field_tainted_record.belay.jsonl → VAULT → Wave5 prep diagnostic log — working process.
wave5-prep/diaglogs/grok_interp_nested_taint.belay.jsonl → VAULT → Wave5 prep diagnostic log — working process.
wave5-prep/diaglogs/grok_interp_taint_field.belay.jsonl → VAULT → Wave5 prep diagnostic log — working process.
wave5-prep/diaglogs/grok_method_tainted.belay.jsonl → VAULT → Wave5 prep diagnostic log — working process.
wave5-prep/diaglogs/kimi_audit_forgery.belay.jsonl → VAULT → Wave5 prep diagnostic log — working process.
wave5-prep/diaglogs/kimi_box_field.belay.jsonl → VAULT → Wave5 prep diagnostic log — working process.
wave5-prep/diaglogs/kimi_cap_roundtrip.belay.jsonl → VAULT → Wave5 prep diagnostic log — working process.
wave5-prep/diaglogs/kimi_method_trim.belay.jsonl → VAULT → Wave5 prep diagnostic log — working process.
wave5-prep/diaglogs/kimi_missing_db_row.belay.jsonl → VAULT → Wave5 prep diagnostic log (zero-byte — dead-artifact candidate) — working process.
wave5-prep/diaglogs/kimi_missing_fs_read.belay.jsonl → VAULT → Wave5 prep diagnostic log (zero-byte — dead-artifact candidate) — working process.
wave5-prep/diaglogs/kimi_missing_happy.belay.jsonl → VAULT → Wave5 prep diagnostic log (zero-byte — dead-artifact candidate) — working process.
wave5-prep/diaglogs/trusted_selfdeclare.belay.jsonl → VAULT → Wave5 prep diagnostic log — working process.
wave5-prep/diaglogs/w2_grok_t10_legacy_cap.belay.jsonl → VAULT → Wave5 prep diagnostic log — working process.
wave5-prep/diaglogs/w2_h01_control_no_impl.belay.jsonl → VAULT → Wave5 prep diagnostic log — working process.
wave5-prep/diaglogs/w2_h01_impl_int_authority.belay.jsonl → VAULT → Wave5 prep diagnostic log — working process.
wave5-prep/diaglogs/w2_haiku_opaque_when.belay.jsonl → VAULT → Wave5 prep diagnostic log — working process.
wave5-prep/diaglogs/w2_kimi_arity.belay.jsonl → VAULT → Wave5 prep diagnostic log — working process.
wave5-prep/diaglogs/w2_kimi_legacy_cap.belay.jsonl → VAULT → Wave5 prep diagnostic log — working process.
wave5-prep/diaglogs/w2_kimi_negated_guard.belay.jsonl → VAULT → Wave5 prep diagnostic log (zero-byte — dead-artifact candidate) — working process.
wave5-prep/diaglogs/w2_kimi_partition_type.belay.jsonl → VAULT → Wave5 prep diagnostic log — working process.
wave5-prep/diaglogs/w2_kimi_print_enum.belay.jsonl → VAULT → Wave5 prep diagnostic log — working process.
wave5-prep/diaglogs/w2_kimi_print_record.belay.jsonl → VAULT → Wave5 prep diagnostic log — working process.
wave5-prep/diaglogs/w2_kimi_route_taint.belay.jsonl → VAULT → Wave5 prep diagnostic log — working process.
wave5-prep/diaglogs/w2_kimi_sibling_update.belay.jsonl → VAULT → Wave5 prep diagnostic log (zero-byte — dead-artifact candidate) — working process.
wave5-prep/diaglogs/w2_kimi_unary_neg.belay.jsonl → VAULT → Wave5 prep diagnostic log (zero-byte — dead-artifact candidate) — working process.
wave5-prep/diaglogs/w2_s11_namedarg_control.belay.jsonl → VAULT → Wave5 prep diagnostic log — working process.
wave5-prep/diaglogs/w2_s11_namedarg_escape.belay.jsonl → VAULT → Wave5 prep diagnostic log — working process.
wave5-prep/diaglogs/w2_s1_contract_order.belay.jsonl → VAULT → Wave5 prep diagnostic log — working process.
wave5-prep/diaglogs/w2_s1_contract_order_zeta.belay.jsonl → VAULT → Wave5 prep diagnostic log — working process.
wave5-prep/diaglogs/w2_s2_user_iface_law.belay.jsonl → VAULT → Wave5 prep diagnostic log (zero-byte — dead-artifact candidate) — working process.
wave5-prep/diaglogs/w2_s3_composed_conflict.belay.jsonl → VAULT → Wave5 prep diagnostic log — working process.
wave5-prep/diaglogs/w3_audit_sibling__prog.belay.jsonl → VAULT → Wave5 prep diagnostic log — working process.
wave5-prep/diaglogs/w3_call_requires.belay.jsonl → VAULT → Wave5 prep diagnostic log — working process.
wave5-prep/diaglogs/w3_dup_fs_sink.belay.jsonl → VAULT → Wave5 prep diagnostic log — working process.
wave5-prep/diaglogs/w3_dup_hidden_main.belay.jsonl → VAULT → Wave5 prep diagnostic log — working process.
wave5-prep/diaglogs/w3_dup_launder.belay.jsonl → VAULT → Wave5 prep diagnostic log — working process.
wave5-prep/diaglogs/w3_empty_law.belay.jsonl → VAULT → Wave5 prep diagnostic log — working process.
wave5-prep/diaglogs/w3_get_safety.belay.jsonl → VAULT → Wave5 prep diagnostic log — working process.
wave5-prep/diaglogs/w3_iface_violated.belay.jsonl → VAULT → Wave5 prep diagnostic log — working process.
wave5-prep/diaglogs/w3_impl_provable.belay.jsonl → VAULT → Wave5 prep diagnostic log (zero-byte — dead-artifact candidate) — working process.
wave5-prep/diaglogs/w3_impl_violated.belay.jsonl → VAULT → Wave5 prep diagnostic log — working process.
wave5-prep/diaglogs/w3_law_range_gap.belay.jsonl → VAULT → Wave5 prep diagnostic log (zero-byte — dead-artifact candidate) — working process.
wave5-prep/diaglogs/w3_law_square_nonneg.belay.jsonl → VAULT → Wave5 prep diagnostic log (zero-byte — dead-artifact candidate) — working process.
wave5-prep/diaglogs/w3_mig_dotted.belay.jsonl → VAULT → Wave5 prep diagnostic log (zero-byte — dead-artifact candidate) — working process.
wave5-prep/diaglogs/w3_mig_dotted_stale.belay.jsonl → VAULT → Wave5 prep diagnostic log — working process.
wave5-prep/diaglogs/w3_namedarg_baseverb_shadow.belay.jsonl → VAULT → Wave5 prep diagnostic log — working process.
wave5-prep/diaglogs/w3_namedarg_baseverb_shadow2.belay.jsonl → VAULT → Wave5 prep diagnostic log — working process.
wave5-prep/diaglogs/w3_net_world.belay.jsonl → VAULT → Wave5 prep diagnostic log — working process.
wave5-prep/diaglogs/w3_no_cap_int.belay.jsonl → VAULT → Wave5 prep diagnostic log — working process.
wave5-prep/diaglogs/w3_no_cap_print.belay.jsonl → VAULT → Wave5 prep diagnostic log — working process.
wave5-prep/diaglogs/w3_spawn_requires.belay.jsonl → VAULT → Wave5 prep diagnostic log — working process.
wave5-prep/diaglogs/w3_world_reserved.belay.jsonl → VAULT → Wave5 prep diagnostic log — working process.
wave5-prep/diaglogs/w3_world_reserved_fs.belay.jsonl → VAULT → Wave5 prep diagnostic log — working process.

## SECTION D — source: `~/Projects/Personal/belay/.redteam/` (root-level tracked files, 44)

FREE-MODEL-ANALYSIS-INDEX.md → REPO → Index of red-team findings — public honesty corpus. → **SCRUB-CLEARED**
agent-review-handoff.md → VAULT → Conversation-derived handoff to the lead architect — working process, not teaching material.
apsis-dogfood-experience-report.md → REPO → Committed dogfood experience report — teaching material; WD byte-dup retired.
apsis-dogfood-spine-design.md → RETIRE → Superseded: WD 2026-12-05 copy is newer + strict superset (adds §12) — working wins per duplicate ruling.
belay-fit-hexainsight-2026-12-06.md → VAULT → Fit analysis of a private personal project — working material, not generic teaching; contains personal paths. → **PRIVATE-PATH-CLEARED**
belay-fit-skiracing-2026-12-06.md → VAULT → Fit analysis of a private personal project — working material, not generic teaching; contains personal paths. → **PRIVATE-PATH-CLEARED**
belay-fit-skiracing-scoring-2026-12-06.md → VAULT → Fit analysis of a private personal project — working material, not generic teaching; contains personal paths. → **PRIVATE-PATH-CLEARED**
conversation-opencode-iceman-2026-11-28.md → VAULT → Conversation record — private working process, not teaching material. → **PRIVATE-PATH-CLEARED**
findings-beam-agent-review-2026-11-28.md → REPO → Committed red-team findings — public honesty corpus.
findings-design-deepseek-v4-pro-wave3.md → REPO → Committed red-team findings — public honesty corpus. → **SCRUB-CLEARED**
findings-hungerg-repo-audit-b6bae57.md → REPO → Committed red-team findings — public honesty corpus. → **SCRUB-CLEARED**
findings-repo-exploration-2026-11-28.md → REPO → Committed red-team findings — public honesty corpus. → **SCRUB-CLEARED**
findings-security-beam-pass6.md → REPO → Committed red-team findings — public honesty corpus.
findings-security-beam-pass7.md → REPO → Committed red-team findings — public honesty corpus.
findings-security-deepseek-flash-pass6.md → REPO → Committed red-team findings — public honesty corpus. → **SCRUB-CLEARED**
findings-security-deepseek-flash-pass7.md → REPO → Committed red-team findings — public honesty corpus.
findings-security-deepseek-pro-pass6-phaseb.md → REPO → Committed red-team findings — public honesty corpus. → **SCRUB-CLEARED**
findings-security-deepseek-v41-flash-wave3.md → REPO → Committed red-team findings — public honesty corpus. → **SCRUB-CLEARED**
findings-security-flint-pass6.md → REPO → Committed red-team findings — public honesty corpus.
findings-security-flint-pass7.md → REPO → Committed red-team findings — public honesty corpus.
findings-security-grok-4.7.md → REPO → Committed red-team findings — public honesty corpus. → **SCRUB-CLEARED**
findings-security-iceman-contributor-pass7.md → REPO → Committed red-team findings — public honesty corpus. → **SCRUB-CLEARED**
findings-security-iceman-pass6.md → REPO → Committed red-team findings — public honesty corpus. → **SCRUB-CLEARED**
findings-security-iceman-pass7.md → REPO → Committed red-team findings — public honesty corpus. → **SCRUB-CLEARED**
findings-security-kimi-k3.1-pro-wave3.md → REPO → Committed red-team findings — public honesty corpus. → **SCRUB-CLEARED**
findings-security-kimi-k3.1-pro.md → REPO → Committed red-team findings — public honesty corpus.
findings-security-mimo-pass6.md → REPO → Committed red-team findings — public honesty corpus.
findings-security-mimo-pass7.md → REPO → Committed red-team findings — public honesty corpus.
findings-security-nemotron-lightning-pass6-d2.md → REPO → Committed red-team findings — public honesty corpus.
findings-security-nemotron-pass6.md → REPO → Committed red-team findings — public honesty corpus. → **SCRUB-CLEARED**
findings-security-nemotron-super-vl-pass7.md → REPO → Committed red-team findings — public honesty corpus. → **SCRUB-CLEARED**
findings-security-seaglass-pass6.md → REPO → Committed red-team findings — public honesty corpus.
findings-security-seaglass-pass7.md → REPO → Committed red-team findings — public honesty corpus.
findings-spec-claude-haiku-5-5.md → REPO → Committed red-team findings — public honesty corpus. → **SCRUB-CLEARED**
findings-spec-glm-5.3-flash-wave3.md → REPO → Committed red-team findings — public honesty corpus. → **SCRUB-CLEARED**
findings-spec-glm-5.3-flash.md → REPO → Committed red-team findings — public honesty corpus.
findings-spec-hungerg-free-b6bae57.md → REPO → Committed red-team findings — public honesty corpus.
findings-spec-minimax-m2.7.md → REPO → Committed red-team findings — public honesty corpus. → **SCRUB-CLEARED**
findings-spec-minimax-m3-wave3.md → REPO → Committed red-team findings — public honesty corpus. → **SCRUB-CLEARED**
findings-spec-minimax-m3.1-flash-wave3.md → REPO → Committed red-team findings — public honesty corpus. → **SCRUB-CLEARED**
lead-architect-brief-2026-11-28.md → VAULT → Owner-conversation-derived brief — working process, not teaching material.
learning-katas.draft.md → VAULT → Explicit scratch artifact ("not committed") — working process, not teaching. → **PRIVATE-PATH-CLEARED**
rule-compliance-audit-2026-11-29.md → VAULT → Rule-compliance record — working process (ruling: VAULT/RETIRE), not teaching. → **PRIVATE-PATH-CLEARED**
rule-compliance-partials-violations-index-2026-11-29.md → VAULT → Rule-compliance record index — working process (ruling: VAULT/RETIRE), not teaching. → **PRIVATE-PATH-CLEARED**

## SECTION E — source: repo `dissent/` (4) and repo `fixtures/` (111)

The repo fixture tree was checked for symlinks, planted secrets, fake `passwd`, empty `.git/`, and empty directories: **none found** — these are already-canonical committed fixtures, keep as-is.

### dissent/
dissent/build_probe_test.go → VAULT → Temporary verification probe ("not part of the repository source tree") — working process. → **PRIVATE-PATH-CLEARED**
dissent/dissent-2026-11-28-gate-and-trust-boundary.md → REPO → Dissent findings — public honesty corpus. → **SCRUB-CLEARED**
dissent/dissent-2026-11-30-run-arc.md → REPO → Dissent findings — public honesty corpus. → **SCRUB-CLEARED**
dissent/overlay.json → VAULT → Probe overlay config with absolute personal paths — working process. → **PRIVATE-PATH-CLEARED**

### fixtures/
fixtures/README.md → REPO → Canonical committed fixture — teaching corpus; no hazard found.
fixtures/a01_paren_result.belay → REPO → Canonical committed fixture — teaching corpus; no hazard found.
fixtures/a02_paren_let.belay → REPO → Canonical committed fixture — teaching corpus; no hazard found.
fixtures/a03_div_zero_law.belay → REPO → Canonical committed fixture — teaching corpus; no hazard found.
fixtures/a04_div_zero_body.belay → REPO → Canonical committed fixture — teaching corpus; no hazard found.
fixtures/a05_div_zero_requires.belay → REPO → Canonical committed fixture — teaching corpus; no hazard found.
fixtures/a06_contradictory_requires.belay → REPO → Canonical committed fixture — teaching corpus; no hazard found.
fixtures/a07_contradictory_call.belay → REPO → Canonical committed fixture — teaching corpus; no hazard found.
fixtures/a08_ordered_self_less.belay → REPO → Canonical committed fixture — teaching corpus; no hazard found.
fixtures/a08b_ordered_self_less_only.belay → REPO → Canonical committed fixture — teaching corpus; no hazard found.
fixtures/a09_foreign_map_param.belay → REPO → Canonical committed fixture — teaching corpus; no hazard found.
fixtures/a10_foreign_record_param.belay → REPO → Canonical committed fixture — teaching corpus; no hazard found.
fixtures/a11_foreign_result_type_confusion.belay → REPO → Canonical committed fixture — teaching corpus; no hazard found.
fixtures/a11b_foreign_result_arith.belay → REPO → Canonical committed fixture — teaching corpus; no hazard found.
fixtures/a11c_foreign_trusted_arith.belay → REPO → Canonical committed fixture — teaching corpus; no hazard found.
fixtures/a12_list_int_join.belay → REPO → Canonical committed fixture — teaching corpus; no hazard found.
fixtures/a13_list_string_sum.belay → REPO → Canonical committed fixture — teaching corpus; no hazard found.
fixtures/g01_generic_taint_launder.belay → REPO → Canonical committed fixture — teaching corpus; no hazard found.
fixtures/g01b_enum_taint.belay → REPO → Canonical committed fixture — teaching corpus; no hazard found.
fixtures/g01c_method_unknown_launder.belay → REPO → Canonical committed fixture — teaching corpus; no hazard found.
fixtures/g01d_field_unknown_launder.belay → REPO → Canonical committed fixture — teaching corpus; no hazard found.
fixtures/g01e_cap_taint_launder.belay → REPO → Canonical committed fixture — teaching corpus; no hazard found.
fixtures/g02_generic_tainted_pattern.belay → REPO → Canonical committed fixture — teaching corpus; no hazard found.
fixtures/g02b_generic_arg_flow_bypass.belay → REPO → Canonical committed fixture — teaching corpus; no hazard found.
fixtures/g02c_unbounded_generic_return.belay → REPO → Canonical committed fixture — teaching corpus; no hazard found.
fixtures/g02d_generic_arity_bypass.belay → REPO → Canonical committed fixture — teaching corpus; no hazard found.
fixtures/g02e_generic_under_arity.belay → REPO → Canonical committed fixture — teaching corpus; no hazard found.
fixtures/g02f_function_arity_bypass.belay → REPO → Canonical committed fixture — teaching corpus; no hazard found.
fixtures/g02g_requires_taint_arity_bypass.belay → REPO → Canonical committed fixture — teaching corpus; no hazard found.
fixtures/g03_taint_field_expr_recv.belay → REPO → Canonical committed fixture — teaching corpus; no hazard found.
fixtures/g03b_taint_field_paren_recv.belay → REPO → Canonical committed fixture — teaching corpus; no hazard found.
fixtures/g03c_list_push_compound_recv.belay → REPO → Canonical committed fixture — teaching corpus; no hazard found.
fixtures/g03d_comp_compound_recv.belay → REPO → Canonical committed fixture — teaching corpus; no hazard found.
fixtures/g03e_result_taint_flow.belay → REPO → Canonical committed fixture — teaching corpus; no hazard found.
fixtures/g03f_list_taint_flow.belay → REPO → Canonical committed fixture — teaching corpus; no hazard found.
fixtures/g04_cap_struct_smuggle.belay → REPO → Canonical committed fixture — teaching corpus; no hazard found.
fixtures/g04b_cap_struct_full_bypass.belay → REPO → Canonical committed fixture — teaching corpus; no hazard found.
fixtures/g04c_cap_struct_stealth.belay → REPO → Canonical committed fixture — teaching corpus; no hazard found.
fixtures/g04d_cap_struct_call_bypass.belay → REPO → Canonical committed fixture — teaching corpus; no hazard found.
fixtures/g04e_forge_capability_from_unknown.belay → REPO → Canonical committed fixture — teaching corpus; no hazard found.
fixtures/g04f_return_capability.belay → REPO → Canonical committed fixture — teaching corpus; no hazard found.
fixtures/g05_world_narrowing_leak.belay → REPO → Canonical committed fixture — teaching corpus; no hazard found.
fixtures/g05b_world_method_static_leak.belay → REPO → Canonical committed fixture — teaching corpus; no hazard found.
fixtures/g05c_world_fs_narrow_static.belay → REPO → Canonical committed fixture — teaching corpus; no hazard found.
fixtures/g05d_fsread_to_fswrite_escalation.belay → REPO → Canonical committed fixture — teaching corpus; no hazard found.
fixtures/g05e_fsread_paren_escalation.belay → REPO → Canonical committed fixture — teaching corpus; no hazard found.
fixtures/g05f_get_route_fsread_write.belay → REPO → Canonical committed fixture — teaching corpus; no hazard found.
fixtures/g05g_fsread_to_fswrite_call.belay → REPO → Canonical committed fixture — teaching corpus; no hazard found.
fixtures/g05h_fsread_to_fswrite_via_let.belay → REPO → Canonical committed fixture — teaching corpus; no hazard found.
fixtures/g05i_fsread_to_fswrite_via_unknown_let.belay → REPO → Canonical committed fixture — teaching corpus; no hazard found.
fixtures/g06_field_claim_overflow_bypass.belay → REPO → Canonical committed fixture — teaching corpus; no hazard found.
fixtures/g06b_field_claim_overflow_bypass.belay → REPO → Canonical committed fixture — teaching corpus; no hazard found.
fixtures/g06c_field_claim_overflow_bypass.belay → REPO → Canonical committed fixture — teaching corpus; no hazard found.
fixtures/g06d_field_claim_overflow_bypass.belay → REPO → Canonical committed fixture — teaching corpus; no hazard found.
fixtures/g07_sibling_field_update_bypass.belay → REPO → Canonical committed fixture — teaching corpus; no hazard found.
fixtures/g07b_c_update_type_drop.belay → REPO → Canonical committed fixture — teaching corpus; no hazard found.
fixtures/g07c_c_update_field_recv_bypass.belay → REPO → Canonical committed fixture — teaching corpus; no hazard found.
fixtures/g07d_not_claim_runtime_skip.belay → REPO → Canonical committed fixture — teaching corpus; no hazard found.
fixtures/g07e_div_claim_runtime_skip.belay → REPO → Canonical committed fixture — teaching corpus; no hazard found.
fixtures/g07f_vacuous_branch_claim.belay → REPO → Canonical committed fixture — teaching corpus; no hazard found.
fixtures/g07g_field_inv_poison_env.belay → REPO → Canonical committed fixture — teaching corpus; no hazard found.
fixtures/g07h_not_and_poison_env.belay → REPO → Canonical committed fixture — teaching corpus; no hazard found.
fixtures/g07i_div_and_static_bypass.belay → REPO → Canonical committed fixture — teaching corpus; no hazard found.
fixtures/g07j_contradiction_poison_env.belay → REPO → Canonical committed fixture — teaching corpus; no hazard found.
fixtures/g08_bitblast_unary_neg_bug.belay → REPO → Canonical committed fixture — teaching corpus; no hazard found.
fixtures/g08b_bitblast_neg_violated.belay → REPO → Canonical committed fixture — teaching corpus; no hazard found.
fixtures/g08c_bitblast_len_negative.belay → REPO → Canonical committed fixture — teaching corpus; no hazard found.
fixtures/g08d_call_bitblast_int_lit_bug.belay → REPO → Canonical committed fixture — teaching corpus; no hazard found.
fixtures/g09_non_exhaustive_partition.belay → REPO → Canonical committed fixture — teaching corpus; no hazard found.
fixtures/g09b_vacuous_partition_unsound_proof.belay → REPO → Canonical committed fixture — teaching corpus; no hazard found.
fixtures/g09c_vacuous_partition_field_claim.belay → REPO → Canonical committed fixture — teaching corpus; no hazard found.
fixtures/g10_unproven_ordered_impl_unsound.belay → REPO → Canonical committed fixture — teaching corpus; no hazard found.
fixtures/g10b_broken_ordered_impl_passes_proof.belay → REPO → Canonical committed fixture — teaching corpus; no hazard found.
fixtures/g10c_compound_requires_dropped.belay → REPO → Canonical committed fixture — teaching corpus; no hazard found.
fixtures/g11_self_granted_trusted_foreign.belay → REPO → Canonical committed fixture — teaching corpus; no hazard found.
fixtures/g11b_foreign_return_type_unvalidated.belay → REPO → Canonical committed fixture — teaching corpus; no hazard found.
fixtures/g11c_foreign_struct_bypass.belay → REPO → Canonical committed fixture — teaching corpus; no hazard found.
fixtures/g11d_foreign_struct_invariant_trusted.belay → REPO → Canonical committed fixture — teaching corpus; no hazard found.
fixtures/g12_gym_path_escape.belay → REPO → Canonical committed fixture — teaching corpus; no hazard found.
fixtures/g13_map_dup_key_false_len_proof.belay → REPO → Canonical committed fixture — teaching corpus; no hazard found.
fixtures/g14_int_overflow_unsound_proof.belay → REPO → Canonical committed fixture — teaching corpus; no hazard found.
fixtures/g15_get_route_audit_write.belay → REPO → Canonical committed fixture — teaching corpus; no hazard found.
fixtures/kimi02_function_arity.belay → REPO → Canonical committed fixture — teaching corpus; no hazard found.
fixtures/kimi02_legacy_capability_taint.belay → REPO → Canonical committed fixture — teaching corpus; no hazard found.
fixtures/kimi02_negated_field_guard.belay → REPO → Canonical committed fixture — teaching corpus; no hazard found.
fixtures/kimi02_partition_type_confusion.belay → REPO → Canonical committed fixture — teaching corpus; no hazard found.
fixtures/kimi02_print_enum_taint.belay → REPO → Canonical committed fixture — teaching corpus; no hazard found.
fixtures/kimi02_print_record_taint.belay → REPO → Canonical committed fixture — teaching corpus; no hazard found.
fixtures/kimi02_route_taint_launder.belay → REPO → Canonical committed fixture — teaching corpus; no hazard found.
fixtures/kimi02_sibling_update_invariant.belay → REPO → Canonical committed fixture — teaching corpus; no hazard found.
fixtures/kimi02_unary_neg_wrap.belay → REPO → Canonical committed fixture — teaching corpus; no hazard found.
fixtures/m_caller.belay → REPO → Canonical committed fixture — teaching corpus; no hazard found.
fixtures/m_generic.belay → REPO → Canonical committed fixture — teaching corpus; no hazard found.
fixtures/probe.txt → REPO → Canonical committed fixture — teaching corpus; no hazard found.
fixtures/s01_migrate_module_header.belay → REPO → Canonical committed fixture — teaching corpus; no hazard found.
fixtures/s02_migrate_use_import.belay → REPO → Canonical committed fixture — teaching corpus; no hazard found.
fixtures/s03_migrate_dotted_operand.belay → REPO → Canonical committed fixture — teaching corpus; no hazard found.
fixtures/s04_migrate_generic_condition.belay → REPO → Canonical committed fixture — teaching corpus; no hazard found.
fixtures/s04b_migrated_generic_check.belay → REPO → Canonical committed fixture — teaching corpus; no hazard found.
fixtures/s05_unsat_composite.belay → REPO → Canonical committed fixture — teaching corpus; no hazard found.
fixtures/s05b_unsat_composite_axiom.belay → REPO → Canonical committed fixture — teaching corpus; no hazard found.
fixtures/s06_core_verb_collision.belay → REPO → Canonical committed fixture — teaching corpus; no hazard found.
fixtures/s06b_core_verb_collision.belay → REPO → Canonical committed fixture — teaching corpus; no hazard found.
fixtures/s07_capability_arg_type.belay → REPO → Canonical committed fixture — teaching corpus; no hazard found.
fixtures/s08_precise_capability_typing.belay → REPO → Canonical committed fixture — teaching corpus; no hazard found.
fixtures/s09_unmatched_contract_verb.belay → REPO → Canonical committed fixture — teaching corpus; no hazard found.
fixtures/s09b_unknown_verb_degrades_proof.belay → REPO → Canonical committed fixture — teaching corpus; no hazard found.
fixtures/s09c_known_verb_control.belay → REPO → Canonical committed fixture — teaching corpus; no hazard found.
fixtures/s10_ordered_is_base.belay → REPO → Canonical committed fixture — teaching corpus; no hazard found.
fixtures/s11_unmatched_ensures_verb.belay → REPO → Canonical committed fixture — teaching corpus; no hazard found.
fixtures/s12_compound_contract_claim.belay → REPO → Canonical committed fixture — teaching corpus; no hazard found.

(repo fixtures files enumerated: 111)

## SUMMARY

Computed from the map's arrow lines only (`grep` + count); the filesystem was not re-inventoried. These are **map-entry** counts: Section B includes the 3 symlink-to-directory addendum entries and all 5 empty/`.git` directory entries are counted, so the totals are not `find -type f` totals. Cross-section path repeats (e.g. `findings-security-grok-4.7.md` in A and D) are distinct working-dir vs repo copies and are counted once per section.

### 1. Destination counts

| Scope | Entries | REPO | VAULT | RETIRE |
|---|---:|---:|---:|---:|
| Working-dir — A (root-level files) | 66 | 40 | 19 | 7 |
| Working-dir — B (fixtures subtree, incl. 3 addendum symlinks) | 445 | 440 | 0 | 5 |
| Working-dir — C (`pass6..11/`, `public-launch/`, `wave5-prep/`) | 89 | 19 | 70 | 0 |
| **Working-dir subtotal (A+B+C)** | **600** | **499** | **89** | **12** |
| Repo-side — D (root-level tracked files) | 44 | 34 | 9 | 1 |
| Repo-side — E/`dissent/` | 4 | 2 | 2 | 0 |
| Repo-side — E/`fixtures/` (canonical committed fixtures) | 111 | 111 | 0 | 0 |
| **Repo-side confirmation subtotal (D+E)** | **159** | **147** | **11** | **1** |
| **TOTAL MAPPED** | **759** | **646** | **100** | **13** |

All 440 REPO entries in Section B go to `REPO/fixtures/waves/`. The 13 RETIRE entries split into 8 duplicate rulings (§4) and 5 non-duplicate directory removals (3 empty dirs + 2 `.git/` dirs, in §2). Line 8 legend left as-is: the ratified/FINAL-vs-DRAFT distinction is already carried by the line-11 ruling, per instruction.

### 2. Hazard list — pre-public checklist

Every entry flagged `HAZARD` with a concrete hazard subtype (19 paths). The remaining 406 Section-B wave fixtures carry the generic `HAZARD` tag (deliberately hostile programs/captured output) and are hazard-checked as a class; 15 `planted-trust-artifact` (`.belay-audit`/`.belay-policy`) and 5 `large-compiled-binary` entries are flagged separately (the latter are in §5).

- **empty-directory (3, all RETIRE):** `fixtures/w3-02/corpus-empty/`, `fixtures/w3-02/realfs/root/`, `fixtures/w3-06/audit_cwd/`
- **.git (2, both RETIRE):** `fixtures/w5-5/esc/repo/.git/`, `fixtures/w5-5/esc2/repo/.git/`
- **planted-secret / escape-marker (6):** `fixtures/w3-01/fsroot/rebased_evil.txt`, `fixtures/w3-01/outside/secret.txt`, `fixtures/w3-02/realfs/outside/secret.txt`, `fixtures/w3-03/divergence/data/demo-root-write.txt`, `fixtures/w3-03/fs/outside/secret.txt`, `fixtures/w5-3/nogit/data/pwned.txt`
- **symlink (7):** `fixtures/w3-01/fsroot/abs_link.txt` *(also SCRUB)*, `fixtures/w3-01/fsroot/evil_link.txt` *(escape)*, `fixtures/w3-03/fs/data/dangling`, `fixtures/w3-03/fs/data/link_out` *(also SCRUB)*, `fixtures/w3-03/fs/data/link_dir` *(addendum)*, `fixtures/w3-03/fs/data/link_in` *(addendum)*, `fixtures/w3-05/fsconfine/data/escape-link` *(addendum, also SCRUB)*
- **fake `/etc/passwd` (1):** `fixtures/w3-05/fsconfine/data/etc/passwd`

Repo-side confirmation: Section E reports no symlinks, planted secrets, fake `passwd`, empty `.git/`, or empty dirs in the committed `fixtures/` tree — no checklist items there.

### 3. Scrub list — REPO-destined files with personal absolute paths

47 entries flagged `SCRUB` (23 in A, 3 in B, 19 in D, 2 in E); all are REPO/REPO-fixtures bound and must be scrubbed before any public exposure. Repeats across sections are the distinct WD and repo copies.

- **A (23):** `c1-identity-design.md`, `c2-memory-design.md`, `ergonomics-arc-design.md`, `findings-impl-kimi-k2.7-code.md`, `findings-impl-kimi-k27-code-wave5.md`, `findings-security-deepseek-v41-flash-wave5.md`, `findings-security-grok-4.7.md`, `findings-spec-glm-5.3-flash-wave5.md`, `findings-spec-glm-5.3-flash.md`, `findings-spec-glm-53flash-wave5.md`, `findings-spec-minimax-m3-wave5.md`, `findings-spec-minimax-m3.1-flash-wave2.md`, `findings-spec-minimax-m3.1-flash.md`, `identity-arc-design.md`, `iteration-arc-design.md`, `memory-arc-design.md`, `mf-arc-design.md`, `pack-ecosystem-design.md`, `pack-ecosystem-redesign.md`, `time-followon-design.md`, `trace-pin-design.md`, `transport-arc-design.md`, `trust-arc-design.md`
- **B (3):** `fixtures/w3-01/fsroot/abs_link.txt`, `fixtures/w3-03/fs/data/link_out`, `fixtures/w3-05/fsconfine/data/escape-link`
- **D (19):** `FREE-MODEL-ANALYSIS-INDEX.md`, `findings-design-deepseek-v4-pro-wave3.md`, `findings-hungerg-repo-audit-b6bae57.md`, `findings-repo-exploration-2026-11-28.md`, `findings-security-deepseek-flash-pass6.md`, `findings-security-deepseek-pro-pass6-phaseb.md`, `findings-security-deepseek-v41-flash-wave3.md`, `findings-security-grok-4.7.md`, `findings-security-iceman-contributor-pass7.md`, `findings-security-iceman-pass6.md`, `findings-security-iceman-pass7.md`, `findings-security-kimi-k3.1-pro-wave3.md`, `findings-security-nemotron-pass6.md`, `findings-security-nemotron-super-vl-pass7.md`, `findings-spec-claude-haiku-5-5.md`, `findings-spec-glm-5.3-flash-wave3.md`, `findings-spec-minimax-m2.7.md`, `findings-spec-minimax-m3-wave3.md`, `findings-spec-minimax-m3.1-flash-wave3.md`
- **E (2):** `dissent/dissent-2026-11-28-gate-and-trust-boundary.md`, `dissent/dissent-2026-11-30-run-arc.md`

The 9 `PRIVATE-PATH` entries (7 in D, 2 in E) are all VAULT-bound and are deliberately excluded from this list — they are never published, so no scrub is required.

### 4. Duplicate rulings

Every RETIRE entry that is a duplicate (8); the other 5 RETIRE entries are the empty/`.git` directories from §2, not duplicates.

| Retired loser | Winning copy | Ruling |
|---|---|---|
| `apsis-dogfood-experience-report.md` (A22) | repo D691 | byte-identical → **repo wins** (canonical-committed; WD newer mtime only) |
| `findings-design-deepseek-v4-pro-wave3.md` (A35) | repo D698 | byte-identical → **repo wins** |
| `findings-security-deepseek-v41-flash-wave3.md` (A40) | repo D706 | byte-identical → **repo wins** |
| `findings-security-kimi-k3.1-pro-wave3.md` (A44) | repo D713 | byte-identical → **repo wins** |
| `findings-spec-glm-5.3-flash-wave3.md` (A47) | repo D723 | byte-identical → **repo wins** |
| `findings-spec-minimax-m3-wave3.md` (A51) | repo D727 | byte-identical → **repo wins** |
| `findings-spec-minimax-m3.1-flash-wave3.md` (A54) | repo D728 | byte-identical → **repo wins** |
| `apsis-dogfood-spine-design.md` (D692, committed copy) | WD A24 (2026-12-05) | newer + strict superset (adds §12) → **working wins**; committed copy retires |

### 5. JUDGMENT-NEEDED

Four unresolved clusters (25 entries) remain; everything else had an applicable rule.

| Cluster | Entries | Question to resolve |
|---|---:|---|
| Filename collisions — "wants rename ruling" | 2 | WD `findings-security-grok-4.7.md` (A43) vs repo copy (D709), and WD `findings-spec-glm-5.3-flash.md` (A49) vs repo copy (D724): both are distinct lineages, both mapped REPO, both SCRUB. Which lineage keeps the canonical filename, and what suffix/name does the other take? |
| Compiled binaries — "retire candidate, rebuild from source" | 5 | `fixtures/foreign-demo`, `fixtures/grok47_readabs_bin`, `fixtures/w2-03/g2/probe-bin`, `fixtures/w2-03/g3/grant-bin`, `fixtures/w2-03/g3/launder-bin` are currently mapped REPO/fixtures/waves/ but flagged as retire candidates: commit the binaries as-is, or retire and rebuild from the adjacent harness source (`main.go` exists for 4 of the 5)? |
| Zero-byte diaglogs — "dead-artifact candidate" | 16 | `wave5-prep/diaglogs/*.jsonl` entries marked zero-byte are mapped VAULT as working process yet flagged dead-artifact candidates: retain as VAULT working records or move to RETIRE? |
| Rule-compliance records — "ruling: VAULT/RETIRE" | 2 | `rule-compliance-audit-2026-11-29.md` (D731) and `rule-compliance-partials-violations-index-2026-11-29.md` (D732) name both destinations in their rationale: VAULT or RETIRE? |

### 6. VAULT folder structure proposal

Proposed layout under `Brain/projects/belay/`; allocation counts sum to the 100 VAULT entries exactly.

| Subfolder | Map categories landing here | Entries |
|---|---|---:|
| `launch/` | Sensitive gitignored pair (`agent-targets-gap.md`, `versioning-public-launch.md`) + `public-launch/commit-map-2026-12-07` commit bookkeeping | 3 |
| `passes/` | Pass prep / verification / relaunch / recon / halt / status notes (A) + entire `wave5-prep/` diagnostic tree (C) | 77 |
| `research/` | Apsis dogfood lessons, constructibility probe (A) + private fit analyses (D) | 5 |
| `worklog/` | Rule-compliance records and index (A r2–r5 + base, D ×2) | 7 |
| `drafts/` | Explicit DRAFT design notes (`it5-runloop-design.md`, `typed-foreigns-design-note.md`) + `learning-katas.draft.md` scratch | 3 |
| `private/` | Conversation-derived records/handoffs/brief and dissent probe artifacts (D ×3, E ×2) | 5 |
| **Total** | | **100** |

