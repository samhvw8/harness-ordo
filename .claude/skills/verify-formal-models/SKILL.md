---
name: verify-formal-models
description: Formal TLA+ (`everystate`) and Lean 4.34.1 verification of hordo's immutable render publishing, account lock exclusion, owned-file sync/reset crash safety, precedence lattice, and usage-pick ordering. Load whenever editing `internal/store`, `internal/plan`, `internal/tree`, `internal/harness`, `internal/profile`, `internal/accountusage`, `internal/migration`, `cmd/run.go`, `cmd/account.go`, `cmd/account_ops.go`, or `cmd/reset.go`.
disable-model-invocation: true
---

# Verify Formal Models

This skill covers `hordo`'s formal verification suite (`2` TLA+ specs checked for both safety and liveness, plus `2` Lean 4.34.1 stdlib-only proof modules).

## Model Files & Properties

| File | Configs / Scope | Properties Verified | Covered Go Packages |
|------|-----------------|---------------------|---------------------|
| `verify/formal/ImmutableRenderAndAccount.tla` | `.cfg` (safety), `_Liveness.cfg` (liveness), `.view.json` | `TypeOK`, `NoHalfWrittenSnapshot`, `MutexLock`, `NoStartAfterRemove`, `ActiveSnapshotNeverPruned`, `DeletedOnlyAfterLock`; liveness: `PublishCompletes`, `LifecycleFinishes` | `internal/store`, `internal/profile` (`render*.go`), `cmd/run.go`, `cmd/account.go`, `cmd/account_ops.go` |
| `verify/formal/OwnedSyncAndReset.tla` | `.cfg` (safety), `_Liveness.cfg` (liveness), `.view.json` | `TypeOK`, `UserEditNeverOverwritten`, `CrashPreservesOwnership`, `ResetLeavesUserFileIntact`; liveness: `ResetEventuallyCompletes` | `internal/tree`, `internal/harness`, `internal/migration` (`resetter.go`), `cmd/reset.go` |
| `verify/formal/lean/PlanAndPickProofs.lean` | Lean 4.34.1 (stdlib only) | `bypass_clears_overrides_and_auto_rules`, `env_override_beats_workspace_for_non_claude`, `claude_ignores_harness_env_override`, `profile_rule_beats_global_rule`, `pickBest_mem`, `pickBest_never_picks_ended_subscription`, `pickBest_total_when_eligible_nonempty` | `internal/plan`, `internal/accountusage`, `cmd/which.go`, `cmd/use.go`, `cmd/run.go` |
| `verify/formal/lean/TreeAndIsolationProofs.lean` | Lean 4.34.1 (stdlib only) | `distinct_digest_disjoint_path`, `sync_never_clobbers_user_file`, `sync_never_clobbers_untracked_owned_edit`, `reset_leaves_user_file_intact`, `claude_never_uses_other_profile_account`, `profileless_accounts_cannot_run_claude` | `internal/tree`, `internal/store`, `internal/profile` (`accounts.go`, `render*.go`), `internal/migration` |

## Run Verification

Run the full E2E, property, TLA+ safety+liveness, and Lean 4 harness:

```sh
bash scripts/verify.sh
```

Run fuzzing across all `7` Go fuzz targets plus TLA+ simulation (`-simulate num=5000`):

```sh
bash scripts/verify.sh --fuzz
```

Run individual checks directly:

```sh
EVERYSTATE="${XDG_DATA_HOME:-$HOME/.local/share}/mise/installs/github-mattzcarey-everystate/latest/everystate"
"$EVERYSTATE" -config verify/formal/ImmutableRenderAndAccount.cfg verify/formal/ImmutableRenderAndAccount.tla
"$EVERYSTATE" -config verify/formal/ImmutableRenderAndAccount_Liveness.cfg verify/formal/ImmutableRenderAndAccount.tla
"$EVERYSTATE" -config verify/formal/OwnedSyncAndReset.cfg verify/formal/OwnedSyncAndReset.tla
"$EVERYSTATE" -config verify/formal/OwnedSyncAndReset_Liveness.cfg verify/formal/OwnedSyncAndReset.tla

LEAN="${XDG_DATA_HOME:-$HOME/.local/share}/mise/installs/http-lean/4.34.1/bin/lean"
"$LEAN" -E warning verify/formal/lean/PlanAndPickProofs.lean
"$LEAN" -E warning verify/formal/lean/TreeAndIsolationProofs.lean
```

Confirm exit code `0` for every check and zero Lean warnings/errors (no `sorryAx` or custom axioms).

## Interpreting Failures & Updating

- **Invariant or theorem failure:** If the model matches your Go change and a property fails, fix the Go code — **never** weaken an invariant or theorem statement to make it pass.
- **Modeling mismatch:** If an intentional Go change alters guards or transitions, update only the matching TLA+ action or Lean definition and cite the affected Go package/function.
- **Visualization:** Render statecharts into a scratch dir outside the repo using `/statechart` or `eleganchart` (using the `.view.json` sidecar files).
