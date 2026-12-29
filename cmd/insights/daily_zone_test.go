package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	_ "time/tzdata"
)

func useDailyZone(t *testing.T, zone *time.Location) {
	home := t.TempDir()
	for _, k := range []string{"USERPROFILE", "HOME", "APPDATA", "LOCALAPPDATA"} {
		t.Setenv(k, home)
	}
	old, orig := time.Local, cfg
	t.Cleanup(func() { time.Local, cfg = old, orig })
	time.Local = zone
}

func dailyFixtureAt(t *testing.T, p Provider, base time.Time) string {
	t.Helper()
	dir := t.TempDir()
	var path string
	switch p {
	case ProviderOpenCode:
		return createOpenCodeFixtureDBAt(t, base)
	case ProviderZcode:
		return filepath.Dir(filepath.Dir(filepath.Dir(createZCodeFixtureDBAt(t, base))))
	case ProviderDsh:
		lines := make([]string, len(dshFixtureLines))
		for i, line := range dshFixtureLines {
			lines[i] = strings.ReplaceAll(line, "178307280", fmt.Sprint(base.UnixMilli()/10000))
		}
		writeDSHFile(t, dir, "main", lines)
		return dir
	case ProviderClaude, ProviderQoder:
		path = writeQoderFixture(t, dir)
	case ProviderCodex:
		path = writeCodexSessionFixture(t, dir)
	case ProviderPi:
		path = writePiFixture(t, dir)
	default:
		t.Fatal(p)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	data := strings.ReplaceAll(string(b), "2026-07-03T10:00:", base.UTC().Format("2006-01-02T15:04:"))
	data = strings.ReplaceAll(data, `"input_tokens":0`, `"input_tokens":7`)
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestDailyZoneProviders(t *testing.T) {
	useDailyZone(t, promptZone)
	for _, p := range allMergeProviderList {
		t.Run(string(p), func(t *testing.T) {
			var first dailyDigestRow
			for i, hour := range []int{15, 16, 23, 24} {
				base := time.Date(2026, 7, 3, hour, 30, 0, 0, time.UTC)
				local := base.Local()
				dir := dailyFixtureAt(t, p, base)
				cfg = Config{DataDir: dir, CacheDir: filepath.Join(dir, "cache"), Provider: p, DataDirExplicit: true}
				rows, err := buildDailyDigestRows("demo")
				if err != nil || len(rows) != 1 {
					t.Fatalf("%v rows=%d", err, len(rows))
				}
				d := rows[0]
				if i == 0 {
					first = d
				}
				if d.Date != local.Format(time.DateOnly) || d.TZ != "+08:00" || d.Messages == 0 || d.Hourly[local.Hour()] != d.Messages || d.Tokens == 0 || d.ToolCalls == 0 || d.Messages != first.Messages || d.Tokens != first.Tokens || d.ToolCalls != first.ToolCalls {
					t.Errorf("%s => %s %s messages=%d tokens=%d calls=%d hours=%v", base.Format(time.RFC3339), d.Date, d.TZ, d.Messages, d.Tokens, d.ToolCalls, d.Hourly)
				}
			}
		})
	}
}

func TestDailyZoneSeparateEvents(t *testing.T) {
	useDailyZone(t, promptZone)
	dir := t.TempDir()
	writeCodexRawFixture(t, dir, "rollout-midnight.jsonl", `{"timestamp":"2026-07-03T15:59:59Z","type":"session_meta","payload":{"id":"demo","cwd":"/tmp/demo"}}
{"timestamp":"2026-07-03T15:59:59Z","type":"response_item","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"ok"}]}}
{"timestamp":"2026-07-03T16:00:00Z","type":"response_item","payload":{"type":"function_call","name":"exec_command","call_id":"call","arguments":"{\"cmd\":\"test\"}"}}
{"timestamp":"2026-07-03T16:00:01Z","type":"event_msg","payload":{"type":"token_count","info":{"last_token_usage":{"input_tokens":7,"output_tokens":3,"total_tokens":10}}}}
`)
	cfg = Config{DataDir: dir, CacheDir: filepath.Join(dir, "cache"), Provider: ProviderCodex}
	rows, err := buildDailyDigestRows("demo")
	if err != nil {
		t.Fatal(err)
	}

	if len(rows) != 2 || rows[0].Date != "2026-07-03" || rows[1].Date != "2026-07-04" || rows[0].Hourly[23] != 1 || rows[1].Projects["/tmp/demo"].Tokens != 10 || rows[0].Messages != 1 || rows[0].Tokens != 0 || rows[0].ToolCalls != 0 || rows[1].Messages != 0 || rows[1].ToolCalls != 1 || rows[1].Tokens != 10 {
		t.Fatalf("lost or misplaced events: %+v", rows)
	}
}

func TestDailyZoneCacheAndMerge(t *testing.T) {
	useDailyZone(t, time.UTC)
	dir := dailyFixtureAt(t, ProviderPi, time.Date(2026, 7, 3, 16, 30, 0, 0, time.UTC))
	cfg = Config{Provider: ProviderPi, DataDir: dir, CacheDir: filepath.Join(dir, "cache")}
	old, err := buildDailyDigestRows("demo")
	if err != nil || len(old) != 1 || old[0].Date != "2026-07-03" {
		t.Fatal(old, err)
	}
	time.Local = promptZone
	fresh, err := buildDailyDigestRows("demo")
	if err != nil || len(fresh) != 1 || fresh[0].Date != "2026-07-04" || fresh[0].Hourly[0] != 3 || old[0].Tokens != fresh[0].Tokens {
		t.Fatal(fresh, err)
	}
	path := filepath.Join(dir, "daily.jsonl")
	for _, key := range []string{old[0].DayZone, ""} {
		old[0].DayZone = key
		if err := writeDailyDigestFile(path, old, true); err != nil {
			t.Fatal(err)
		}
		if err := writeDailyDigestFile(path, fresh, false); err == nil {
			t.Fatal("mixed calendars")
		}
		kept, err := readDailyDigestRows(path)
		if err != nil || len(kept) != 1 || kept[0].Date != old[0].Date {
			t.Fatal(kept, err)
		}
	}
	if err := writeDailyDigestFile(path, fresh, true); err != nil {
		t.Fatal(err)
	}
	if err := writeDailyDigestFile(path, fresh, false); err != nil {
		t.Fatal(err)
	}
	got, err := readDailyDigestRows(path)
	if err != nil || len(got) != 1 || got[0].Date != fresh[0].Date {
		t.Fatal(got, err)
	}
}

func TestDailyZoneWindow(t *testing.T) {
	useDailyZone(t, promptZone)
	tf, err := NewTimeFilterCustom("2026-07-04", "2026-07-04")
	if err != nil {
		t.Fatal(err)
	}
	for stamp, want := range map[string]bool{"2026-07-03T15:59:59.999Z": false, "2026-07-03T16:00:00Z": true, "2026-07-03T09:00:00-07:00": true, "2026-07-04T15:59:59.999999999Z": true, "2026-07-04T16:00:00Z": false} {
		ts, ok := parseProjectRecordTimestamp(stamp)
		if !ok || tf.Contains(ts) != want || (ts.Format(time.DateOnly) == "2026-07-04") != want {
			t.Fatal(stamp, ts)
		}
	}
}

func TestDailyZoneHistoricalOffset(t *testing.T) {
	loc, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	useDailyZone(t, loc)
	for _, tc := range []struct {
		month  time.Month
		offset string
		hour   int
	}{{time.January, "-05:00", 18}, {time.July, "-04:00", 19}} {
		dir := dailyFixtureAt(t, ProviderPi, time.Date(2026, tc.month, 3, 23, 30, 0, 0, time.UTC))
		cfg = Config{Provider: ProviderPi, DataDir: dir, CacheDir: filepath.Join(dir, "cache")}
		rows, err := buildDailyDigestRows("demo")
		if err != nil || len(rows) != 1 || rows[0].TZ != tc.offset || rows[0].Hourly[tc.hour] != 3 {
			t.Fatal(rows, err)
		}
	}
	// 秋季回拨时，墙上时钟更早的一次导出实际更晚。
	old := dailyDigestRow{ExportedAt: "2026-11-01T01:50:00-04:00", Messages: 1}
	fresh := dailyDigestRow{ExportedAt: "2026-11-01T01:10:00-05:00", Messages: 2}
	if got := mergeDailyDigestRows([]dailyDigestRow{old}, []dailyDigestRow{fresh}); got[0].Messages != 2 {
		t.Fatal(got)
	}
}
