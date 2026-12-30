package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func promptSandbox(t *testing.T) (string, func(...string) (string, error)) {
	t.Helper()
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("USERPROFILE", home)
	t.Setenv("HOME", home)
	old := cfg
	t.Cleanup(func() { cfg = old })
	return home, func(args ...string) (string, error) {
		t.Helper()
		f, err := os.CreateTemp(home, "out")
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		prev := os.Stdout
		os.Stdout = f
		defer func() { os.Stdout = prev }()
		err = runCLI(append([]string{"rec", "--prompts"}, args...))
		if _, e := f.Seek(0, 0); e != nil {
			t.Fatal(e)
		}
		b, e := io.ReadAll(f)
		if e != nil {
			t.Fatal(e)
		}
		return string(b), err
	}
}

func writePromptFixture(t *testing.T, root, name, data string) {
	t.Helper()
	path := filepath.Join(root, name)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestPromptBucketRoundTrip(t *testing.T) {
	home, run := promptSandbox(t)
	root := filepath.Join(home, ".claude")
	for id, seconds := range map[string][]int{"private-A": {0, 0, 1, 2}, "private-B": {0, 1}} {
		var data strings.Builder
		fmt.Fprintf(&data, `{"sessionId":%q,"cwd":"/work/%s","type":"assistant","timestamp":"2026-01-01T15:59:59Z","message":{"role":"assistant","content":[{"type":"text","text":"https://secret.example"}]}}`+"\n", id, id)
		for _, sec := range seconds {
			fmt.Fprintf(&data, `{"sessionId":%q,"cwd":"/work/%s","type":"user","timestamp":"2026-01-01T16:00:0%dZ","message":{"role":"user","content":" 你好🌏 "}}`+"\n", id, id, sec)
		}
		writePromptFixture(t, root, "projects/"+id+".jsonl", data.String())
	}
	call := func(args ...string) string {
		t.Helper()
		out, err := run(append([]string{"--provider", "claude", "--data", root, "--preset", "all"}, args...)...)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	for _, tc := range []struct {
		filter     []string
		raw, valid int
	}{
		{nil, 6, 5}, {[]string{"--session", "private-A"}, 4, 3}, {[]string{"--project", "PRIVATE-A"}, 4, 3}, {[]string{"--session", "private-B"}, 2, 2}, {[]string{"--project", "absent"}, 0, 0}, {[]string{"--session", "absent"}, 0, 0}, {[]string{"--session", "private-A", "--project", "private-B"}, 0, 0},
	} {
		raw := call(append([]string{"--export", "-"}, tc.filter...)...)
		daily := call(append([]string{"--daily"}, tc.filter...)...)
		details := call(append([]string{"--prompt-details", "--start", "2026-01-02", "--end", "2026-01-02"}, tc.filter...)...)
		if strings.Count(raw, "\n") != tc.raw || strings.Count(details, "\n") != tc.valid || strings.Contains(details, "context") || (tc.raw > 0 && !strings.Contains(daily, fmt.Sprintf(" %d", tc.raw))) || (tc.raw == 0 && strings.Contains(daily, "claude")) {
			t.Fatalf("%v: %s %s %s", tc.filter, raw, daily, details)
		}
		if tc.raw == 4 && strings.Contains(raw+details, "private-B") {
			t.Fatal("session leak")
		}
	}
	out := call("--prompt-stats", "--device", "demo")
	var report promptSummary
	if err := json.Unmarshal([]byte(out), &report); err != nil || len(report.Rows) != 1 {
		t.Fatal(out, err)
	}
	d := report.Rows[0]
	if d.Raw != 6 || d.Prompts != 5 || d.Characters != 15 || d.Kinds["task"] != 2 || d.Kinds["followup"] != 3 || d.Hourly[0] != 5 || d.Date != "2026-01-02" {
		t.Fatal(out)
	}
	for _, secret := range []string{"private", "你好", "work", "https", "session", "context", "text", "fingerprint", "hash", "project"} {
		if strings.Contains(out, secret) {
			t.Fatal(out)
		}
	}
	tasks := call("--prompt-details", "--start", d.Date, "--end", d.Date, "--kind", "task", "--context")
	if strings.Count(tasks, "https://secret.example") != d.Kinds["task"] || strings.Count(tasks, "+08:00") != 2 {
		t.Fatal(tasks)
	}
}

func TestPromptChannelHealth(t *testing.T) {
	home, run := promptSandbox(t)
	line := `{"type":"user","sessionId":"one","timestamp":"2026-01-01T00:00:00Z","message":{"content":"test"}}`
	writePromptFixture(t, home, ".claude/projects/a.jsonl", line)
	writePromptFixture(t, home, ".qoder/projects/b.jsonl", line)
	writePromptFixture(t, home, ".pi/agent/sessions/c.jsonl", "{")
	out, err := run("--prompt-stats", "--provider", "all", "--device", "demo")
	var r promptSummary
	if err != nil || json.Unmarshal([]byte(out), &r) != nil || len(r.Rows) != 2 || r.Rows[0].Provider == r.Rows[1].Provider || r.Channels[ProviderPi] != "error" || r.Channels[ProviderDsh] != "missing" || len(r.Channels) != len(allMergeProviderList) {
		t.Fatal(out, err)
	}
	out, err = run("--prompt-stats", "--provider", "pi", "--device", "demo")
	if err == nil || !strings.Contains(out, `"rows":[]`) || !strings.Contains(out, `"pi":"error"`) {
		t.Fatal(out, err)
	}
	for _, args := range [][]string{{"--prompt-stats", "--device", "https://bad"}, {"--prompt-details"}, {"--prompt-stats", "--device", "ok", "--export", "-"}, {"--prompt-stats", "--device", "ok", "--context"}} {
		if out, err := run(args...); err == nil || out != "" {
			t.Fatal(out, err)
		}
	}
}

func TestPromptTopicBoundary(t *testing.T) {
	dir := t.TempDir()
	writePromptFixture(t, dir, "rules.json", `[{"name":"alpha","pattern":"abc|def"},{"name":"beta","pattern":"xyz"}]`)
	rules, err := loadPromptTopics(filepath.Join(dir, "rules.json"))
	if err != nil {
		t.Fatal(err)
	}
	ts := time.Date(2026, 1, 1, 15, 59, 0, 0, time.UTC)
	msg := func(offset int, text string) humanMessage {
		return humanMessage{Provider: "claude", Session: "one", Time: ts.Add(time.Duration(offset) * time.Minute).Format(time.RFC3339), Text: text, Kind: "followup"}
	}
	msgs := []humanMessage{msg(0, "xyz ## My request: ABC def"), msg(30, "继续"), msg(31, "好"), msg(32, "  "), msg(33, "bot"), msg(34, "bot"), msg(35, "bot"), msg(36, "okay")}
	msgs[4].Subagent = true
	msgs[5].Provider = "claude:sub"
	msgs[6].Origin = "wechat"
	msgs[7].Origin = "manual"
	o := cliOptions{Start: "2026-01-02", End: "2026-01-02", PromptStats: true}
	tf, err := promptWindow(o, ts)
	if err != nil {
		t.Fatal(err)
	}
	var report promptSummary
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	if err := report.addChannel(enc, ProviderClaude, msgs, tf, o, rules); err != nil {
		t.Fatal(err)
	}
	d := report.Rows[0]
	if d.Prompts != 3 || d.Topics["other"] != 2 || d.Topics["alpha"] != 1 || d.Inferred["alpha"] != 1 || d.Raw != 7 {
		t.Fatalf("%+v", d)
	}
	o.PromptStats, o.PromptDetails, o.InferredOnly = false, true, true
	if err := report.addChannel(enc, ProviderClaude, msgs, tf, o, rules); err != nil || strings.Count(b.String(), "\n") != 1 || !strings.Contains(b.String(), "继续") {
		t.Fatal(b.String(), err)
	}
}

func TestPromptCodexSessionKey(t *testing.T) {
	home, run := promptSandbox(t)
	root := filepath.Join(home, ".codex")
	const line = `{"timestamp":"2026-01-01T16:00:00Z","type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"hello"}]}}`
	expected := map[string]bool{}
	for _, tc := range []struct{ name, meta, id string }{
		{"a", `{"session_id":"synthetic-id-alt"}`, "synthetic-id-alt"},
		{"b", `{"id":"preferred","session_id":"ignored"}`, "preferred"},
		{"c", `{}`, filepath.Join(root, "sessions", "c", "same.jsonl")},
		{"d", `{"id":"  "}`, filepath.Join(root, "sessions", "d", "same.jsonl")},
		{"e", `{"session_id":"child","source":{"subagent":{"thread_spawn":{}}}}`, ""},
		{"f", `{"session_id":"fork","forked_from_id":"parent"}`, ""},
	} {
		path := filepath.Join("sessions", tc.name, "same.jsonl")
		writePromptFixture(t, root, path, `{"type":"session_meta","payload":`+tc.meta+"}\n"+line+"\n")
		if tc.id != "" {
			expected[tc.id] = true
		}
	}
	args := []string{"--provider", "codex", "--data", root, "--prompt-details", "--start", "2026-01-02", "--end", "2026-01-02"}
	out, err := run(args...)
	if err != nil || strings.Count(out, "\n") != len(expected) {
		t.Fatal(out, err)
	}
	for _, row := range strings.Split(strings.TrimSpace(out), "\n") {
		var m humanMessage
		if err := json.Unmarshal([]byte(row), &m); err != nil || !expected[m.Session] {
			t.Fatal(row, err)
		}
		delete(expected, m.Session)
		filtered, err := run(append(args, "--session", m.Session)...)
		if err != nil || strings.TrimSpace(filtered) != row {
			t.Fatal(filtered, err)
		}
	}
	if out, err := run(append(args, "--session", "")...); err == nil || out != "" {
		t.Fatal(out, err)
	}
	for _, name := range []string{"ses", "why"} {
		if _, err := parseCLIOptions(lookupCommand(name), []string{"--session", " "}); err == nil {
			t.Fatalf("%s accepted blank session", name)
		}
	}
	if out, err := run("--prompt-stats", "--device", "demo", "--invalid"); err == nil || out != "" {
		t.Fatal(out, err)
	}
}
