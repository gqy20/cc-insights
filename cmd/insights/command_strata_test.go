package main

import (
	"testing"
	"time"
)

func TestBuildCommandStrataFromAggregate(t *testing.T) {
	agg := newProjectAggregate()
	runtime := newProjectAggregate()
	runtime.BashCommandStats["go"] = &BashCommandStat{
		CommandName:   "go",
		SampleCommand: "go test ./...",
	}
	runtime.BashCommandModelStats["anthropic/gpt-5.5\x00go"] = &BashCommandModelStat{
		Model:        "anthropic/gpt-5.5",
		CommandName:  "go",
		CallCount:    12,
		SuccessCount: 9,
		FailureCount: 3,
	}
	agg.DailyProjectRuntime["2026-12-25"] = map[string]*ProjectAggregate{
		`E:\AI\Demo`: runtime,
	}

	strata := buildCommandStrataFromAggregate(agg)
	rows := strata["2026-12-25"]
	if len(rows) != 1 {
		t.Fatalf("strata=%+v, want one row", strata)
	}
	row := rows[0]
	if row.Project != "E:/ai/demo" || row.Model != "anthropic/gpt-5.5" || row.Family != "test" {
		t.Fatalf("row=%+v, want canonical project, raw model and test family", row)
	}
	if row.CallCount != 12 || row.SuccessCount != 9 || row.FailureCount != 3 || row.MissingResultCount != 0 {
		t.Fatalf("counts=%+v", row)
	}
}

func TestCollectCommandStrataUsesCachedStrata(t *testing.T) {
	tf := TimeFilter{}
	cache := &CacheFile{
		Provider: string(ProviderClaude),
		CommandStrata: map[string][]CachedCommandStratum{
			"2026-12-25": {{
				Project:      "E:/ai/demo",
				Model:        "anthropic/claude-sonnet-4-5",
				Family:       "test",
				CallCount:    30,
				SuccessCount: 28,
				FailureCount: 2,
			}},
		},
	}
	sources := []providerCommandCache{{Provider: ProviderClaude, Cache: cache}}
	rows := collectCommandStrata(tf, sources, cliCommandCompareFilter{})
	if len(rows) != 1 {
		t.Fatalf("rows=%+v, want one cached stratum", rows)
	}
	row := rows[0]
	if row.Provider != string(ProviderClaude) || row.Project != "E:/ai/demo" ||
		row.Model != "claude-sonnet-4-5" || row.Family != "test" {
		t.Fatalf("row=%+v, want cross-channel canonical identity", row)
	}
	if row.FailureRate < 6.66 || row.FailureRate > 6.67 || row.LowSample {
		t.Fatalf("row metrics=%+v", row)
	}

	// 模型过滤同时支持 canonical 和原始模型名。
	filtered := collectCommandStrata(tf, sources, cliCommandCompareFilter{Model: "anthropic/claude-sonnet-4-5"})
	if len(filtered) != 1 {
		t.Fatalf("raw model filter rows=%+v, want one", filtered)
	}

	// 日期过滤应排除缓存外的日期。
	start := time.Date(2026, 12, 1, 0, 0, 0, 0, time.Local)
	end := time.Date(2026, 12, 24, 23, 59, 59, 0, time.Local)
	outdated := collectCommandStrata(TimeFilter{Start: &start, End: &end}, sources, cliCommandCompareFilter{})
	if len(outdated) != 0 {
		t.Fatalf("outdated rows=%+v, want none", outdated)
	}
}

func TestCollectCommandStrataFallsBackWithoutStrata(t *testing.T) {
	date := "2026-12-25"
	runtime := &ProjectFileAggregate{
		BashCommandStats: map[string]BashCommandStat{
			"go": {CommandName: "go", SampleCommand: "go test ./..."},
		},
		BashCommandModelStats: map[string]BashCommandModelStat{
			"gpt-5.5\x00go": {Model: "gpt-5.5", CommandName: "go", CallCount: 25, SuccessCount: 23, FailureCount: 2},
		},
	}
	cache := &CacheFile{
		Provider: string(ProviderCodex),
		DailyProjectRuntime: map[string]map[string]ProjectFileAggregate{
			date: {"E:/ai/demo": *runtime},
		},
	}
	sources := []providerCommandCache{{Provider: ProviderCodex, Cache: cache}}
	rows := collectCommandStrata(TimeFilter{}, sources, cliCommandCompareFilter{})
	if len(rows) != 1 || rows[0].CallCount != 25 || rows[0].FailureCount != 2 || rows[0].Family != "test" {
		t.Fatalf("fallback rows=%+v", rows)
	}
}
