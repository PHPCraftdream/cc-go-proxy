package prompt

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/PHPCraftdream/cc-go-proxy/internal/config"
	"github.com/PHPCraftdream/cc-go-proxy/internal/promptedit"
)

const testConfig = "providers: [\n    {\n        name: zai\n        type: anthropic_compat\n        base_url: https://api.z.ai/api/anthropic\n    }\n    {\n        name: work\n        type: claude\n    }\n]\n" +
	"profiles: [\n    {\n        name: zai\n        provider: zai\n    }\n    {\n        name: work\n        provider: work\n    }\n]\n"

func setup(t *testing.T) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "config.ktav")
	if err := os.WriteFile(p, []byte(testConfig), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv(config.ConfigFileEnv, p)
	return p
}

func run(t *testing.T, args ...string) (string, error) {
	t.Helper()
	var b bytes.Buffer
	err := Run(&b, args)
	return b.String(), err
}

func TestListShowsTheEditsAndTheProxiedProfiles(t *testing.T) {
	setup(t)
	out, err := run(t)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"signatures", "agent-report-ban", "profile zai: nothing dropped"} {
		if !strings.Contains(out, want) {
			t.Errorf("the listing lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "work") {
		t.Errorf("a Claude profile is listed:\n%s", out)
	}
}

func TestDropAndKeepEditTheConfig(t *testing.T) {
	path := setup(t)
	steps := []struct {
		args    []string
		changed bool
		want    string
	}{
		{[]string{"zai", "drop", "signatures"}, true, "profile zai: drops signatures"},
		{[]string{"zai", "drop", "signatures"}, false, "profile zai: drops signatures"},
		{[]string{"zai", "drop", "agent-report-ban"}, true, "profile zai: drops signatures, agent-report-ban"},
		{[]string{"zai", "keep", "signatures"}, true, "profile zai: drops agent-report-ban"},
		{[]string{"zai"}, false, "profile zai: drops agent-report-ban"},
		{[]string{"zai", "keep", "agent-report-ban"}, true, "profile zai: nothing dropped"},
		{[]string{"zai", "keep", "agent-report-ban"}, false, "profile zai: nothing dropped"},
	}
	for _, s := range steps {
		out, err := run(t, s.args...)
		if err != nil {
			t.Fatalf("%v: %v", s.args, err)
		}
		updated := strings.Contains(out, "config.ktav updated")
		if s.changed != updated && len(s.args) == 3 {
			t.Errorf("%v: config changed = %v, want %v\n%s", s.args, updated, s.changed, out)
		}
		if !strings.Contains(out, s.want) {
			t.Errorf("%v: output lacks %q:\n%s", s.args, s.want, out)
		}
	}
	if data, _ := os.ReadFile(path); strings.Contains(string(data), "prompt_drop") {
		t.Errorf("the key stays after the last keep:\n%s", data)
	}
}

func TestStateSaysWhatAProfileDrops(t *testing.T) {
	tests := []struct {
		p    *config.Profile
		want string
	}{
		{nil, "x: nothing dropped"},
		{&config.Profile{}, "x: nothing dropped"},
		{&config.Profile{PromptDrop: []string{"signatures"}}, "x: drops signatures"},
		{&config.Profile{PromptDrop: []string{"signatures", "agent-report-ban"}}, "x: drops signatures, agent-report-ban"},
	}
	for _, tt := range tests {
		if got := State("x", tt.p); got != tt.want {
			t.Errorf("State(%+v) = %q, want %q", tt.p, got, tt.want)
		}
	}
}

func TestListEditsPrintsEveryEditWithItsText(t *testing.T) {
	var b bytes.Buffer
	ListEdits(&b)
	for _, e := range promptedit.Catalog() {
		if !strings.Contains(b.String(), e.Name) || !strings.Contains(b.String(), e.Desc) {
			t.Errorf("the listing lacks %q or its text:\n%s", e.Name, b.String())
		}
	}
}

func TestListWithOnlyClaudeProfiles(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.ktav")
	text := "providers: [\n    {\n        name: work\n        type: claude\n    }\n]\nprofiles: [\n    {\n        name: work\n        provider: work\n    }\n]\n"
	if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv(config.ConfigFileEnv, p)
	out, err := run(t)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "no profile goes through ccgp") || strings.Contains(out, "profile work") {
		t.Errorf("listing:\n%s", out)
	}
}

// An edit is a surgical config edit: the comments stay, the old file is kept
// as a backup, the loader reads the choice back, and a repeat writes nothing.
func TestDropKeepsCommentsMakesABackupAndLoads(t *testing.T) {
	path := setup(t)
	original := "## my own note\n" + testConfig
	if err := os.WriteFile(path, []byte(original), 0o600); err != nil {
		t.Fatal(err)
	}
	out, err := run(t, "zai", "drop", "signatures")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "config.ktav updated (old one saved as ") {
		t.Errorf("no word about the backup:\n%s", out)
	}
	data, _ := os.ReadFile(path)
	if !strings.HasPrefix(string(data), "## my own note\n") || !strings.Contains(string(data), "prompt_drop") {
		t.Errorf("the edit lost the comment or did not write the key:\n%s", data)
	}
	backups, _ := filepath.Glob(path + ".bak-*")
	if len(backups) != 1 {
		t.Fatalf("backups = %v, want one", backups)
	}
	if old, _ := os.ReadFile(backups[0]); string(old) != original {
		t.Errorf("the backup is not the old file:\n%s", old)
	}
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.Profiles["zai"].Drops("signatures") || cfg.Profiles["zai"].Drops("agent-report-ban") {
		t.Errorf("the loader reads %v", cfg.Profiles["zai"].PromptDrop)
	}
	if out, err = run(t, "zai", "drop", "signatures"); err != nil || !strings.Contains(out, "config.ktav unchanged") {
		t.Errorf("a repeat: %v\n%s", err, out)
	}
	if again, _ := filepath.Glob(path + ".bak-*"); len(again) != 1 {
		t.Errorf("a repeat made another backup: %v", again)
	}
}

func TestRefusals(t *testing.T) {
	setup(t)
	tests := []struct {
		args []string
		want string
	}{
		{[]string{"zai", "drop", "no-such-edit"}, "unknown prompt edit"},
		{[]string{"nobody", "drop", "signatures"}, "unknown profile"},
		{[]string{"work", "drop", "signatures"}, "does not go through ccgp"},
		{[]string{"zai", "forget", "signatures"}, "usage:"},
		{[]string{"zai", "drop"}, "usage:"},
		{[]string{"zai", "drop", "signatures", "more"}, "usage:"},
	}
	for _, tt := range tests {
		if _, err := run(t, tt.args...); err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%v: err = %v, want containing %q", tt.args, err, tt.want)
		}
	}
}
