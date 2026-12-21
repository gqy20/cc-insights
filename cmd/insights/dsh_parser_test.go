package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/klauspost/compress/zstd"
)

// dshFixtureLines 每行一个独立 zstd 帧，与 DSH 落盘格式一致。
var dshFixtureLines = []string{
	`{"type":"session","version":4,"id":"session-dsh-1","createdAt":1783072800000,"cwd":"E:\\dsh-project","isSeeded":false,"delegationDepth":0}`,
	`{"type":"user/message","seq":1,"time":1783072801000,"surfaceOp":"append","data":{"content":[{"type":"text","text":"看一下这个项目"}],"source":{"kind":"user","rpcId":"r1","clientTimeZone":"Asia/Shanghai"},"role":"user","id":"u1"}}`,
	`{"type":"user/message","seq":2,"time":1783072802000,"surfaceOp":"append","data":{"content":[{"type":"text","text":"<system-reminder>injected</system-reminder>"}],"source":{"kind":"time-context"},"role":"user","id":"u2"}}`,
	`{"type":"assistant/message","seq":3,"time":1783072803000,"surfaceOp":"append","data":{"turn":1,"step":1,"message":{"role":"assistant","content":[{"type":"text","text":"好的"}],"source":{"kind":"assistant","provider":"glm","model":"glm-5"}},"usage":{"inputTokens":100,"outputTokens":50,"totalTokens":150}}}`,
	`{"type":"tool/call","seq":4,"time":1783072804000,"surfaceOp":"append","data":{"turn":1,"step":1,"callId":"call-1","name":"bash","arguments":"{\"command\":\"false\"}"}}`,
	`{"type":"tool/result","seq":5,"time":1783072805000,"surfaceOp":"append","data":{"turn":1,"step":1,"message":{"role":"tool","source":{"kind":"tool","callId":"call-1"},"toolCallId":"call-1","content":[{"type":"text","text":"Process exited with code 1"}],"isError":true}}}`,
	`{"type":"tool/call","seq":6,"time":1783072806000,"surfaceOp":"append","data":{"turn":1,"step":1,"callId":"call-2","name":"read","arguments":"not json"}}`,
	`{"type":"user/message","seq":7,"time":1783072807000,"surfaceOp":"append","data":{"content":[{"type":"text","text":"checkpoint"}],"source":{"kind":"compact-checkpoint"}}}`,
	`{"type":"user/message","seq":8,"time":1783072808000,"surfaceOp":"append","data":{"content":[{"type":"text","text":"可以，开始吧"}],"source":{"kind":"user-approval"}}}`,
}

func writeDSHFixture(t *testing.T, dataDir string) string {
	t.Helper()
	dir := filepath.Join(dataDir, "sessions", "--E-dsh-project--", "session-dsh-1")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatalf("mkdir failed: %v", err)
	}
	enc, err := zstd.NewWriter(nil)
	if err != nil {
		t.Fatalf("zstd writer: %v", err)
	}
	var buf bytes.Buffer
	for _, line := range dshFixtureLines {
		buf.Write(enc.EncodeAll([]byte(line+"\n"), nil))
	}
	enc.Close()
	path := filepath.Join(dir, dshSessionFile)
	if err := os.WriteFile(path, buf.Bytes(), 0644); err != nil {
		t.Fatalf("write failed: %v", err)
	}
	return path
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
	if m == nil || m.Tokens != 150 || m.InputTokens != 100 || m.OutputTokens != 50 {
		t.Fatalf("ModelUsage = %+v, want tokens=150 in=100 out=50", m)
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
