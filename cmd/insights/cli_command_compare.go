package main

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// 命令分层对比的分层样本下限（与 rec 命令族诊断阈值一致）。
// 低于该值的分层仍输出，但标记 low_sample 且不参与"最高失败率"结论。
const minCommandStratumCalls = 20

type cliCommandCompareReport struct {
	TimeRange        TimeRangeInfo           `json:"time_range"`
	Providers        []string                `json:"providers"`
	SkippedProviders []string                `json:"skipped_providers,omitempty"`
	Filter           cliCommandCompareFilter `json:"filter"`
	MinSampleCalls   int                     `json:"min_sample_calls"`
	TotalStrata      int                     `json:"total_strata"`
	Strata           []cliCommandStratum     `json:"strata"`
	Capabilities     []ProviderCapabilities  `json:"provider_capabilities,omitempty"`
	Insights         []string                `json:"insights"`
}

type cliCommandCompareFilter struct {
	Project string `json:"project,omitempty"`
	Model   string `json:"model,omitempty"`
	Family  string `json:"family,omitempty"`
}

type cliCommandStratum struct {
	Provider           string  `json:"provider"`
	Project            string  `json:"project"`
	Model              string  `json:"model"`
	Family             string  `json:"family"`
	CallCount          int     `json:"call_count"`
	SuccessCount       int     `json:"success_count"`
	FailureCount       int     `json:"failure_count"`
	UnattributedCount  int     `json:"unattributed_count"`
	MissingResultCount int     `json:"missing_result_count"`
	FailureRate        float64 `json:"failure_rate"`
	ConfidenceLow      float64 `json:"failure_rate_ci_low"`
	ConfidenceHigh     float64 `json:"failure_rate_ci_high"`
	LowSample          bool    `json:"low_sample,omitempty"`
}

type providerCommandCache struct {
	Provider Provider
	Cache    *CacheFile
}

func runCommandCompare(opts cliOptions) error {
	tf, preset, err := timeFilterFromCLIOptions(opts)
	if err != nil {
		return err
	}
	if err := InitLogger(filepath.Join(filepath.Dir(cfg.CacheDir), "logs")); err != nil {
		return fmt.Errorf(tr("日志初始化失败: %w"), err)
	}
	defer CloseLogger()
	report, err := buildCommandCompareReportFromConfig(cfg, tf, preset, opts)
	if err != nil {
		return err
	}
	return outputCLI(*report, opts.Format, os.Stdout)
}

// commandCompareProviders 决定对比哪些渠道：
// 未显式指定渠道时默认比较全部渠道；显式单渠道时只比较该渠道；
// 显式 --data 且未指定渠道时按数据目录自动识别单渠道。
func commandCompareProviders(config Config) ([]Provider, error) {
	if config.DataDirExplicit {
		if config.ProviderExplicit && config.Provider == ProviderAll {
			return nil, fmt.Errorf("%s", tr("--compare --provider all 不支持自定义 --data（各渠道使用各自默认数据目录）"))
		}
		if !config.ProviderExplicit || config.Provider == "" || config.Provider == ProviderAuto {
			return []Provider{resolveProvider(ProviderAuto, config.DataDir)}, nil
		}
		return []Provider{config.Provider}, nil
	}
	if config.ProviderExplicit && config.Provider != "" && config.Provider != ProviderAll {
		if config.Provider == ProviderAuto {
			return []Provider{resolveProvider(ProviderAuto, config.DataDir)}, nil
		}
		return []Provider{config.Provider}, nil
	}
	return append([]Provider(nil), allMergeProviderList...), nil
}

type commandCacheLoader func(Config) (*CacheFile, error)

func buildCommandCompareReportFromConfig(config Config, tf TimeFilter, preset string, opts cliOptions) (*cliCommandCompareReport, error) {
	filter := cliCommandCompareFilter{
		Project: strings.TrimSpace(opts.Project),
		Model:   strings.TrimSpace(opts.Model),
		Family:  strings.TrimSpace(opts.Family),
	}
	return buildCommandCompareReportWithLoader(config, tf, preset, filter, func(sub Config) (*CacheFile, error) {
		return refreshCacheForConfig(sub, false)
	})
}

type commandCompareSources struct {
	list       []providerCommandCache
	included   []string
	skipped    []string
	generation string
}

func buildCommandCompareReportWithLoader(config Config, tf TimeFilter, preset string, filter cliCommandCompareFilter, load commandCacheLoader) (*cliCommandCompareReport, error) {
	sources, err := loadCommandCompareSources(config, load)
	if err != nil {
		return nil, err
	}
	return buildCommandCompareReport(tf, preset, sources.list, sources.included, sources.skipped, filter), nil
}

func loadCommandCompareSources(config Config, load commandCacheLoader) (commandCompareSources, error) {
	providers, err := commandCompareProviders(config)
	if err != nil {
		return commandCompareSources{}, err
	}
	sources := commandCompareSources{
		list:     make([]providerCommandCache, 0, len(providers)),
		included: make([]string, 0, len(providers)),
		skipped:  make([]string, 0),
	}
	generation := strings.Builder{}
	for _, provider := range providers {
		sub := config
		sub.Provider = provider
		if !config.DataDirExplicit {
			sub.DataDir = defaultDataDirForProvider(provider)
			sub.DataDirExplicit = false
			if _, err := os.Stat(sub.DataDir); err != nil {
				sources.skipped = append(sources.skipped, string(provider))
				continue
			}
		}
		cache, err := load(sub)
		if err != nil || cache == nil {
			Warn(tr("命令分层对比跳过 provider"), "provider", string(provider), "error", fmt.Sprint(err))
			sources.skipped = append(sources.skipped, string(provider))
			continue
		}
		sources.list = append(sources.list, providerCommandCache{Provider: provider, Cache: cache})
		sources.included = append(sources.included, string(provider))
		fmt.Fprintf(&generation, "%s|%p|%s|%s|%s|%d|", provider, cache, cache.Version, cache.BashRulesHash, cache.BuildID, cache.LastUpdate.UnixNano())
	}
	sources.generation = generation.String()
	return sources, nil
}

func buildCommandCompareReport(tf TimeFilter, preset string, sources []providerCommandCache, included, skipped []string, filter cliCommandCompareFilter) *cliCommandCompareReport {
	if included == nil {
		included = []string{}
	}
	report := &cliCommandCompareReport{
		TimeRange:        buildTimeRangeInfo(tf, preset),
		Providers:        included,
		SkippedProviders: skipped,
		Filter:           filter,
		MinSampleCalls:   minCommandStratumCalls,
		Strata:           collectCommandStrata(tf, sources, filter),
		Capabilities:     providerCapabilitiesList(included),
	}
	report.TotalStrata = len(report.Strata)
	report.Insights = locale(cfg.Language).buildCommandCompareInsights(report)
	return report
}

// collectCommandStrata 从各渠道缓存的 DailyProjectRuntime 聚合
// provider × 项目 × 模型 × 命令族 分层；项目路径和模型名做跨渠道归一。
func collectCommandStrata(tf TimeFilter, sources []providerCommandCache, filter cliCommandCompareFilter) []cliCommandStratum {
	if commandStrataReady(sources) {
		return collectCachedCommandStrata(tf, sources, filter)
	}
	rangeFilter := TimeRange{}
	if tf.Start != nil {
		rangeFilter.Start = *tf.Start
	}
	if tf.End != nil {
		rangeFilter.End = *tf.End
	}
	projectFilter := ""
	if strings.TrimSpace(filter.Project) != "" {
		projectFilter = canonicalProjectPath(filter.Project)
	}
	modelFilter := strings.TrimSpace(filter.Model)
	familyFilter := strings.TrimSpace(filter.Family)

	type stratumKey struct {
		Provider string
		Project  string
		Model    string
		Family   string
	}
	acc := make(map[stratumKey]*cliCommandStratum)
	for _, source := range sources {
		if source.Cache == nil {
			continue
		}
		provider := string(source.Provider)
		for date, projects := range source.Cache.DailyProjectRuntime {
			day, err := parseDateOnly(date)
			if err != nil || !rangeFilter.Contains(day) {
				continue
			}
			for project, snapshot := range projects {
				canonical := canonicalProjectPath(project)
				if projectFilter != "" && !strings.Contains(strings.ToLower(canonical), strings.ToLower(projectFilter)) {
					continue
				}
				// 命令族依赖 SampleCommand（如 uv run pytest 归 test），先按命令汇总一次。
				families := make(map[string]string, len(snapshot.BashCommandStats))
				for commandName, stat := range snapshot.BashCommandStats {
					families[commandName] = classifyBashCommandFamily(stat)
				}
				for _, stat := range snapshot.BashCommandModelStats {
					if stat.CallCount == 0 {
						continue
					}
					model := canonicalCommandModel(stat.Model)
					if modelFilter != "" && !matchContains(modelFilter, model) && !matchContains(modelFilter, stat.Model) {
						continue
					}
					family := families[stat.CommandName]
					if family == "" {
						family = classifyBashCommandFamily(BashCommandStat{CommandName: stat.CommandName})
					}
					if familyFilter != "" && !matchContains(familyFilter, family) {
						continue
					}
					key := stratumKey{Provider: provider, Project: canonical, Model: model, Family: family}
					row := acc[key]
					if row == nil {
						row = &cliCommandStratum{
							Provider: provider,
							Project:  canonical,
							Model:    model,
							Family:   family,
						}
						acc[key] = row
					}
					row.CallCount += stat.CallCount
					row.SuccessCount += stat.SuccessCount
					row.FailureCount += stat.FailureCount
					row.MissingResultCount += stat.MissingResultCount
					row.UnattributedCount += stat.UnattributedCount
				}
			}
		}
	}

	rows := make([]cliCommandStratum, 0, len(acc))
	for _, row := range acc {
		if row.CallCount > 0 {
			row.FailureRate = float64(row.FailureCount) / float64(row.CallCount) * 100
			row.ConfidenceLow, row.ConfidenceHigh = wilsonFailureRateCI(row.FailureCount, row.CallCount)
		}
		row.LowSample = row.CallCount < minCommandStratumCalls
		rows = append(rows, *row)
	}
	// 同一 项目/模型/命令族 下按渠道排序，便于横向对比不同智能体。
	sortCommandStratumRows(rows)
	return rows
}

func sortCommandStratumRows(rows []cliCommandStratum) {
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].Project != rows[j].Project {
			return rows[i].Project < rows[j].Project
		}
		if rows[i].Model != rows[j].Model {
			return rows[i].Model < rows[j].Model
		}
		if rows[i].Family != rows[j].Family {
			return rows[i].Family < rows[j].Family
		}
		ri, rj := providerRank(rows[i].Provider), providerRank(rows[j].Provider)
		if ri != rj {
			return ri < rj
		}
		return rows[i].Provider < rows[j].Provider
	})
}

// commandStrataReady 所有 provider cache 都是新版且已写入分层时才走快速路径；
// 任一旧缓存存在就整体 fallback，避免跨渠道结果口径不一致。
func commandStrataReady(sources []providerCommandCache) bool {
	if len(sources) == 0 {
		return false
	}
	for _, source := range sources {
		if source.Cache == nil || source.Cache.CommandStrata == nil {
			return false
		}
	}
	return true
}

func collectCachedCommandStrata(tf TimeFilter, sources []providerCommandCache, filter cliCommandCompareFilter) []cliCommandStratum {
	rangeFilter := TimeRange{}
	if tf.Start != nil {
		rangeFilter.Start = *tf.Start
	}
	if tf.End != nil {
		rangeFilter.End = *tf.End
	}
	projectFilter := ""
	if strings.TrimSpace(filter.Project) != "" {
		projectFilter = canonicalProjectPath(filter.Project)
	}
	modelFilter := strings.TrimSpace(filter.Model)
	familyFilter := strings.TrimSpace(filter.Family)

	type stratumKey struct {
		Provider string
		Project  string
		Model    string
		Family   string
	}
	acc := make(map[stratumKey]*cliCommandStratum)
	for _, source := range sources {
		if source.Cache == nil {
			continue
		}
		provider := string(source.Provider)
		for date, strata := range source.Cache.CommandStrata {
			day, err := parseDateOnly(date)
			if err != nil || !rangeFilter.Contains(day) {
				continue
			}
			for _, stat := range strata {
				canonical := canonicalProjectPath(stat.Project)
				if projectFilter != "" && !strings.Contains(strings.ToLower(canonical), strings.ToLower(projectFilter)) {
					continue
				}
				model := canonicalCommandModel(stat.Model)
				if modelFilter != "" && !matchContains(modelFilter, model) && !matchContains(modelFilter, stat.Model) {
					continue
				}
				family := stat.Family
				if family == "" {
					family = "other"
				}
				if familyFilter != "" && !matchContains(familyFilter, family) {
					continue
				}
				key := stratumKey{Provider: provider, Project: canonical, Model: model, Family: family}
				row := acc[key]
				if row == nil {
					row = &cliCommandStratum{
						Provider: provider,
						Project:  canonical,
						Model:    model,
						Family:   family,
					}
					acc[key] = row
				}
				row.CallCount += stat.CallCount
				row.SuccessCount += stat.SuccessCount
				row.FailureCount += stat.FailureCount
				row.MissingResultCount += stat.MissingResultCount
				row.UnattributedCount += stat.UnattributedCount
			}
		}
	}

	rows := make([]cliCommandStratum, 0, len(acc))
	for _, row := range acc {
		if row.CallCount > 0 {
			row.FailureRate = float64(row.FailureCount) / float64(row.CallCount) * 100
			row.ConfidenceLow, row.ConfidenceHigh = wilsonFailureRateCI(row.FailureCount, row.CallCount)
		}
		row.LowSample = row.CallCount < minCommandStratumCalls
		rows = append(rows, *row)
	}
	sortCommandStratumRows(rows)
	return rows
}

func providerRank(provider string) int {
	for i, p := range allMergeProviderList {
		if string(p) == provider {
			return i
		}
	}
	return len(allMergeProviderList)
}

// wilsonFailureRateCI 计算失败率的 Wilson 95% 置信区间（返回百分数 0-100）。
func wilsonFailureRateCI(failures, calls int) (float64, float64) {
	if calls <= 0 {
		return 0, 0
	}
	const z = 1.959963984540054
	n := float64(calls)
	p := float64(failures) / n
	if p < 0 {
		p = 0
	}
	if p > 1 {
		p = 1
	}
	z2 := z * z
	denom := 1 + z2/n
	center := (p + z2/(2*n)) / denom
	margin := z * math.Sqrt((p*(1-p)+z2/(4*n))/n) / denom
	return math.Max(0, center-margin) * 100, math.Min(1, center+margin) * 100
}

func (lang locale) buildCommandCompareInsights(report *cliCommandCompareReport) []string {
	insights := make([]string, 0, 4)
	if len(report.SkippedProviders) > 0 {
		insights = append(insights, fmt.Sprintf(lang.text("跳过无数据或不可用的渠道: %s。"), strings.Join(report.SkippedProviders, ", ")))
	}
	if len(report.Strata) == 0 {
		insights = append(insights, lang.text("当前筛选下没有可比较的命令分层数据（失败率口径：确认失败/调用数；疑似文本失败与缺失结果不计为失败）。"))
		return insights
	}
	insights = append(insights, fmt.Sprintf(lang.text("共 %d 个分层，覆盖渠道: %s。失败率 = 确认失败 / 调用数；疑似文本命中不计为失败，missing 单列。"), len(report.Strata), strings.Join(report.Providers, ", ")))

	var top *cliCommandStratum
	lowCount := 0
	for i := range report.Strata {
		row := &report.Strata[i]
		if row.LowSample {
			lowCount++
			continue
		}
		if top == nil || row.FailureRate > top.FailureRate ||
			(row.FailureRate == top.FailureRate && row.CallCount > top.CallCount) {
			top = row
		}
	}
	if top != nil {
		insights = append(insights, fmt.Sprintf(
			lang.text("样本量 ≥%d 的分层中失败率最高: %s | %s | %s | %s（%d/%d = %.1f%%，95%% CI %.1f–%.1f%%）。"),
			report.MinSampleCalls, top.Provider, top.Project, top.Model, top.Family,
			top.FailureCount, top.CallCount, top.FailureRate, top.ConfidenceLow, top.ConfidenceHigh,
		))
	} else if lowCount > 0 {
		insights = append(insights, fmt.Sprintf(lang.text("所有 %d 个分层的调用数都低于 %d，已标记 low_sample；不要仅据失败率排序判断智能体优劣。"), lowCount, report.MinSampleCalls))
	}
	if lowCount > 0 && top != nil {
		insights = append(insights, fmt.Sprintf(lang.text("%d 个分层调用数低于 %d（low_sample），未参与最高失败率结论。"), lowCount, report.MinSampleCalls))
	}
	// 信号覆盖核验提示：调用很多但确认失败为 0 的渠道，可能是真实无失败，也可能是失败信号未解析。
	type providerCoverage struct {
		calls, failures int
	}
	coverage := map[string]*providerCoverage{}
	for i := range report.Strata {
		row := &report.Strata[i]
		cov := coverage[row.Provider]
		if cov == nil {
			cov = &providerCoverage{}
			coverage[row.Provider] = cov
		}
		cov.calls += row.CallCount
		cov.failures += row.FailureCount
	}
	for _, provider := range report.Providers {
		cov := coverage[provider]
		if cov != nil && cov.calls >= 100 && cov.failures == 0 {
			insights = append(insights, fmt.Sprintf(lang.text("口径待核验: %s 渠道 %d 次命令调用确认失败为 0，请核对该渠道结构化失败信号是否覆盖完整。"), provider, cov.calls))
		}
	}
	return insights
}

// clipDisplay 按 rune 截断终端表格/Markdown 展示文本。
func clipDisplay(value string, limit int) string {
	value = strings.TrimSpace(value)
	runes := []rune(value)
	if len(runes) <= limit {
		return value
	}
	if limit <= 1 {
		return string(runes[:limit])
	}
	return string(runes[:limit-1]) + "…"
}
