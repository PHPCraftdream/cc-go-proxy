package prompt

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/PHPCraftdream/cc-go-proxy/internal/config"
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
