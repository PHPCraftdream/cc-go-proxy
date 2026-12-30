package search_test

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/PHPCraftdream/cc-go-proxy/internal/codex/sse"
	"github.com/PHPCraftdream/cc-go-proxy/internal/codex/sse/search"
)

type sent struct {
	event string
	data  map[string]any
}

// run feeds a Responses stream through the translator and returns the Anthropic
// events it sent and the assembled non-streaming message.
func run(t *testing.T, lines ...string) ([]sent, map[string]any) {
	t.Helper()
	var events []sent
	col := &sse.Collector{}
	tr := &sse.Translator{Model: "m", Emit: func(ev string, data any) {
		d, _ := data.(map[string]any)
		events = append(events, sent{ev, d})
		col.Emit(ev, data)
	}}
	var body strings.Builder
	for _, l := range lines {
		body.WriteString("data: " + l + "\n\n")
	}
	if err := tr.Run(strings.NewReader(body.String())); err != nil {
		t.Fatal(err)
	}
	msg, err := col.Result()
	if err != nil {
		t.Fatal(err)
	}
	return events, msg
}

const (
	created   = `{"type":"response.created","response":{"id":"resp_1"}}`
	completed = `{"type":"response.completed","response":{"id":"resp_1","usage":{"input_tokens":10,"output_tokens":5}}}`
)

func call(id, query string) []string {
	q, _ := json.Marshal(query)
	return []string{
		`{"type":"response.output_item.added","item":{"id":"` + id + `","type":"web_search_call","status":"searching"}}`,
		`{"type":"response.output_item.done","item":{"id":"` + id + `","type":"web_search_call","status":"completed","action":{"type":"search","queries":[` + string(q) + `],"query":` + string(q) + `}}}`,
	}
}

// callSeeing is a finished search that names the pages it looked at.
func callSeeing(id, query string, pages ...string) []string {
	q, _ := json.Marshal(query)
	var srcs []string
	for _, p := range pages {
		srcs = append(srcs, `{"type":"url","url":"`+p+`"}`)
	}
	return []string{
		`{"type":"response.output_item.added","item":{"id":"` + id + `","type":"web_search_call","status":"searching"}}`,
		`{"type":"response.output_item.done","item":{"id":"` + id + `","type":"web_search_call","status":"completed","action":{"type":"search","query":` + string(q) + `,"sources":[` + strings.Join(srcs, ",") + `]}}}`,
	}
}

func answer(id, text string, urls ...string) []string {
	var anns []string
	for _, u := range urls {
		anns = append(anns, `{"type":"url_citation","url":"`+u+`","title":"T `+u+`","start_index":0,"end_index":1}`)
	}
	t, _ := json.Marshal(text)
	return []string{
		`{"type":"response.output_item.added","item":{"id":"` + id + `","type":"message","content":[]}}`,
		`{"type":"response.output_text.delta","item_id":"` + id + `","delta":` + string(t) + `}`,
		`{"type":"response.output_item.done","item":{"id":"` + id + `","type":"message","content":[{"type":"output_text","text":` + string(t) + `,"annotations":[` + strings.Join(anns, ",") + `]}]}}`,
	}
}

func lines(parts ...[]string) []string {
	var out []string
	for _, p := range parts {
		out = append(out, p...)
	}
	return out
}

func blocks(msg map[string]any) []map[string]any {
	var out []map[string]any
	for _, b := range msg["content"].([]any) {
		out = append(out, b.(map[string]any))
	}
	return out
}

func TestSearchAnswerBecomesToolUseResultAndText(t *testing.T) {
	events, msg := run(t, lines(
		[]string{created}, call("ws_abc", "go release"),
		answer("msg_1", "Go 1.27.5 ([go.dev](https://go.dev/dl/))", "https://go.dev/dl/", "https://go.dev/dl/", "https://go.dev/doc/"),
		[]string{completed})...)

	b := blocks(msg)
	if len(b) != 3 {
		t.Fatalf("blocks = %d, want 3: %v", len(b), b)
	}
	if b[0]["type"] != "server_tool_use" || b[0]["id"] != "srvtoolu_abc" || b[0]["name"] != "web_search" ||
		!reflect.DeepEqual(b[0]["input"], map[string]any{"query": "go release"}) {
		t.Errorf("tool use = %v", b[0])
	}
	if b[1]["type"] != "web_search_tool_result" || b[1]["tool_use_id"] != "srvtoolu_abc" {
		t.Fatalf("result = %v", b[1])
	}
	hits := b[1]["content"].([]any)
	if len(hits) != 2 {
		t.Fatalf("hits = %v, want each source once", hits)
	}
	first := hits[0].(map[string]any)
	if first["type"] != "web_search_result" || first["url"] != "https://go.dev/dl/" || first["title"] != "T https://go.dev/dl/" {
		t.Errorf("first hit = %v", first)
	}
	if b[2]["type"] != "text" || b[2]["text"] != "Go 1.27.5 ([go.dev](https://go.dev/dl/))" {
		t.Errorf("text = %v", b[2])
	}
	if got := msg["usage"].(map[string]any)["server_tool_use"]; !reflect.DeepEqual(got, map[string]any{"web_search_requests": 1}) {
		t.Errorf("usage server_tool_use = %v", got)
	}
	if msg["stop_reason"] != "end_turn" {
		t.Errorf("stop_reason = %v", msg["stop_reason"])
	}

	// The stream: tool use, result, then the text whole; indexes in step.
	var kinds []string
	for _, e := range events {
		if e.event == "content_block_start" {
			kinds = append(kinds, e.data["content_block"].(map[string]any)["type"].(string))
			if e.data["index"] != len(kinds)-1 {
				t.Errorf("block %d has index %v", len(kinds)-1, e.data["index"])
			}
		}
	}
	if want := []string{"server_tool_use", "web_search_tool_result", "text"}; !reflect.DeepEqual(kinds, want) {
		t.Errorf("blocks started = %v, want %v", kinds, want)
	}
	if last := events[len(events)-1]; last.event != "message_stop" {
		t.Errorf("last event = %s", last.event)
	}
}

func TestSearchQueryIsEscaped(t *testing.T) {
	const q = `"הרבנות" site:gov.il \ line` + "\n"
	_, msg := run(t, lines([]string{created}, call("ws_q", q), []string{completed})...)
	b := blocks(msg)
	if got := b[0]["input"].(map[string]any)["query"]; got != q {
		t.Errorf("query = %q, want %q", got, q)
	}
}

func TestSeveralSearchesGetAResultEachAndTheSourcesGoToTheLastWhenNoPagesAreNamed(t *testing.T) {
	_, msg := run(t, lines(
		[]string{created}, call("ws_1", "one"), call("ws_2", "two"),
		answer("msg_1", "done", "https://a.example/"),
		[]string{completed})...)
	b := blocks(msg)
	var kinds []string
	for _, x := range b {
		kinds = append(kinds, x["type"].(string))
	}
	want := []string{"server_tool_use", "server_tool_use", "web_search_tool_result", "web_search_tool_result", "text"}
	if !reflect.DeepEqual(kinds, want) {
		t.Fatalf("blocks = %v, want %v", kinds, want)
	}
	if b[2]["tool_use_id"] != "srvtoolu_1" || len(b[2]["content"].([]any)) != 0 {
		t.Errorf("first result = %v, want empty for srvtoolu_1", b[2])
	}
	if b[3]["tool_use_id"] != "srvtoolu_2" || len(b[3]["content"].([]any)) != 1 {
		t.Errorf("second result = %v, want the source for srvtoolu_2", b[3])
	}
	if got := msg["usage"].(map[string]any)["server_tool_use"]; !reflect.DeepEqual(got, map[string]any{"web_search_requests": 2}) {
		t.Errorf("usage server_tool_use = %v", got)
	}
}

func TestSearchWithoutAnAnswerStillGetsItsResult(t *testing.T) {
	_, msg := run(t, lines([]string{created}, call("ws_1", "q"), []string{completed})...)
	b := blocks(msg)
	if len(b) != 2 || b[1]["type"] != "web_search_tool_result" || b[1]["tool_use_id"] != "srvtoolu_1" {
		t.Fatalf("blocks = %v", b)
	}
	if got := b[1]["content"]; !reflect.DeepEqual(got, []any{}) {
		t.Errorf("content = %#v, want an empty list", got)
	}
}

func TestAnswerWithoutASearchStreamsAsBefore(t *testing.T) {
	events, msg := run(t, lines([]string{created}, answer("msg_1", "plain", "https://a.example/"), []string{completed})...)
	b := blocks(msg)
	if len(b) != 1 || b[0]["type"] != "text" || b[0]["text"] != "plain" {
		t.Fatalf("blocks = %v", b)
	}
	if _, ok := msg["usage"].(map[string]any)["server_tool_use"]; ok {
		t.Error("usage names server tool use without a search")
	}
	deltas := 0
	for _, e := range events {
		if e.event == "content_block_delta" {
			deltas++
		}
	}
	if deltas != 1 {
		t.Errorf("text deltas = %d, want the one the backend sent", deltas)
	}
}

func TestOpeningAPageIsNotASearch(t *testing.T) {
	open := []string{
		`{"type":"response.output_item.added","item":{"id":"ws_p","type":"web_search_call","status":"searching"}}`,
		`{"type":"response.output_item.done","item":{"id":"ws_p","type":"web_search_call","status":"completed","action":{"type":"open_page","url":"https://a.example/"}}}`,
	}
	_, msg := run(t, lines([]string{created}, open, answer("msg_1", "text"), []string{completed})...)
	b := blocks(msg)
	if len(b) != 1 || b[0]["type"] != "text" {
		t.Fatalf("blocks = %v, want the text alone", b)
	}
}

func TestHitsLeaveOutWhatIsNotACitedPage(t *testing.T) {
	text, hits := search.Answer([]search.Part{
		{Type: "refusal", Text: "no"},
		{Type: "output_text", Text: "a", Annotations: []search.Annotation{
			{Type: "file_citation", URL: "https://f.example/", Title: "f"},
			{Type: "url_citation", URL: "", Title: "empty"},
			{Type: "url_citation", URL: "https://x.example/", Title: "x"},
		}},
		{Type: "output_text", Text: "b", Annotations: []search.Annotation{{Type: "url_citation", URL: "https://x.example/", Title: "again"}}},
	})
	if text != "ab" {
		t.Errorf("text = %q", text)
	}
	if len(hits) != 1 || hits[0]["url"] != "https://x.example/" || hits[0]["title"] != "x" {
		t.Errorf("hits = %v", hits)
	}
}

func TestActionText(t *testing.T) {
	for _, c := range []struct {
		a    *search.Action
		want string
	}{
		{nil, ""},
		{&search.Action{Type: "search", Query: "q"}, "q"},
		{&search.Action{Type: "search", Queries: []string{"first", "second"}}, "first"},
		{&search.Action{Query: "no type"}, "no type"},
		{&search.Action{Type: "open_page", Query: "q"}, ""},
		{&search.Action{Type: "find_in_page"}, ""},
	} {
		if got := c.a.Text(); got != c.want {
			t.Errorf("%+v -> %q, want %q", c.a, got, c.want)
		}
	}
}

func TestResultWithoutSourcesIsAnEmptyListNotNull(t *testing.T) {
	raw, err := json.Marshal(search.Result("srvtoolu_x", nil))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"content":[]`) {
		t.Errorf("result = %s", raw)
	}
}

func TestCitedPagesGoToTheSearchThatLookedAtThem(t *testing.T) {
	_, msg := run(t, lines(
		[]string{created},
		callSeeing("ws_1", "one", "https://a.example/x", "https://shared.example/"),
		callSeeing("ws_2", "two", "https://b.example/y#top", "https://shared.example/"),
		// The citations carry utm_source=openai, a source may not.
		answer("msg_1", "done",
			"https://b.example/y?utm_source=openai", "https://a.example/x?utm_source=openai",
			"https://shared.example/?utm_source=openai", "https://nobody.example/"),
		[]string{completed})...)
	b := blocks(msg)
	if len(b) != 5 {
		t.Fatalf("blocks = %v", b)
	}
	urls := func(r map[string]any) []string {
		var out []string
		for _, h := range r["content"].([]any) {
			out = append(out, h.(map[string]any)["url"].(string))
		}
		return out
	}
	if b[2]["tool_use_id"] != "srvtoolu_1" || b[3]["tool_use_id"] != "srvtoolu_2" {
		t.Fatalf("results = %v, %v", b[2], b[3])
	}
	// Cited order is kept inside a result; a page nobody named goes to the last.
	if got, want := urls(b[2]), []string{"https://a.example/x?utm_source=openai", "https://shared.example/?utm_source=openai"}; !reflect.DeepEqual(got, want) {
		t.Errorf("first result = %v, want %v", got, want)
	}
	if got, want := urls(b[3]), []string{"https://b.example/y?utm_source=openai", "https://nobody.example/"}; !reflect.DeepEqual(got, want) {
		t.Errorf("second result = %v, want %v", got, want)
	}
}

func TestSplitSharesPagesOutByWhoLookedAtThem(t *testing.T) {
	page := func(u string) map[string]any { return map[string]any{"url": u} }
	one := search.NewCall("a", &search.Action{Sources: []search.Source{{URL: "https://x.example/p"}, {URL: "https://both.example/"}}})
	two := search.NewCall("b", &search.Action{Sources: []search.Source{{URL: "https://both.example/#frag"}, {URL: "https://y.example/p?utm_source=openai&k=v"}}})

	got := search.Split([]search.Call{one, two}, []map[string]any{
		page("https://both.example/"), page("https://y.example/p?k=v"), page("https://x.example/p?utm_source=openai"), page("https://none.example/"),
	})
	if len(got) != 2 || len(got[0]) != 2 || len(got[1]) != 2 {
		t.Fatalf("split = %v", got)
	}
	if got[0][0]["url"] != "https://both.example/" || got[0][1]["url"] != "https://x.example/p?utm_source=openai" {
		t.Errorf("first = %v: the first search to know a page keeps it", got[0])
	}
	if got[1][0]["url"] != "https://y.example/p?k=v" || got[1][1]["url"] != "https://none.example/" {
		t.Errorf("second = %v: an unknown page goes to the last", got[1])
	}

	if got := search.Split(nil, []map[string]any{page("https://x.example/")}); len(got) != 0 {
		t.Errorf("no searches, but pages were placed: %v", got)
	}
	if got := search.Split([]search.Call{search.NewCall("a", nil)}, nil); len(got) != 1 || len(got[0]) != 0 {
		t.Errorf("no pages: %v", got)
	}
}
