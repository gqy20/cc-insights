package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// Resolve every provider and user override under the same private demo root,
// including background dashboard queries and cross-provider comparisons.
func insightsHomeDir() (string, error) {
	if cfg.demoRoot != "" {
		return cfg.demoRoot, nil
	}
	return os.UserHomeDir()
}

func runDemo(cmd *Command, opts cliOptions) error {
	root, err := os.MkdirTemp("", "cc-insights-demo-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(root)
	if err = writeDemoLogs(root, time.Now()); err != nil {
		return err
	}
	old := cfg
	defer func() { cfg = old }()
	cfg.demoRoot = root
	opts.demoRoot = root
	opts.CacheDir = filepath.Join(root, ".cc-insights", "cache")
	if !opts.ProviderExplicit || opts.Provider == ProviderAuto {
		opts.Provider = ProviderCodex
		if opts.Prompts && !opts.PromptStats && !opts.PromptDetails && !opts.Daily && opts.Export == "" {
			opts.Provider = ProviderClaude
		}
	}
	opts.DataDir = defaultDataDirForProvider(opts.Provider)
	if opts.ListenAddr == ":8932" {
		opts.ListenAddr = "127.0.0.1:8932"
	}
	if opts.Device == "" && (opts.PromptStats || cmd.Name == "sum") {
		opts.Device = "demo"
	}
	if opts.Daily && opts.Out == "" {
		opts.Out = "-"
	}
	cfg = opts.Config
	fmt.Fprintln(os.Stderr, tr("演示模式，使用合成日志。"))
	return cmd.Run(opts)
}

func writeDemoLogs(root string, now time.Time) error {
	type obj = map[string]any
	write := func(name string, records []obj) error {
		file := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
			return err
		}
		f, err := os.OpenFile(file, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			return err
		}
		enc := json.NewEncoder(f)
		for _, r := range records {
			if err := enc.Encode(r); err != nil {
				f.Close()
				return err
			}
		}
		return f.Close()
	}
	const project = "/demo/bookshop"
	for day := 2; day >= 0; day-- {
		start := now.AddDate(0, 0, -day).Add(-18 * time.Minute).Truncate(time.Second)
		id := fmt.Sprintf("demo-checkout-%d", day)
		var rows []obj
		add := func(seconds int, kind string, p obj) {
			rows = append(rows, obj{"timestamp": start.Add(time.Duration(seconds) * time.Second), "type": kind, "payload": p})
		}
		add(0, "session_meta", obj{"id": id, "cwd": project})
		add(0, "turn_context", obj{"model": "gpt-5", "cwd": project})
		add(1, "response_item", obj{"type": "message", "role": "user", "content": []obj{{"type": "input_text", "text": "Check the checkout tests and preview the store."}}})
		add(2, "response_item", obj{"type": "message", "role": "assistant", "content": []obj{{"type": "output_text", "text": "I will reproduce the failure first."}}})
		add(2, "response_item", obj{"type": "function_call", "name": "browser_navigate", "call_id": "page-" + id, "arguments": `{"url":"https://example.org/bookshop"}`})
		add(3, "response_item", obj{"type": "function_call_output", "call_id": "page-" + id, "output": `{"success":true}`})
		add(3, "response_item", obj{"type": "web_search_call", "id": "docs-" + id, "action": obj{"type": "open_page", "url": "https://example.org/docs"}, "status": "completed"})
		total := 0
		for n, cmd := range []string{"go test ./...", "go test ./...", "go test ./...", "pwd; rg missing README.md", "pnpm preview"} {
			at := 4 + 2*n
			item := obj{"id": fmt.Sprintf("%s-%d", id, n), "type": "CommandExecution", "command": []string{"sh", "-c", cmd}, "exit_code": 0, "status": "completed", "duration": obj{"secs": 1}}
			if day == 0 && n < 3 {
				item["status"] = "failed"
				item["exit_code"] = 1
				item["aggregated_output"] = "--- FAIL: TestCheckout\nexpected 12.00, got 10.00\nFAIL"
			}
			if n == 3 {
				item["exit_code"] = 1
				item["aggregated_output"] = project
			}
			if n == 4 {
				item["duration"] = obj{"secs": 900}
				at += 900
			}
			add(at, "event_msg", obj{"type": "item_completed", "item": item})
			tokens := 60000/(1+day) + 1000
			total += tokens
			add(at+1, "event_msg", obj{"type": "token_count", "info": obj{"last_token_usage": obj{"input_tokens": tokens - 1000, "cached_input_tokens": 5000, "output_tokens": 1000, "total_tokens": tokens}, "total_token_usage": obj{"total_tokens": total}}})
		}
		if day == 0 {
			add(915, "event_msg", obj{"type": "item_completed", "item": obj{"id": "demo-args", "type": "CommandExecution", "command": []string{"go", "test", "-unknown-flag"}, "status": "failed", "exit_code": 2, "aggregated_output": "invalid argument: unknown flag -unknown-flag"}})
		}
		if err := write(".codex/sessions/"+start.Format("2006/01/02")+"/"+id+".jsonl", rows); err != nil {
			return err
		}
	}
	at := now.Add(-time.Hour)
	return write(".claude/projects/demo-bookshop/demo-catalog.jsonl", []obj{
		{"sessionId": "demo-catalog", "cwd": project, "timestamp": at, "type": "user", "message": obj{"role": "user", "content": "Review the book catalog."}},
		{"sessionId": "demo-catalog", "cwd": project, "timestamp": at.Add(time.Second), "type": "assistant", "message": obj{"role": "assistant", "id": "demo-reply", "model": "claude-sonnet-4-5", "usage": obj{"input_tokens": 1600, "output_tokens": 230}, "content": []obj{{"type": "tool_use", "id": "demo-test", "name": "Bash", "input": obj{"command": "go test ./..."}}}}},
		{"sessionId": "demo-catalog", "cwd": project, "timestamp": at.Add(3 * time.Second), "type": "user", "message": obj{"role": "user", "content": []obj{{"type": "tool_result", "tool_use_id": "demo-test", "content": "PASS"}}}},
	})
}
