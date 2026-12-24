package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestParseProjectsConcurrentOnce_FailureAnalysis(t *testing.T) {
	tmpDir := t.TempDir()
	dataDir := filepath.Join(tmpDir, "data")
	projectDir := filepath.Join(dataDir, "projects", "failure-project")
	if err := os.MkdirAll(projectDir, 0755); err != nil {
		t.Fatalf("创建测试项目目录失败: %v", err)
	}

	base := time.Date(2026, 6, 10, 9, 0, 0, 0, time.UTC)
	content := toolUseRecordWithInput("/tmp/failure-project", "session-failures", base, "bash-exit", "Bash", "claude-sonnet-4.5", false, "", `{"command":"npm test"}`) + "\n" +
		toolErrorResultRecord("/tmp/failure-project", "session-failures", base.Add(time.Second), "bash-exit", "Command failed with exit code 127: npm test") + "\n" +
		toolUseRecordWithInput("/tmp/failure-project", "session-failures", base.Add(2*time.Second), "edit-mismatch", "Edit", "claude-sonnet-4.5", false, "", `{"file_path":"/tmp/failure-project/main.go","old_string":"missing","new_string":"fixed"}`) + "\n" +
		toolErrorResultRecord("/tmp/failure-project", "session-failures", base.Add(3*time.Second), "edit-mismatch", "Error: old_string not found in file") + "\n" +
		toolUseRecordWithInput("/tmp/failure-project", "session-failures", base.Add(4*time.Second), "mcp-rate", "mcp__server__search", "glm-5v-turbo", false, "", `{}`) + "\n" +
		toolErrorResultRecord("/tmp/failure-project", "session-failures", base.Add(5*time.Second), "mcp-rate", "Error: HTTP 429 too many requests rate limit") + "\n"

	if err := os.WriteFile(filepath.Join(projectDir, "session.jsonl"), []byte(content), 0644); err != nil {
		t.Fatalf("写入测试 jsonl 失败: %v", err)
	}

	agg, err := ParseProjectsConcurrentOnceFromDir(TimeFilter{}, dataDir)
	if err != nil {
		t.Fatalf("ParseProjectsConcurrentOnceFromDir failed: %v", err)
	}
	if agg.FailureAnalysis == nil {
		t.Fatal("FailureAnalysis should not be nil")
	}
	if agg.FailureAnalysis.TotalFailures != 3 {
		t.Fatalf("TotalFailures=%d, want 3", agg.FailureAnalysis.TotalFailures)
	}

	reasons := make(map[string]int)
	for _, item := range agg.FailureAnalysis.ByReason {
		reasons[item.Category+"/"+item.Reason] = item.Count
	}
	for _, key := range []string{"bash/exit_code_127", "edit/old_string_mismatch", "rate_limit/rate_limit_429"} {
		if reasons[key] != 1 {
			t.Fatalf("reason %q count=%d, want 1; all=%+v", key, reasons[key], agg.FailureAnalysis.ByReason)
		}
	}

	toolReasons := make(map[string]FailureToolReasonStat)
	for _, item := range agg.FailureAnalysis.ByToolReason {
		toolReasons[item.Tool+"/"+item.Category+"/"+item.Reason] = item
	}
	if toolReasons["Bash/bash/exit_code_127"].Count != 1 {
		t.Fatalf("Bash exit_code_127 stat=%+v, want count 1", toolReasons["Bash/bash/exit_code_127"])
	}
	if toolReasons["Edit/edit/old_string_mismatch"].Count != 1 {
		t.Fatalf("Edit old_string_mismatch stat=%+v, want count 1", toolReasons["Edit/edit/old_string_mismatch"])
	}
	if toolReasons["mcp__server__search/rate_limit/rate_limit_429"].Count != 1 {
		t.Fatalf("MCP rate_limit stat=%+v, want count 1", toolReasons["mcp__server__search/rate_limit/rate_limit_429"])
	}

	modelReasons := make(map[string]int)
	for _, item := range agg.FailureAnalysis.ByModelReason {
		modelReasons[item.Model+"/"+item.Category+"/"+item.Reason] = item.Count
	}
	if modelReasons["claude-sonnet-4.5/bash/exit_code_127"] != 1 {
		t.Fatalf("model reason map=%+v, want claude bash exit_code_127", modelReasons)
	}
	if modelReasons["glm-5v-turbo/rate_limit/rate_limit_429"] != 1 {
		t.Fatalf("model reason map=%+v, want glm rate limit", modelReasons)
	}

	if len(agg.FailureAnalysis.Samples) != 3 {
		t.Fatalf("samples=%d, want 3", len(agg.FailureAnalysis.Samples))
	}
	if agg.FailureAnalysis.Samples[0].Category == "" || agg.FailureAnalysis.Samples[0].Reason == "" {
		t.Fatalf("sample missing category/reason: %+v", agg.FailureAnalysis.Samples[0])
	}
}

func TestReadToolResultTextDoesNotCreateFailure(t *testing.T) {
	tmpDir := t.TempDir()
	dataDir := filepath.Join(tmpDir, "data")
	projectDir := filepath.Join(dataDir, "projects", "read-project")
	if err := os.MkdirAll(projectDir, 0755); err != nil {
		t.Fatalf("创建测试项目目录失败: %v", err)
	}

	base := time.Date(2026, 6, 10, 9, 0, 0, 0, time.UTC)
	content := toolUseRecordWithInput("/tmp/read-project", "session-read", base, "read-ok", "Read", "claude-sonnet-4.5", false, "", `{"file_path":"README.md"}`) + "\n" +
		toolResultRecord("/tmp/read-project", "session-read", base.Add(time.Second), "read-ok", "This document mentions error handling, failed retries, and permission denied examples.") + "\n"

	if err := os.WriteFile(filepath.Join(projectDir, "session.jsonl"), []byte(content), 0644); err != nil {
		t.Fatalf("写入测试 jsonl 失败: %v", err)
	}

	agg, err := ParseProjectsConcurrentOnceFromDir(TimeFilter{}, dataDir)
	if err != nil {
		t.Fatalf("ParseProjectsConcurrentOnceFromDir failed: %v", err)
	}
	if agg.FailureAnalysis == nil {
		t.Fatal("FailureAnalysis should not be nil")
	}
	if agg.FailureAnalysis.TotalFailures != 0 {
		t.Fatalf("TotalFailures=%d, want 0; failures=%+v", agg.FailureAnalysis.TotalFailures, agg.FailureAnalysis.ByReason)
	}
}

func TestBashReportTextDoesNotCreateFailure(t *testing.T) {
	tmpDir := t.TempDir()
	dataDir := filepath.Join(tmpDir, "data")
	projectDir := filepath.Join(dataDir, "projects", "bash-report-project")
	if err := os.MkdirAll(projectDir, 0755); err != nil {
		t.Fatalf("创建测试项目目录失败: %v", err)
	}

	base := time.Date(2026, 6, 10, 9, 0, 0, 0, time.UTC)
	content := toolUseRecordWithInput("/tmp/bash-report-project", "session-report", base, "bash-report", "Bash", "claude-sonnet-4.5", false, "", `{"command":"python report.py"}`) + "\n" +
		toolResultRecord("/tmp/bash-report-project", "session-report", base.Add(time.Second), "bash-report", "整体: 10篇 成功7 失败3 成本$14.12 error_text coverage report") + "\n"

	if err := os.WriteFile(filepath.Join(projectDir, "session.jsonl"), []byte(content), 0644); err != nil {
		t.Fatalf("写入测试 jsonl 失败: %v", err)
	}

	agg, err := ParseProjectsConcurrentOnceFromDir(TimeFilter{}, dataDir)
	if err != nil {
		t.Fatalf("ParseProjectsConcurrentOnceFromDir failed: %v", err)
	}
	if agg.FailureAnalysis.TotalFailures != 0 {
		t.Fatalf("TotalFailures=%d, want 0; failures=%+v", agg.FailureAnalysis.TotalFailures, agg.FailureAnalysis.ByReason)
	}
}

func TestBashStrongErrorTextStillCreatesFailure(t *testing.T) {
	tmpDir := t.TempDir()
	dataDir := filepath.Join(tmpDir, "data")
	projectDir := filepath.Join(dataDir, "projects", "bash-error-project")
	if err := os.MkdirAll(projectDir, 0755); err != nil {
		t.Fatalf("创建测试项目目录失败: %v", err)
	}

	base := time.Date(2026, 6, 10, 9, 0, 0, 0, time.UTC)
	content := toolUseRecordWithInput("/tmp/bash-error-project", "session-error", base, "bash-error", "Bash", "claude-sonnet-4.5", false, "", `{"command":"node broken.js"}`) + "\n" +
		toolErrorResultRecord("/tmp/bash-error-project", "session-error", base.Add(time.Second), "bash-error", "SyntaxError: Unexpected token ';'") + "\n"

	if err := os.WriteFile(filepath.Join(projectDir, "session.jsonl"), []byte(content), 0644); err != nil {
		t.Fatalf("写入测试 jsonl 失败: %v", err)
	}

	agg, err := ParseProjectsConcurrentOnceFromDir(TimeFilter{}, dataDir)
	if err != nil {
		t.Fatalf("ParseProjectsConcurrentOnceFromDir failed: %v", err)
	}
	if agg.FailureAnalysis.TotalFailures != 1 {
		t.Fatalf("TotalFailures=%d, want 1", agg.FailureAnalysis.TotalFailures)
	}
	reason := agg.FailureAnalysis.ByReason[0]
	if reason.Category != "bash" || reason.Reason != "syntax_error" {
		t.Fatalf("reason=%+v, want bash/syntax_error", reason)
	}
}

func TestBashStrongErrorTextGetsSpecificReasons(t *testing.T) {
	cases := []struct {
		name         string
		content      string
		wantCategory string
		wantReason   string
	}{
		{
			name:         "pytest import",
			content:      "ERROR collecting tests/test_cli.py\nImportError while importing test module",
			wantCategory: "bash",
			wantReason:   "python_import_error",
		},
		{
			name:         "syntax",
			content:      "SyntaxError: Unexpected token ';'",
			wantCategory: "bash",
			wantReason:   "syntax_error",
		},
		{
			name:         "python runtime",
			content:      "Traceback (most recent call last):\n  File '<string>', line 4, in <module>\njson.decoder.JSONDecodeError: Expecting value",
			wantCategory: "python",
			wantReason:   "runtime_error",
		},
		{
			name:         "playwright type error",
			content:      "### Error Error: page._evaluateFunction: TypeError: result is not a function",
			wantCategory: "javascript",
			wantReason:   "type_error",
		},
		{
			name:         "playwright snapshot error",
			content:      "### Error Error: Ref link '4' not found in the current page snapshot. Try capturing new snapshot.",
			wantCategory: "browser",
			wantReason:   "playwright_error",
		},
		{
			name:         "javascript reference",
			content:      "ReferenceError: window is not defined",
			wantCategory: "javascript",
			wantReason:   "reference_error",
		},
		{
			name:         "missing dependency",
			content:      "XlsxConverter threw MissingDependencyException with message: dependencies need to be installed",
			wantCategory: "dependency",
			wantReason:   "missing_dependency",
		},
		{
			name:         "invalid config",
			content:      "Error: some parameters have not been read correctly from paramfile 'paramfile'. OVERRIDE_WARNINGS was not set to a valid number.",
			wantCategory: "config",
			wantReason:   "invalid_config",
		},
		{
			name:         "port in use",
			content:      "error when starting dev server: Error: Port 5173 is already in use",
			wantCategory: "network",
			wantReason:   "port_in_use",
		},
		{
			name:         "cli usage",
			content:      "Error: unknown flag: --list",
			wantCategory: "bash",
			wantReason:   "usage_error",
		},
		{
			name:         "bun test fail",
			content:      "(fail) knowledge base route contracts > uploads a file [70.00ms]",
			wantCategory: "bash",
			wantReason:   "test_failure",
		},
		{
			name:         "network",
			content:      "TLS connect error: unexpected eof while reading",
			wantCategory: "network",
			wantReason:   "network_error",
		},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			classification := classifyToolResult("Bash", AssistantContent{
				Type:    "tool_result",
				IsError: true,
				Content: json.RawMessage(strconv.Quote(tt.content)),
			})
			if !classification.Failed || classification.Suspected {
				t.Fatalf("classification=%+v, want confirmed failure", classification)
			}
			if classification.Category != tt.wantCategory || classification.Reason != tt.wantReason {
				t.Fatalf("classification=%+v, want %s/%s", classification, tt.wantCategory, tt.wantReason)
			}
		})
	}
}

func TestBashEvidenceTextDoesNotCreateFailure(t *testing.T) {
	cases := []struct {
		name    string
		content string
	}{
		{
			name:    "license text",
			content: "# Licensed under the Apache License, Version 2.0 (the 'License');\n# distributed on an AS IS BASIS",
		},
		{
			name:    "git log text",
			content: "commit 4ff00dbb973f22608fdd7985ff4d7f9401323d62\nrefactor: drop dead public helpers and unused entries",
		},
		{
			name:    "npm verbose cache",
			content: "94 silly packumentCache full:https://registry.npmmirror.com/rollup-plugin-babel set size:23678 disposed:false\n95 silly fetch manifest rollup-plugin-server@^0.7.0",
		},
		{
			name:    "file listing with failed in filename",
			content: "-rw-rw-r-- 1 qy113 qy113 60650 Jun 25 gamma_vs_failed.png",
		},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			classification := classifyToolResult("Bash", AssistantContent{
				Type:    "tool_result",
				Content: json.RawMessage(strconv.Quote(tt.content)),
			})
			if classification.Failed {
				t.Fatalf("classification=%+v, want no failure", classification)
			}
		})
	}
}

func TestStructuredSuccessToolTextDoesNotCreateFailure(t *testing.T) {
	cases := []struct {
		name    string
		tool    string
		content string
	}{
		{
			name:    "mcp crawl success markdown mentions error",
			tool:    "mcp__crawl-mcp__crawl_single",
			content: `{"success":true,"markdown":"Compiling /_error page documentation"}`,
		},
		{
			name:    "mcp search success snippet mentions failed",
			tool:    "mcp__crawl-mcp__search_text",
			content: `{'success':true,'results':[{'title':'Hydration error caused by mismatched id'}]}`,
		},
		{
			name:    "task create success",
			tool:    "TaskCreate",
			content: "Task #12 created successfully: 重跑 9 篇失败验证修复",
		},
		{
			name:    "task stop success",
			tool:    "TaskStop",
			content: "Successfully stopped task: abc123",
		},
		{
			name:    "exit plan approved",
			tool:    "ExitPlanMode",
			content: "User has approved your plan. You can now start coding.",
		},
		{
			name:    "agent report mentions issues",
			tool:    "Agent",
			content: "[{'type':'text','text':'I now have all the data needed for a comprehensive audit report with issues.'}]",
		},
		{
			name:    "minimax search success mentions error",
			tool:    "mcp__MiniMax__web_search",
			content: "{'type':'text','text':'{\"organic\":[{\"title\":\"Hydration error caused by mismatched id\"}]}' }",
		},
		{
			name:    "minimax image understanding text",
			tool:    "mcp__MiniMax__understand_image",
			content: "{'type':'text','text':'# 页面检查\\nLoading spinner 已消失，没有错误提示。'}",
		},
		{
			name:    "task output completed",
			tool:    "TaskOutput",
			content: "<retrieval_status>success</retrieval_status><status>completed</status><exit_code>0</exit_code><output>ERROR log text from child process</output>",
		},
		{
			name:    "task output running",
			tool:    "TaskOutput",
			content: "<retrieval_status>not_ready</retrieval_status><status>running</status><output>Agent start</output>",
		},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			classification := classifyToolResult(tt.tool, AssistantContent{
				Type:    "tool_result",
				Content: json.RawMessage(strconv.Quote(tt.content)),
			})
			if classification.Failed {
				t.Fatalf("classification=%+v, want no failure", classification)
			}
		})
	}
}

func TestNonBashToolsGetSpecificFailureReasons(t *testing.T) {
	cases := []struct {
		name         string
		tool         string
		content      string
		wantCategory string
		wantReason   string
	}{
		{
			name:         "agent rate limit",
			tool:         "Agent",
			content:      "API Error: [1302][您的账户已达到速率限制，请您控制请求频率]",
			wantCategory: "rate_limit",
			wantReason:   "rate_limit_429",
		},
		{
			name:         "task output failed",
			tool:         "TaskOutput",
			content:      "<retrieval_status>success</retrieval_status><status>failed</status><exit_code>1</exit_code>",
			wantCategory: "task",
			wantReason:   "task_failed",
		},
		{
			name:         "mcp missing playwright browser",
			tool:         "mcp__crawl-mcp__crawl_single",
			content:      "BrowserType.launch: Executable doesn't exist at /home/user/.cache/ms-playwright/chromium/chrome",
			wantCategory: "dependency",
			wantReason:   "missing_browser",
		},
		{
			name:         "mcp search failed",
			tool:         "mcp__MiniMax__web_search",
			content:      "{'type':'text','text':'Failed to perform search: API Error: upstream unavailable'}",
			wantCategory: "mcp",
			wantReason:   "search_failed",
		},
		{
			name:         "mcp safety filter",
			tool:         "mcp__MiniMax__understand_image",
			content:      "Failed to perform VLM analysis: API Error: 1026-input new_sensitive, input image sensitive",
			wantCategory: "policy",
			wantReason:   "safety_filter",
		},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			classification := classifyToolResult(tt.tool, AssistantContent{
				Type:    "tool_result",
				IsError: true,
				Content: json.RawMessage(strconv.Quote(tt.content)),
			})
			if !classification.Failed || classification.Suspected {
				t.Fatalf("classification=%+v, want confirmed failure", classification)
			}
			if classification.Category != tt.wantCategory || classification.Reason != tt.wantReason {
				t.Fatalf("classification=%+v, want %s/%s", classification, tt.wantCategory, tt.wantReason)
			}
		})
	}
}

func TestFailureSamplesKeepBeyondFirstThirty(t *testing.T) {
	tmpDir := t.TempDir()
	dataDir := filepath.Join(tmpDir, "data")
	projectDir := filepath.Join(dataDir, "projects", "many-failures")
	if err := os.MkdirAll(projectDir, 0755); err != nil {
		t.Fatalf("创建测试项目目录失败: %v", err)
	}

	base := time.Date(2026, 6, 10, 9, 0, 0, 0, time.UTC)
	lines := make([]string, 0, 80)
	for i := 0; i < 40; i++ {
		callID := "bash-fail-" + formatInt(i)
		lines = append(lines,
			toolUseRecordWithInput("/tmp/many-failures", "session-many", base.Add(time.Duration(i*2)*time.Second), callID, "Bash", "claude-sonnet-4.5", false, "", `{"command":"npm test"}`),
			toolErrorResultRecord("/tmp/many-failures", "session-many", base.Add(time.Duration(i*2+1)*time.Second), callID, "Command failed with exit code 1: npm test"),
		)
	}

	if err := os.WriteFile(filepath.Join(projectDir, "session.jsonl"), []byte(strings.Join(lines, "\n")+"\n"), 0644); err != nil {
		t.Fatalf("写入测试 jsonl 失败: %v", err)
	}

	agg, err := ParseProjectsConcurrentOnceFromDir(TimeFilter{}, dataDir)
	if err != nil {
		t.Fatalf("ParseProjectsConcurrentOnceFromDir failed: %v", err)
	}
	if got := len(agg.FailureAnalysis.Samples); got != 40 {
		t.Fatalf("samples=%d, want 40", got)
	}
	report := buildCLIInspectFailuresReport(&DashboardData{
		TimeRange:       TimeRangeInfo{Preset: "all"},
		FailureAnalysis: agg.FailureAnalysis,
	}, cliOptions{Category: "bash", Reason: "exit_code_1", Tool: "Bash", Limit: 5, Samples: 5})
	if report.Summary.MatchedSamples != 40 {
		t.Fatalf("MatchedSamples=%d, want 40", report.Summary.MatchedSamples)
	}
	if len(report.Samples) != 5 {
		t.Fatalf("Samples=%d, want 5", len(report.Samples))
	}
}
