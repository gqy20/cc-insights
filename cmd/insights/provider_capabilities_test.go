package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestProviderCapabilitiesMatrix(t *testing.T) {
	cases := map[string]struct {
		cacheRead  bool
		cacheWrite bool
	}{
		string(ProviderClaude):   {true, true},
		string(ProviderCodex):    {true, false},
		string(ProviderOpenCode): {true, true},
		string(ProviderPi):       {true, true},
		string(ProviderZcode):    {true, true},
		string(ProviderQoder):    {false, false},
		string(ProviderDsh):      {true, false},
	}
	for provider, want := range cases {
		cap := providerCapabilitiesFor(provider)
		if cap.CacheRead != want.cacheRead || cap.CacheWrite != want.cacheWrite {
			t.Errorf("%s capabilities cacheRead=%v cacheWrite=%v, want %v/%v", provider, cap.CacheRead, cap.CacheWrite, want.cacheRead, want.cacheWrite)
		}
		if want.cacheWrite == false && cap.CacheNote == "" {
			t.Errorf("%s should explain missing cache write/read field", provider)
		}
	}
	if got := providerCapabilitiesFor(string(ProviderAll)).CacheWrite; got {
		t.Fatal("all merged view should not imply complete cache write coverage")
	}
	if got := providerCapabilitiesFor(string(ProviderDsh)).FailureNote; got == "" {
		t.Fatalf("DSH failure note=%q, want command exit-code caveat", got)
	}
}

func TestCLICostReportShowsMissingCacheWrite(t *testing.T) {
	data := &DashboardData{
		Provider:  string(ProviderDsh),
		TimeRange: TimeRangeInfo{Preset: "all"},
		CostAnalysis: &CostAnalysisData{
			Totals: TokenUsageBreakdown{
				TotalTokens:              1000,
				InputTokens:              100,
				OutputTokens:             200,
				CacheReadInputTokens:     700,
				CacheCreationInputTokens: 0,
				CacheReadRatio:           87.5,
				RequestCount:             10,
			},
			ByModel: []CostModelStat{{Model: "deepseek", TotalTokens: 1000, InputTokens: 100, OutputTokens: 200, CacheReadTokens: 700, RequestCount: 10}},
		},
	}
	report := buildCLICostReport(data, 5)
	if report.Capabilities == nil || report.Capabilities.CacheWrite {
		t.Fatalf("capabilities=%+v, want cache_write=false", report.Capabilities)
	}
	if !strings.Contains(strings.Join(report.Insights, "\n"), "缓存口径") {
		t.Fatalf("insights=%v, want cache capability note", report.Insights)
	}

	var buf bytes.Buffer
	if err := outputCLI(report, "table", &buf); err != nil {
		t.Fatalf("table output: %v", err)
	}
	if !strings.Contains(buf.String(), "缓存写入: —") {
		t.Fatalf("table output missing cache write placeholder:\n%s", buf.String())
	}
	buf.Reset()
	if err := outputCLI(report, "markdown", &buf); err != nil {
		t.Fatalf("markdown output: %v", err)
	}
	if !strings.Contains(buf.String(), "- 缓存写入: —") {
		t.Fatalf("markdown output missing cache write placeholder:\n%s", buf.String())
	}
}
