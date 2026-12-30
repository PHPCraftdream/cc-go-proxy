// Package search turns the backend's own web search (web_search_call items
// and the citations of the answer) into the blocks of Anthropic's web_search
// server tool, which is what Claude Code's WebSearch reads.
package search

import (
	"encoding/json"
	"strings"
)

// Action is the action of a web_search_call item.
type Action struct {
	Type    string   `json:"type"`
	Query   string   `json:"query"`
	Queries []string `json:"queries"`
}

// Text is the query of a search action, "" for any other action (opening or
// reading a page has no counterpart in the Anthropic blocks).
func (a *Action) Text() string {
	if a == nil || (a.Type != "" && a.Type != "search") {
		return ""
	}
	if a.Query != "" {
		return a.Query
	}
	if len(a.Queries) > 0 {
		return a.Queries[0]
	}
	return ""
}

// Annotation is a citation of an output text.
type Annotation struct {
	Type  string `json:"type"`
	URL   string `json:"url"`
	Title string `json:"title"`
}

// Part is a content part of a message item.
type Part struct {
	Type        string       `json:"type"`
	Text        string       `json:"text"`
	Annotations []Annotation `json:"annotations"`
}

// Answer returns the text of a message's parts and the sources they cite.
func Answer(parts []Part) (string, []map[string]any) {
	var text strings.Builder
	var anns []Annotation
	for _, p := range parts {
		if p.Type == "output_text" {
			text.WriteString(p.Text)
			anns = append(anns, p.Annotations...)
		}
	}
	return text.String(), hits(anns)
}

// hits lists the sources once each, in the order they were first cited.
func hits(anns []Annotation) []map[string]any {
	seen := map[string]bool{}
	var out []map[string]any
	for _, a := range anns {
		if a.Type != "url_citation" || a.URL == "" || seen[a.URL] {
			continue
		}
		seen[a.URL] = true
		out = append(out, map[string]any{
			"type": "web_search_result", "url": a.URL, "title": a.Title,
			"encrypted_content": "", "page_age": nil,
		})
	}
	return out
}

// ToolUse is the server_tool_use block of a finished search and the JSON of
// its input; id is what the matching result names.
func ToolUse(itemID, query string) (id string, block map[string]any, input string) {
	id = "srvtoolu_" + strings.TrimPrefix(itemID, "ws_")
	block = map[string]any{"type": "server_tool_use", "id": id, "name": "web_search", "input": map[string]any{}}
	q, _ := json.Marshal(query)
	return id, block, `{"query":` + string(q) + `}`
}

// Result is the web_search_tool_result block of the search id; sources may be empty.
func Result(id string, sources []map[string]any) map[string]any {
	content := make([]any, len(sources))
	for i, s := range sources {
		content[i] = s
	}
	return map[string]any{"type": "web_search_tool_result", "tool_use_id": id, "content": content}
}
