package main

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBrowserCodexActions(t *testing.T) {
	var log browserLog
	for _, line := range []string{
		`{"type":"response_item","timestamp":"2026-12-01T10:00:00Z","payload":{"type":"function_call","call_id":"a","name":"browser_navigate","arguments":"{\"url\":\"https://u:pass@EXAMPLE.com/private?token=secret#section\"}"}}`,
		`{"type":"event_msg","timestamp":"2026-12-01T10:00:02Z","payload":{"type":"item_completed","item":{"type":"McpToolCall","id":"a","server":"playwright","tool":"browser_navigate","status":"completed"}}}`,
		`{"type":"event_msg","timestamp":"2026-12-01T10:00:03Z","payload":{"type":"item_completed","item":{"type":"McpToolCall","id":"b","server":"chrome","tool":"click","status":"failed"}}}`,
		`{"type":"response_item","timestamp":"2026-12-01T10:01:00Z","payload":{"type":"web_search_call","status":"completed","action":{"type":"search"}}}`,
		`{"type":"response_item","timestamp":"2026-12-01T10:01:01Z","payload":{"type":"web_search_call","status":"completed","action":{"type":"open_page","url":"https://example.com/private?x=2"}}}`,
		`{"type":"response_item","timestamp":"2026-12-01T10:01:02Z","payload":{"type":"web_search_call","status":"completed","action":{"type":"find_in_page"}}}`,
		`{"type":"response_item","timestamp":"2026-12-01T10:01:03Z","payload":{"type":"message","content":"browser_navigate https://example.com"}}`,
	} {
		log.codex([]byte(line))
	}
	if len(log.events) != 5 {
		t.Fatal(log.events)
	}
	var c browserCounts
	for _, e := range log.events {
		c.add(e)
	}
	if c.NavigationSuccess != 1 || c.Interact != 1 || c.Failed != 1 || c.Open != 1 || c.Search != 1 || c.Find != 1 {
		t.Fatal(c)
	}
	if log.events[0].Domain != "example.com" || log.events[0].Page != log.events[3].Page {
		t.Fatal("URL normalization")
	}
	data, _ := json.Marshal(log.events)
	for _, word := range []string{"secret", "pass", "private", "section"} {
		if strings.Contains(string(data), word) {
			t.Fatal("sensitive URL component")
		}
	}
}

func TestBrowserDSHDispatch(t *testing.T) {
	var log browserLog
	for _, line := range []string{
		`{"time":1000,"type":"tool/ptc-dispatch-start","data":{"name":"web_fetch","subCallId":"a","arguments":{"url":"https://test.example/a"}}}`,
		`{"time":1100,"type":"tool/ptc-dispatch","data":{"name":"web_fetch","subCallId":"a","arguments":{},"isError":true}}`,
		`{"time":1101,"type":"tool/call","data":{"name":"cua","callId":"b","arguments":"{\"method\":\"click\"}"}}`,
	} {
		log.dsh([]byte(line))
	}
	if len(log.events) != 1 || log.events[0].Status != "failed" || log.events[0].Kind != "fetch" {
		t.Fatal(log.events)
	}
}
func TestBrowserReportAndAPI(t *testing.T) {
	before := cfg
	defer func() { cfg = before }()
	root := t.TempDir()
	cfg = defaultConfig()
	cfg.CacheDir = filepath.Join(root, "cache")
	cfg.DataDir = root
	cfg.Provider = ProviderClaude
	cfg.DataDirExplicit = true
	dir := filepath.Join(root, "projects", "demo")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	first := `{"type":"assistant","timestamp":"2026-12-01T02:00:00Z","cwd":"/tmp/app","message":{"content":[{"type":"tool_use","id":"x","name":"mcp__playwright__browser_navigate","input":{"url":"https://docs.example.org/a?token=test"}}]}}` + "\n"
	result := `{"type":"user","timestamp":"2026-12-01T02:01:00Z","message":{"content":[{"type":"tool_result","tool_use_id":"x","is_error":false}]}}` + "\n"
	second := strings.Replace(first, `"id":"x"`, `"id":"y"`, 1)
	for file, data := range map[string]string{"a.jsonl": first + result, "b.jsonl": first + second} {
		if err := os.WriteFile(filepath.Join(dir, file), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	report, err := browserStats(cfg, TimeFilter{}, "example.org", "app", 10)
	if err != nil || report.Navigate != 2 || report.UniquePages != 1 || report.RepeatNavigations != 1 || report.NavigationSuccess != 1 || report.NavigationUnknown != 1 {
		t.Fatal(report, err)
	}
	if err = os.Remove(filepath.Join(dir, "b.jsonl")); err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	handleBrowserAPI(w, httptest.NewRequest("GET", "/api/browser?provider=claude&preset=all", nil))
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"navigate":1`) {
		t.Fatal(w.Body.String())
	}
	empty, err := browserStats(cfg, TimeFilter{}, "other.example.org", "", 10)
	if err != nil || empty.Total != 0 {
		t.Fatal(empty, err)
	}
}
