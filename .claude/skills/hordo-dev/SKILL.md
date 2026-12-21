---
name: hordo-dev
description: "Develop, debug, and extend hordo (Harness Ordo CLI). Use when modifying Cobra commands, harness isolation/renders, caching, profile/hub/source logic, settings generation, migrations, symlinks, or tests in Go. For using hordo as a CLI user, use the `hordo` skill."
---

# hordo Development

Go CLI (`github.com/samhvw8/harness-ordo`) for managing profiles, cross-harness Hook IR, and multi-account isolation across unmodified AI coding harnesses (`claude`, `agy`, `codex`, `opencode`, `omp`, `pi`) through a central hub (`~/.hordo/`).

## Architecture

```text
cmd/                    # Feature-grouped Cobra commands; keep thin and delegate to internal/
└── hordo/              # Binary entry point (go build -o hordo ./cmd/hordo)
internal/
├── accountusage/       # OAuth usage/profile polling & --account auto selection
├── config/             # Path resolution, HordoConfig (hordo.toml), HordoLock (hordo.lock), hook JSON types
├── harness/            # Unified six-harness registry & integration layer
├── hookadapt/          # Canonical two-layer Hook IR shared by AgyCodec and CodexCodec
├── hub/                # Hub scanning, item management, settings templates, bundles, item validation
├── migration/          # Init, reset, legacy ccp->hordo migration (ccp_migrate.go), keychain cache
├── plan/               # Precedence lattice & plan resolution
├── profile/            # Profile CRUD, manifests, settings, drift, harness sync, immutable renders
├── source/             # Source system (Registry -> Provider -> Installer, shadow links, hordo.toml)
├── store/              # Atomic writes, content-addressed snapshot store, locking primitives
├── symlink/            # Platform-specific symlink operations (unix/windows build tags)
└── tree/               # Owned-file tree hashing & write-ahead syncer
```

## Patterns

### Adding or Updating Commands
1. Group commands by feature in `cmd/<command>.go` (split large helpers into `cmd/<area>_ops.go`, `cmd/helpers.go`, or `cmd/envfile.go` rather than one file per subcommand).
2. Keep `cmd/` thin: validate flags/args, call `internal/`, and format output.
3. Update `TestCLIFlagContracts` in `cmd/doctor_contract_test.go` whenever adding, renaming, or removing top-level commands, aliases, or key flags (`hordo run` uses `DisableFlagParsing: true` + `parseRunArgs` in `cmd/run.go`).
4. Respect the **7-concept budget** (6 in use): prefer flags on existing commands over adding new top-level commands.

### Profile Safety & Nil Checks
- Always validate profile names through `profile.ValidateProfileName` (`Manager.{Get,Create,Delete,Exists}` in `internal/profile/profile.go` and `cmd/profile.go`) to block path traversal, hidden names, whitespace, and `"shared"`.
- `Manager.Get(name)` returns `(nil, nil)` when the profile directory does not exist; always check `err != nil || p == nil` before dereferencing `*profile.Profile`.

### Harnesses, Per-Session Isolation & Caching
- **Global follow:** commands changing the active profile or hub links call `followHarnesses` (`cmd/follow.go`). `hordo profile sync` runs full `OmpSync` when opted in plus `syncNamedHarnesses` (`builtinHarnesses` in `cmd/profile_ops.go`) for `--harness`.
- **Per-session isolated renders (`internal/profile/render*.go`):** `hordo run` renders content-addressed immutable workspaces under `~/.hordo/state/render/<harness>/<key>/` (`render.go`, `render_agy.go`, `render_codex.go`, `render_opencode.go`, `render_omp.go`, `render_pi.go`, `frontmatter.go`).
- **Fingerprint & stamp invariants:**
  - Every input read during render or `OmpSync` must be hashed in `computeRenderFingerprint` (`render.go`) and `ompGlobalFingerprint` (`omp.go`): `hub.BundleManifestFile` (`bundle.yaml`), `hashManifestRules` (for unlinked harness-scoped hub rules), `hashHookDir`/`hashHooksUnderDir` (profile, manifest, and bundle hooks for `agy` and `codex`), dual `follow` stats for `agyAllowlistEntries`, and global `plugins/*/mcp_config.json`.
  - Keep `ompGlobalConfigUsesClaudeProvider` (`omp.go`) fail-closed (`return true` when `~/.omp/agent/config.yml` is missing or unreadable YAML) so fast-path `omp` launches never leak `~/.claude` from another active profile.
- **CLI help contract & live probe:** `harness_contract.go` verifies CLI flag/subcommand parity and live `omp` zero-leak isolation (`hordo doctor --probe`).
- **Global & per-harness shims (`cmd/use.go`, `cmd/envfile.go`):** `hordo init` / `hordo migrate` install global pass-through shims in `~/.hordo/bin/` (`claude`, `agy`, `codex`, `opencode`, `omp`, `pi`). Precedence: `HORDO_<H>_PROFILE` > workspace `CLAUDE_CONFIG_DIR` > global `~/.claude` default (`HORDO_BYPASS=1` bypasses; legacy `CCP_*` env vars remain accepted as fallbacks).
- **Test hygiene:** keep harness tests in scratch `HOME` (`accountCmdEnv`); if running a local `./hordo` build touches `~/.gemini/config/plugins/hordo/hooks.json`, re-run the installed `hordo agy sync` afterward.

### Sources, Settings, Migrations, Symlinks
- **Source system (`internal/source/`):** three layers — `registry*.go` (skills.sh, GitHub), `provider.go` (shared `fetchJSON` + `provider_git.go`, `provider_http.go`), and `installer.go` (`shadow.go`), with shared types/errors/URL/follow helpers in `types.go`.
- **Settings generation:** single-function pipeline `profile.GenerateSettings(manifest, paths, profileDir)` (`generator.go`) + `GenerateSettingsHooks` (`settings_generator.go`); never re-introduce processor chains or key fragments.
- **Migrations (`internal/migration/`):** `ccp_migrate.go` performs idempotent `~/.ccp` -> `~/.hordo` upgrades (preserving live `state/render/` dirs and rewriting legacy hook command paths through dotfile symlinks); macOS `KeychainStore.ListServices` (`credentials.go`) caches `login.keychain-db` service dumps keyed by path, size, mtime, and prefix.
- **Symlinks (`internal/symlink/`):** prefer relative symlinks; on macOS handle `/var` -> `/private/var` via `filepath.EvalSymlinks()`, and resolve relative `os.Readlink` targets with `filepath.Dir(link)` before `os.Stat`.

## Anti-Patterns (Do NOT Re-introduce)

| Pattern | Why Removed |
|---------|-------------|
| Engines / Contexts | Premature abstraction for solo-dev CLI |
| Setting fragments | Per-key YAML replaced by full templates |
| `CLAUDE.md` `@import` parsing | High complexity for niche usage |
| Processor interface chains | Direct functions (`GenerateSettings`) suffice |
| Configurable data sharing | All session data dirs share unconditionally |
| Force-updating git tags | Prevents GitHub release CI from re-running |

## Build, Test & Verification

```bash
go build -o hordo ./cmd/hordo                                  # or: mise run build
go test -race -count=1 ./...                                   # Full suite with race detector
go vet ./...
bash scripts/verify.sh                                         # E2E + properties + TLA+ (safety & liveness) + Lean 4
bash scripts/verify.sh --fuzz                                  # All 7 Go fuzz targets + TLA+ simulation
codegraph cycles                                               # Must report 0 circular imports
okf validate .okf --strict                                     # Check OKF docs (v0.3)
```

Read project knowledge with `okf find <query>` and `okf show <path#section>` before editing an unfamiliar area (`architecture/package-layout.md`, `cli/command-reference.md`, `decisions/harness-profile-management.md`, `decisions/rebrand-harness-ordo.md`).
