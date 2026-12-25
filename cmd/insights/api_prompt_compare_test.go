package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestBuildPromptCompareReportCountsHumanPrompts(t *testing.T) {
	dir := t.TempDir()
	projectDir := filepath.Join(dir, "projects", "prompt-project")
	if err := os.MkdirAll(projectDir, 0755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	content := `{"type":"user","cwd":"E:/demo","sessionId":"s1","timestamp":"2026-12-25T10:00:00Z","message":{"role":"user","content":[{"type":"text","text":"hello"}]}}` + "\n"
	if err := os.WriteFile(filepath.Join(projectDir, "session.jsonl"), []byte(content), 0644); err != nil {
		t.Fatalf("write: %v", err)
	}
	report := buildPromptCompareReport(Config{Provider: ProviderClaude, DataDir: dir, DataDirExplicit: true}, TimeFilter{}, "all", "")
	if report.Total != 1 {
		t.Fatalf("total=%d, want 1\n%+v", report.Total, report)
	}
	if len(report.Daily) != 1 || report.Daily[0].Total != 1 || report.Daily[0].Counts["claude"] != 1 {
		t.Fatalf("daily=%+v", report.Daily)
	}
	if len(report.Channels) != 1 || report.Channels[0].Provider != "claude" {
		t.Fatalf("channels=%+v", report.Channels)
	}
	if report.LatestCount != 1 || len(report.Insights) == 0 {
		t.Fatalf("report=%+v", report)
	}
}
