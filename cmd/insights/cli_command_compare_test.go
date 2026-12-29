package main

import (
	"bytes"
	"encoding/json"
	"math"
	"strings"
	"testing"
	"time"
)

func TestCanonicalCommandModel(t *testing.T) {
	cases := map[string]string{
		"anthropic/claude-sonnet-4-5":             "claude-sonnet-4-5",
		"openrouter/openai/gpt-5.4":               "gpt-5.4",
		"claude-sonnet-4-5":                       "claude-sonnet-4-5",
		"glm/glm-5v-turbo":                        "glm-5v-turbo",
		"GLM-5.4":                                 "glm-5.4",
		"magpie/opencode-go/deepseek-v4.1-flash":  "deepseek-v4.1-flash",
		"  ":                                      "unknown",
		"model-without-prefix-but/inside-slashes": "inside-slashes",
	}
	for input, want := range cases {
		if got := canonicalCommandModel(input); got != want {
			t.Errorf("canonicalCommandModel(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestCanonicalProjectPath(t *testing.T) {
	cases := map[string]string{
		`E:\AI\Demo\`:          "E:/ai/demo",
		`e:/ai/demo`:           "E:/ai/demo",
		`/mnt/e/ai/demo/`:      "E:/ai/demo",
		`/e/ai/demo/`:          "E:/ai/demo",
		`/home/user/repo/`:     "/home/user/repo",
		`/`:                    "/",
		`C:\`:                  "C:/",
		`E:/ai//demo`:          "E:/ai/demo",
		`\\SERVER\Share\Repo\`: "//server/share/repo",
	}
	for input, want := range cases {
		if got := canonicalProjectPath(input); got != want {
			t.Errorf("canonicalProjectPath(%q) = %q, want %q", input, got, want)
		}
	}
	if got := canonicalProjectPath(""); got != "Unknown" {
		t.Errorf("canonicalProjectPath(empty) = %q, want Unknown", got)
	}
}

func TestWilsonFailureRateCI(t *testing.T) {
	low, high := wilsonFailureRateCI(3, 12)
	if low >= 25 || high <= 25 {
		t.Fatalf("CI for 3/12 = [%.2f, %.2f], want around 25%%", low, high)
	}
	if math.Abs(low-8.9) > 1.5 || math.Abs(high-53.2) > 1.5 {
		t.Fatalf("CI for 3/12 = [%.2f, %.2f], want ~[8.9, 53.2]", low, high)
	}
	if low, high := wilsonFailureRateCI(0, 0); low != 0 || high != 0 {
		t.Fatalf("CI for 0/0 = [%.2f, %.2f], want [0, 0]", low, high)
	}
	if low, high := wilsonFailureRateCI(0, 20); low != 0 || high <= 0 || high > 100 {
		t.Fatalf("CI for 0/20 = [%.2f, %.2f], want 0..~16.8", low, high)
	}
	if low, high := wilsonFailureRateCI(20, 20); low >= 100 || high != 100 {
		t.Fatalf("CI for 20/20 = [%.2f, %.2f], want ~83.2..100", low, high)
	}
}

func TestCollectCommandStrataAcrossProviders(t *testing.T) {
	dateIn := "2026-12-24"
	dateOut := "2026-11-01"
	claudeSnap := ProjectFileAggregate{
		BashCommandStats: map[string]BashCommandStat{
			"go":  {CommandName: "go", SampleCommand: "go test ./..."},
			"git": {CommandName: "git", SampleCommand: "git status"},
		},
		BashCommandModelStats: map[string]BashCommandModelStat{
			"claude-sonnet-4-5\x00go":  {Model: "claude-sonnet-4-5", CommandName: "go", CallCount: 12, SuccessCount: 9, FailureCount: 3, MissingResultCount: 1},
			"claude-sonnet-4-5\x00git": {Model: "claude-sonnet-4-5", CommandName: "git", CallCount: 5, SuccessCount: 4, FailureCount: 1},
		},
	}
	codexSnap := ProjectFileAggregate{
		BashCommandStats: map[string]BashCommandStat{
			"go": {CommandName: "go", SampleCommand: "go test ./..."},
		},
		BashCommandModelStats: map[string]BashCommandModelStat{
			"anthropic/claude-sonnet-4-5\x00go": {Model: "anthropic/claude-sonnet-4-5", CommandName: "go", CallCount: 25, SuccessCount: 23, FailureCount: 2},
		},
	}
	claudeCache := &CacheFile{
		Version:  CacheVersion,
		DayZone:  dailyZoneKey(),
		Provider: string(ProviderClaude),
		DailyProjectRuntime: map[string]map[string]ProjectFileAggregate{
			dateIn:  {`E:\AI\Demo\`: claudeSnap},
			dateOut: {`E:\AI\Demo\`: {BashCommandModelStats: map[string]BashCommandModelStat{"claude-sonnet-4-5\x00go": {Model: "claude-sonnet-4-5", CommandName: "go", CallCount: 100, FailureCount: 100}}}},
		},
	}
	codexCache := &CacheFile{
		Version:  CacheVersion,
		DayZone:  dailyZoneKey(),
		Provider: string(ProviderCodex),
		DailyProjectRuntime: map[string]map[string]ProjectFileAggregate{
			dateIn: {`e:/ai/demo/`: codexSnap},
		},
	}
	sources := []providerCommandCache{
		{Provider: ProviderCodex, Cache: codexCache},
		{Provider: ProviderClaude, Cache: claudeCache},
	}
	start := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	end := time.Date(2026, 12, 31, 23, 59, 59, 0, time.UTC)
	tf := TimeFilter{Start: &start, End: &end}

	rows := collectCommandStrata(tf, sources, cliCommandCompareFilter{Project: `E:\ai\demo`, Model: "claude-sonnet-4-5", Family: "test"})
	if len(rows) != 2 {
		t.Fatalf("rows=%d, want 2 (claude+codex test family)\n%+v", len(rows), rows)
	}
	if rows[0].Provider != string(ProviderClaude) || rows[1].Provider != string(ProviderCodex) {
		t.Fatalf("providers order = %s,%s; want claude,codex", rows[0].Provider, rows[1].Provider)
	}
	for _, row := range rows {
		if row.Project != "E:/ai/demo" || row.Model != "claude-sonnet-4-5" || row.Family != "test" {
			t.Fatalf("unexpected stratum identity: %+v", row)
		}
	}
	if rows[0].CallCount != 12 || rows[0].FailureCount != 3 || rows[0].MissingResultCount != 1 || rows[0].FailureRate != 25 {
		t.Fatalf("claude row = %+v, want calls=12 fail=3 missing=1 rate=25", rows[0])
	}
	if !rows[0].LowSample {
		t.Fatalf("claude row calls=12 should be low_sample")
	}
	if rows[1].CallCount != 25 || rows[1].FailureCount != 2 || rows[1].FailureRate != 8 {
		t.Fatalf("codex row = %+v, want calls=25 fail=2 rate=8", rows[1])
	}
	if rows[1].LowSample {
		t.Fatalf("codex row calls=25 should not be low_sample")
	}

	// 不加 family 过滤时应包含 git 族，且日期范围外数据不进入分母。
	all := collectCommandStrata(tf, sources, cliCommandCompareFilter{Project: "ai/demo", Model: "claude-sonnet-4-5"})
	if len(all) != 3 {
		t.Fatalf("rows without family=%d, want 3\n%+v", len(all), all)
	}
	for _, row := range all {
		if row.Provider == string(ProviderClaude) && row.Family == "test" && row.CallCount != 12 {
			t.Fatalf("out-of-range snapshot leaked into aggregate: %+v", row)
		}
	}

	// 原始带 provider 前缀的模型名过滤也应匹配。
	prefixed := collectCommandStrata(tf, sources, cliCommandCompareFilter{Model: "anthropic/claude-sonnet-4-5"})
	if len(prefixed) != 1 || prefixed[0].Provider != string(ProviderCodex) {
		t.Fatalf("prefixed model filter rows=%+v, want only codex", prefixed)
	}
}

func TestBuildCommandCompareReport(t *testing.T) {
	dateIn := "2026-12-24"
	start := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	end := time.Date(2026, 12, 31, 23, 59, 59, 0, time.UTC)
	tf := TimeFilter{Start: &start, End: &end}
	sources := []providerCommandCache{
		{Provider: ProviderClaude, Cache: &CacheFile{DailyProjectRuntime: map[string]map[string]ProjectFileAggregate{
			dateIn: {`E:\ai\demo`: {
				BashCommandStats: map[string]BashCommandStat{"go": {CommandName: "go", SampleCommand: "go test ./..."}},
				BashCommandModelStats: map[string]BashCommandModelStat{
					"claude-sonnet-4-5\x00go": {Model: "claude-sonnet-4-5", CommandName: "go", CallCount: 10, FailureCount: 4},
				},
			}},
		}}},
		{Provider: ProviderCodex, Cache: &CacheFile{DailyProjectRuntime: map[string]map[string]ProjectFileAggregate{
			dateIn: {"e:/ai/demo": {
				BashCommandStats: map[string]BashCommandStat{"go": {CommandName: "go", SampleCommand: "go test ./..."}},
				BashCommandModelStats: map[string]BashCommandModelStat{
					"anthropic/claude-sonnet-4-5\x00go": {Model: "anthropic/claude-sonnet-4-5", CommandName: "go", CallCount: 30, FailureCount: 3},
				},
			}},
		}}},
	}
	report := buildCommandCompareReport(tf, "30d", sources, []string{"claude", "codex"}, []string{"opencode"}, cliCommandCompareFilter{Project: "demo", Model: "claude-sonnet-4-5"})
	if report.TotalStrata != 2 || report.MinSampleCalls != minCommandStratumCalls {
		t.Fatalf("report totals=%+v, want 2 strata", report)
	}
	if report.TimeRange.Preset != "30d" {
		t.Fatalf("TimeRange.Preset=%q, want 30d", report.TimeRange.Preset)
	}
	joined := strings.Join(report.Insights, "\n")
	if !strings.Contains(joined, "opencode") {
		t.Fatalf("insights missing skipped provider: %s", joined)
	}
	// claude 低样本，不应成为最高失败率结论；codex 3/30=10% 才是可下结论的最高行。
	if !strings.Contains(joined, "codex | E:/ai/demo | claude-sonnet-4-5 | test") {
		t.Fatalf("insights top eligible stratum missing: %s", joined)
	}
	if !strings.Contains(joined, "1 个分层调用数低于 20") {
		t.Fatalf("insights low_sample count missing: %s", joined)
	}

	var buf bytes.Buffer
	if err := outputCLI(*report, "table", &buf); err != nil {
		t.Fatalf("table output: %v", err)
	}
	table := buf.String()
	for _, want := range []string{"provider", "project", "95%CI", "Claude Code", "Codex", "low_sample", "claude-sonnet-4-5"} {
		if !strings.Contains(table, want) {
			t.Errorf("table output missing %q:\n%s", want, table)
		}
	}
	buf.Reset()
	if err := outputCLI(*report, "markdown", &buf); err != nil {
		t.Fatalf("markdown output: %v", err)
	}
	md := buf.String()
	for _, want := range []string{"| 渠道 |", "| Claude Code |", "claude-sonnet-4-5", "95% CI"} {
		if !strings.Contains(md, want) {
			t.Errorf("markdown output missing %q:\n%s", want, md)
		}
	}
	buf.Reset()
	if err := outputCLI(*report, "json", &buf); err != nil {
		t.Fatalf("json output: %v", err)
	}
	var decoded cliCommandCompareReport
	if err := json.Unmarshal(buf.Bytes(), &decoded); err != nil {
		t.Fatalf("json decode: %v", err)
	}
	if decoded.TotalStrata != 2 || len(decoded.Strata) != 2 || decoded.Strata[0].Provider != "claude" {
		t.Fatalf("decoded report=%+v", decoded)
	}
	if len(decoded.Capabilities) != 2 || decoded.Capabilities[0].Provider != "claude" || decoded.Capabilities[1].Provider != "codex" {
		t.Fatalf("compare capabilities=%+v, want claude/codex", decoded.Capabilities)
	}
	if !decoded.Capabilities[0].CacheWrite || decoded.Capabilities[1].CacheWrite || decoded.Capabilities[1].CacheNote == "" {
		t.Fatalf("compare capabilities notes=%+v, want codex missing cache-write note", decoded.Capabilities)
	}
}

func TestCommandCompareEmptyReport(t *testing.T) {
	report := buildCommandCompareReport(TimeFilter{}, "all", nil, []string{}, []string{"claude"}, cliCommandCompareFilter{})
	if report.TotalStrata != 0 || report.Strata == nil || len(report.Strata) != 0 {
		t.Fatalf("empty report=%+v, want non-nil empty strata", report)
	}
	joined := strings.Join(report.Insights, "\n")
	if !strings.Contains(joined, "claude") || !strings.Contains(joined, "没有可比较") {
		t.Fatalf("empty report insights=%v", report.Insights)
	}
}

func TestLoadCommandCompareSourcesGeneration(t *testing.T) {
	cache := &CacheFile{
		Provider:      string(ProviderClaude),
		DataDir:       "C:/data",
		Version:       CacheVersion,
		DayZone:       dailyZoneKey(),
		BashRulesHash: "rules",
		LastUpdate:    time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC),
	}
	config := Config{Provider: ProviderClaude, ProviderExplicit: true, DataDir: "C:/data", DataDirExplicit: true}
	loaded := 0
	loader := func(Config) (*CacheFile, error) {
		loaded++
		return cache, nil
	}
	first, err := loadCommandCompareSources(config, loader)
	if err != nil {
		t.Fatalf("load sources: %v", err)
	}
	second, err := loadCommandCompareSources(config, loader)
	if err != nil {
		t.Fatalf("reload sources: %v", err)
	}
	if loaded != 2 {
		t.Fatalf("loader calls=%d, want 2", loaded)
	}
	if len(first.included) != 1 || first.included[0] != string(ProviderClaude) {
		t.Fatalf("sources=%+v", first)
	}
	if first.generation != second.generation {
		t.Fatalf("generation unstable:\n%s\n%s", first.generation, second.generation)
	}
}

func TestBuildCommandCompareReportWithLoader(t *testing.T) {
	start := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	end := time.Date(2026, 12, 31, 23, 59, 59, 0, time.UTC)
	tf := TimeFilter{Start: &start, End: &end}
	calls := 0
	loader := func(sub Config) (*CacheFile, error) {
		calls++
		if sub.Provider != ProviderCodex || sub.DataDir != `C:\custom-data` {
			t.Fatalf("loader sub config=%+v, want codex with custom data dir", sub)
		}
		return &CacheFile{DailyProjectRuntime: map[string]map[string]ProjectFileAggregate{
			"2026-12-24": {"E:/ai/demo": {
				BashCommandStats: map[string]BashCommandStat{"go": {CommandName: "go", SampleCommand: "go test ./..."}},
				BashCommandModelStats: map[string]BashCommandModelStat{
					"gpt-5.4\x00go": {Model: "gpt-5.4", CommandName: "go", CallCount: 25, FailureCount: 2},
				},
			}},
		}}, nil
	}
	config := Config{
		Provider:         ProviderCodex,
		ProviderExplicit: true,
		DataDir:          `C:\custom-data`,
		DataDirExplicit:  true,
	}
	report, err := buildCommandCompareReportWithLoader(config, tf, "30d", cliCommandCompareFilter{}, loader)
	if err != nil {
		t.Fatalf("loader report: %v", err)
	}
	if calls != 1 {
		t.Fatalf("loader calls=%d, want 1", calls)
	}
	if len(report.Providers) != 1 || report.Providers[0] != "codex" || report.TotalStrata != 1 {
		t.Fatalf("report providers=%v strata=%d, want codex / 1", report.Providers, report.TotalStrata)
	}
}

func TestCommandCompareProviders(t *testing.T) {
	all, err := commandCompareProviders(Config{Provider: ProviderClaude})
	if err != nil {
		t.Fatalf("default providers: %v", err)
	}
	if len(all) != len(allMergeProviderList) {
		t.Fatalf("default providers=%v, want all %d", all, len(allMergeProviderList))
	}
	single, err := commandCompareProviders(Config{Provider: ProviderCodex, ProviderExplicit: true})
	if err != nil || len(single) != 1 || single[0] != ProviderCodex {
		t.Fatalf("explicit codex=%v err=%v, want [codex]", single, err)
	}
	explicitAll, err := commandCompareProviders(Config{Provider: ProviderAll, ProviderExplicit: true})
	if err != nil || len(explicitAll) != len(allMergeProviderList) {
		t.Fatalf("explicit all=%v err=%v", explicitAll, err)
	}
	if _, err := commandCompareProviders(Config{Provider: ProviderAll, ProviderExplicit: true, DataDirExplicit: true, DataDir: t.TempDir()}); err == nil {
		t.Fatal("explicit --provider all + --data should error")
	}
	custom, err := commandCompareProviders(Config{Provider: ProviderClaude, DataDirExplicit: true, DataDir: t.TempDir()})
	if err != nil || len(custom) != 1 || custom[0] != ProviderClaude {
		t.Fatalf("custom data dir=%v err=%v, want [claude]", custom, err)
	}
}

func TestCmdCompareFlagsAndNonCompareGuard(t *testing.T) {
	opts, err := parseCLIOptions(cmdCmd, []string{"--compare", "--project", "demo", "--model", "claude-sonnet-4-5", "--family", "test", "-p", "7d", "-j"})
	if err != nil {
		t.Fatalf("parse compare flags: %v", err)
	}
	if !opts.Compare || opts.Project != "demo" || opts.Model != "claude-sonnet-4-5" || opts.Family != "test" || opts.Format != "json" {
		t.Fatalf("opts=%+v, want compare filters and json format", opts)
	}
	bad, err := parseCLIOptions(cmdCmd, []string{"--project", "demo"})
	if err != nil {
		t.Fatalf("parse non-compare flags: %v", err)
	}
	if err := cmdCmd.Run(bad); err == nil || !strings.Contains(err.Error(), "--compare") {
		t.Fatalf("non-compare filter err=%v, want hint to use --compare", err)
	}
}
