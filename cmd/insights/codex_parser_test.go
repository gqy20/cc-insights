package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/klauspost/compress/zstd"
)

func TestParseCodexSessionFileAggregate(t *testing.T) {
	sessionPath := writeCodexSessionFixture(t, t.TempDir())

	agg := newProjectAggregate()
	parseCodexSessionFileAggregate(sessionPath, TimeFilter{}, agg)
	agg.finalize()

	if got := agg.DailyActivity["2026-07-03"]; got != 1 {
		t.Fatalf("DailyActivity = %d, want 1", got)
	}
	if got := agg.DailySessions["2026-07-03"]["sess-codex"]; !got {
		t.Fatalf("DailySessions missing sess-codex: %+v", agg.DailySessions)
	}
	if stat := agg.ProjectStats["/tmp/codex-project"]; stat == nil || stat.MessageCount != 1 {
		t.Fatalf("ProjectStats = %+v, want one assistant message", stat)
	}
	if model := agg.ModelUsage["gpt-5.5"]; model == nil || model.Count != 1 || model.Tokens != 42 {
		t.Fatalf("ModelUsage[gpt-5.5] = %+v, want count=1 tokens=42", model)
	} else if model.InputTokens != 20 || model.CachedInputTokens != 8 || model.OutputTokens != 10 || model.ReasoningOutputTokens != 12 {
		t.Fatalf("ModelUsage token breakdown = %+v, want input=20 cached=8 output=10 reasoning=12", model)
	}
	if agg.CostAnalysis == nil || len(agg.CostAnalysis.ByModel) == 0 {
		t.Fatalf("CostAnalysis missing: %+v", agg.CostAnalysis)
	}
	cost := agg.CostAnalysis.ByModel[0]
	if cost.CostUSD < 0.000723 || cost.CostUSD > 0.000725 {
		t.Fatalf("Codex CostUSD = %.9f, want about 0.000724", cost.CostUSD)
	}
	if cost.InputCostUSD < 0.000059 || cost.InputCostUSD > 0.000061 {
		t.Fatalf("Codex InputCostUSD = %.9f, want uncached input only", cost.InputCostUSD)
	}

	execStat := agg.ToolStats["exec_command"]
	if execStat == nil {
		t.Fatal("missing exec_command tool stat")
	}
	if execStat.CallCount != 3 || execStat.SuccessCount != 1 || execStat.FailureCount != 1 || execStat.MissingResultCount != 1 {
		t.Fatalf("exec_command stat = %+v, want calls=3 success=1 failure=1 missing=1", execStat)
	}
	if patchStat := agg.ToolStats["apply_patch"]; patchStat == nil || patchStat.SuccessCount != 1 {
		t.Fatalf("apply_patch stat = %+v, want success=1", patchStat)
	}
	if searchStat := agg.ToolStats["tool_search"]; searchStat == nil || searchStat.CallCount != 1 || searchStat.SuccessCount != 1 {
		t.Fatalf("tool_search stat = %+v, want 1 call 1 success from tool_search_output", searchStat)
	}
	if cmd := agg.BashCommandStats["go"]; cmd == nil || cmd.CallCount != 1 || cmd.SuccessCount != 1 || cmd.FailureCount != 0 {
		t.Fatalf("go command stat = %+v, want one successful call", cmd)
	}
	if cmd := agg.BashCommandStats["false"]; cmd == nil || cmd.FailureCount != 1 {
		t.Fatalf("false command stat = %+v, want one failed call", cmd)
	}
	if agg.TaskPlanAnalysis == nil || agg.TaskPlanAnalysis.PlanLifecycle.EntryCount != 1 || agg.TaskPlanAnalysis.PlanLifecycle.ExitCount != 1 {
		t.Fatalf("TaskPlanAnalysis lifecycle = %+v, want one codex update_plan entry and task_complete exit", agg.TaskPlanAnalysis)
	}
	if agg.EventAnalysis == nil || agg.EventAnalysis.PlanModeCount != 1 || agg.EventAnalysis.PlanModeExitCount != 1 {
		t.Fatalf("EventAnalysis plan counts = %+v, want one in/out", agg.EventAnalysis)
	}
	if agg.ToolPerformance == nil || agg.ToolPerformance.TurnCount != 1 || agg.ToolPerformance.MaxTurnDurationMs != 12345 {
		t.Fatalf("ToolPerformance turn stats = %+v, want one 12345ms codex task_complete", agg.ToolPerformance)
	}
	if agg.FileAnalysis == nil || agg.FileAnalysis.Totals.TotalEdits != 1 || agg.FileAnalysis.Totals.TotalWrites != 1 {
		t.Fatalf("FileAnalysis totals = %+v, want one edit and one write from patch changes", agg.FileAnalysis)
	}
	if agg.FileAnalysis.DiffTotals.ChangedFiles != 2 || agg.FileAnalysis.DiffTotals.AddedLines != 2 || agg.FileAnalysis.DiffTotals.DeletedLines != 1 {
		t.Fatalf("FileAnalysis diff totals = %+v, want changed=2 added=2 deleted=1", agg.FileAnalysis.DiffTotals)
	}
	if agg.TaskPlanAnalysis.PlanSteps.UpdateEvents != 1 || agg.TaskPlanAnalysis.PlanSteps.TotalSteps != 1 {
		t.Fatalf("PlanSteps = %+v, want one update with one step", agg.TaskPlanAnalysis.PlanSteps)
	}
	if agg.CostAnalysis.Context == nil || agg.CostAnalysis.Context.TokenEvents != 1 || agg.CostAnalysis.Context.ContextCompactions != 2 {
		t.Fatalf("CostAnalysis.Context = %+v, want token event and 2 compactions", agg.CostAnalysis.Context)
	}
}

// Codex 关闭后的 rollout 是单帧 zstd；主解析路径必须透明解压。
func TestParseCodexZstdSessionFile(t *testing.T) {
	plainPath := writeCodexSessionFixture(t, t.TempDir())
	compressedPath := strings.TrimSuffix(plainPath, ".jsonl") + ".jsonl.zst"
	plain, err := os.ReadFile(plainPath)
	if err != nil {
		t.Fatalf("read plain fixture: %v", err)
	}
	enc, err := zstd.NewWriter(nil)
	if err != nil {
		t.Fatalf("zstd writer: %v", err)
	}
	compressed := enc.EncodeAll(plain, nil)
	if err := enc.Close(); err != nil {
		t.Fatalf("zstd close: %v", err)
	}
	if err := os.WriteFile(compressedPath, compressed, 0644); err != nil {
		t.Fatalf("write zstd fixture: %v", err)
	}

	agg := newProjectAggregate()
	parseCodexSessionFileAggregateFull(compressedPath, TimeFilter{}, agg)
	agg.finalize()

	if got := agg.DailyActivity["2026-07-03"]; got != 1 {
		t.Fatalf("DailyActivity = %d, want 1 from compressed rollout", got)
	}
	if stat := agg.ProjectStats["/tmp/codex-project"]; stat == nil || stat.MessageCount != 1 {
		t.Fatalf("ProjectStats = %+v, want one assistant message", stat)
	}
	if stat := agg.ToolStats["exec_command"]; stat == nil || stat.CallCount != 3 {
		t.Fatalf("exec_command stat = %+v, want calls=3", stat)
	}
}

func TestBuildFullCacheCodexProvider(t *testing.T) {
	dataDir := t.TempDir()
	writeCodexSessionFixture(t, dataDir)
	cachePath := filepath.Join(t.TempDir(), "cache.db")

	builder := &CacheBuilder{CachePath: cachePath, DataDir: dataDir, Provider: ProviderCodex}
	if err := builder.BuildFullCache(); err != nil {
		t.Fatalf("BuildFullCache() failed: %v", err)
	}
	cache, err := LoadCacheFile(cachePath)
	if err != nil {
		t.Fatalf("LoadCacheFile() failed: %v", err)
	}
	if cache.Provider != string(ProviderCodex) {
		t.Fatalf("Provider = %q, want %q", cache.Provider, ProviderCodex)
	}
	if cache.TotalMessages != 1 {
		t.Fatalf("TotalMessages = %d, want 1", cache.TotalMessages)
	}
	if stat := cache.ToolStats["exec_command"]; stat == nil || stat.CallCount != 3 {
		t.Fatalf("cache exec_command stat = %+v, want 3 calls", stat)
	}
	var stratum *CachedCommandStratum
	for _, row := range cache.CommandStrata["2026-07-03"] {
		if row.Project == "/tmp/codex-project" && row.Family == "test" {
			stratum = &row
			break
		}
	}
	if stratum == nil || stratum.CallCount != 1 || stratum.FailureCount != 0 {
		t.Fatalf("cache command strata = %+v, want one successful test row", cache.CommandStrata)
	}
	filtered := cache.QueryByTimeRange(
		time.Date(2026, 7, 3, 0, 0, 0, 0, time.Local),
		time.Date(2026, 7, 4, 0, 0, 0, 0, time.Local),
	)
	if filtered.TaskPlanAnalysis == nil || filtered.TaskPlanAnalysis.PlanLifecycle.SessionsWithPlan != 1 {
		t.Fatalf("filtered plan sessions = %+v, want one session preserved through cache snapshot", filtered.TaskPlanAnalysis)
	}
}

func writeCodexSessionFixture(t *testing.T, dataDir string) string {
	t.Helper()
	sessionPath := filepath.Join(dataDir, "sessions", "2026", "07", "03", "rollout-test.jsonl")
	if err := os.MkdirAll(filepath.Dir(sessionPath), 0755); err != nil {
		t.Fatalf("Create sessions dir failed: %v", err)
	}
	content := `{"timestamp":"2026-07-03T10:00:00Z","type":"session_meta","payload":{"id":"sess-codex","timestamp":"2026-07-03T10:00:00Z","cwd":"/tmp/codex-project"}}
{"timestamp":"2026-07-03T10:00:01Z","type":"turn_context","payload":{"cwd":"/tmp/codex-project","model":"gpt-5.5"}}
{"timestamp":"2026-07-03T10:00:02Z","type":"response_item","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"ready"}]}}
{"timestamp":"2026-07-03T10:00:02.500Z","type":"response_item","payload":{"type":"function_call","name":"update_plan","call_id":"call-plan","arguments":"{\"plan\":[{\"step\":\"Inspect\",\"status\":\"in_progress\"}]}"}}
{"timestamp":"2026-07-03T10:00:02.600Z","type":"response_item","payload":{"type":"function_call_output","call_id":"call-plan","output":"ok"}}
{"timestamp":"2026-07-03T10:00:03Z","type":"response_item","payload":{"type":"function_call","name":"exec_command","call_id":"call-success","arguments":"{\"cmd\":\"go test ./...\"}"}}
{"timestamp":"2026-07-03T10:00:04Z","type":"response_item","payload":{"type":"function_call_output","call_id":"call-success","output":"Process exited with code 1"}}
{"timestamp":"2026-07-03T10:00:05Z","type":"event_msg","payload":{"type":"exec_command_end","call_id":"call-success","command":"go test ./...","status":"completed","exit_code":0,"stdout":"ok","stderr":"","duration":2000}}
{"timestamp":"2026-07-03T10:00:06Z","type":"response_item","payload":{"type":"function_call","name":"exec_command","call_id":"call-fail","arguments":"{\"cmd\":\"false\"}"}}
{"timestamp":"2026-07-03T10:00:07Z","type":"event_msg","payload":{"type":"exec_command_end","call_id":"call-fail","command":"false","status":"failed","exit_code":1,"stdout":"","stderr":"boom","duration":100}}
{"timestamp":"2026-07-03T10:00:08Z","type":"response_item","payload":{"type":"function_call","name":"exec_command","call_id":"call-missing","arguments":"{\"cmd\":\"pwd\"}"}}
{"timestamp":"2026-07-03T10:00:09Z","type":"response_item","payload":{"type":"custom_tool_call","name":"apply_patch","call_id":"call-patch","input":"*** Begin Patch"}}
{"timestamp":"2026-07-03T10:00:10Z","type":"event_msg","payload":{"type":"patch_apply_end","call_id":"call-patch","success":true,"status":"success","stdout":"done","stderr":"","changes":{"/tmp/codex-project/main.go":{"type":"update","unified_diff":"@@ -1 +1 @@\n-old\n+new\n"},"/tmp/codex-project/new.go":{"type":"add","content":"package main\n"}}}}
{"timestamp":"2026-07-03T10:00:10.500Z","type":"response_item","payload":{"type":"tool_search_call","call_id":"call-ts","arguments":"{}"}}
{"timestamp":"2026-07-03T10:00:10.600Z","type":"response_item","payload":{"type":"tool_search_output","call_id":"call-ts","status":"completed","tools":[]}}
{"timestamp":"2026-07-03T10:00:11Z","type":"event_msg","payload":{"type":"token_count","info":{"last_token_usage":{"input_tokens":20,"cached_input_tokens":8,"output_tokens":10,"reasoning_output_tokens":12,"total_tokens":42},"total_token_usage":{"total_tokens":999}}}}
{"timestamp":"2026-07-03T10:00:11.500Z","type":"event_msg","payload":{"type":"context_compacted"}}
{"timestamp":"2026-07-03T10:00:11.600Z","type":"compacted","payload":{"message":""}}
{"timestamp":"2026-07-03T10:00:12Z","type":"event_msg","payload":{"type":"task_complete","duration_ms":12345}}
`
	if err := os.WriteFile(sessionPath, []byte(content), 0644); err != nil {
		t.Fatalf("Write session fixture failed: %v", err)
	}
	return sessionPath
}

func writeCodexRawFixture(t *testing.T, dataDir, name, content string) string {
	t.Helper()
	path := filepath.Join(dataDir, "sessions", "2026", "12", "20", name)
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatalf("mkdir failed: %v", err)
	}
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatalf("write failed: %v", err)
	}
	return path
}

func TestCodexTokenCountReplay(t *testing.T) {
	useDailyZone(t, time.UTC)
	const first = `{"timestamp":"2026-12-20T23:59:59Z","type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"total_tokens":100},"last_token_usage":{"input_tokens":8,"cached_input_tokens":5,"output_tokens":2,"total_tokens":10}}}}` + "\n"
	const nextDay = "2026-12-21"
	replay := strings.Replace(first, "2026-12-20T23:59:59Z", nextDay+"T00:00:01Z", 1)
	content := `{"timestamp":"2026-12-20T23:59:58Z","type":"session_meta","payload":{"id":"s","cwd":"/p"}}
{"timestamp":"2026-12-20T23:59:58Z","type":"turn_context","payload":{"model":"m"}}
` + first
	// 跨日重复上报、压缩后只更新上下文大小，以及与上次等量的新请求。
	tail := replay + `{"timestamp":"2026-12-21T00:00:02Z","type":"compacted","payload":{}}
{"timestamp":"2026-12-21T00:00:03Z","type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"total_tokens":100},"last_token_usage":{"total_tokens":7}}}}
` + strings.Replace(replay, ":100", ":110", 1)
	dir := t.TempDir()
	path := writeCodexRawFixture(t, dir, "rollout.jsonl", content)
	builder := CacheBuilder{DataDir: dir, Provider: ProviderCodex, CachePath: filepath.Join(t.TempDir(), "cache.db")}
	if err := builder.BuildFullCache(); err != nil {
		t.Fatal(err)
	}
	header, err := loadCacheHeader(builder.CachePath)
	if err != nil {
		t.Fatal(err)
	}
	header.Version = "4.39"
	if rebuilt, err := builder.buildFullCache(header); err != nil || rebuilt.BuildStats.ParsedFiles != 1 {
		t.Fatalf("Codex must reparse files on upgrade: %v", err)
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.WriteString(tail)
	if closeErr := f.Close(); err != nil || closeErr != nil {
		t.Fatal(err, closeErr)
	}
	if err := builder.BuildFullCache(); err != nil {
		t.Fatal(err)
	}
	cache, err := LoadCacheFile(builder.CachePath)
	if err != nil || len(cache.ProjectFiles) != 1 {
		t.Fatalf("load incremental cache: %v", err)
	}
	var incremental *ProjectAggregate
	for _, file := range cache.ProjectFiles {
		if file.TailState == nil || file.TailState.TokenTotal != 110 {
			t.Fatalf("tail snapshot: %+v", file.TailState)
		}
		incremental = projectFileAggregateToAggregate(file.Aggregate)
	}
	full := newProjectAggregate()
	parseCodexSessionFileAggregate(path, TimeFilter{}, full)
	start := time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC)
	window := newProjectAggregate()
	parseCodexSessionFileAggregate(path, TimeFilter{Start: &start}, window)
	for name, agg := range map[string]*ProjectAggregate{"full": full, "tail": incremental, "window": window} {
		want := 2
		if name == "window" {
			want = 1
		}
		if m := agg.ModelUsage["m"]; m == nil || m.Count != want || m.Tokens != want*10 || m.CachedInputTokens != want*5 {
			t.Errorf("%s: model = %+v", name, m)
		}
		if agg.ContextStats.TokenEvents != want || agg.ContextStats.ContextCompactions != 1 || agg.CostModelStats["m"].RequestCount != want || agg.SessionStatsMap["s"].TotalTokens != want*10 {
			t.Errorf("%s: context = %+v, cost = %+v", name, agg.ContextStats, agg.CostModelStats["m"])
		}
		if agg.DailyModelCounts[nextDay]["m"] != 1 || agg.DailyModelTokens[nextDay]["m"] != 10 ||
			agg.DailyProjectRuntime[nextDay]["/p"].CostProjectStats["/p"].TotalTokens != 10 ||
			agg.DailySessionRuntime[nextDay]["s"].CostSessionStats["s"].RequestCount != 1 {
			t.Errorf("%s: daily usage = %v", name, agg.DailyModelTokens)
		}
	}
}

func TestCodexTokenCountResetAndLegacy(t *testing.T) {
	const event = `{"type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"total_tokens":50},"last_token_usage":{"total_tokens":10}}}}` + "\n"
	legacy := strings.Replace(event, `"total_token_usage":{"total_tokens":50},`, "", 1)
	reset := strings.Replace(event, ":50", ":10", 1)
	other := `{"type":"session_meta","payload":{"id":"other"}}` + "\n"
	content := event + reset + reset + other + reset + legacy + legacy
	agg := newProjectAggregate()
	parseCodexSessionFileAggregate(writeCodexRawFixture(t, t.TempDir(), "reset.jsonl", content), TimeFilter{}, agg)
	if m := agg.ModelUsage["unknown"]; m == nil || m.Count != 5 || m.Tokens != 50 {
		t.Fatalf("usage after reset and session change = %+v", m)
	}
}

func TestParseCodexItemCompletedStructuredResults(t *testing.T) {
	content := `{"timestamp":"2026-12-20T10:00:00Z","type":"session_meta","payload":{"id":"sess-item","timestamp":"2026-12-20T10:00:00Z","cwd":"/tmp/codex-item"}}
{"timestamp":"2026-12-20T10:00:01Z","type":"turn_context","payload":{"cwd":"/tmp/codex-item","model":"gpt-5.5"}}
{"timestamp":"2026-12-20T10:00:02Z","type":"response_item","payload":{"type":"custom_tool_call","name":"exec","call_id":"call-exec-1","input":"text(await tools.exec_command({cmd:\"go test ./...\"}))"}}
{"timestamp":"2026-12-20T10:00:03Z","type":"event_msg","payload":{"type":"item_completed","item":{"type":"CommandExecution","id":"exec-cmd-1","command":["pwsh","-Command","go test ./..."],"parsed_cmd":[{"type":"unknown","cmd":"go test ./..."}],"status":"completed","aggregated_output":"PASS","exit_code":0,"duration":{"secs":2,"nanos":500000000}}}}
{"timestamp":"2026-12-20T10:00:04Z","type":"response_item","payload":{"type":"custom_tool_call_output","call_id":"call-exec-1","output":"wrapper output mentions error and failed"}}
{"timestamp":"2026-12-20T10:00:05Z","type":"response_item","payload":{"type":"custom_tool_call","name":"exec","call_id":"call-exec-2","input":"await tools.exec_command({cmd:\"false\"})"}}
{"timestamp":"2026-12-20T10:00:06Z","type":"event_msg","payload":{"type":"item_completed","item":{"type":"CommandExecution","id":"exec-cmd-2","parsed_cmd":[{"type":"unknown","cmd":"false"}],"status":"failed","aggregated_output":"boom","exit_code":1,"duration":{"secs":1,"nanos":0}}}}
{"timestamp":"2026-12-20T10:00:07Z","type":"event_msg","payload":{"type":"item_completed","item":{"type":"McpToolCall","id":"exec-mcp-1","server":"demo","tool":"echo","arguments":{"x":1},"status":"failed","result":{"content":[{"type":"text","text":"bad"}],"isError":true},"duration":{"secs":0,"nanos":100000000}}}}
{"timestamp":"2026-12-20T10:00:08Z","type":"event_msg","payload":{"type":"item_completed","item":{"type":"FileChange","id":"exec-fc-1","status":"completed","stdout":"Success. Updated the following files:","stderr":"","changes":{"/tmp/codex-item/main.go":{"type":"update","unified_diff":"@@ -1 +1 @@\n-old\n+new\n"}}}}}
{"timestamp":"2026-12-20T10:00:09Z","type":"response_item","payload":{"type":"custom_tool_call_output","call_id":"call-exec-2","output":"wrapper error text ignored"}}
`
	path := writeCodexRawFixture(t, t.TempDir(), "rollout-item.jsonl", content)

	agg := newProjectAggregate()
	parseCodexSessionFileAggregate(path, TimeFilter{}, agg)
	agg.finalize()

	if stat := agg.ToolStats["exec"]; stat != nil {
		t.Fatalf("exec wrapper with structured children should not be counted: %+v", stat)
	}
	exec := agg.ToolStats["exec_command"]
	if exec == nil || exec.CallCount != 2 || exec.SuccessCount != 1 || exec.FailureCount != 1 {
		t.Fatalf("exec_command stat = %+v, want 2 calls / 1 success / 1 failure", exec)
	}
	if mcp := agg.ToolStats["mcp__demo__echo"]; mcp == nil || mcp.CallCount != 1 || mcp.FailureCount != 1 {
		t.Fatalf("mcp__demo__echo stat = %+v, want 1 call / 1 failure", mcp)
	}
	if patch := agg.ToolStats["apply_patch"]; patch == nil || patch.CallCount != 1 || patch.SuccessCount != 1 {
		t.Fatalf("apply_patch stat = %+v, want 1 call / 1 success", patch)
	}
	if agg.FailureAnalysis == nil || agg.FailureAnalysis.TotalFailures != 2 || agg.FailureAnalysis.TotalSuspected != 0 {
		t.Fatalf("FailureAnalysis = %+v, want 2 confirmed / 0 suspected (wrapper outputs ignored)", agg.FailureAnalysis)
	}
	reasons := map[string]int{}
	for _, item := range agg.FailureAnalysis.ByReason {
		reasons[item.Category+"/"+item.Reason] = item.Count
	}
	if reasons["bash/exit_code_1"] != 1 || reasons["mcp/mcp_error"] != 1 {
		t.Fatalf("failure reasons = %+v, want bash/exit_code_1 and mcp/mcp_error", reasons)
	}
	if cmd := agg.BashCommandStats["go"]; cmd == nil || cmd.CallCount != 1 {
		t.Fatalf("BashCommandStats[go] = %+v, want nested go command counted", cmd)
	}
	if agg.FileAnalysis == nil || agg.FileAnalysis.Totals.TotalEdits != 1 {
		t.Fatalf("FileAnalysis = %+v, want one file edit from FileChange item", agg.FileAnalysis)
	}
}

func TestParseCodexItemCompletedAttachesToPendingCalls(t *testing.T) {
	content := `{"timestamp":"2026-12-20T10:00:00Z","type":"session_meta","payload":{"id":"sess-direct","timestamp":"2026-12-20T10:00:00Z","cwd":"/tmp/codex-direct"}}
{"timestamp":"2026-12-20T10:00:01Z","type":"turn_context","payload":{"cwd":"/tmp/codex-direct","model":"gpt-5.5"}}
{"timestamp":"2026-12-20T10:00:02Z","type":"response_item","payload":{"type":"function_call","name":"exec_command","call_id":"call-direct-1","arguments":"{\"cmd\":\"false\"}"}}
{"timestamp":"2026-12-20T10:00:03Z","type":"event_msg","payload":{"type":"item_completed","item":{"type":"CommandExecution","id":"call-direct-1","parsed_cmd":[{"type":"unknown","cmd":"false"}],"status":"failed","aggregated_output":"boom","exit_code":2}}}
{"timestamp":"2026-12-20T10:00:04Z","type":"response_item","payload":{"type":"function_call_output","call_id":"call-direct-1","output":"error text should be ignored"}}
{"timestamp":"2026-12-20T10:00:05Z","type":"response_item","payload":{"type":"custom_tool_call","name":"apply_patch","call_id":"call-ap-1","input":"*** Begin Patch"}}
{"timestamp":"2026-12-20T10:00:06Z","type":"event_msg","payload":{"type":"item_completed","item":{"type":"FileChange","id":"call-ap-1","status":"completed","stdout":"Success.","changes":{"/tmp/codex-direct/a.go":{"type":"update","unified_diff":"@@ -1 +1 @@\n-a\n+b\n"}}}}}
{"timestamp":"2026-12-20T10:00:07Z","type":"response_item","payload":{"type":"custom_tool_call_output","call_id":"call-ap-1","output":"Exit code: 0"}}
`
	path := writeCodexRawFixture(t, t.TempDir(), "rollout-direct.jsonl", content)

	agg := newProjectAggregate()
	parseCodexSessionFileAggregate(path, TimeFilter{}, agg)
	agg.finalize()

	if stat := agg.ToolStats["exec_command"]; stat == nil || stat.CallCount != 1 || stat.FailureCount != 1 {
		t.Fatalf("exec_command stat = %+v, want 1 call / 1 failure (no duplicate)", stat)
	}
	if stat := agg.ToolStats["apply_patch"]; stat == nil || stat.CallCount != 1 || stat.SuccessCount != 1 {
		t.Fatalf("apply_patch stat = %+v, want 1 call / 1 success (no duplicate)", stat)
	}
	if agg.FailureAnalysis == nil || agg.FailureAnalysis.TotalFailures != 1 || agg.FailureAnalysis.TotalSuspected != 0 {
		t.Fatalf("FailureAnalysis = %+v, want 1 confirmed / 0 suspected", agg.FailureAnalysis)
	}
	if reason := agg.FailureAnalysis.ByReason[0]; reason.Category != "bash" || reason.Reason != "exit_code_2" {
		t.Fatalf("failure reason = %+v, want bash/exit_code_2", reason)
	}
}

func TestParseCodexExecWrapperWithoutChildrenFallback(t *testing.T) {
	content := `{"timestamp":"2026-12-20T10:00:00Z","type":"session_meta","payload":{"id":"sess-js","timestamp":"2026-12-20T10:00:00Z","cwd":"/tmp/codex-js"}}
{"timestamp":"2026-12-20T10:00:01Z","type":"turn_context","payload":{"cwd":"/tmp/codex-js","model":"gpt-5.5"}}
{"timestamp":"2026-12-20T10:00:02Z","type":"response_item","payload":{"type":"custom_tool_call","name":"exec","call_id":"call-js-1","input":"text(1+1)"}}
{"timestamp":"2026-12-20T10:00:03Z","type":"response_item","payload":{"type":"custom_tool_call_output","call_id":"call-js-1","output":"Script completed"}}
`
	path := writeCodexRawFixture(t, t.TempDir(), "rollout-js.jsonl", content)

	agg := newProjectAggregate()
	parseCodexSessionFileAggregate(path, TimeFilter{}, agg)
	agg.finalize()

	if stat := agg.ToolStats["exec"]; stat == nil || stat.CallCount != 1 || stat.SuccessCount != 1 {
		t.Fatalf("exec stat = %+v, want fallback 1 call / 1 success for pure JS exec", stat)
	}
}

func TestCodexRGExitAndChain(t *testing.T) {
	agg := newProjectAggregate()
	state := codexSessionState{PendingTools: make(map[string]*codexPendingTool), SessionID: "s", Project: "p"}
	for _, raw := range []string{
		`{"id":"a","command":["pwsh.exe","-Command","rg 'a|b' src"],"exit_code":1,"status":"failed"}`,
		`{"id":"b","command":["rg","bad"],"exit_code":1,"aggregated_output":"permission denied"}`,
		`{"id":"c","command":["rg","bad"],"exit_code":2}`,
		`{"id":"d","command":["bash","-lc","rg x && go test"],"exit_code":1}`,
		`{"id":"e","command":["pwsh","-c","rg x | sort"],"exit_code":1}`,
	} {
		recordCodexItemCommandExecution([]byte(raw), &state, time.Now(), agg)
	}
	st := agg.BashCommandStats["rg"]
	if st == nil || st.CallCount != 5 || st.SuccessCount != 1 || st.FailureCount != 2 || st.UnattributedCount != 2 {
		t.Fatalf("rg: %+v", st)
	}
}
