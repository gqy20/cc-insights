package main

import (
	"strings"
	"testing"
	"time"
)

func TestSearchNoMatch(t *testing.T) {
	for _, tc := range []struct {
		command, output string
		want            bool
	}{
		{"grep needle README", "", true},
		{"cd repo && rg 'a|b' src", "", true},
		{"pwd; ls; rg 'a;b' README", "/repo\nREADME", true},
		{"git status\ngrep missing README", "On branch main", true},
		{"ls | grep -i needle", "", true},
		{"echo 'x && y'; rg 'a|b' .", "x && y", true},
		{"rg x && go test", "", false},
		{"rg x; false", "", false},
		{"false && rg x", "", false},
		{"swift test | grep failure", "", false},
		{"set -o pipefail; cat a | grep x", "", false},
		{"rg x | head", "", false},
		{"go test; rg x", "FAIL", false},
		{"pwd; rg x", "compiler error: build failed", false},
		{"cd missing && rg x", "no such file or directory", false},
		{"echo ready; grep x file", "ready\ngrep: file: Permission denied", false},
		{"echo ok; rg x", "zsh:1: no matches found: *.txt", false},
		{"echo 'rg x'", "", false},
		{"rg $(false)", "", false},
		{"! rg x", "", false},
		{"grep x || false", "", false},
		{"rg x 2>/dev/null", "", false},
		{"rg 'unterminated", "", false},
		{"rg x", "unexpected output", false},
	} {
		call := pendingToolCall{Tool: "Bash", Input: mustJSONRaw(map[string]string{"command": tc.command})}
		code := 1
		if got := searchNoMatch(call, &code, tc.output); got != tc.want {
			t.Errorf("%q output=%q: got %t", tc.command, tc.output, got)
		}
		code = 2
		if searchNoMatch(call, &code, tc.output) {
			t.Errorf("suppressed exit 2 for %q", tc.command)
		}
	}
}

func TestCodexSearchPreservesShellOperators(t *testing.T) {
	agg := newProjectAggregate()
	state := codexSessionState{SessionID: "s", Project: "p", PendingTools: make(map[string]*codexPendingTool)}
	for _, raw := range []string{
		`{"id":"a","command":["zsh","-lc","pwd; rg x"],"parsed_cmd":[{"cmd":"pwd"},{"cmd":"rg x"}],"aggregated_output":"/repo","exit_code":1}`,
		`{"id":"b","command":["bash","-lc","pwd || rg x"],"parsed_cmd":[{"cmd":"pwd"},{"cmd":"rg x"}],"exit_code":1}`,
		`{"id":"c","command":["bash","-lc","rg x; go test"],"exit_code":1}`,
		`{"id":"d","command":["echo","foo; rg x"],"exit_code":1}`,
	} {
		recordCodexItemCommandExecution([]byte(raw), &state, time.Now(), agg)
	}
	if st := agg.ToolStats["exec_command"]; st == nil || st.SuccessCount != 1 || st.FailureCount != 3 {
		t.Fatalf("tool result: %+v", st)
	}
	// cmd 只拆分 ; 和 &&，不会把 || 后未必执行的 rg 记为独立调用。
	if st := agg.BashCommandStats["rg"]; st == nil || st.CallCount != 2 || st.SuccessCount != 1 || st.UnattributedCount != 1 {
		t.Fatalf("rg attribution: %+v", st)
	}
	recordCodexExecCommandEnd([]byte(`{"call_id":"e","command":"pwd; grep foo src","exit_code":1,"stderr":"error"}`), &state, time.Now(), agg)
	if agg.ToolStats["exec_command"].FailureCount != 4 {
		t.Fatal("stderr was ignored")
	}
	recordCodexItemCommandExecution([]byte(`{"id":"f","parsed_cmd":[{"cmd":"pwd"},{"cmd":"rg x"}],"exit_code":1}`), &state, time.Now(), agg)
	if agg.ToolStats["exec_command"].FailureCount != 5 {
		t.Fatal("missing shell operators must not imply a successful search")
	}
}

func TestResidentProcess(t *testing.T) {
	for _, tc := range []struct {
		cmd  string
		want bool
	}{
		{"export PORT=4173; pnpm preview --host 127.0.0.1", true},
		{"cd web && npm run dev", true},
		{"python3 -m http.server 9000", true},
		{"vite preview", true},
		{"tsc --watch", true},
		{"tail -f app.log", true},
		{"pnpm build", false},
		{"pnpm test --watch=false", false},
		{"echo 'pnpm dev'", false},
		{"pnpm dev & go test", false},
		{"pnpm dev --help", false},
		{"go test && pnpm preview", false},
		{"go test; pnpm preview", false},
		{"pnpm dev; pnpm build", false},
		{"sleep 7200", false},
	} {
		call := pendingToolCall{Tool: "Bash", Input: mustJSONRaw(map[string]string{"command": tc.cmd})}
		if residentProcess(call, 60_000) != tc.want || residentProcess(call, 59_999) {
			t.Errorf("unexpected classification: %q", tc.cmd)
		}
	}
}

func TestResidentPerformanceAcrossCacheAndFilters(t *testing.T) {
	agg := newProjectAggregate()
	state := codexSessionState{SessionID: "s", Project: "p", PendingTools: make(map[string]*codexPendingTool)}
	for _, raw := range []string{
		`{"id":"a","command":["zsh","-lc","export PORT=4173; pnpm preview --host 127.0.0.1"],"duration":{"secs":26945},"exit_code":-1}`,
		`{"id":"b","command":["pnpm","build"],"duration":{"secs":90},"exit_code":0}`,
		`{"id":"c","command":["pnpm","test"],"duration":{"secs":2},"exit_code":0}`,
	} {
		recordCodexItemCommandExecution([]byte(raw), &state, time.Now(), agg)
	}
	merged := newProjectAggregate()
	mergeProjectAggregate(merged, projectFileAggregateToAggregate(aggregateToProjectFileAggregate(agg)))
	merged.finalize()
	p := merged.ToolPerformance
	check := func() {
		t.Helper()
		if p.ResidentCount != 1 || p.ResidentDurationMs != 26945000 || p.TotalPairedCalls != 3 || p.TotalErrors != 1 || p.OverallAvgDuration != 46000 {
			t.Fatalf("performance: %+v", p)
		}
		if len(p.SlowestCalls) != 2 || p.SlowestCalls[0].DurationMs != 90000 {
			t.Fatal(p.SlowestCalls)
		}
		c := p.ByCategory[0]
		if c.TotalDurationMs != 92000 || c.AvgDurationMs != 46000 || c.MaxDurationMs != 90000 || c.MinDurationMs != 2000 || c.ResidentCount != 1 {
			t.Fatal(c)
		}
	}
	check()
	data := &DashboardData{ToolPerformance: p}
	filterPerformance(data, AnalysisFilter{Tool: "exec_command"})
	check()
	report := buildCLIRecommendationReport(data, cliOptions{Limit: 20})
	if !strings.Contains(strings.Join(report.Insights, " "), "常驻进程") {
		t.Fatal(report.Insights)
	}
	filterPerformance(data, AnalysisFilter{Tool: "Read"})
	if p.ResidentCount != 0 || p.OverallAvgDuration != 0 {
		t.Fatal("stale totals after filtering")
	}
}
