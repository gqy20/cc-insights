package main

import (
	"database/sql"
	"fmt"
	"testing"
	"time"
)

func TestPiCommandStatsReceiveFailure(t *testing.T) {
	path := writePiFixture(t, t.TempDir())
	agg := newProjectAggregate()
	parsePiSessionFileAggregateFull(path, TimeFilter{}, agg)
	agg.finalize()

	if stat := agg.BashCommandStats["ls"]; stat == nil || stat.CallCount != 1 || stat.SuccessCount != 1 {
		t.Fatalf("ls command stats=%+v, want call=1 success=1", stat)
	}
	if stat := agg.BashCommandStats["false"]; stat == nil || stat.CallCount != 1 || stat.FailureCount != 1 {
		t.Fatalf("false command stats=%+v, want call=1 failure=1", stat)
	}
	if stat := agg.BashCommandModelStats["glm/glm-5v-turbo\x00false"]; stat == nil || stat.FailureCount != 1 {
		t.Fatalf("model command stats=%+v, want failure=1", stat)
	}
}

func TestDSHTopLevelErrorCountsAsFailure(t *testing.T) {
	ts := time.Date(2026, 7, 3, 10, 0, 0, 0, time.UTC).UnixMilli()
	lines := []string{
		`{"type":"session","version":4,"id":"session-dsh-error","createdAt":1783072800000,"cwd":"E:\\dsh-project"}`,
		fmt.Sprintf(`{"type":"tool/call","seq":1,"time":%d,"data":{"turn":1,"step":1,"callId":"call-edit","name":"edit","arguments":"{\"file_path\":\"E:\\\\dsh-project\\\\a.go\"}"}}`, ts),
		fmt.Sprintf(`{"type":"tool/result","seq":2,"time":%d,"data":{"turn":1,"step":1,"error":{"name":"FsError","code":"FS_PATCH_MISMATCH"},"message":{"role":"tool","toolCallId":"call-edit","isError":false,"content":[{"type":"text","text":""}]}}}`, ts+1000),
	}
	path := writeDSHFile(t, t.TempDir(), "session-dsh-error", lines)
	agg := newProjectAggregate()
	parseDSHSessionFileAggregate(path, TimeFilter{}, agg)
	agg.finalize()

	if stat := agg.ToolStats["Edit"]; stat == nil || stat.CallCount != 1 || stat.FailureCount != 1 {
		t.Fatalf("Edit tool stats=%+v, want call=1 failure=1", stat)
	}
	found := false
	for _, stat := range agg.FailureAnalysis.ByReason {
		if stat.Category == "edit" && stat.Reason == "fs_patch_mismatch" {
			found = true
		}
	}
	if !found {
		t.Fatalf("FailureAnalysis=%+v, want edit/fs_patch_mismatch", agg.FailureAnalysis.ByReason)
	}
}

func TestDSHPwshCountsAsBashCommand(t *testing.T) {
	ts := time.Date(2026, 7, 3, 10, 0, 0, 0, time.UTC).UnixMilli()
	lines := []string{
		`{"type":"session","version":4,"id":"session-dsh-pwsh","createdAt":1783072800000,"cwd":"E:\\dsh-project"}`,
		fmt.Sprintf(`{"type":"tool/call","seq":1,"time":%d,"data":{"turn":1,"step":1,"callId":"call-pwsh","name":"pwsh","arguments":"{\"command\":\"git status --short; Write-Output ok\"}"}}`, ts),
		fmt.Sprintf(`{"type":"tool/result","seq":2,"time":%d,"data":{"turn":1,"step":1,"message":{"role":"tool","toolCallId":"call-pwsh","isError":true,"content":[{"type":"text","text":"workspace grant failed"}]}}}`, ts+1000),
	}
	path := writeDSHFile(t, t.TempDir(), "session-dsh-pwsh", lines)
	agg := newProjectAggregate()
	parseDSHSessionFileAggregate(path, TimeFilter{}, agg)
	agg.finalize()

	if stat := agg.ToolStats["Bash"]; stat == nil || stat.CallCount != 1 || stat.FailureCount != 1 {
		t.Fatalf("Bash tool stats=%+v, want call=1 failure=1", stat)
	}
	if stat := agg.BashCommandStats["git"]; stat == nil || stat.CallCount != 1 || stat.FailureCount != 0 || stat.UnattributedCount != 1 {
		t.Fatalf("git command stats=%+v, want call=1 unattributed=1", stat)
	}
}

func TestOpenCodeCompletedBashMetadataExitCountsAsFailure(t *testing.T) {
	dataDir := createOpenCodeFixtureDB(t)
	dbPath := openCodeDBPathForDataDir(dataDir)
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("open opencode db: %v", err)
	}
	defer db.Close()
	start := time.Date(2026, 6, 15, 10, 20, 0, 0, time.Local).UnixMilli()
	_, err = db.Exec(`insert into part (id, message_id, session_id, time_created, data) values
('p-oc6', 'm-a1', 'ses-oc1', ?, ?)`, start,
		fmt.Sprintf(`{"type":"tool","callID":"call-oc-exit","tool":"bash","state":{"status":"completed","input":{"command":"go build ./..."},"output":"","metadata":{"exit":1},"time":{"start":%d,"end":%d}}}`, start, start+1000))
	if err != nil {
		t.Fatalf("insert opencode part: %v", err)
	}

	agg := newProjectAggregate()
	if err := parseOpenCodeDBAggregate(dbPath, TimeFilter{}, agg); err != nil {
		t.Fatalf("parse opencode db: %v", err)
	}
	agg.finalize()
	if stat := agg.ToolStats["Bash"]; stat == nil || stat.CallCount != 2 || stat.FailureCount != 1 {
		t.Fatalf("Bash stats=%+v, want call=2 failure=1", stat)
	}
	if stat := agg.BashCommandStats["go"]; stat == nil || stat.CallCount != 1 || stat.FailureCount != 1 {
		t.Fatalf("go command stats=%+v, want call=1 failure=1", stat)
	}
}

func TestZCodeCompletedNonZeroExitCountsAsFailure(t *testing.T) {
	dbPath := createZCodeFixtureDB(t)
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("open zcode db: %v", err)
	}
	defer db.Close()
	start := time.Date(2026, 6, 15, 10, 30, 0, 0, time.Local).UnixMilli()
	_, err = db.Exec(`insert into part (id, message_id, session_id, time_created, time_updated, data) values
('p-z6', 'msg-a1', 'sess-z1', ?, ?, ?)`, start, start+1000,
		fmt.Sprintf(`{"type":"tool","callID":"call-z6","tool":"Bash","state":{"status":"completed","input":{"command":"cargo check"},"output":"","time":{"start":%d,"end":%d}}}`, start, start+1000))
	if err != nil {
		t.Fatalf("insert zcode part: %v", err)
	}
	_, err = db.Exec(`insert into tool_usage (id, session_id, tool_call_id, tool_name, status, error_type, exit_code, destructive) values
('tu-z6', 'sess-z1', 'call-z6', 'Bash', 'completed', null, 2, 0)`)
	if err != nil {
		t.Fatalf("insert zcode tool_usage: %v", err)
	}

	agg := newProjectAggregate()
	if err := parseZCodeDBAggregate(dbPath, TimeFilter{}, agg); err != nil {
		t.Fatalf("parse zcode db: %v", err)
	}
	agg.finalize()
	if stat := agg.BashCommandStats["cargo"]; stat == nil || stat.CallCount != 1 || stat.FailureCount != 1 {
		t.Fatalf("cargo command stats=%+v, want call=1 failure=1", stat)
	}
}
