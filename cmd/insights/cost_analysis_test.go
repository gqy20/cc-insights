package main

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

func TestParseProjectsConcurrentOnce_CostAnalysis(t *testing.T) {
	tmpDir := t.TempDir()
	dataDir := filepath.Join(tmpDir, "data")
	projectDir := filepath.Join(dataDir, "projects", "cost-project")
	if err := os.MkdirAll(projectDir, 0755); err != nil {
		t.Fatalf("创建测试项目目录失败: %v", err)
	}

	base := time.Date(2026, 6, 10, 9, 0, 0, 0, time.UTC)
	content := costAssistantRecord("/tmp/cost-project", "session-a", base, "claude-sonnet-4.5", false, "", 100, 40, 300, 20, 2, 1) + "\n" +
		costAssistantRecord("/tmp/cost-project", "session-a", base.Add(time.Minute), "claude-sonnet-4.5", false, "", 50, 30, 200, 10, 0, 0) + "\n" +
		costAssistantRecord("/tmp/cost-project", "session-b", base.Add(2*time.Minute), "glm-5v-turbo", true, "agent-cost", 80, 25, 40, 5, 1, 0) + "\n" +
		attachmentRecord("/tmp/cost-project", "session-a", base.Add(3*time.Minute), `{"type":"budget_usd","used":0.42,"total":10,"remaining":9.58}`) + "\n"

	if err := os.WriteFile(filepath.Join(projectDir, "session.jsonl"), []byte(content), 0644); err != nil {
		t.Fatalf("写入测试 jsonl 失败: %v", err)
	}

	agg, err := ParseProjectsConcurrentOnceFromDir(TimeFilter{}, dataDir)
	if err != nil {
		t.Fatalf("ParseProjectsConcurrentOnceFromDir failed: %v", err)
	}

	if agg.CostAnalysis == nil {
		t.Fatal("CostAnalysis should not be nil")
	}

	totals := agg.CostAnalysis.Totals
	if totals.RequestCount != 3 {
		t.Fatalf("RequestCount=%d, want 3", totals.RequestCount)
	}
	if totals.InputTokens != 230 || totals.OutputTokens != 95 || totals.CacheReadInputTokens != 540 || totals.CacheCreationInputTokens != 35 {
		t.Fatalf("unexpected totals: %+v", totals)
	}
	if totals.ServerToolUseRequests != 4 {
		t.Fatalf("ServerToolUseRequests=%d, want 4", totals.ServerToolUseRequests)
	}
	if totals.TotalTokens != 900 {
		t.Fatalf("TotalTokens=%d, want 900", totals.TotalTokens)
	}
	if totals.BillableInputTokens != 265 {
		t.Fatalf("BillableInputTokens=%d, want 265", totals.BillableInputTokens)
	}

	if len(agg.CostAnalysis.ByModel) < 2 || agg.CostAnalysis.ByModel[0].Model != "claude-sonnet-4.5" {
		t.Fatalf("ByModel=%+v, want claude-sonnet-4.5 first", agg.CostAnalysis.ByModel)
	}
	if agg.CostAnalysis.ByModel[0].TotalTokens != 750 {
		t.Fatalf("claude total=%d, want 750", agg.CostAnalysis.ByModel[0].TotalTokens)
	}
	if agg.CostAnalysis.ByModel[0].AvgOutputTokens != 35 {
		t.Fatalf("claude avg output=%f, want 35", agg.CostAnalysis.ByModel[0].AvgOutputTokens)
	}
	// Claude 的 input 不含缓存：分母 = input + 缓存读 + 缓存写 = 150+500+30。
	if got := agg.CostAnalysis.ByModel[0].CacheReadRatio; got < 73.5 || got > 73.6 {
		t.Fatalf("claude cache read ratio=%f, want ~73.53", got)
	}
	if got := agg.CostAnalysis.Totals.CacheReadRatio; got < 67.0 || got > 67.1 {
		t.Fatalf("totals cache read ratio=%f, want ~67.08", got)
	}
	if agg.CostAnalysis.Context == nil {
		t.Fatal("Claude ContextStats should be derived from usage")
	}
	if ctx := agg.CostAnalysis.Context; ctx.TokenEvents != 3 || ctx.TotalInputTokens != 230 || ctx.TotalCacheCreationTokens != 35 || ctx.CacheHitRate < 67.0 || ctx.CacheHitRate > 67.1 {
		t.Fatalf("context=%+v, want events=3 input=230 creation=35 hit~67.08", ctx)
	}

	if len(agg.CostAnalysis.BySession) < 2 || agg.CostAnalysis.BySession[0].SessionID != "session-a" {
		t.Fatalf("BySession=%+v, want session-a first", agg.CostAnalysis.BySession)
	}
	if agg.CostAnalysis.BySession[0].Model != "claude-sonnet-4.5" {
		t.Fatalf("session-a model=%q, want claude-sonnet-4.5", agg.CostAnalysis.BySession[0].Model)
	}
	if got := agg.CostAnalysis.BySession[0]; got.CacheReadTokens != 500 || got.CacheCreationTokens != 30 || got.CacheReadRatio < 73.5 || got.CacheReadRatio > 73.6 {
		t.Fatalf("session-a cache=%+v, want read=500 write=30 ratio~73.53", got)
	}
	if len(agg.CostAnalysis.ByProject) == 0 {
		t.Fatal("ByProject should not be empty")
	}
	if got := agg.CostAnalysis.ByProject[0]; got.CacheReadTokens != 540 || got.CacheCreationTokens != 35 || got.CacheReadRatio < 67.0 || got.CacheReadRatio > 67.1 {
		t.Fatalf("project cache=%+v, want read=540 write=35 ratio~67.08", got)
	}

	agents := make(map[string]CostAgentStat)
	for _, item := range agg.CostAnalysis.ByAgent {
		agents[item.AgentID] = item
	}
	if agents["main"].TotalTokens != 750 {
		t.Fatalf("main agent tokens=%d, want 750", agents["main"].TotalTokens)
	}
	if agents["agent-cost"].TotalTokens != 150 || !agents["agent-cost"].IsSidechain {
		t.Fatalf("agent-cost=%+v, want sidechain with 150 tokens", agents["agent-cost"])
	}
	if got := agents["main"]; got.CacheReadTokens != 500 || got.CacheCreationTokens != 30 || got.CacheReadRatio < 73.5 || got.CacheReadRatio > 73.6 {
		t.Fatalf("main agent cache=%+v, want read=500 write=30 ratio~73.53", got)
	}
	if got := agents["agent-cost"]; got.CacheReadTokens != 40 || got.CacheCreationTokens != 5 || got.CacheReadRatio < 31.9 || got.CacheReadRatio > 32.1 {
		t.Fatalf("agent-cost cache=%+v, want read=40 write=5 ratio~32", got)
	}

	if len(agg.CostAnalysis.BudgetTimeline) != 1 {
		t.Fatalf("BudgetTimeline len=%d, want 1", len(agg.CostAnalysis.BudgetTimeline))
	}
	if agg.CostAnalysis.BudgetTimeline[0].Used != 0.42 {
		t.Fatalf("budget used=%f, want 0.42", agg.CostAnalysis.BudgetTimeline[0].Used)
	}
}

func costAssistantRecord(cwd, sessionID string, ts time.Time, model string, isSidechain bool, agentID string, input, output, cacheRead, cacheCreation, webSearch, webFetch int) string {
	sidechain := "false"
	if isSidechain {
		sidechain = "true"
	}
	agentField := ""
	if agentID != "" {
		agentField = `,"agentId":"` + agentID + `"`
	}
	return `{"type":"assistant","cwd":"` + cwd + `","sessionId":"` + sessionID + `","isSidechain":` + sidechain + agentField + `,"timestamp":"` + ts.Format(time.RFC3339Nano) + `","message":{"model":"` + model + `","content":[{"type":"text","text":"ok"}],"usage":{"input_tokens":` +
		strconv.Itoa(input) + `,"output_tokens":` + strconv.Itoa(output) + `,"cache_read_input_tokens":` + strconv.Itoa(cacheRead) + `,"cache_creation_input_tokens":` + strconv.Itoa(cacheCreation) + `,"server_tool_use":{"web_search_requests":` + strconv.Itoa(webSearch) + `,"web_fetch_requests":` + strconv.Itoa(webFetch) + `}}}}`
}

func TestClaudeCacheCreation1hSplit(t *testing.T) {
	agg := newProjectAggregate()
	var msg AssistantMessage
	msg.Model = "glm-5v-turbo"
	msg.Usage.CacheCreationInputTokens = 300
	msg.Usage.CacheCreation.Ephemeral5mInputTokens = 100
	msg.Usage.CacheCreation.Ephemeral1hInputTokens = 200
	recordCostUsageLocked(agg, msg, ProjectRecord{SessionID: "s1"}, "p", 0)
	agg.finalize()

	if len(agg.CostAnalysis.ByModel) != 1 {
		t.Fatalf("ByModel=%+v, want 1 model", agg.CostAnalysis.ByModel)
	}
	stat := agg.CostAnalysis.ByModel[0]
	if stat.CacheCreationTokens != 300 || stat.CacheCreation1hTokens != 200 {
		t.Fatalf("creation=%d 1h=%d, want 300/200", stat.CacheCreationTokens, stat.CacheCreation1hTokens)
	}
}
