package preset

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/PHPCraftdream/cc-go-proxy/internal/config"
	"github.com/PHPCraftdream/cc-go-proxy/internal/config/cfgedit"
)

// The preset is written down once (preset.go); the shipped config template and
// the docs repeat it. These tests render both from ZAI and fail when they
// drift; `go test ./internal/preset -update` rewrites the two files after a
// preset edit, so the edit itself stays one line in preset.go.
var update = flag.Bool("update", false, "rewrite config.example.ktav and docs/providers.md from the preset")

var (
	examplePath = filepath.Join("..", "config", "config.example.ktav")
	docsPath    = filepath.Join("..", "..", "docs", "providers.md")
	docsBegin   = "<!-- ccgp:preset:zai begin -->"
	docsEnd     = "<!-- ccgp:preset:zai end -->"
	// The canonical order of Claude Code effort levels.
	effortOrder = []string{"low", "medium", "high", "xhigh", "max"}
)

func ruleOf(t *testing.T, match string) config.ModelRule {
	t.Helper()
	for _, r := range ZAI.Rules {
		if r.Match == match {
			return r
		}
	}
	t.Fatalf("no %q rule in the preset", match)
	return config.ModelRule{}
}

// fmtWindow renders a context window the way the docs do (1M, 200K, raw tokens).
func fmtWindow(t *testing.T, w int64) string {
	t.Helper()
	switch {
	case w <= 0:
		t.Fatalf("bad context window %d", w)
	case w%1_000_000 == 0:
		return strconv.FormatInt(w/1_000_000, 10) + "M"
	case w%1_000 == 0:
		return strconv.FormatInt(w/1_000, 10) + "K"
	}
	return strconv.FormatInt(w, 10)
}

// lf drops the carriage returns a Windows checkout (autocrlf) adds to text
// files, so the comparison does not depend on how git wrote them out.
func lf(s string) string { return strings.ReplaceAll(s, "\r\n", "\n") }

func TestLF(t *testing.T) {
	if got := lf("a\r\nb\nc\r\n"); got != "a\nb\nc\n" {
		t.Errorf("lf = %q", got)
	}
}

func TestExampleTemplateMatchesPreset(t *testing.T) {
	template := lf(string(config.DefaultTemplate()))

	// The managed block is byte-for-byte what `--models apply zai` writes.
	got, err := cfgedit.ReplaceManaged(template, "zai", cfgedit.ManagedModels{Rules: ZAI.Rules})
	if err != nil {
		t.Fatal(err)
	}

	// The prose comment above the markers names the same two models.
	full, fast := ruleOf(t, "*fable*"), ruleOf(t, "*")
	if full.ContextWindow != fast.ContextWindow {
		t.Fatalf("fable window %d != catch-all window %d; the comment assumes one shared window", full.ContextWindow, fast.ContextWindow)
	}
	comment := fmt.Sprintf("## Fable -> %s, Opus and everything below -> %s (%s windows).",
		full.Model, fast.Model, fmtWindow(t, full.ContextWindow))
	got, err = setCommentAbove(got, "## ccgp:managed-models begin zai", "## Fable -> ", comment)
	if err != nil {
		t.Fatal(err)
	}

	if *update {
		if err := os.WriteFile(examplePath, []byte(got), 0o600); err != nil {
			t.Fatal(err)
		}
		return
	}
	if got != template {
		t.Errorf("config.example.ktav does not match the preset; run: go test ./internal/preset -update")
	}
}

// setCommentAbove rewrites the "Fable ->" comment line in the comment group
// directly above the profile's managed block markers.
func setCommentAbove(text, marker, prefix, line string) (string, error) {
	lines := strings.Split(text, "\n")
	begin := -1
	for i, l := range lines {
		if strings.TrimSpace(l) == marker {
			begin = i
			break
		}
	}
	if begin < 0 {
		return "", fmt.Errorf("no %q line in the template", marker)
	}
	for i := begin - 1; i >= 0; i-- {
		l := strings.TrimSpace(lines[i])
		if !strings.HasPrefix(l, "##") {
			break // left the comment group above the block
		}
		if strings.HasPrefix(l, prefix) {
			indent := lines[i][:len(lines[i])-len(strings.TrimLeft(lines[i], " \t"))]
			lines[i] = indent + line
			return strings.Join(lines, "\n"), nil
		}
	}
	return "", fmt.Errorf("no %q comment above %q", prefix, marker)
}

func TestDocsMatchPreset(t *testing.T) {
	b, err := os.ReadFile(docsPath)
	if err != nil {
		t.Fatal(err)
	}
	text := lf(string(b))

	full, fast := ruleOf(t, "*fable*"), ruleOf(t, "*")
	list, levels := effortLines()
	lines := []string{
		"| Claude tier | z.ai model | Context |",
		"| --- | --- | --- |",
		fmt.Sprintf("| Fable | `%s` | %s |", full.Model, fmtWindow(t, full.ContextWindow)),
		fmt.Sprintf("| Opus, Sonnet, Haiku, anything else | `%s` | %s |", fast.Model, fmtWindow(t, fast.ContextWindow)),
		"",
		fmt.Sprintf("z.ai has %s effort levels, so Claude Code's %s are converted by the provider's `effort_map`:",
			word(levels), word(len(effortOrder))),
		list + ".",
	}
	want := docsBegin + "\n" + strings.Join(lines, "\n") + "\n" + docsEnd

	got, err := replaceRegion(text, docsBegin, docsEnd, want)
	if err != nil {
		t.Fatal(err)
	}

	if *update {
		if err := os.WriteFile(docsPath, []byte(got), 0o600); err != nil {
			t.Fatal(err)
		}
		return
	}
	if got != text {
		t.Errorf("docs/providers.md does not match the preset; run: go test ./internal/preset -update")
	}
}

// replaceRegion replaces everything from begin marker through end marker.
func replaceRegion(text, begin, end, want string) (string, error) {
	i := strings.Index(text, begin)
	j := strings.Index(text, end)
	if i < 0 || j < 0 || j < i {
		return "", fmt.Errorf("docs have no %q … %q region", begin, end)
	}
	return text[:i] + want + text[j+len(end):], nil
}

// word renders a small count the way the docs prose does ("three"); larger counts stay digits.
func word(n int) string {
	words := []string{"zero", "one", "two", "three", "four", "five", "six", "seven", "eight", "nine", "ten", "eleven", "twelve"}
	if n >= 0 && n < len(words) {
		return words[n]
	}
	return strconv.Itoa(n)
}

// effortLines turns EffortMap into the docs enumeration, grouping the Claude
// levels that share a target: "`low` → `low`, `medium` → `high`, `high` / `xhigh` / `max` → `max`"
// (the caller adds the full stop). It also returns the number of distinct targets ("three effort levels").
func effortLines() (list string, targets int) {
	type group struct {
		sources []string
		target  string
	}
	var groups []group
	at := map[string]int{}
	for _, src := range effortOrder {
		dst, ok := ZAI.EffortMap[src]
		if !ok {
			continue
		}
		if i, seen := at[dst]; seen {
			groups[i].sources = append(groups[i].sources, src)
			continue
		}
		at[dst] = len(groups)
		groups = append(groups, group{sources: []string{src}, target: dst})
	}
	parts := make([]string, len(groups))
	for i, g := range groups {
		quoted := make([]string, len(g.sources))
		for j, s := range g.sources {
			quoted[j] = "`" + s + "`"
		}
		parts[i] = strings.Join(quoted, " / ") + " → `" + g.target + "`"
	}
	return strings.Join(parts, ", "), len(groups)
}
