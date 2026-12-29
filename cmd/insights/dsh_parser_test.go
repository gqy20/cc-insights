package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/klauspost/compress/zstd"
)

// dshFixtureLines 每行一个独立 zstd 帧，与 DSH 落盘格式一致。
var dshFixtureLines = []string{
	`{"type":"session","version":4,"id":"session-dsh-1","createdAt":1783072800000,"cwd":"E:\\dsh-project","isSeeded":false,"delegationDepth":0}`,
	`{"type":"user/message","seq":1,"time":1783072801000,"surfaceOp":"append","data":{"content":[{"type":"text","text":"看一下这个项目"}],"source":{"kind":"user","rpcId":"r1","clientTimeZone":"Asia/Shanghai"},"role":"user","id":"u1"}}`,
	`{"type":"user/message","seq":2,"time":1783072802000,"surfaceOp":"append","data":{"content":[{"type":"text","text":"<system-reminder>injected</system-reminder>"}],"source":{"kind":"time-context"},"role":"user","id":"u2"}}`,
	`{"type":"assistant/message","seq":3,"time":1783072803000,"surfaceOp":"append","data":{"turn":1,"step":1,"message":{"role":"assistant","content":[{"type":"text","text":"好的"}],"source":{"kind":"assistant","provider":"glm","model":"glm-5"}},"usage":{"inputTokens":100,"outputTokens":50,"cacheReadTokens":30,"totalTokens":180}}}`,
	`{"type":"tool/call","seq":4,"time":1783072804000,"surfaceOp":"append","data":{"turn":1,"step":1,"callId":"call-1","name":"bash","arguments":"{\"command\":\"false\"}"}}`,
	`{"type":"tool/result","seq":5,"time":1783072805000,"surfaceOp":"append","data":{"turn":1,"step":1,"message":{"role":"tool","source":{"kind":"tool","callId":"call-1"},"toolCallId":"call-1","content":[{"type":"text","text":"Process exited with code 1"}],"isError":true}}}`,
	`{"type":"tool/call","seq":6,"time":1783072806000,"surfaceOp":"append","data":{"turn":1,"step":1,"callId":"call-2","name":"read","arguments":"not json"}}`,
	`{"type":"user/message","seq":7,"time":1783072807000,"surfaceOp":"append","data":{"content":[{"type":"text","text":"checkpoint"}],"source":{"kind":"compact-checkpoint"}}}`,
	`{"type":"user/message","seq":8,"time":1783072808000,"surfaceOp":"append","data":{"content":[{"type":"text","text":"可以，开始吧"}],"source":{"kind":"user-approval"}}}`,
	`{"type":"session/title","seq":9,"time":1783072808500,"data":{"title":"项目诊断","messageSeqs":[1],"source":{"kind":"fallback"}}}`,
	`{"type":"turn/end","seq":10,"time":1783072809000,"data":{"turn":1,"reason":{"kind":"completed"}}}`,
	`{"type":"assistant/attempt","seq":11,"time":1783072809500,"data":{"turn":1,"step":1,"stream":[{"type":"chunk","time":1783072809500,"chunk":{"type":"finish","reason":{"kind":"error","failure":{"code":"RATE_LIMIT","message":"rate limited"}}}}]}}`,
}

func writeDSHFile(t *testing.T, dataDir, dirName string, lines []string) string {
	t.Helper()
	dir := filepath.Join(dataDir, "sessions", "--E-dsh-project--", dirName)
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatalf("mkdir failed: %v", err)
	}
	enc, err := zstd.NewWriter(nil)
	if err != nil {
		t.Fatalf("zstd writer: %v", err)
	}
	var buf bytes.Buffer
	for _, line := range lines {
		buf.Write(enc.EncodeAll([]byte(line+"\n"), nil))
	}
	enc.Close()
	path := filepath.Join(dir, dshSessionFile)
	if err := os.WriteFile(path, buf.Bytes(), 0644); err != nil {
		t.Fatalf("write failed: %v", err)
	}
	return path
}

func writeDSHFixture(t *testing.T, dataDir string) string {
	t.Helper()
	return writeDSHFile(t, dataDir, "session-dsh-1", dshFixtureLines)
}

func TestParseDSHSessionFileAggregate(t *testing.T) {
	path := writeDSHFixture(t, t.TempDir())

	agg := newProjectAggregate()
	offset, tail := parseDSHSessionFileAggregate(path, TimeFilter{}, agg)
	agg.finalize()

	if offset != 0 || tail != nil {
		t.Fatalf("dsh 不做 tail 增量, got offset=%d tail=%v", offset, tail)
	}
	stat := agg.SessionStatsMap["session-dsh-1"]
	if stat == nil {
		t.Fatalf("session stat missing")
	}
	// 真人 2 条（user + user-approval）；time-context 与 compact-checkpoint 不算。
	if stat.UserMessageCount != 2 || stat.AssistantMessageCount != 1 {
		t.Fatalf("session messages = user %d assistant %d, want 2/1", stat.UserMessageCount, stat.AssistantMessageCount)
	}
	if stat.Project != "E:\\dsh-project" {
		t.Fatalf("project = %q", stat.Project)
	}
	if p := agg.ProjectStats["E:\\dsh-project"]; p == nil || p.MessageCount != 1 {
		t.Fatalf("ProjectStats = %+v, want 1 assistant message", p)
	}
	m := agg.ModelUsage["glm/glm-5"]
	if m == nil || m.Tokens != 180 || m.InputTokens != 100 || m.OutputTokens != 50 || m.CachedInputTokens != 30 {
		t.Fatalf("ModelUsage = %+v, want tokens=180 in=100 out=50 cached=30", m)
	}
	if cost := agg.CostModelStats["glm/glm-5"]; cost == nil || cost.CacheReadTokens != 30 || cost.InputTokens != 100 {
		t.Fatalf("CostModelStats = %+v, want cacheRead=30 input=100", cost)
	}
	bash := agg.ToolStats["Bash"]
	if bash == nil || bash.CallCount != 1 || bash.FailureCount != 1 {
		t.Fatalf("Bash = %+v, want calls=1 failure=1", bash)
	}
	if read := agg.ToolStats["Read"]; read == nil || read.CallCount != 1 {
		t.Fatalf("Read = %+v, want calls=1", read)
	}
	if agg.EventTypes["dsh:tool/call"] != 2 {
		t.Fatalf("EventTypes = %v", agg.EventTypes)
	}
	if stat.Title != "项目诊断" || stat.TitleSource != "ai-title" {
		t.Fatalf("session title = %q/%q, want ai-title from session/title", stat.Title, stat.TitleSource)
	}
	if stat.Outcome != "completed" {
		t.Fatalf("session outcome = %q, want completed from turn/end", stat.Outcome)
	}
	if agg.EventTypes["dsh:model_error:rate_limit"] != 1 {
		t.Fatalf("model error event = %d, want 1 from assistant/attempt", agg.EventTypes["dsh:model_error:rate_limit"])
	}
	agg.finalize()
}

func TestDSHProviderRegistration(t *testing.T) {
	dataDir := t.TempDir()
	writeDSHFixture(t, dataDir)
	os.WriteFile(filepath.Join(dataDir, "sessions", "noise.jsonl.zstd"), []byte("x"), 0644)

	files, err := listLogFileInfos(ProviderDsh, dataDir)
	if err != nil || len(files) != 1 || filepath.Base(files[0].AbsPath) != dshSessionFile {
		t.Fatalf("want only %s, got %+v err=%v", dshSessionFile, files, err)
	}
	if got := resolveProvider(ProviderAuto, dataDir); got != ProviderDsh {
		t.Fatalf("resolveProvider = %q, want dsh", got)
	}
	var p Provider
	if err := p.Set("dsh"); err != nil || p != ProviderDsh {
		t.Fatalf("Provider.Set(dsh) = %v %q", err, p)
	}
	if providerTitle(string(ProviderDsh)) != "DeepSeek Harness" || defaultDataDirForProvider(ProviderDsh) == "" {
		t.Fatalf("provider registration incomplete")
	}
}

func TestParseDSHSubagentSessionMergesIntoParent(t *testing.T) {
	lines := []string{
		`{"type":"session","version":4,"id":"session-dsh-sub","createdAt":1783072800000,"cwd":"E:\\dsh-project","parentSession":"session-dsh-1","origin":"subagent","delegationDepth":1,"isSeeded":false}`,
		`{"type":"assistant/message","seq":1,"time":1783072801000,"data":{"message":{"role":"assistant","content":[{"type":"text","text":"子任务"}],"source":{"kind":"model","provider":"glm","model":"glm-5"}},"usage":{"inputTokens":10,"outputTokens":5,"cacheReadTokens":20,"totalTokens":35}}}`,
		`{"type":"tool/call","seq":2,"time":1783072802000,"data":{"callId":"sub-call-1","name":"bash","arguments":"{\"command\":\"ls\"}"}}`,
		`{"type":"tool/result","seq":3,"time":1783072803000,"data":{"message":{"role":"tool","toolCallId":"sub-call-1","isError":false,"content":[{"type":"text","text":"ok"}]}}}`,
	}
	path := writeDSHFile(t, t.TempDir(), "session-dsh-sub", lines)

	agg := newProjectAggregate()
	parseDSHSessionFileAggregate(path, TimeFilter{}, agg)
	agg.finalize()

	if agg.SessionStatsMap["session-dsh-sub"] != nil {
		t.Fatal("subagent session should merge into parent session")
	}
	parent := agg.SessionStatsMap["session-dsh-1"]
	if parent == nil || parent.AssistantMessageCount != 1 {
		t.Fatalf("parent session = %+v, want merged subagent assistant message", parent)
	}
	agent := agg.AgentStats["subagent"]
	if agent == nil || !agent.IsSidechain || agent.ToolCallCount != 1 {
		t.Fatalf("subagent agent = %+v, want sidechain tool call", agent)
	}
}

func TestDSHSeededHistory(t *testing.T) {
	dir := t.TempDir()
	lines := []string{
		`{"type":"session","id":"child","parentSession":"parent","isSeeded":true,"createdAt":1783072810000}`,
		dshFixtureLines[1], dshFixtureLines[3], dshFixtureLines[4], dshFixtureLines[5],
		`{"type":"session/end-seed","time":1783072806000,"data":{}}`,
		`{"type":"tool/call","time":1783072807000,"data":{"name":"web_fetch","callId":"old","arguments":"{}"}}`,
		dshFixtureLines[8], dshFixtureLines[9], dshFixtureLines[11],
		`{"type":"session/end-seed","time":1783072809900,"data":{"inherited":true}}`,
		`{"type":"turn/end","time":1783072809900,"data":{"reason":{"kind":"forked"}}}`,
		`{"type":"user/message","time":1783072810000,"data":{"source":{"kind":"user"},"content":[{"type":"text","text":"检查新分支"}]}}`,
		`{"type":"assistant/message","time":1783072810001,"data":{"message":{"source":{"model":"local"}},"usage":{"totalTokens":42}}}`,
		`{"type":"session/end-seed","time":1783072810002,"data":{}}`,
		`{"type":"tool/call","time":1783072810003,"data":{"name":"web_fetch","callId":"call-1","arguments":"{}"}}`,
	}
	path := writeDSHFile(t, dir, "child", lines)
	agg := newProjectAggregate()
	parseDSHSessionFileAggregate(path, TimeFilter{}, agg)
	agg.finalize()
	stat := agg.SessionStatsMap["parent"]
	if stat == nil || stat.UserMessageCount != 1 || stat.AssistantMessageCount != 1 || stat.Title != "" || stat.Outcome == "forked" || stat.StartedAt != time.UnixMilli(1783072810000).Format(time.RFC3339) {
		t.Errorf("parent stats: %+v", stat)
	}
	if len(agg.ModelUsage) != 1 || agg.ModelUsage["local"] == nil || agg.ModelUsage["local"].Tokens != 42 {
		t.Errorf("usage: %+v", agg.ModelUsage)
	}
	if agg.EventTypes["dsh:tool/call"] != 1 || agg.EventTypes["dsh:turn/end"] != 0 || agg.EventTypes["dsh:assistant/attempt"] != 0 || agg.ToolStats["Bash"] != nil {
		t.Errorf("events: %v", agg.EventTypes)
	}
	msgs, err := collectDSHHumanMessages(dir, TimeFilter{})
	if err != nil || len(msgs) != 1 || msgs[0].Text != "检查新分支" || !msgs[0].Subagent || msgs[0].Context != "" {
		t.Errorf("messages: %+v, err=%v", msgs, err)
	}
	events, err := scanBrowserLog(ProviderDsh, path)
	if err != nil || len(events) != 1 || events[0].At.UnixMilli() != 1783072810003 {
		t.Errorf("browser events: %+v, err=%v", events, err)
	}
}

func TestDSHSeedBoundary(t *testing.T) {
	for _, tc := range []struct {
		name, header, boundary string
	}{
		{"marker", `{"type":"session","isSeeded":true}`, `{"type":"session/end-seed","data":{"inherited":true}}`},
		{"creation time", `{"type":"session","isSeeded":true,"createdAt":1783072803000}`, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			lines := []string{tc.header, dshFixtureLines[1], `{"type":"session/end-seed","data":{}}`, dshFixtureLines[2], tc.boundary, dshFixtureLines[3]}
			agg := newProjectAggregate()
			parseDSHSessionFileAggregate(writeDSHFile(t, t.TempDir(), "child", lines), TimeFilter{}, agg)
			if agg.EventTypes["dsh:user/message"] != 0 || agg.EventTypes["dsh:assistant/message"] != 1 {
				t.Fatal(agg.EventTypes)
			}
		})
	}
}

func TestDSHSeedCacheUpgrade(t *testing.T) {
	dir := t.TempDir()
	writeDSHFixture(t, dir)
	builder := CacheBuilder{DataDir: dir, Provider: ProviderDsh, CachePath: filepath.Join(t.TempDir(), "cache.db")}
	cache, err := builder.buildFullCache(nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, version := range []string{"4.37", "4.38", "4.39", "4.40", "4.41", CacheVersion} {
		cache.Version = version
		cache, err = builder.buildFullCache(cache)
		if err != nil {
			t.Fatal(err)
		}
		if (cache.BuildStats.ReusedFiles == 1) != (version == CacheVersion) {
			t.Fatalf("DSH upgrade from %s: %+v", version, cache.BuildStats)
		}
	}
}

func TestDSHDispatch(t *testing.T) {
	start := `{"type":"tool/ptc-dispatch-start","time":1783072804000,"data":{"rootCallId":"r","subCallId":"s","name":"pwsh","arguments":{"command":"Remove-Item Env:GIT_CONFIG_COUNT -ErrorAction SilentlyContinue; pnpm test"}}}`
	end := `{"type":"tool/ptc-dispatch","time":1783072805000,"data":{"subCallId":"s","isError":true,"error":{"code":"command_failed"}}}`
	lines := []string{dshFixtureLines[0], dshFixtureLines[3], start, start, end, end,
		`{"type":"tool/ptc-dispatch-start","time":1783072806000,"data":{"subCallId":"m","name":"pwsh","arguments":{"command":"git status"}}}`,
		`{"type":"tool/ptc-dispatch","time":1783072807000,"data":{"subCallId":"a","name":"pwsh","arguments":{"command":"rg needle"},"meta":{"exitCode":1}}}`,
		`{"type":"tool/ptc-dispatch","time":1783072808000,"data":{"subCallId":"b","name":"pwsh","arguments":{"command":"rg missing"},"exitCode":2}}`}
	path := writeDSHFile(t, t.TempDir(), "nested", lines)
	agg := newProjectAggregate()
	parseDSHSessionFileAggregate(path, TimeFilter{}, agg)
	agg.finalize()
	stats := agg.BashCommandStats
	if len(stats) != 3 || stats["pnpm"] == nil || stats["git"] == nil || stats["rg"] == nil {
		t.Fatalf("commands: %v", stats)
	}
	if st := stats["pnpm"]; st.CallCount != 1 || st.FailureCount != 1 {
		t.Errorf("pnpm: %+v", st)
	}
	if st := stats["git"]; st.MissingResultCount != 1 {
		t.Errorf("git: %+v", st)
	}
	if st := stats["rg"]; st.SuccessCount != 1 || st.FailureCount != 1 {
		t.Errorf("rg: %+v", st)
	}
}
