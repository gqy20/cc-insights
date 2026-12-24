package main

import (
	"os"
	"path/filepath"
	"testing"
)

// api-request-blob 行不带时间戳：应归入上一条带时间戳行的日期，
// 且在时间过滤下也不丢失（否则 tok 的按天重建会把它丢掉）。
func TestParseAPIRequestBlobAttribution(t *testing.T) {
	tmpDir := t.TempDir()
	projDir := filepath.Join(tmpDir, "projects", "p")
	os.MkdirAll(projDir, 0755)
	content := `{"type":"assistant","message":{"role":"assistant","model":"m","content":[{"type":"text","text":"ok"}],"usage":{"input_tokens":5,"output_tokens":1}},"timestamp":"2026-01-03T10:00:00Z","cwd":"/p","sessionId":"s1"}` + "\n" +
		`{"type":"api-request-blob","sessionId":"s1","hash":"h1","message":{"role":"user","content":[{"type":"text","text":"big prompt"}]}}` + "\n" +
		`{"type":"user","message":{"role":"user","content":"hi"},"timestamp":"2026-01-03T10:01:00Z","cwd":"/p","sessionId":"s1"}` + "\n"
	os.WriteFile(filepath.Join(projDir, "s1.jsonl"), []byte(content), 0644)

	orig := cfg.DataDir
	cfg.DataDir = tmpDir
	defer func() { cfg.DataDir = orig }()

	agg := newProjectAggregate()
	parseProjectFileAggregate(filepath.Join(projDir, "s1.jsonl"), TimeFilter{}, agg)

	stats := ensureContextStats(agg)
	if stats.APIRequests != 1 {
		t.Fatalf("file-level APIRequests = %d, want 1", stats.APIRequests)
	}
	if stats.MaxAPIRequestChars == 0 || stats.TotalAPIRequestChars != int64(stats.MaxAPIRequestChars) {
		t.Fatalf("chars = total %d max %d", stats.TotalAPIRequestChars, stats.MaxAPIRequestChars)
	}

	// 按天快照：blob 应归入 2026-01-03（上一条带时间戳行的日期）。
	daily := ensureDailyRuntimeAggregate(agg, "2026-01-03")
	if d := ensureContextStats(daily); d.APIRequests != 1 {
		t.Fatalf("daily APIRequests = %d, want 1", d.APIRequests)
	}

	// 带时间过滤（覆盖 2026-01-03）时同样不丢。
	agg2 := newProjectAggregate()
	tf, _ := NewTimeFilterCustom("2026-01-03", "2026-01-03")
	parseProjectFileAggregate(filepath.Join(projDir, "s1.jsonl"), tf, agg2)
	if d := ensureContextStats(ensureDailyRuntimeAggregate(agg2, "2026-01-03")); d.APIRequests != 1 {
		t.Fatalf("filtered daily APIRequests = %d, want 1", d.APIRequests)
	}
}
