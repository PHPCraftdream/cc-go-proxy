package promptedit

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

// reminder is the JSON text of the attribution reminder Claude Code puts into
// the first user message (as captured from Claude Code 2.1.327).
const reminder = `<system-reminder>\nAttribution for git commits and pull requests you create from here on (this replaces Claude Code's own earlier attribution guidance):\n- End git commit messages with:\nCo-Authored-By: Claude Sonnet 5.5 <noreply@anthropic.com>\n- End pull request descriptions with:\n🤖 Generated with [Claude Code](https://claude.com/claude-code)\n</system-reminder>\n`

const banLine = "- Do NOT Write report/summary/findings/analysis .md files. Return findings directly as your final assistant message — the parent agent reads your text output, not files you create. (Files written as input to another tool are fine; this note is about report files.)"

type block struct{ Type, Text string }

type message struct {
	Role    string
	Content []block
}

type shape struct {
	System   []block
	Messages []message
}

func parse(t *testing.T, body []byte) shape {
	t.Helper()
	var s shape
	if err := json.Unmarshal(body, &s); err != nil {
		t.Fatalf("the body does not parse: %v\n%s", err, body)
	}
	return s
}

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func plainReminder() string { return strings.ReplaceAll(reminder, `\n`, "\n") }

func textBlock(s string) map[string]any { return map[string]any{"type": "text", "text": s} }

func TestSignatureReminderBlockIsDropped(t *testing.T) {
	body := []byte(`{"model":"m","tools":[{"name":"Bash","description":"a <b> & c"}],"system":[{"type":"text","text":"x"}],` +
		`"messages":[{"role":"user","content":[{"type":"text","text":"<system-reminder>\nctx & <more>\n</system-reminder>\n"},` +
		`{"type":"text","text":"` + reminder + `"},{"type":"text","text":"hello"}]}]}`)
	out, hits, err := Apply(body, []string{Signatures})
	if err != nil {
		t.Fatal(err)
	}
	if hits[Signatures] != 1 || len(hits) != 1 {
		t.Errorf("hits = %v, want signatures=1", hits)
	}
	got := parse(t, out)
	if len(got.Messages) != 1 || len(got.Messages[0].Content) != 2 || got.Messages[0].Content[1].Text != "hello" {
		t.Fatalf("messages after the edit: %+v", got.Messages)
	}
	if strings.Contains(string(out), "Attribution") {
		t.Errorf("the reminder is still there:\n%s", out)
	}
	// What is not edited keeps its bytes, and the kept blocks are not HTML-escaped.
	for _, want := range []string{`"tools":[{"name":"Bash","description":"a <b> & c"}]`, `ctx & <more>`} {
		if !strings.Contains(string(out), want) {
			t.Errorf("the body lost %q:\n%s", want, out)
		}
	}
}

func TestAgentReportBanLineIsDropped(t *testing.T) {
	text := "Notes:\n- Do not use a colon before tool calls.\n" + banLine
	body := mustJSON(t, map[string]any{"model": "m", "system": []any{textBlock("x"), textBlock(text)}, "messages": []any{}})
	out, hits, err := Apply(body, []string{AgentReportBan})
	if err != nil {
		t.Fatal(err)
	}
	if hits[AgentReportBan] != 1 {
		t.Errorf("hits = %v", hits)
	}
	got := parse(t, out)
	if len(got.System) != 2 || got.System[0].Text != "x" || got.System[1].Text != "Notes:\n- Do not use a colon before tool calls.\n" {
		t.Errorf("system after the edit: %+v", got.System)
	}
}

func TestSystemPromptAsAString(t *testing.T) {
	body := mustJSON(t, map[string]any{"model": "m", "system": "Notes:\n- keep me.\n" + banLine + "\n- and me.\n", "messages": []any{}})
	out, hits, err := Apply(body, []string{AgentReportBan})
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatal(err)
	}
	if got["system"] != "Notes:\n- keep me.\n- and me.\n" || hits[AgentReportBan] != 1 {
		t.Errorf("system = %q, hits = %v", got["system"], hits)
	}
}

func TestAMessageWithOnlyTheReminderIsRemoved(t *testing.T) {
	body := mustJSON(t, map[string]any{"model": "m", "messages": []any{
		map[string]any{"role": "user", "content": []any{textBlock(plainReminder())}},
		map[string]any{"role": "user", "content": []any{textBlock("hi")}},
	}})
	out, _, err := Apply(body, []string{Signatures})
	if err != nil {
		t.Fatal(err)
	}
	got := parse(t, out)
	if len(got.Messages) != 1 || got.Messages[0].Content[0].Text != "hi" {
		t.Errorf("messages after the edit: %+v", got.Messages)
	}
}

func TestReminderInAStringContent(t *testing.T) {
	body := mustJSON(t, map[string]any{"model": "m", "messages": []any{
		map[string]any{"role": "user", "content": plainReminder() + "Question?"},
	}})
	out, hits, err := Apply(body, []string{Signatures})
	if err != nil {
		t.Fatal(err)
	}
	var got struct{ Messages []struct{ Content string } }
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Messages) != 1 || got.Messages[0].Content != "Question?" || hits[Signatures] != 1 {
		t.Errorf("messages = %+v, hits = %v", got.Messages, hits)
	}
}

func TestAssistantTextAndToolResultsAreNotTouched(t *testing.T) {
	body := mustJSON(t, map[string]any{"model": "m", "messages": []any{
		map[string]any{"role": "assistant", "content": []any{textBlock(plainReminder())}},
		map[string]any{"role": "user", "content": []any{
			map[string]any{"type": "tool_result", "tool_use_id": "t1", "content": plainReminder()},
			textBlock(plainReminder()),
		}},
	}})
	out, hits, err := Apply(body, []string{Signatures})
	if err != nil {
		t.Fatal(err)
	}
	if hits[Signatures] != 1 {
		t.Errorf("hits = %v, want the one reminder in the user text", hits)
	}
	if n := strings.Count(string(out), "Attribution for git commits"); n != 2 {
		t.Errorf("%d reminders left, want the assistant's and the tool result's:\n%s", n, out)
	}
}

func TestBothEditsWhateverTheOrderOfTheKeys(t *testing.T) {
	msgs := mustJSON(t, []any{map[string]any{"role": "user", "content": []any{textBlock(plainReminder()), textBlock("hi")}}})
	sys := mustJSON(t, []any{textBlock("Notes:\n" + banLine)})
	body := []byte(`{"messages":` + string(msgs) + `,"model":"m","system":` + string(sys) + `}`)
	out, hits, err := Apply(body, Names())
	if err != nil {
		t.Fatal(err)
	}
	got := parse(t, out)
	if hits[Signatures] != 1 || hits[AgentReportBan] != 1 || got.System[0].Text != "Notes:\n" || len(got.Messages[0].Content) != 1 {
		t.Errorf("hits = %v, system = %+v, messages = %+v", hits, got.System, got.Messages)
	}
}

func TestNothingToDropLeavesTheBody(t *testing.T) {
	body := mustJSON(t, map[string]any{"model": "m", "system": "plain", "messages": []any{}})
	out, hits, err := Apply(body, Names())
	if err != nil || hits != nil || &out[0] != &body[0] {
		t.Errorf("out = %s, hits = %v, err = %v", out, hits, err)
	}
}

func TestOnlyTheNamedEditsApply(t *testing.T) {
	body := mustJSON(t, map[string]any{"model": "m", "messages": []any{
		map[string]any{"role": "user", "content": []any{textBlock(plainReminder())}},
	}})
	for _, drop := range [][]string{nil, {AgentReportBan}, {"no-such-edit"}} {
		out, hits, err := Apply(body, drop)
		if err != nil || hits != nil || !bytes.Equal(out, body) {
			t.Errorf("drop %v: out = %s, hits = %v, err = %v", drop, out, hits, err)
		}
	}
}

func TestAnUnparsableBodyIsReturnedWithTheError(t *testing.T) {
	body := []byte(`{"messages": [ Attribution for git commits and pull requests`)
	out, hits, err := Apply(body, []string{Signatures})
	if err == nil || hits != nil || !bytes.Equal(out, body) {
		t.Errorf("out = %s, hits = %v, err = %v", out, hits, err)
	}
}

func TestHitsText(t *testing.T) {
	if got := HitsText(map[string]int{AgentReportBan: 2, Signatures: 1}); got != "signatures=1 agent-report-ban=2" {
		t.Errorf("HitsText = %q", got)
	}
	if got := HitsText(nil); got != "" {
		t.Errorf("HitsText(nil) = %q", got)
	}
}

func TestCatalog(t *testing.T) {
	if got := strings.Join(Names(), ","); got != "signatures,agent-report-ban" {
		t.Errorf("Names = %q", got)
	}
	for _, c := range Catalog() {
		if c.Desc == "" || !Valid(c.Name) {
			t.Errorf("catalog entry %+v", c)
		}
	}
	if Valid("nope") || Valid("") {
		t.Error("an unknown name is valid")
	}
}
