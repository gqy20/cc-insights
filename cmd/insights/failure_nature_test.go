package main

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

func TestFailureNature(t *testing.T) {
	for text, want := range map[string]string{
		"ParserError: Missing argument":                  "shell_syntax",
		"rg: src/*.go: os error 123":                     "invalid_glob",
		"bad path (os error 123)":                        "other",
		"unknown option --prefer-online":                 "invalid_argument",
		"ModuleNotFoundError: no module":                 "missing_dependency",
		"error: missing config value GIT_CONFIG_VALUE_0": "environment",
		"Post https://example.test: EOF":                 "network",
		"HTTP 403 rate limit exceeded":                   "rate_limit",
		"access is denied":                               "access",
		"no such file or directory":                      "not_found",
		"deadline exceeded":                              "timeout",
		strings.Repeat("x", 9000) + " FAILED (errors=1)": "test_failure",
		"Would reformat: a.py":                           "lint_failure",
		"build\tpending\t0":                              "expected_status",
		"build\tpending\t0\nlint\tfail\t1":               "other",
		"0 tests failed":                                 "other",
	} {
		c := toolFailureClassification{Failed: true, Reason: "exit_code_1"}
		c.identifyNature(text)
		if c.Nature != want || c.Reason != "exit_code_1" {
			t.Errorf("%.60s: %+v want %s", text, c, want)
		}
	}
}
func TestFailureNatureCacheAndCLI(t *testing.T) {
	a := newProjectAggregate()
	call := pendingToolCall{Tool: "Bash", Model: "m", SessionID: "s"}
	fail := newFailureClassification("command_failed", "bash", "exit_code_1")
	for i := 0; i < maxFailureSamples+1; i++ {
		addToolResultLocked(a, call, fail, "ParserError:", time.Now(), 0, 0)
	}
	call.Model = "other"
	addToolResultLocked(a, call, fail, "unknown flag", time.Now(), 0, 0)
	addToolResultLocked(a, call, toolFailureClassification{}, "unknown flag", time.Now(), 0, 0)
	addToolResultLocked(a, call, newSuspectedFailureClassification("error_text", "bash", "error_text", "regex_text"), "unknown flag", time.Now(), 0, 0)
	path := t.TempDir() + "/cache.db"
	cache := CacheFile{DailyRuntime: map[string]ProjectFileAggregate{"day": aggregateToProjectFileAggregate(a)}}
	if err := cache.Save(path); err != nil {
		t.Fatal(err)
	}
	loaded, err := LoadCacheFile(path)
	if err != nil {
		t.Fatal(err)
	}
	dst := newProjectAggregate()
	mergeProjectAggregate(dst, projectFileAggregateToAggregate(loaded.DailyRuntime["day"]))
	dst.finalize()
	data := &DashboardData{FailureAnalysis: cloneFailureAnalysis(dst.FailureAnalysis)}
	report := buildCLIFailureReport(data, 10)
	if len(report.ByNature) != 2 || report.ByNature[0].Count != maxFailureSamples+1 || report.ByNature[1].Count != 1 || report.TotalFailures != maxFailureSamples+2 {
		t.Fatalf("counts: %+v", report.ByNature)
	}
	for _, format := range []string{"json", "markdown", "table"} {
		var out bytes.Buffer
		if err := outputCLI(report, format, &out); err != nil || !strings.Contains(out.String(), "shell_syntax") {
			t.Fatalf("%s: %v", format, err)
		}
	}
	why := buildCLIInspectFailuresReport(data, cliOptions{Nature: "shell_syntax", Samples: 1, Limit: 1})
	if len(why.Samples) != 1 || why.Samples[0].Nature != "shell_syntax" || matchFailureSample(why.Samples[0], cliInspectFailureFilter{Nature: "network"}) {
		t.Fatal("bad nature filter")
	}
	normalizeFailureAnalysis(data, AnalysisFilter{Model: "other"})
	if got := data.FailureAnalysis.ByNature; len(got) != 1 || got[0].Name != "invalid_argument" || got[0].Count != 1 {
		t.Fatalf("filter: %+v", got)
	}
}
