/*
 Copyright (C) 2026 fkzys <fkzys@proton.me>
                    https://github.com/fkzys/dotm

 SPDX-License-Identifier: AGPL-3.0-or-later

 You should have received a copy of the GNU Affero General Public License
 along with this program.  If not, see <https://www.gnu.org/licenses/>.
*/

package engine

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"dotm/internal/config"
	"dotm/internal/prompt"
)

// ─── isValidShell ────────────────────────────────────────────────────────────

func TestIsValidShell(t *testing.T) {
	tests := []struct {
		name  string
		shell string
		want  bool
	}{
		{"bare bash", "bash", true},
		{"bare sh", "sh", true},
		{"bare zsh", "zsh", true},
		{"bare fish", "fish", true},
		{"abs /bin/bash", "/bin/bash", true},
		{"abs /bin/sh", "/bin/sh", true},
		{"abs /bin/zsh", "/bin/zsh", true},
		{"abs /bin/fish", "/bin/fish", true},
		{"abs /usr/bin/bash", "/usr/bin/bash", true},
		{"abs /usr/bin/zsh", "/usr/bin/zsh", true},
		{"unknown bare", "dash", false},
		{"relative path", "bin/bash", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := isValidShell(tt.shell)
			if got != tt.want {
				t.Errorf("isValidShell(%q) = %v, want %v", tt.shell, got, tt.want)
			}
		})
	}
}

func TestIsValidShellAbsolutePath(t *testing.T) {
	tmp := t.TempDir()

	execPath := filepath.Join(tmp, "myshell")
	if err := os.WriteFile(execPath, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	nonExecPath := filepath.Join(tmp, "notshell")
	if err := os.WriteFile(nonExecPath, []byte("data"), 0o644); err != nil {
		t.Fatal(err)
	}

	dirPath := filepath.Join(tmp, "dirshell")
	if err := os.Mkdir(dirPath, 0o755); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name  string
		shell string
		want  bool
	}{
		{"existing executable", execPath, true},
		{"existing non-executable", nonExecPath, false},
		{"directory", dirPath, false},
		{"nonexistent", filepath.Join(tmp, "doesnotexist"), false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := isValidShell(tt.shell)
			if got != tt.want {
				t.Errorf("isValidShell(%q) = %v, want %v", tt.shell, got, tt.want)
			}
		})
	}
}

// ─── applyPerms fallback (no perms.tmpl → default 0o644) ────────────────────

func TestApplyPermsFallback(t *testing.T) {
	sourceDir := t.TempDir()
	destDir := t.TempDir()

	cfgContent := `dest = "` + destDir + `"`
	if err := os.WriteFile(filepath.Join(sourceDir, "dotm.toml"), []byte(cfgContent), 0o644); err != nil {
		t.Fatal(err)
	}

	filesDir := filepath.Join(sourceDir, "files")
	if err := os.MkdirAll(filepath.Join(filesDir, ".config"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(filesDir, ".config", "test.conf"), []byte("content"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Do NOT create a perms.tmpl file.
	cfg, err := config.Load(filepath.Join(sourceDir, "dotm.toml"))
	if err != nil {
		t.Fatalf("load config: %v", err)
	}

	state := &prompt.State{
		Data:         make(map[string]any),
		ScriptHashes: make(map[string]string),
	}

	eng, err := New(cfg, state, sourceDir, false)
	if err != nil {
		t.Fatalf("new engine: %v", err)
	}

	err = eng.Apply(ScopeFiles)
	if err != nil {
		t.Fatalf("apply: %v", err)
	}

	destPath := filepath.Join(destDir, ".config", "test.conf")
	info, err := os.Stat(destPath)
	if err != nil {
		t.Fatalf("stat dest: %v", err)
	}

	// Verify permissions: should be 0o644 (fallback), not 0o600 (initial write).
	got := info.Mode().Perm()
	want := os.FileMode(0o644)
	if got != want {
		t.Errorf("permissions = %04o, want %04o", got, want)
	}
}

func TestApplyPermsFallbackDoesNotOverrideExplicitPerms(t *testing.T) {
	sourceDir := t.TempDir()
	destDir := t.TempDir()

	cfgContent := `dest = "` + destDir + `"`
	if err := os.WriteFile(filepath.Join(sourceDir, "dotm.toml"), []byte(cfgContent), 0o644); err != nil {
		t.Fatal(err)
	}

	filesDir := filepath.Join(sourceDir, "files")
	if err := os.MkdirAll(filepath.Join(filesDir, ".config"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(filesDir, ".config", "test.conf"), []byte("content"), 0o644); err != nil {
		t.Fatal(err)
	}

	permsContent := `.config/** 0600 - -` + "\n"
	if err := os.WriteFile(filepath.Join(sourceDir, "perms.tmpl"), []byte(permsContent), 0o644); err != nil {
		t.Fatal(err)
	}

	cfg, err := config.Load(filepath.Join(sourceDir, "dotm.toml"))
	if err != nil {
		t.Fatalf("load config: %v", err)
	}

	state := &prompt.State{
		Data:         make(map[string]any),
		ScriptHashes: make(map[string]string),
	}

	eng, err := New(cfg, state, sourceDir, false)
	if err != nil {
		t.Fatalf("new engine: %v", err)
	}

	err = eng.Apply(ScopeFiles)
	if err != nil {
		t.Fatalf("apply: %v", err)
	}

	destPath := filepath.Join(destDir, ".config", "test.conf")
	info, err := os.Stat(destPath)
	if err != nil {
		t.Fatalf("stat dest: %v", err)
	}

	// Explicit perms.tmpl should override the 0o644 fallback.
	got := info.Mode().Perm()
	want := os.FileMode(0o600)
	if got != want {
		t.Errorf("permissions = %04o, want %04o", got, want)
	}
}

func TestApplyPermsFallbackDryRun(t *testing.T) {
	sourceDir := t.TempDir()
	destDir := t.TempDir()

	cfgContent := `dest = "` + destDir + `"`
	if err := os.WriteFile(filepath.Join(sourceDir, "dotm.toml"), []byte(cfgContent), 0o644); err != nil {
		t.Fatal(err)
	}

	filesDir := filepath.Join(sourceDir, "files")
	if err := os.MkdirAll(filepath.Join(filesDir, ".config"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(filesDir, ".config", "test.conf"), []byte("content"), 0o644); err != nil {
		t.Fatal(err)
	}

	// No perms.tmpl file.
	cfg, err := config.Load(filepath.Join(sourceDir, "dotm.toml"))
	if err != nil {
		t.Fatalf("load config: %v", err)
	}

	state := &prompt.State{
		Data:         make(map[string]any),
		ScriptHashes: make(map[string]string),
	}

	eng, err := New(cfg, state, sourceDir, true) // dryRun = true
	if err != nil {
		t.Fatalf("new engine: %v", err)
	}

	err = eng.Apply(ScopeFiles)
	if err != nil {
		t.Fatalf("apply: %v", err)
	}

	// In dry-run mode, the file should NOT be written at all.
	destPath := filepath.Join(destDir, ".config", "test.conf")
	if _, err := os.Stat(destPath); err == nil {
		t.Error("expected file NOT to exist in dry-run mode")
	}
}

// ─── Initial file permissions (0o600) before applyPerms corrects them ───────

func TestWalkAndWriteInitialPermissions(t *testing.T) {
	sourceDir := t.TempDir()
	destDir := t.TempDir()

	filesDir := filepath.Join(sourceDir, "files", ".config")
	if err := os.MkdirAll(filesDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(filesDir, "secret.conf"), []byte("secret=value"), 0o644); err != nil {
		t.Fatal(err)
	}

	cfg := &config.Config{
		Dest:  destDir,
		Shell: "bash",
	}
	state := &prompt.State{
		Data:         make(map[string]any),
		ScriptHashes: make(map[string]string),
	}

	eng, err := New(cfg, state, sourceDir, false)
	if err != nil {
		t.Fatalf("new engine: %v", err)
	}

	// walkAndWrite writes files with 0o600, then applyPerms corrects to 0o644.
	written, err := eng.walkAndWrite()
	if err != nil {
		t.Fatalf("walkAndWrite: %v", err)
	}
	if len(written) < 1 {
		t.Fatalf("expected at least 1 written path, got %d", len(written))
	}

	// At this point, before applyPerms, the file should still be 0o600.
	destPath := filepath.Join(destDir, ".config", "secret.conf")
	info, err := os.Stat(destPath)
	if err != nil {
		t.Fatalf("stat dest: %v", err)
	}
	got := info.Mode().Perm()
	want := os.FileMode(0o600)
	if got != want {
		t.Errorf("permissions before applyPerms = %04o, want %04o", got, want)
	}

	// Now call applyPerms — it should lift to 0o644 (no perms.tmpl file).
	if err := eng.applyPerms(written); err != nil {
		t.Fatalf("applyPerms: %v", err)
	}

	info, err = os.Stat(destPath)
	if err != nil {
		t.Fatalf("stat dest after applyPerms: %v", err)
	}
	got = info.Mode().Perm()
	want = os.FileMode(0o644)
	if got != want {
		t.Errorf("permissions after applyPerms = %04o, want %04o", got, want)
	}
}

// ─── stripTmplSuffix ────────────────────────────────────────────────────────

func TestStripTmplSuffix(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{"with .tmpl", "config.conf.tmpl", "config.conf"},
		{"nested .tmpl", ".config/app/settings.tmpl", ".config/app/settings"},
		{"no .tmpl", "config.conf", "config.conf"},
		{"only .tmpl", ".tmpl", ""},
		{"empty", "", ""},
		{"double .tmpl", "file.tmpl.tmpl", "file.tmpl"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := stripTmplSuffix(tt.input)
			if got != tt.want {
				t.Errorf("stripTmplSuffix(%q) = %q, want %q", tt.input, got, tt.want)
			}
		})
	}
}

// ─── writeTmp ───────────────────────────────────────────────────────────────

func TestWriteTmp(t *testing.T) {
	content := []byte("test content")
	path, err := writeTmp("dotm-test-", content)
	if err != nil {
		t.Fatalf("writeTmp: %v", err)
	}
	defer func() { _ = os.Remove(path) }()

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read tmp: %v", err)
	}
	if string(data) != string(content) {
		t.Errorf("content = %q, want %q", data, content)
	}

	// Verify file is in secure temp dir, not /tmp.
	if filepath.Dir(path) == "/tmp" {
		t.Error("writeTmp should not use /tmp directly")
	}
}

func TestWriteTmpEmptyContent(t *testing.T) {
	path, err := writeTmp("dotm-empty-", nil)
	if err != nil {
		t.Fatalf("writeTmp: %v", err)
	}
	defer func() { _ = os.Remove(path) }()

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read tmp: %v", err)
	}
	if len(data) != 0 {
		t.Errorf("expected empty content, got %q", data)
	}
}

// ─── fileContent ────────────────────────────────────────────────────────────

func TestFileContent(t *testing.T) {
	sourceDir := t.TempDir()
	filesDir := filepath.Join(sourceDir, "files", ".config")
	if err := os.MkdirAll(filesDir, 0o755); err != nil {
		t.Fatal(err)
	}

	plainPath := filepath.Join(filesDir, "plain.conf")
	if err := os.WriteFile(plainPath, []byte("plain content"), 0o644); err != nil {
		t.Fatal(err)
	}

	tmplPath := filepath.Join(filesDir, "templated.conf.tmpl")
	if err := os.WriteFile(tmplPath, []byte("hostname: {{ .hostname }}"), 0o644); err != nil {
		t.Fatal(err)
	}

	cfg := &config.Config{
		Dest:  t.TempDir(),
		Shell: "bash",
	}
	state := &prompt.State{
		Data:         make(map[string]any),
		ScriptHashes: make(map[string]string),
	}

	eng, err := New(cfg, state, sourceDir, false)
	if err != nil {
		t.Fatalf("new engine: %v", err)
	}

	plainContent, err := eng.fileContent(plainPath, ".config/plain.conf")
	if err != nil {
		t.Fatalf("fileContent(plain): %v", err)
	}
	if string(plainContent) != "plain content" {
		t.Errorf("plain content = %q, want %q", plainContent, "plain content")
	}

	tmplContent, err := eng.fileContent(tmplPath, ".config/templated.conf.tmpl")
	if err != nil {
		t.Fatalf("fileContent(tmpl): %v", err)
	}
	if len(tmplContent) == 0 {
		t.Error("tmpl content should not be empty")
	}
}

// ─── execScript ─────────────────────────────────────────────────────────────

func TestExecScriptInvalidShell(t *testing.T) {
	// Should fail for invalid shell.
	err := execScript([]byte("echo test"), "invalidshell")
	if err == nil {
		t.Error("expected error for invalid shell, got nil")
	}
}

func TestExecScriptValid(t *testing.T) {
	bashPath, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash not found")
	}

	tmpDir := t.TempDir()
	outFile := filepath.Join(tmpDir, "output.txt")
	script := []byte("echo 'hello from script' > " + outFile)

	err = execScript(script, bashPath)
	if err != nil {
		t.Fatalf("execScript: %v", err)
	}

	data, err := os.ReadFile(outFile)
	if err != nil {
		t.Fatalf("read output: %v", err)
	}
	if string(data) != "hello from script\n" {
		t.Errorf("output = %q, want %q", data, "hello from script\n")
	}
}

func TestExecScriptTemplateScript(t *testing.T) {
	bashPath, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash not found")
	}

	// Script with template-like content (just ensure it executes).
	tmpDir := t.TempDir()
	outFile := filepath.Join(tmpDir, "output2.txt")
	script := []byte("echo '{{ .value }}' > " + outFile)

	err = execScript(script, bashPath)
	if err != nil {
		t.Fatalf("execScript template: %v", err)
	}

	data, err := os.ReadFile(outFile)
	if err != nil {
		t.Fatalf("read output: %v", err)
	}
	if strings.TrimSpace(string(data)) != "{{ .value }}" {
		t.Errorf("output = %q, want '{{ .value }}'", strings.TrimSpace(string(data)))
	}
}

func TestExecScriptEmptyContent(t *testing.T) {
	bashPath, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash not found")
	}

	// Empty script should still execute without error.
	err = execScript([]byte(""), bashPath)
	if err != nil {
		t.Fatalf("execScript empty: %v", err)
	}
}

// ─── showDiff ───────────────────────────────────────────────────────────────

func TestShowDiffNilOld(t *testing.T) {
	// nil old content should be treated as empty.
	err := showDiff("test", "test", nil, []byte("new content"))
	// diff exits 1 when files differ — we treat this as success.
	if err != nil {
		t.Fatalf("showDiff with nil old: %v", err)
	}
}

func TestShowDiffNilBoth(t *testing.T) {
	// Both nil — files are identical (both empty).
	err := showDiff("test", "test", nil, nil)
	if err != nil {
		t.Fatalf("showDiff with both nil: %v", err)
	}
}

func TestShowDiffIdentical(t *testing.T) {
	// Identical content — diff exits 0, no output.
	content := []byte("same content")
	err := showDiff("test", "test", content, content)
	if err != nil {
		t.Fatalf("showDiff with identical: %v", err)
	}
}

// ─── applyPerms — error paths ───────────────────────────────────────────────

func TestApplyPermsInvalidPermsFile(t *testing.T) {
	sourceDir := t.TempDir()
	destDir := t.TempDir()

	cfgContent := `dest = "` + destDir + `"`
	if err := os.WriteFile(filepath.Join(sourceDir, "dotm.toml"), []byte(cfgContent), 0o644); err != nil {
		t.Fatal(err)
	}

	filesDir := filepath.Join(sourceDir, "files")
	if err := os.MkdirAll(filepath.Join(filesDir, ".config"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(filesDir, ".config", "test.conf"), []byte("content"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(sourceDir, "perms.tmpl"), []byte("invalid perms content"), 0o644); err != nil {
		t.Fatal(err)
	}

	cfg, err := config.Load(filepath.Join(sourceDir, "dotm.toml"))
	if err != nil {
		t.Fatalf("load config: %v", err)
	}

	state := &prompt.State{
		Data:         make(map[string]any),
		ScriptHashes: make(map[string]string),
	}

	eng, err := New(cfg, state, sourceDir, false)
	if err != nil {
		t.Fatalf("new engine: %v", err)
	}

	// Apply should fail due to invalid perms.tmpl file.
	err = eng.Apply(ScopeFiles)
	if err == nil {
		t.Fatal("expected error for invalid perms.tmpl file")
	}
	if !strings.Contains(err.Error(), "perms") {
		t.Errorf("error = %q, should mention perms", err)
	}
}

func TestApplyPermsDryRunWithPermsFile(t *testing.T) {
	sourceDir := t.TempDir()
	destDir := t.TempDir()

	cfgContent := `dest = "` + destDir + `"`
	if err := os.WriteFile(filepath.Join(sourceDir, "dotm.toml"), []byte(cfgContent), 0o644); err != nil {
		t.Fatal(err)
	}

	filesDir := filepath.Join(sourceDir, "files")
	if err := os.MkdirAll(filepath.Join(filesDir, ".config"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(filesDir, ".config", "test.conf"), []byte("content"), 0o644); err != nil {
		t.Fatal(err)
	}

	permsContent := `.config/** 0600 - -` + "\n"
	if err := os.WriteFile(filepath.Join(sourceDir, "perms.tmpl"), []byte(permsContent), 0o644); err != nil {
		t.Fatal(err)
	}

	cfg, err := config.Load(filepath.Join(sourceDir, "dotm.toml"))
	if err != nil {
		t.Fatalf("load config: %v", err)
	}

	state := &prompt.State{
		Data:         make(map[string]any),
		ScriptHashes: make(map[string]string),
	}

	eng, err := New(cfg, state, sourceDir, true) // dryRun = true
	if err != nil {
		t.Fatalf("new engine: %v", err)
	}

	// Dry run should succeed without writing anything.
	err = eng.Apply(ScopeFiles)
	if err != nil {
		t.Fatalf("apply dry run: %v", err)
	}

	// File should not be created.
	destPath := filepath.Join(destDir, ".config", "test.conf")
	if _, err := os.Stat(destPath); err == nil {
		t.Error("dry run should not create files")
	}
}

// ─── walkAndWrite — skip identical content ─────────────────────────────────

func TestWalkAndWriteSkipIdentical(t *testing.T) {
	sourceDir := t.TempDir()
	destDir := t.TempDir()

	filesDir := filepath.Join(sourceDir, "files", ".config")
	if err := os.MkdirAll(filesDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(filesDir, "test.conf"), []byte("same content"), 0o644); err != nil {
		t.Fatal(err)
	}

	destPath := filepath.Join(destDir, ".config", "test.conf")
	if err := os.MkdirAll(filepath.Dir(destPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(destPath, []byte("same content"), 0o644); err != nil {
		t.Fatal(err)
	}

	cfg := &config.Config{
		Dest:  destDir,
		Shell: "bash",
	}
	state := &prompt.State{
		Data:         make(map[string]any),
		ScriptHashes: make(map[string]string),
	}

	eng, err := New(cfg, state, sourceDir, false)
	if err != nil {
		t.Fatalf("new engine: %v", err)
	}

	written, err := eng.walkAndWrite()
	if err != nil {
		t.Fatalf("walkAndWrite: %v", err)
	}

	// File and directory should be in written list (for manifest tracking).
	found := make(map[string]bool)
	for _, p := range written {
		found[p] = true
	}
	if !found[destPath] {
		t.Errorf("expected %s in written paths", destPath)
	}
}

// ─── runScripts — error path: missing script file ───────────────────────────

func TestRunScriptsMissingFile(t *testing.T) {
	sourceDir := t.TempDir()

	bashPath := "/bin/bash"
	if _, err := os.Stat(bashPath); err != nil {
		bashPath = "/usr/bin/bash"
	}
	if _, err := os.Stat(bashPath); err != nil {
		t.Skip("bash not found")
	}

	cfg := &config.Config{
		Dest:  "/tmp",
		Shell: bashPath,
		Scripts: []config.ScriptConfig{
			{Path: "scripts/nonexistent.sh", Trigger: "always"},
		},
	}
	state := &prompt.State{
		Data:         make(map[string]any),
		ScriptHashes: make(map[string]string),
	}

	eng, err := New(cfg, state, sourceDir, false)
	if err != nil {
		t.Fatalf("new engine: %v", err)
	}

	err = eng.runScripts()
	if err == nil {
		t.Fatal("expected error for missing script")
	}
	if !strings.Contains(err.Error(), "script") {
		t.Errorf("error = %q, should mention script", err)
	}
}

// ─── recordManifest — edge cases ────────────────────────────────────────────

func TestRecordManifestDestRoot(t *testing.T) {
	sourceDir := t.TempDir()

	cfg := &config.Config{
		Dest:  "/",
		Shell: "bash",
	}
	state := &prompt.State{
		Data:         make(map[string]any),
		ScriptHashes: make(map[string]string),
	}

	eng, err := New(cfg, state, sourceDir, false)
	if err != nil {
		t.Fatalf("new engine: %v", err)
	}

	// Should not panic with dest = "/".
	eng.recordManifest([]string{"/etc/test.conf"})
}

func TestRecordManifestStatError(t *testing.T) {
	sourceDir := t.TempDir()
	destDir := t.TempDir()

	cfg := &config.Config{
		Dest:  destDir,
		Shell: "bash",
	}
	state := &prompt.State{
		Data:         make(map[string]any),
		ScriptHashes: make(map[string]string),
	}

	eng, err := New(cfg, state, sourceDir, false)
	if err != nil {
		t.Fatalf("new engine: %v", err)
	}

	// Pass nonexistent path — should log warning but not panic.
	eng.recordManifest([]string{filepath.Join(destDir, "nonexistent")})
}

// ─── applySymlinks — error path: invalid template target ────────────────────

func TestApplySymlinksInvalidTemplate(t *testing.T) {
	sourceDir := t.TempDir()
	destDir := t.TempDir()

	cfg := &config.Config{
		Dest:  destDir,
		Shell: "bash",
		Symlinks: map[string]string{
			"config": "{{ .missing_key }}",
		},
	}
	state := &prompt.State{
		Data:         make(map[string]any),
		ScriptHashes: make(map[string]string),
	}

	eng, err := New(cfg, state, sourceDir, false)
	if err != nil {
		t.Fatalf("new engine: %v", err)
	}

	err = eng.applySymlinks()
	if err == nil {
		t.Fatal("expected error for invalid template target")
	}
	if !strings.Contains(err.Error(), "symlink") {
		t.Errorf("error = %q, should mention symlink", err)
	}
}

// ─── New — error paths ──────────────────────────────────────────────────────

func TestNewBuildDataError(t *testing.T) {
	sourceDir := "\x00invalid" // NUL byte in path — invalid on most systems.
	cfg := &config.Config{
		Dest:  "/tmp",
		Shell: "bash",
	}
	state := &prompt.State{
		Data:         make(map[string]any),
		ScriptHashes: make(map[string]string),
	}

	_, err := New(cfg, state, sourceDir, false)
	if err == nil {
		t.Error("expected error for invalid sourceDir")
	}
}

func TestNewLoadIgnoreError(t *testing.T) {
	sourceDir := t.TempDir()
	destDir := t.TempDir()

	if err := os.WriteFile(filepath.Join(sourceDir, "ignore.tmpl"), []byte("{{ invalid }}"), 0o644); err != nil {
		t.Fatal(err)
	}

	cfg := &config.Config{
		Dest:  destDir,
		Shell: "bash",
	}
	state := &prompt.State{
		Data:         make(map[string]any),
		ScriptHashes: make(map[string]string),
	}

	_, err := New(cfg, state, sourceDir, false)
	if err == nil {
		t.Fatal("expected error for invalid ignore.tmpl")
	}
	if !strings.Contains(err.Error(), "ignore") {
		t.Errorf("error = %q, should mention ignore", err)
	}
}

// ─── applyPerms — templated perms file ─────────────────────────────────────

func TestApplyPermsTemplateConditional(t *testing.T) {
	for _, enabled := range []bool{true, false} {
		name := "disabled"
		if enabled {
			name = "enabled"
		}
		t.Run(name, func(t *testing.T) {
			sourceDir := t.TempDir()
			destDir := t.TempDir()

			cfgContent := `dest = "` + destDir + `"` + "\n" +
				"[prompts]\nrestrict = { type = \"bool\", question = \"restrict?\" }\n"
			if err := os.WriteFile(filepath.Join(sourceDir, "dotm.toml"), []byte(cfgContent), 0o644); err != nil {
				t.Fatal(err)
			}

			filesDir := filepath.Join(sourceDir, "files")
			if err := os.MkdirAll(filepath.Join(filesDir, ".config"), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(filesDir, ".config", "test.conf"), []byte("content"), 0o644); err != nil {
				t.Fatal(err)
			}

			permsContent := "{{ if .restrict -}}\n.config/** 0600 - -\n{{ end -}}\n"
			if err := os.WriteFile(filepath.Join(sourceDir, "perms.tmpl"), []byte(permsContent), 0o644); err != nil {
				t.Fatal(err)
			}

			cfg, err := config.Load(filepath.Join(sourceDir, "dotm.toml"))
			if err != nil {
				t.Fatalf("load config: %v", err)
			}

			state := &prompt.State{
				Data:         map[string]any{"restrict": enabled},
				ScriptHashes: make(map[string]string),
			}

			eng, err := New(cfg, state, sourceDir, false)
			if err != nil {
				t.Fatalf("new engine: %v", err)
			}

			if err := eng.Apply(ScopeFiles); err != nil {
				t.Fatalf("apply: %v", err)
			}

			info, err := os.Stat(filepath.Join(destDir, ".config", "test.conf"))
			if err != nil {
				t.Fatalf("stat dest: %v", err)
			}

			want := os.FileMode(0o644)
			if enabled {
				want = 0o600
			}
			if got := info.Mode().Perm(); got != want {
				t.Errorf("permissions = %04o, want %04o", got, want)
			}
		})
	}
}

func TestApplyPermsTemplateInvalid(t *testing.T) {
	sourceDir := t.TempDir()
	destDir := t.TempDir()

	cfgContent := `dest = "` + destDir + `"`
	if err := os.WriteFile(filepath.Join(sourceDir, "dotm.toml"), []byte(cfgContent), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(sourceDir, "perms.tmpl"), []byte("{{ if .broken }}\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	cfg, err := config.Load(filepath.Join(sourceDir, "dotm.toml"))
	if err != nil {
		t.Fatalf("load config: %v", err)
	}

	eng, err := New(cfg, &prompt.State{Data: map[string]any{}, ScriptHashes: map[string]string{}}, sourceDir, false)
	if err != nil {
		t.Fatalf("new engine: %v", err)
	}

	if err := eng.applyPerms(nil); err == nil {
		t.Fatal("expected error for malformed perms.tmpl")
	}
}

// ─── applyPerms — literal rules on paths dotm does not deploy ──────────────

func TestApplyPermsLiteralRuleTargetsExistingPath(t *testing.T) {
	sourceDir := t.TempDir()
	destDir := t.TempDir()

	cfgContent := `dest = "` + destDir + `"`
	if err := os.WriteFile(filepath.Join(sourceDir, "dotm.toml"), []byte(cfgContent), 0o644); err != nil {
		t.Fatal(err)
	}

	filesDir := filepath.Join(sourceDir, "files")
	if err := os.MkdirAll(filepath.Join(filesDir, "etc"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(filesDir, "etc", "keep.conf"), []byte("k"), 0o644); err != nil {
		t.Fatal(err)
	}

	external := filepath.Join(destDir, "opt", "news_bot")
	if err := os.MkdirAll(external, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(external, 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(sourceDir, "perms.tmpl"), []byte("opt/news_bot/ 0700 - -\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	cfg, err := config.Load(filepath.Join(sourceDir, "dotm.toml"))
	if err != nil {
		t.Fatalf("load config: %v", err)
	}

	eng, err := New(cfg, &prompt.State{Data: map[string]any{}, ScriptHashes: map[string]string{}}, sourceDir, false)
	if err != nil {
		t.Fatalf("new engine: %v", err)
	}

	if err := eng.Apply(ScopeFiles); err != nil {
		t.Fatalf("apply: %v", err)
	}

	info, err := os.Stat(external)
	if err != nil {
		t.Fatalf("stat external: %v", err)
	}
	if got := info.Mode().Perm(); got != 0o700 {
		t.Errorf("external dir mode = %04o, want 0700", got)
	}
}

func TestApplyPermsGlobRuleIgnoresExistingPath(t *testing.T) {
	sourceDir := t.TempDir()
	destDir := t.TempDir()

	cfgContent := `dest = "` + destDir + `"`
	if err := os.WriteFile(filepath.Join(sourceDir, "dotm.toml"), []byte(cfgContent), 0o644); err != nil {
		t.Fatal(err)
	}

	filesDir := filepath.Join(sourceDir, "files")
	if err := os.MkdirAll(filepath.Join(filesDir, "etc"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(filesDir, "etc", "keep.conf"), []byte("k"), 0o644); err != nil {
		t.Fatal(err)
	}

	external := filepath.Join(destDir, "opt", "news_bot")
	if err := os.MkdirAll(external, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(external, 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(sourceDir, "perms.tmpl"), []byte("opt/**/ 0700 - -\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	cfg, err := config.Load(filepath.Join(sourceDir, "dotm.toml"))
	if err != nil {
		t.Fatalf("load config: %v", err)
	}

	eng, err := New(cfg, &prompt.State{Data: map[string]any{}, ScriptHashes: map[string]string{}}, sourceDir, false)
	if err != nil {
		t.Fatalf("new engine: %v", err)
	}

	if err := eng.Apply(ScopeFiles); err != nil {
		t.Fatalf("apply: %v", err)
	}

	info, err := os.Stat(external)
	if err != nil {
		t.Fatalf("stat external: %v", err)
	}
	if got := info.Mode().Perm(); got != 0o755 {
		t.Errorf("glob rule must not touch unmanaged path: mode = %04o, want 0755", got)
	}
}

// ─── applyPerms — a plain perms file is not read ───────────────────────────

func TestApplyPermsPlainFileIgnored(t *testing.T) {
	sourceDir := t.TempDir()
	destDir := t.TempDir()

	cfgContent := `dest = "` + destDir + `"`
	if err := os.WriteFile(filepath.Join(sourceDir, "dotm.toml"), []byte(cfgContent), 0o644); err != nil {
		t.Fatal(err)
	}

	filesDir := filepath.Join(sourceDir, "files")
	if err := os.MkdirAll(filepath.Join(filesDir, ".config"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(filesDir, ".config", "test.conf"), []byte("content"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(sourceDir, "perms"), []byte(".config/** 0600 - -\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	cfg, err := config.Load(filepath.Join(sourceDir, "dotm.toml"))
	if err != nil {
		t.Fatalf("load config: %v", err)
	}

	eng, err := New(cfg, &prompt.State{Data: map[string]any{}, ScriptHashes: map[string]string{}}, sourceDir, false)
	if err != nil {
		t.Fatalf("new engine: %v", err)
	}

	if err := eng.Apply(ScopeFiles); err != nil {
		t.Fatalf("apply: %v", err)
	}

	info, err := os.Stat(filepath.Join(destDir, ".config", "test.conf"))
	if err != nil {
		t.Fatalf("stat dest: %v", err)
	}
	if got := info.Mode().Perm(); got != 0o644 {
		t.Errorf("plain perms must be ignored: mode = %04o, want 0644", got)
	}
}

// ─── Apply — verbose output ────────────────────────────────────────────────

func TestApplyVerbosePrintsActions(t *testing.T) {
	sourceDir := t.TempDir()
	destDir := t.TempDir()

	cfgContent := `dest = "` + destDir + `"` + "\n" +
		"[symlinks]\n\".config/editor\" = \"{{ .homeDir }}/.nix-profile/bin/nvim\"\n"
	if err := os.WriteFile(filepath.Join(sourceDir, "dotm.toml"), []byte(cfgContent), 0o644); err != nil {
		t.Fatal(err)
	}

	filesDir := filepath.Join(sourceDir, "files")
	if err := os.MkdirAll(filepath.Join(filesDir, ".config"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(filesDir, ".config", "test.conf"), []byte("content"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sourceDir, "perms.tmpl"), []byte(".config/** 0600 - -\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	cfg, err := config.Load(filepath.Join(sourceDir, "dotm.toml"))
	if err != nil {
		t.Fatalf("load config: %v", err)
	}

	eng, err := New(cfg, &prompt.State{Data: map[string]any{}, ScriptHashes: map[string]string{}}, sourceDir, false)
	if err != nil {
		t.Fatalf("new engine: %v", err)
	}
	eng.SetVerbose(true)

	first := captureStdout(func() {
		if err := eng.Apply(ScopeFiles); err != nil {
			t.Fatalf("apply: %v", err)
		}
	})
	for _, want := range []string{"mkdir ", "write ", "symlink ", "0600 -:- "} {
		if !strings.Contains(first, want) {
			t.Errorf("first apply output missing %q:\n%s", want, first)
		}
	}

	second := captureStdout(func() {
		if err := eng.Apply(ScopeFiles); err != nil {
			t.Fatalf("second apply: %v", err)
		}
	})
	for _, want := range []string{"unchanged ", "unchanged symlink "} {
		if !strings.Contains(second, want) {
			t.Errorf("second apply output missing %q:\n%s", want, second)
		}
	}
	if strings.Contains(second, "write ") {
		t.Errorf("second apply should not rewrite:\n%s", second)
	}
}

func TestApplyNotVerboseIsQuiet(t *testing.T) {
	sourceDir := t.TempDir()
	destDir := t.TempDir()

	if err := os.WriteFile(filepath.Join(sourceDir, "dotm.toml"), []byte(`dest = "`+destDir+`"`), 0o644); err != nil {
		t.Fatal(err)
	}
	filesDir := filepath.Join(sourceDir, "files")
	if err := os.MkdirAll(filepath.Join(filesDir, "etc"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(filesDir, "etc", "keep.conf"), []byte("k"), 0o644); err != nil {
		t.Fatal(err)
	}

	cfg, err := config.Load(filepath.Join(sourceDir, "dotm.toml"))
	if err != nil {
		t.Fatalf("load config: %v", err)
	}

	eng, err := New(cfg, &prompt.State{Data: map[string]any{}, ScriptHashes: map[string]string{}}, sourceDir, false)
	if err != nil {
		t.Fatalf("new engine: %v", err)
	}

	out := captureStdout(func() {
		if err := eng.Apply(ScopeFiles); err != nil {
			t.Fatalf("apply: %v", err)
		}
	})
	if out != "" {
		t.Errorf("non-verbose apply should print nothing, got:\n%s", out)
	}
}

func TestApplyPermsSettingsSection(t *testing.T) {
	sourceDir := t.TempDir()
	destDir := t.TempDir()

	if err := os.WriteFile(filepath.Join(sourceDir, "dotm.toml"),
		[]byte(`dest = "`+destDir+`"`), 0o644); err != nil {
		t.Fatal(err)
	}

	filesDir := filepath.Join(sourceDir, "files")
	if err := os.MkdirAll(filepath.Join(filesDir, ".config"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(filesDir, "etc"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(filesDir, ".config", "test.conf"),
		[]byte("content"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(filesDir, "etc", "secret.conf"),
		[]byte("secret"), 0o644); err != nil {
		t.Fatal(err)
	}

	permsContent := `[settings]
dirs=0700
files=0600

[perms]
etc/secret.conf 0640 - -
`
	if err := os.WriteFile(filepath.Join(sourceDir, "perms.tmpl"),
		[]byte(permsContent), 0o644); err != nil {
		t.Fatal(err)
	}

	cfg, err := config.Load(filepath.Join(sourceDir, "dotm.toml"))
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	eng, err := New(cfg, &prompt.State{
		Data:         map[string]any{},
		ScriptHashes: map[string]string{},
	}, sourceDir, false)
	if err != nil {
		t.Fatalf("new engine: %v", err)
	}
	if err := eng.Apply(ScopeFiles); err != nil {
		t.Fatalf("apply: %v", err)
	}

	checkMode := func(rel string, want os.FileMode) {
		t.Helper()
		info, err := os.Stat(filepath.Join(destDir, rel))
		if err != nil {
			t.Fatalf("stat %s: %v", rel, err)
		}
		if got := info.Mode().Perm(); got != want {
			t.Errorf("%s mode = %04o, want %04o", rel, got, want)
		}
	}
	checkMode(".config", 0o700)
	checkMode(".config/test.conf", 0o600)
	checkMode("etc", 0o700)
	checkMode("etc/secret.conf", 0o640)
}

func TestApplyPermsDefaultSettingsWithRules(t *testing.T) {
	sourceDir := t.TempDir()
	destDir := t.TempDir()

	if err := os.WriteFile(filepath.Join(sourceDir, "dotm.toml"),
		[]byte(`dest = "`+destDir+`"`), 0o644); err != nil {
		t.Fatal(err)
	}

	filesDir := filepath.Join(sourceDir, "files")
	if err := os.MkdirAll(filesDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(filesDir, "plain.conf"),
		[]byte("plain"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(filesDir, "secret.conf"),
		[]byte("secret"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sourceDir, "perms.tmpl"),
		[]byte("[perms]\nsecret.conf 0600 - -\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	cfg, err := config.Load(filepath.Join(sourceDir, "dotm.toml"))
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	eng, err := New(cfg, &prompt.State{
		Data:         map[string]any{},
		ScriptHashes: map[string]string{},
	}, sourceDir, false)
	if err != nil {
		t.Fatalf("new engine: %v", err)
	}
	if err := eng.Apply(ScopeFiles); err != nil {
		t.Fatalf("apply: %v", err)
	}

	info, err := os.Stat(filepath.Join(destDir, "plain.conf"))
	if err != nil {
		t.Fatalf("stat plain.conf: %v", err)
	}
	if got := info.Mode().Perm(); got != 0o644 {
		t.Errorf("unmatched file mode = %04o, want 0644", got)
	}
	info, err = os.Stat(filepath.Join(destDir, "secret.conf"))
	if err != nil {
		t.Fatalf("stat secret.conf: %v", err)
	}
	if got := info.Mode().Perm(); got != 0o600 {
		t.Errorf("matched file mode = %04o, want 0600", got)
	}
}

func TestApplyPermsDestRootDefaultsOwnerRoot(t *testing.T) {
	sourceDir := t.TempDir()

	if err := os.WriteFile(filepath.Join(sourceDir, "dotm.toml"),
		[]byte(`dest = "/"`), 0o644); err != nil {
		t.Fatal(err)
	}

	filesDir := filepath.Join(sourceDir, "files")
	if err := os.MkdirAll(filepath.Join(filesDir, "tmp"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(filesDir, "tmp", "dotm-owner-test.conf"),
		[]byte("content"), 0o644); err != nil {
		t.Fatal(err)
	}

	cfg, err := config.Load(filepath.Join(sourceDir, "dotm.toml"))
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	eng, err := New(cfg, &prompt.State{
		Data:         map[string]any{},
		ScriptHashes: map[string]string{},
	}, sourceDir, true)
	if err != nil {
		t.Fatalf("new engine: %v", err)
	}

	out := captureStdout(func() {
		if err := eng.Apply(ScopeFiles); err != nil {
			t.Fatalf("apply dry run: %v", err)
		}
	})
	if !strings.Contains(out, "0644 root:- /tmp/dotm-owner-test.conf") {
		t.Errorf("missing root-owned file action in output:\n%s", out)
	}
	if strings.Contains(out, "root:- /tmp\n") {
		t.Errorf("root-level directory /tmp must be left untouched:\n%s", out)
	}
}

func TestApplyPermsLegacyRulesLeaveUnmatchedUntouched(t *testing.T) {
	sourceDir := t.TempDir()
	destDir := t.TempDir()

	if err := os.WriteFile(filepath.Join(sourceDir, "dotm.toml"),
		[]byte(`dest = "`+destDir+`"`), 0o644); err != nil {
		t.Fatal(err)
	}

	filesDir := filepath.Join(sourceDir, "files")
	if err := os.MkdirAll(filesDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(filesDir, "plain.conf"), []byte("plain"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(filesDir, "secret.conf"), []byte("secret"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sourceDir, "perms.tmpl"),
		[]byte("secret.conf 0640 - -\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	cfg, err := config.Load(filepath.Join(sourceDir, "dotm.toml"))
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	eng, err := New(cfg, &prompt.State{
		Data:         map[string]any{},
		ScriptHashes: map[string]string{},
	}, sourceDir, false)
	if err != nil {
		t.Fatalf("new engine: %v", err)
	}
	if err := eng.Apply(ScopeFiles); err != nil {
		t.Fatalf("apply: %v", err)
	}

	info, err := os.Stat(filepath.Join(destDir, "plain.conf"))
	if err != nil {
		t.Fatalf("stat plain.conf: %v", err)
	}
	if got := info.Mode().Perm(); got != 0o600 {
		t.Errorf("unmatched file mode = %04o, want 0600", got)
	}
	info, err = os.Stat(filepath.Join(destDir, "secret.conf"))
	if err != nil {
		t.Fatalf("stat secret.conf: %v", err)
	}
	if got := info.Mode().Perm(); got != 0o640 {
		t.Errorf("matched file mode = %04o, want 0640", got)
	}
}

func TestApplyPermsLegacyRulesAtRootUseDefaults(t *testing.T) {
	sourceDir := t.TempDir()

	if err := os.WriteFile(filepath.Join(sourceDir, "dotm.toml"),
		[]byte(`dest = "/"`), 0o644); err != nil {
		t.Fatal(err)
	}

	filesDir := filepath.Join(sourceDir, "files")
	if err := os.MkdirAll(filepath.Join(filesDir, "tmp"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(filesDir, "tmp", "plain.conf"),
		[]byte("plain"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(filesDir, "tmp", "secret.conf"),
		[]byte("secret"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sourceDir, "perms.tmpl"),
		[]byte("tmp/secret.conf 0640 - -\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	cfg, err := config.Load(filepath.Join(sourceDir, "dotm.toml"))
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	eng, err := New(cfg, &prompt.State{
		Data:         map[string]any{},
		ScriptHashes: map[string]string{},
	}, sourceDir, true)
	if err != nil {
		t.Fatalf("new engine: %v", err)
	}

	out := captureStdout(func() {
		if err := eng.Apply(ScopeFiles); err != nil {
			t.Fatalf("apply dry run: %v", err)
		}
	})
	if !strings.Contains(out, "0644 root:- /tmp/plain.conf") {
		t.Errorf("unmatched root file must get default mode and owner:\n%s", out)
	}
	if !strings.Contains(out, "0640 -:- /tmp/secret.conf") {
		t.Errorf("matched root file must keep rule mode and skip owner:\n%s", out)
	}
	if strings.Contains(out, "root:- /tmp\n") {
		t.Errorf("root-level directory /tmp must be left untouched:\n%s", out)
	}
}

func TestApplyPermsRejectsParentTraversalRule(t *testing.T) {
	sourceDir := t.TempDir()
	destDir := t.TempDir()

	if err := os.WriteFile(filepath.Join(sourceDir, "dotm.toml"),
		[]byte(`dest = "`+destDir+`"`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sourceDir, "perms.tmpl"),
		[]byte("../outside.conf 0600 - -\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	cfg, err := config.Load(filepath.Join(sourceDir, "dotm.toml"))
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	eng, err := New(cfg, &prompt.State{
		Data:         map[string]any{},
		ScriptHashes: map[string]string{},
	}, sourceDir, true)
	if err != nil {
		t.Fatalf("new engine: %v", err)
	}
	if err := eng.Apply(ScopeFiles); err == nil || !strings.Contains(err.Error(), "pattern") {
		t.Fatalf("expected parent traversal error, got %v", err)
	}
}

func TestApplyPermsLiteralRuleSkipsSymlink(t *testing.T) {
	sourceDir := t.TempDir()
	destDir := t.TempDir()

	if err := os.WriteFile(filepath.Join(sourceDir, "dotm.toml"),
		[]byte(`dest = "`+destDir+`"`), 0o644); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(destDir, "target.conf")
	if err := os.WriteFile(target, []byte("content"), 0o644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(destDir, "link.conf")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sourceDir, "perms.tmpl"),
		[]byte("link.conf 0600 - -\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	cfg, err := config.Load(filepath.Join(sourceDir, "dotm.toml"))
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	eng, err := New(cfg, &prompt.State{
		Data:         map[string]any{},
		ScriptHashes: map[string]string{},
	}, sourceDir, false)
	if err != nil {
		t.Fatalf("new engine: %v", err)
	}
	if err := eng.Apply(ScopeFiles); err != nil {
		t.Fatalf("apply: %v", err)
	}

	info, err := os.Stat(target)
	if err != nil {
		t.Fatalf("stat target: %v", err)
	}
	if got := info.Mode().Perm(); got != 0o644 {
		t.Errorf("symlink target mode = %04o, want 0644", got)
	}
}
