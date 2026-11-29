package preset

import "testing"

func TestForBaseURL(t *testing.T) {
	for _, u := range []string{ZAIBaseURL, "https://API.z.ai/api/anthropic/", "https://open.bigmodel.cn/api/anthropic"} {
		if p, ok := ForBaseURL(u); !ok || p.Name != "zai" {
			t.Errorf("ForBaseURL(%q) = %v, %v", u, p.Name, ok)
		}
	}
	for _, u := range []string{"", "https://api.openai.com/v1", "https://example.com/z.ai", "::not a url"} {
		if _, ok := ForBaseURL(u); ok {
			t.Errorf("ForBaseURL(%q) matched", u)
		}
	}
}

// Structure and policy, not the model names: the names live only in preset.go
// (sync_test.go keeps the template and the docs in step with it). Fable gets
// the full model, everything else the fast one; every rule states its window
// and the list ends with a catch-all.
func TestZAIMapping(t *testing.T) {
	if len(ZAI.Rules) != 5 {
		t.Fatalf("rules = %+v", ZAI.Rules)
	}
	first, last := ZAI.Rules[0], ZAI.Rules[len(ZAI.Rules)-1]
	if last.Match != "*" {
		t.Fatalf("last rule %q is not the catch-all", last.Match)
	}
	if first.Match != "*fable*" {
		t.Fatalf("first rule %q is not the fable rule", first.Match)
	}
	for _, r := range ZAI.Rules {
		if r.ContextWindow != 1_000_000 {
			t.Errorf("rule %+v: want a 1M window", r)
		}
		if r.Match != "*fable*" && r.Model != last.Model {
			t.Errorf("rule %+v: only fable takes the full model, the rest the fast %q", r, last.Model)
		}
	}
	if first.Model == last.Model {
		t.Error("fable and the rest share one model: the full/fast split is gone")
	}
}
