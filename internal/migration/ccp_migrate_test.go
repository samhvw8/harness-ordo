package migration

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/samhvw8/harness-ordo/internal/config"
)

type memCredStore struct {
	items       map[string]memCredItem
	deleteCalls []string
}

type memCredItem struct {
	acct   string
	secret []byte
}

func newMemCredStore() *memCredStore {
	return &memCredStore{items: map[string]memCredItem{}}
}

func (m *memCredStore) Get(key string) ([]byte, string, bool, error) {
	it, ok := m.items[key]
	if !ok {
		return nil, "", false, nil
	}
	return slices.Clone(it.secret), it.acct, true, nil
}

func (m *memCredStore) Set(key, acct string, secret []byte) error {
	m.items[key] = memCredItem{acct: acct, secret: slices.Clone(secret)}
	return nil
}

func (m *memCredStore) Delete(key, _ string) (string, error) {
	m.deleteCalls = append(m.deleteCalls, key)
	delete(m.items, key)
	return "", nil
}

func TestUpgradeLegacyCcp_DryRunFullAndIdempotent(t *testing.T) {
	root := t.TempDir()
	home := filepath.Join(root, "home")
	legacyDir := filepath.Join(home, ".ccp")
	hordoDir := filepath.Join(home, ".hordo")
	geminiDir := filepath.Join(home, ".gemini")
	agyCfgDir := filepath.Join(geminiDir, "config")
	dotsDir := filepath.Join(root, "dotfiles")
	projDir := filepath.Join(root, "project")

	t.Setenv("HOME", home)
	t.Setenv("HORDO_DIR", hordoDir)
	t.Setenv("CCP_DIR", "")
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	t.Setenv("CODEX_HOME", filepath.Join(home, ".codex"))
	t.Setenv("OMP_AGENT_DIR", filepath.Join(home, ".omp", "agent"))
	t.Setenv("OPENCODE_CONFIG_HOME", "")
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("PI_CODING_AGENT_DIR", filepath.Join(home, ".pi", "agent"))

	for _, d := range []string{
		filepath.Join(legacyDir, "hub", "skills", "s1"),
		filepath.Join(legacyDir, "hub", "hooks", "guard"),
		filepath.Join(legacyDir, "profiles", "default", "skills"),
		filepath.Join(legacyDir, "profiles", "work", "skills"),
		filepath.Join(legacyDir, "profiles", "shared"),
		filepath.Join(legacyDir, "accounts", "cl1"),
		filepath.Join(legacyDir, "accounts", "agt1"),
		filepath.Join(legacyDir, "state", "render", "codex", "default"),
		filepath.Join(legacyDir, "state", "harnesses"),
		filepath.Join(geminiDir, "antigravity-cli-ccp-agt1"),
		filepath.Join(agyCfgDir, "plugins", "ccp"),
		filepath.Join(agyCfgDir, "plugins", "user-plugin"),
		filepath.Join(dotsDir, "profiles", "default"),
		projDir,
	} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	// Dotfile-symlinked ccp.toml + dotfile-symlinked settings.json + local settings.json/hooks.json/ccp.lock.
	dotToml := filepath.Join(dotsDir, "ccp.toml")
	if err := os.WriteFile(dotToml, []byte("default_registry = \"skills.sh\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(dotToml, filepath.Join(legacyDir, "ccp.toml")); err != nil {
		t.Fatal(err)
	}
	dotDefaultSettings := filepath.Join(dotsDir, "profiles", "default", "settings.json")
	if err := os.WriteFile(dotDefaultSettings, []byte(`{"hooks":{"PreToolUse":[{"hooks":[{"type":"command","command":"\"$HOME/.ccp/hub/skills/impeccable/scripts/impeccable\" hook"}]}]}}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(dotDefaultSettings, filepath.Join(legacyDir, "profiles", "default", "settings.json")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(legacyDir, "profiles", "work", "settings.json"), []byte(`{"hooks":{"Stop":[{"hooks":[{"type":"command","command":"`+legacyDir+`/profiles/work/hooks/stop.sh"}]}]}}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(legacyDir, "hub", "hooks", "guard", "hooks.json"), []byte(`{"hooks":{"PreToolUse":[{"hooks":[{"type":"command","command":"$HOME/.ccp/hub/hooks/guard/check.sh"}]}]}}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(legacyDir, "ccp.lock"), []byte("version = 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"default", "work"} {
		if err := os.WriteFile(filepath.Join(legacyDir, "profiles", p, "profile.toml"), []byte("version = 3\nname = \""+p+"\"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(legacyDir, "accounts", "cl1", ".ccp-account.toml"), []byte("profile = \"default\"\nharness = \"claude\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(legacyDir, "accounts", "agt1", ".ccp-account.toml"), []byte("harness = \"agy\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// ~/.claude -> .ccp/profiles/default
	claudeDir := filepath.Join(home, ".claude")
	if err := os.Symlink(".ccp/profiles/default", claudeDir); err != nil {
		t.Fatal(err)
	}

	// Keychain items for default, work, and cl1 (and stale keychain cache).
	credStore := newMemCredStore()
	for _, rel := range []string{
		filepath.Join("profiles", "default"),
		filepath.Join("profiles", "work"),
		filepath.Join("accounts", "cl1"),
	} {
		oldSvc := KeychainServiceFor(filepath.Join(legacyDir, rel), false)
		if err := credStore.Set(oldSvc, "samhv", []byte(`{"claudeAiOauth":{"accessToken":"tok-`+filepath.Base(rel)+`"}}`)); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(legacyDir, "state", "keychain-services-cache.json"), []byte(`{"services":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}

	// Legacy plugins/ccp (owned + unowned file) and untouched user-plugin.
	if err := os.WriteFile(filepath.Join(agyCfgDir, "plugins", "ccp", "plugin.json"), []byte(`{"name":"ccp"}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(agyCfgDir, "plugins", "ccp", "hooks.json"), []byte(`{"hooks":{}}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(agyCfgDir, "plugins", "ccp", "user-keep.txt"), []byte("user note\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(agyCfgDir, "plugins", "user-plugin", "plugin.json"), []byte(`{"name":"user-plugin"}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// State files with legacy dir paths + opted-in harnesses.
	agyStateJSON := `{
  "profile": "default",
  "root": "` + filepath.Join(legacyDir, "profiles", "default") + `",
  "files": {
    "plugins/ccp/plugin.json": "h1",
    "plugins/ccp/hooks.json": "h2"
  }
}`
	if err := os.WriteFile(filepath.Join(legacyDir, "state", "agy.json"), []byte(agyStateJSON), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(legacyDir, "state", "codex.json"), []byte(`{"profile":"work","files":{}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(legacyDir, "state", "omp-sync-stamp.json"), []byte(`{"profile":"default"}`), 0o644); err != nil {
		t.Fatal(err)
	}

	// Project mise.toml with CLAUDE_CONFIG_DIR and CCP_CODEX_PROFILE.
	misePath := filepath.Join(projDir, "mise.toml")
	miseBefore := "[env]\n_.path = [\"" + filepath.Join(legacyDir, "bin") + "\"]\nCLAUDE_CONFIG_DIR = \"" + filepath.Join(legacyDir, "profiles", "work") + "\"\nCCP_CODEX_PROFILE = \"work\"\n"
	if err := os.WriteFile(misePath, []byte(miseBefore), 0o644); err != nil {
		t.Fatal(err)
	}

	paths, err := config.ResolvePaths()
	if err != nil {
		t.Fatal(err)
	}

	// 1. Dry-run must plan everything without mutating disk, Keychain, or calling sync.
	var drySynced []string
	dryReport, err := UpgradeLegacyCcp(LegacyMigrateOptions{
		Paths:     paths,
		GeminiDir: geminiDir,
		Cwd:       projDir,
		GOOS:      "darwin",
		DryRun:    true,
		CredStore: credStore,
		SyncHarness: func(_ *config.Paths, h, prof string) error {
			drySynced = append(drySynced, h+":"+prof)
			return nil
		},
	})
	if err != nil {
		t.Fatalf("dry-run error: %v", err)
	}
	if dryReport.Conflict {
		t.Fatalf("unexpected conflict in dry-run: %+v", dryReport)
	}
	if len(drySynced) != 0 {
		t.Fatalf("dry-run invoked SyncHarness: %v", drySynced)
	}
	if _, err := os.Lstat(hordoDir); !os.IsNotExist(err) {
		t.Fatalf("dry-run created %s", hordoDir)
	}
	if _, err := os.Lstat(legacyDir); err != nil {
		t.Fatalf("dry-run removed %s: %v", legacyDir, err)
	}
	if gotMise, _ := os.ReadFile(misePath); string(gotMise) != miseBefore {
		t.Fatalf("dry-run modified mise.toml:\n%s", gotMise)
	}
	if len(credStore.items) != 3 {
		t.Fatalf("dry-run modified Keychain store: %d items", len(credStore.items))
	}
	joinedDry := strings.Join(dryReport.Actions, "\n")
	for _, want := range []string{
		"Move " + legacyDir + " -> " + hordoDir,
		"ccp.toml",
		"Repoint " + claudeDir,
		"Copy Keychain item",
		"antigravity-cli-ccp-agt1",
		"Rewrite legacy paths",
		"Rewrite legacy hook paths",
		"plugins/ccp",
		"Re-sync opted-in harness codex",
		"Re-sync opted-in harness agy",
		"Re-sync opted-in harness omp",
		"mise.toml",
	} {
		if !strings.Contains(joinedDry, want) {
			t.Errorf("dry-run actions missing %q:\n%s", want, joinedDry)
		}
	}

	// Verify dry-run kept hook files untouched.
	if rawDotSettings, _ := os.ReadFile(dotDefaultSettings); !strings.Contains(string(rawDotSettings), "$HOME/.ccp/") {
		t.Fatalf("dry-run modified symlinked dotfile settings.json: %s", rawDotSettings)
	}

	// 2. Real migration run.
	var synced []string
	report, err := UpgradeLegacyCcp(LegacyMigrateOptions{
		Paths:     paths,
		GeminiDir: geminiDir,
		Cwd:       projDir,
		GOOS:      "darwin",
		DryRun:    false,
		CredStore: credStore,
		SyncHarness: func(_ *config.Paths, h, prof string) error {
			synced = append(synced, h+":"+prof)
			return nil
		},
	})
	if err != nil {
		t.Fatalf("UpgradeLegacyCcp error: %v", err)
	}
	if report.Conflict || len(report.Warnings) > 0 {
		t.Fatalf("unexpected conflict/warnings: %+v", report)
	}

	// Verify ~/.ccp moved -> ~/.hordo, dotfile symlink preserved for hordo.toml, hordo.lock renamed.
	if _, err := os.Lstat(legacyDir); !os.IsNotExist(err) {
		t.Errorf("legacyDir %s still exists after move", legacyDir)
	}
	hordoToml := filepath.Join(hordoDir, "hordo.toml")
	if info, err := os.Lstat(hordoToml); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("expected %s to remain a symlink, got err=%v", hordoToml, err)
	}
	if target, err := os.Readlink(hordoToml); err != nil || target != dotToml {
		t.Errorf("hordo.toml symlink target = %q, want %q", target, dotToml)
	}
	if _, err := os.Stat(filepath.Join(hordoDir, "hordo.lock")); err != nil {
		t.Errorf("hordo.lock missing: %v", err)
	}

	// Verify ~/.claude repointed to .hordo/profiles/default.
	if target, err := os.Readlink(claudeDir); err != nil || target != filepath.Join(".hordo", "profiles", "default") {
		t.Errorf("~/.claude symlink = %q (err=%v), want .hordo/profiles/default", target, err)
	}

	// Verify Keychain copied WITHOUT deleting legacy items, and cache deleted.
	if len(credStore.deleteCalls) != 0 {
		t.Errorf("Keychain Delete called unexpectedly: %v", credStore.deleteCalls)
	}
	for _, rel := range []string{
		filepath.Join("profiles", "default"),
		filepath.Join("profiles", "work"),
		filepath.Join("accounts", "cl1"),
	} {
		oldSvc := KeychainServiceFor(filepath.Join(legacyDir, rel), false)
		newSvc := KeychainServiceFor(filepath.Join(hordoDir, rel), false)
		if _, _, ok, _ := credStore.Get(oldSvc); !ok {
			t.Errorf("legacy Keychain item %s was deleted", oldSvc)
		}
		if sec, _, ok, _ := credStore.Get(newSvc); !ok || !strings.Contains(string(sec), filepath.Base(rel)) {
			t.Errorf("new Keychain item %s missing or wrong secret: ok=%v sec=%q", newSvc, ok, sec)
		}
	}
	if _, err := os.Stat(filepath.Join(hordoDir, "state", "keychain-services-cache.json")); !os.IsNotExist(err) {
		t.Errorf("stale keychain-services-cache.json not removed")
	}

	// Verify agy data dir renamed.
	if _, err := os.Stat(filepath.Join(geminiDir, "antigravity-cli-hordo-agt1")); err != nil {
		t.Errorf("antigravity-cli-hordo-agt1 missing: %v", err)
	}
	if _, err := os.Stat(filepath.Join(geminiDir, "antigravity-cli-ccp-agt1")); !os.IsNotExist(err) {
		t.Errorf("antigravity-cli-ccp-agt1 still exists")
	}

	// Verify state/agy.json paths rewritten, plugins/ccp owned files removed, user files untouched, state/render preserved, and hook command paths rewritten.
	agyStateAfter, err := os.ReadFile(filepath.Join(hordoDir, "state", "agy.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(agyStateAfter), legacyDir) || !strings.Contains(string(agyStateAfter), hordoDir) {
		t.Errorf("state/agy.json did not rewrite legacy path:\n%s", agyStateAfter)
	}
	if strings.Contains(string(agyStateAfter), "plugins/ccp/") {
		t.Errorf("state/agy.json still tracks plugins/ccp/: \n%s", agyStateAfter)
	}
	if _, err := os.Stat(filepath.Join(agyCfgDir, "plugins", "ccp", "hooks.json")); !os.IsNotExist(err) {
		t.Errorf("ccp-owned plugins/ccp/hooks.json still exists")
	}
	if _, err := os.Stat(filepath.Join(agyCfgDir, "plugins", "ccp", "user-keep.txt")); err != nil {
		t.Errorf("unowned user-keep.txt in plugins/ccp was deleted: %v", err)
	}
	if _, err := os.Stat(filepath.Join(agyCfgDir, "plugins", "user-plugin", "plugin.json")); err != nil {
		t.Errorf("user-plugin was touched: %v", err)
	}
	if _, err := os.Stat(filepath.Join(hordoDir, "state", "render", "codex", "default")); err != nil {
		t.Errorf("state/render should be preserved for running harnesses, got err=%v", err)
	}
	defaultSettingsLink := filepath.Join(hordoDir, "profiles", "default", "settings.json")
	if info, err := os.Lstat(defaultSettingsLink); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("expected %s to stay a symlink, got err=%v", defaultSettingsLink, err)
	}
	if gotDotSettings, _ := os.ReadFile(dotDefaultSettings); !strings.Contains(string(gotDotSettings), "$HOME/.hordo/hub/skills/impeccable") || strings.Contains(string(gotDotSettings), "$HOME/.ccp/") {
		t.Errorf("symlinked dotfile settings.json hook path not rewritten: %s", gotDotSettings)
	}
	if gotWorkSettings, _ := os.ReadFile(filepath.Join(hordoDir, "profiles", "work", "settings.json")); !strings.Contains(string(gotWorkSettings), hordoDir+"/profiles/work/hooks/stop.sh") || strings.Contains(string(gotWorkSettings), legacyDir) {
		t.Errorf("work settings.json hook path not rewritten: %s", gotWorkSettings)
	}
	if gotHubHook, _ := os.ReadFile(filepath.Join(hordoDir, "hub", "hooks", "guard", "hooks.json")); !strings.Contains(string(gotHubHook), "$HOME/.hordo/hub/hooks/guard/check.sh") || strings.Contains(string(gotHubHook), "$HOME/.ccp/") {
		t.Errorf("hub hooks.json path not rewritten: %s", gotHubHook)
	}

	// Verify harnesses re-synced.
	for _, want := range []string{"codex:work", "agy:default", "omp:default"} {
		if !slices.Contains(synced, want) {
			t.Errorf("missing harness resync %q; got %v", want, synced)
		}
	}

	// Verify mise.toml rewritten.
	miseAfter, _ := os.ReadFile(misePath)
	if strings.Contains(string(miseAfter), ".ccp") || strings.Contains(string(miseAfter), "CCP_") {
		t.Errorf("mise.toml still has legacy references:\n%s", miseAfter)
	}
	for _, want := range []string{
		filepath.Join(hordoDir, "bin"),
		filepath.Join(hordoDir, "profiles", "work"),
		`HORDO_CODEX_PROFILE = "work"`,
	} {
		if !strings.Contains(string(miseAfter), want) {
			t.Errorf("mise.toml missing %q:\n%s", want, miseAfter)
		}
	}

	// 3. Idempotent second run must perform 0 actions and 0 syncs.
	var secondSynced []string
	secondReport, err := UpgradeLegacyCcp(LegacyMigrateOptions{
		Paths:     paths,
		GeminiDir: geminiDir,
		Cwd:       projDir,
		GOOS:      "darwin",
		DryRun:    false,
		CredStore: credStore,
		SyncHarness: func(_ *config.Paths, h, prof string) error {
			secondSynced = append(secondSynced, h+":"+prof)
			return nil
		},
	})
	if err != nil {
		t.Fatalf("second run error: %v", err)
	}
	if len(secondReport.Actions) != 0 || len(secondReport.Warnings) != 0 || len(secondSynced) != 0 {
		t.Errorf("second run was not idempotent: actions=%v warnings=%v synced=%v",
			secondReport.Actions, secondReport.Warnings, secondSynced)
	}
}

func TestUpgradeLegacyCcp_SymlinkedLegacyDir(t *testing.T) {
	root := t.TempDir()
	home := filepath.Join(root, "home")
	dotsCcp := filepath.Join(root, "dots", "ccp")
	legacyDir := filepath.Join(home, ".ccp")
	hordoDir := filepath.Join(home, ".hordo")

	t.Setenv("HOME", home)
	t.Setenv("HORDO_DIR", hordoDir)
	t.Setenv("CLAUDE_CONFIG_DIR", "")

	for _, d := range []string{
		home,
		filepath.Join(dotsCcp, "hub"),
		filepath.Join(dotsCcp, "profiles", "default"),
	} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(dotsCcp, legacyDir); err != nil {
		t.Fatal(err)
	}

	paths, err := config.ResolvePaths()
	if err != nil {
		t.Fatal(err)
	}

	report, err := UpgradeLegacyCcp(LegacyMigrateOptions{
		Paths:     paths,
		GeminiDir: filepath.Join(home, ".gemini"),
		GOOS:      "linux",
	})
	if err != nil {
		t.Fatalf("symlinked legacy migrate: %v", err)
	}
	if report.Conflict {
		t.Fatalf("unexpected conflict: %+v", report)
	}
	info, err := os.Lstat(hordoDir)
	if err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("expected %s to be a symlink, got err=%v", hordoDir, err)
	}
	target, err := os.Readlink(hordoDir)
	if err != nil || target != dotsCcp {
		t.Errorf("symlink target = %q, want %q", target, dotsCcp)
	}
	if _, err := os.Stat(filepath.Join(dotsCcp, "hub")); err != nil {
		t.Errorf("original symlink target was moved or damaged: %v", err)
	}

	// Second run on symlinked dir must be idempotent and NOT report dual-init conflict.
	report2, err := UpgradeLegacyCcp(LegacyMigrateOptions{
		Paths:     paths,
		GeminiDir: filepath.Join(home, ".gemini"),
		GOOS:      "linux",
	})
	if err != nil {
		t.Fatalf("second run error: %v", err)
	}
	if report2.Conflict || len(report2.Actions) != 0 {
		t.Errorf("second run on symlinked root not idempotent: %+v", report2)
	}
}

func TestUpgradeLegacyCcp_DualInitConflict(t *testing.T) {
	root := t.TempDir()
	home := filepath.Join(root, "home")
	legacyDir := filepath.Join(home, ".ccp")
	hordoDir := filepath.Join(home, ".hordo")

	t.Setenv("HOME", home)
	t.Setenv("HORDO_DIR", hordoDir)
	t.Setenv("CLAUDE_CONFIG_DIR", "")

	for _, d := range []string{
		filepath.Join(legacyDir, "hub"),
		filepath.Join(hordoDir, "hub"),
	} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(legacyDir, "ccp.toml"), []byte("legacy = true\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(hordoDir, "hordo.toml"), []byte("hordo = true\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	paths, err := config.ResolvePaths()
	if err != nil {
		t.Fatal(err)
	}
	report, err := UpgradeLegacyCcp(LegacyMigrateOptions{
		Paths:     paths,
		GeminiDir: filepath.Join(home, ".gemini"),
		GOOS:      "linux",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !report.Conflict {
		t.Fatalf("expected Conflict = true when both hubs exist")
	}
	if len(report.Warnings) == 0 || !strings.Contains(report.Warnings[0], "refusing to overwrite") {
		t.Errorf("expected conflict warning, got %v", report.Warnings)
	}
	if data, _ := os.ReadFile(filepath.Join(hordoDir, "hordo.toml")); string(data) != "hordo = true\n" {
		t.Errorf("hordo.toml was modified during conflict: %q", data)
	}
}

func TestUpgradeLegacyCcp_SyncWarningNonFatal(t *testing.T) {
	root := t.TempDir()
	home := filepath.Join(root, "home")
	legacyDir := filepath.Join(home, ".ccp")
	hordoDir := filepath.Join(home, ".hordo")

	t.Setenv("HOME", home)
	t.Setenv("HORDO_DIR", hordoDir)
	t.Setenv("CLAUDE_CONFIG_DIR", "")

	for _, d := range []string{
		filepath.Join(legacyDir, "hub"),
		filepath.Join(legacyDir, "profiles", "default"),
		filepath.Join(legacyDir, "state"),
	} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(legacyDir, "state", "codex.json"), []byte(`{"profile":"default"}`), 0o644); err != nil {
		t.Fatal(err)
	}

	paths, err := config.ResolvePaths()
	if err != nil {
		t.Fatal(err)
	}
	report, err := UpgradeLegacyCcp(LegacyMigrateOptions{
		Paths:     paths,
		GeminiDir: filepath.Join(home, ".gemini"),
		GOOS:      "linux",
		SyncHarness: func(_ *config.Paths, h, _ string) error {
			return errors.New("boom-" + h)
		},
	})
	if err != nil {
		t.Fatalf("expected non-fatal warning, got error: %v", err)
	}
	if len(report.Warnings) == 0 || !strings.Contains(report.Warnings[0], "boom-codex") {
		t.Errorf("expected sync warning, got %v", report.Warnings)
	}
}

func TestUpgradeLegacyCcp_ExternalDotfileSymlinksAndIdempotent(t *testing.T) {
	root := t.TempDir()
	home := filepath.Join(root, "home")
	hordoDir := filepath.Join(home, ".hordo")
	dotsHordo := filepath.Join(home, ".dotfiles", "home", ".hordo")
	dotsCcpLive := filepath.Join(home, ".dotfiles", "home", ".ccp")

	t.Setenv("HOME", home)
	t.Setenv("HORDO_DIR", hordoDir)
	t.Setenv("CCP_DIR", "")
	t.Setenv("CLAUDE_CONFIG_DIR", "")

	for _, d := range []string{
		filepath.Join(hordoDir, "hub", "agents"),
		filepath.Join(hordoDir, "hub", "skills", "gone"),
		filepath.Join(hordoDir, "profiles", "default"),
		filepath.Join(hordoDir, "sources", "third-party"),
		filepath.Join(hordoDir, "state"),
		filepath.Join(dotsHordo, "hub", "agents"),
		filepath.Join(dotsCcpLive, "hub", "agents"),
	} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	// Valid targets in dotfiles home/.hordo.
	if err := os.WriteFile(filepath.Join(dotsHordo, "hordo.toml"), []byte("default_registry = \"skills.sh\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dotsHordo, "hordo.lock"), []byte("version = 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dotsHordo, "hub", "agents", "a.md"), []byte("# agent a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dotsHordo, "hub", "agents", "rel.md"), []byte("# agent rel\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Live .ccp symlink target (must remain untouched).
	if err := os.WriteFile(filepath.Join(dotsCcpLive, "hub", "agents", "live.md"), []byte("# live\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Broken external .ccp symlinks in ~/.hordo.
	cfgLink := filepath.Join(hordoDir, "hordo.toml")
	lockLink := filepath.Join(hordoDir, "hordo.lock")
	absAgentLink := filepath.Join(hordoDir, "hub", "agents", "a.md")
	relAgentLink := filepath.Join(hordoDir, "hub", "agents", "rel.md")
	liveAgentLink := filepath.Join(hordoDir, "hub", "agents", "live.md")
	goneLink := filepath.Join(hordoDir, "hub", "skills", "gone", "SKILL.md")
	sourceLink := filepath.Join(hordoDir, "sources", "third-party", "link.md")

	if err := os.Symlink(filepath.Join(home, ".dotfiles", "home", ".ccp", "ccp.toml"), cfgLink); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(home, ".dotfiles", "home", ".ccp", "ccp.lock"), lockLink); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(home, ".dotfiles", "home", ".ccp", "hub", "agents", "a.md"), absAgentLink); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join("..", "..", "..", ".dotfiles", "home", ".ccp", "hub", "agents", "rel.md"), relAgentLink); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(dotsCcpLive, "hub", "agents", "live.md"), liveAgentLink); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(home, ".dotfiles", "home", ".ccp", "hub", "skills", "gone", "SKILL.md"), goneLink); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(home, ".dotfiles", "home", ".ccp", "hub", "agents", "a.md"), sourceLink); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(hordoDir, "state", "codex.json"), []byte(`{"profile":"default","files":{}}`), 0o644); err != nil {
		t.Fatal(err)
	}

	paths, err := config.ResolvePaths()
	if err != nil {
		t.Fatal(err)
	}

	// 1. Dry-run plans repoint + warns on dangling .ccp link without mutating.
	var drySynced []string
	dryReport, err := UpgradeLegacyCcp(LegacyMigrateOptions{
		Paths:     paths,
		GeminiDir: filepath.Join(home, ".gemini"),
		GOOS:      "linux",
		DryRun:    true,
		SyncHarness: func(_ *config.Paths, h, prof string) error {
			drySynced = append(drySynced, h+":"+prof)
			return nil
		},
	})
	if err != nil {
		t.Fatalf("dry-run error: %v", err)
	}
	if len(drySynced) != 0 {
		t.Fatalf("dry-run called SyncHarness: %v", drySynced)
	}
	if got, _ := os.Readlink(cfgLink); !strings.Contains(got, ".ccp") {
		t.Fatalf("dry-run modified hordo.toml symlink: %q", got)
	}
	if joined := strings.Join(dryReport.Actions, "\n"); !strings.Contains(joined, "Repoint 4 external dotfile symlink(s) from .ccp -> .hordo") {
		t.Fatalf("dry-run missing external repoint action:\n%s", joined)
	}
	if joinedW := strings.Join(dryReport.Warnings, "\n"); !strings.Contains(joinedW, "1 broken symlink(s)") || !strings.Contains(joinedW, "hub/skills/gone/SKILL.md") {
		t.Fatalf("dry-run missing dangling .ccp warning:\n%s", joinedW)
	}

	// 2. Apply repoints broken external links, leaves live and sources/ links alone, and triggers SyncHarness.
	var synced []string
	applyReport, err := UpgradeLegacyCcp(LegacyMigrateOptions{
		Paths:     paths,
		GeminiDir: filepath.Join(home, ".gemini"),
		GOOS:      "linux",
		SyncHarness: func(_ *config.Paths, h, prof string) error {
			synced = append(synced, h+":"+prof)
			return nil
		},
	})
	if err != nil {
		t.Fatalf("apply error: %v", err)
	}
	if len(synced) != 1 || synced[0] != "codex:default" {
		t.Fatalf("synced = %v, want [codex:default]", synced)
	}
	if got, _ := os.Readlink(cfgLink); got != filepath.Join(dotsHordo, "hordo.toml") {
		t.Errorf("hordo.toml symlink = %q, want %q", got, filepath.Join(dotsHordo, "hordo.toml"))
	}
	if got, _ := os.Readlink(lockLink); got != filepath.Join(dotsHordo, "hordo.lock") {
		t.Errorf("hordo.lock symlink = %q, want %q", got, filepath.Join(dotsHordo, "hordo.lock"))
	}
	if got, _ := os.Readlink(absAgentLink); got != filepath.Join(dotsHordo, "hub", "agents", "a.md") {
		t.Errorf("abs agent symlink = %q", got)
	}
	if got, _ := os.Readlink(relAgentLink); got != filepath.Join("..", "..", "..", ".dotfiles", "home", ".hordo", "hub", "agents", "rel.md") {
		t.Errorf("rel agent symlink = %q", got)
	}
	if got, _ := os.Readlink(liveAgentLink); got != filepath.Join(dotsCcpLive, "hub", "agents", "live.md") {
		t.Errorf("live .ccp symlink was changed: %q", got)
	}
	if got, _ := os.Readlink(sourceLink); !strings.Contains(got, ".ccp") {
		t.Errorf("sources/ symlink should be skipped: %q", got)
	}
	if joinedW := strings.Join(applyReport.Warnings, "\n"); !strings.Contains(joinedW, "hub/skills/gone/SKILL.md") {
		t.Errorf("apply missing dangling warning: %s", joinedW)
	}

	// 3. Re-run after removing gone link reports zero actions and zero warnings.
	if err := os.Remove(goneLink); err != nil {
		t.Fatal(err)
	}
	reReport, err := UpgradeLegacyCcp(LegacyMigrateOptions{
		Paths:     paths,
		GeminiDir: filepath.Join(home, ".gemini"),
		GOOS:      "linux",
		SyncHarness: func(_ *config.Paths, h, prof string) error {
			return nil
		},
	})
	if err != nil {
		t.Fatalf("second apply error: %v", err)
	}
	if len(reReport.Actions) != 0 || len(reReport.Warnings) != 0 {
		t.Fatalf("second run not idempotent: actions=%v warnings=%v", reReport.Actions, reReport.Warnings)
	}
}
