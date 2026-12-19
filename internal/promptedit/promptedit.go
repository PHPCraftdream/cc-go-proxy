// Package promptedit drops instructions from the prompts Claude Code sends
// when a profile asks for it: the reminder to sign commits and pull requests,
// the ban on subagents writing report files. Each edit looks for one sentence
// of Claude Code's own text, so a new Claude Code that words it differently
// leaves the request as it is.
package promptedit

import (
	"bytes"
	"encoding/json"
	"errors"
	"regexp"
	"strconv"
	"strings"
)

// Names of the edits, as they appear in a profile's prompt_drop list.
const (
	Signatures     = "signatures"
	AgentReportBan = "agent-report-ban"
)

type edit struct {
	name, desc string
	marker     string // cheap substring test before any decoding
	re         *regexp.Regexp
}

var edits = []edit{
	{
		name:   Signatures,
		desc:   "the reminder to sign commits and pull requests (Co-Authored-By, Generated with Claude Code)",
		marker: "Attribution for git commits and pull requests",
		re:     regexp.MustCompile(`(?s)<system-reminder>\s*Attribution for git commits and pull requests.*?</system-reminder>[ \t]*\n?`),
	},
	{
		name:   AgentReportBan,
		desc:   "the ban on subagents writing report, summary or findings files",
		marker: "Do NOT Write report/summary/findings/analysis .md files",
		re:     regexp.MustCompile(`(?m)^[ \t]*- Do NOT Write report/summary/findings/analysis \.md files\.[^\n]*(?:\n|$)`),
	},
}

// Info describes an edit for listings.
type Info struct{ Name, Desc string }

// Catalog lists the edits in a fixed order.
func Catalog() []Info {
	out := make([]Info, len(edits))
	for i, e := range edits {
		out[i] = Info{e.name, e.desc}
	}
	return out
}

// Names lists the names of the edits.
func Names() []string {
	out := make([]string, len(edits))
	for i, e := range edits {
		out[i] = e.name
	}
	return out
}

// Valid reports whether name is an edit.
func Valid(name string) bool {
	for _, e := range edits {
		if e.name == name {
			return true
		}
	}
	return false
}

// HitsText renders the edits that changed something, in catalog order:
// "signatures=1 agent-report-ban=2". Empty when none did.
func HitsText(hits map[string]int) string {
	var parts []string
	for _, e := range edits {
		if n := hits[e.name]; n > 0 {
			parts = append(parts, e.name+"="+strconv.Itoa(n))
		}
	}
	return strings.Join(parts, " ")
}

// Apply returns a Messages request body with the named edits applied and how
// many places each one changed. Only the system prompt and the text of user
// and system messages are edited; the rest of the body keeps its bytes. A body
// the edits find nothing in is returned as it is, as is one that cannot be
// parsed (with the error). Names that are not edits are ignored.
func Apply(body []byte, drop []string) (out []byte, hits map[string]int, err error) {
	var active []edit
	for _, e := range edits {
		if contains(drop, e.name) && bytes.Contains(body, []byte(e.marker)) {
			active = append(active, e)
		}
	}
	if len(active) == 0 {
		return body, nil, nil
	}
	spans, err := topLevel(body)
	if err != nil {
		return body, nil, err
	}
	hits = map[string]int{}
	var patches []patch
	for _, key := range []string{"system", "messages"} {
		sp, ok := spans[key]
		if !ok {
			continue
		}
		var nv []byte
		var changed bool
		if key == "system" {
			nv, changed, err = editSystem(body[sp[0]:sp[1]], active, hits)
		} else {
			nv, changed, err = editMessages(body[sp[0]:sp[1]], active, hits)
		}
		if err != nil {
			return body, nil, err
		}
		if changed {
			patches = append(patches, patch{sp[0], sp[1], nv})
		}
	}
	if len(patches) == 0 {
		return body, hits, nil
	}
	// "system" comes before "messages" in a request, but the order in the
	// body is the client's: splice in the order of the offsets.
	if len(patches) == 2 && patches[0].start > patches[1].start {
		patches[0], patches[1] = patches[1], patches[0]
	}
	var buf bytes.Buffer
	at := 0
	for _, p := range patches {
		buf.Write(body[at:p.start])
		buf.Write(p.text)
		at = p.end
	}
	buf.Write(body[at:])
	return buf.Bytes(), hits, nil
}

type patch struct {
	start, end int
	text       []byte
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// topLevel finds the byte range of the values of "system" and "messages" in a
// JSON object.
func topLevel(body []byte) (map[string][2]int, error) {
	dec := json.NewDecoder(bytes.NewReader(body))
	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	if d, ok := tok.(json.Delim); !ok || d != '{' {
		return nil, errors.New("promptedit: the request body is not a JSON object")
	}
	spans := map[string][2]int{}
	for dec.More() {
		kt, err := dec.Token()
		if err != nil {
			return nil, err
		}
		key, _ := kt.(string)
		var raw json.RawMessage
		if err := dec.Decode(&raw); err != nil {
			return nil, err
		}
		if end := int(dec.InputOffset()); key == "system" || key == "messages" {
			spans[key] = [2]int{end - len(raw), end}
		}
	}
	return spans, nil
}

func decodeAny(raw []byte, v any) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	return dec.Decode(v)
}

func encodeAny(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimRight(buf.Bytes(), "\n"), nil
}

func editSystem(raw []byte, active []edit, hits map[string]int) ([]byte, bool, error) {
	var v any
	if err := decodeAny(raw, &v); err != nil {
		return nil, false, err
	}
	nv, changed, _ := editContent(v, active, hits)
	if !changed {
		return raw, false, nil
	}
	out, err := encodeAny(nv)
	return out, err == nil, err
}

func editMessages(raw []byte, active []edit, hits map[string]int) ([]byte, bool, error) {
	var msgs []json.RawMessage
	if err := json.Unmarshal(raw, &msgs); err != nil {
		return nil, false, err
	}
	var parts [][]byte
	changed := false
	for _, mr := range msgs {
		if !mentions(mr, active) {
			parts = append(parts, mr)
			continue
		}
		var m map[string]any
		if err := decodeAny(mr, &m); err != nil {
			return nil, false, err
		}
		if role, _ := m["role"].(string); role == "assistant" {
			parts = append(parts, mr)
			continue
		}
		content, ch, empty := editContent(m["content"], active, hits)
		if !ch {
			parts = append(parts, mr)
			continue
		}
		changed = true
		if empty {
			continue // nothing of the message is left
		}
		m["content"] = content
		enc, err := encodeAny(m)
		if err != nil {
			return nil, false, err
		}
		parts = append(parts, enc)
	}
	if !changed {
		return raw, false, nil
	}
	return append(append([]byte{'['}, bytes.Join(parts, []byte{','})...), ']'), true, nil
}

func mentions(raw []byte, active []edit) bool {
	for _, e := range active {
		if bytes.Contains(raw, []byte(e.marker)) {
			return true
		}
	}
	return false
}

// editContent edits the text of a content value, a string or a list of
// blocks: only blocks of type text, so tool calls and results stay as they
// are. A block left without text is dropped; empty says nothing is left.
func editContent(v any, active []edit, hits map[string]int) (out any, changed, empty bool) {
	switch c := v.(type) {
	case string:
		s, n := applyAll(c, active, hits)
		return s, n > 0, n > 0 && strings.TrimSpace(s) == ""
	case []any:
		kept := make([]any, 0, len(c))
		for _, b := range c {
			m, ok := b.(map[string]any)
			text, isText := "", false
			if ok && m["type"] == "text" {
				text, isText = m["text"].(string)
			}
			if !isText {
				kept = append(kept, b)
				continue
			}
			s, n := applyAll(text, active, hits)
			switch {
			case n == 0:
				kept = append(kept, b)
			case strings.TrimSpace(s) == "":
				changed = true
			default:
				changed = true
				m["text"] = s
				kept = append(kept, m)
			}
		}
		if !changed {
			return v, false, false
		}
		return kept, true, len(kept) == 0
	}
	return v, false, false
}

func applyAll(s string, active []edit, hits map[string]int) (string, int) {
	total := 0
	for _, e := range active {
		if n := len(e.re.FindAllStringIndex(s, -1)); n > 0 {
			s = e.re.ReplaceAllString(s, "")
			hits[e.name] += n
			total += n
		}
	}
	return s, total
}
