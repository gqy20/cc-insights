package main

import (
	"fmt"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"
)

const promptCompareCacheTTL = 10 * time.Minute

var promptCompareCacheMu sync.Mutex
var promptCompareCache = map[string]promptCompareCacheEntry{}

type promptCompareCacheEntry struct {
	report    *cliPromptCompareReport
	expiresAt time.Time
}

type cliPromptCompareFilter struct {
	Project string `json:"project,omitempty"`
}

type cliPromptCompareChannel struct {
	Provider string `json:"provider"`
	Count    int    `json:"count"`
}

type cliPromptCompareDay struct {
	Date   string         `json:"date"`
	Total  int            `json:"total"`
	Counts map[string]int `json:"counts"`
}

type cliPromptCompareReport struct {
	scanError   string
	TimeRange   TimeRangeInfo             `json:"time_range"`
	Filter      cliPromptCompareFilter    `json:"filter"`
	Total       int                       `json:"total"`
	LatestDate  string                    `json:"latest_date,omitempty"`
	LatestCount int                       `json:"latest_count"`
	Channels    []cliPromptCompareChannel `json:"channels"`
	Daily       []cliPromptCompareDay     `json:"daily"`
	Insights    []string                  `json:"insights"`
}

func handlePromptCompareAPI(w http.ResponseWriter, r *http.Request) {
	filter, err := parseAnalysisFilter(r)
	if err != nil {
		sendInteractiveError(w, err.Error(), http.StatusBadRequest)
		return
	}
	startedAt := time.Now()
	force := r.URL.Query().Get("force") == "1" || strings.EqualFold(r.URL.Query().Get("force"), "true")
	report := cachedPromptCompareReport(cfg, filter.TimeFilter, filter.Preset, filter.Project, filter.Start, filter.End, force)
	localized := *report
	localized.Insights = requestLocale(r).buildPromptCompareInsights(report)
	report = &localized
	sendJSON(w, interactiveAPIResponse{
		Success: true,
		Meta: apiMeta{
			Source:       "parsing",
			CacheVersion: CacheVersion,
			GeneratedAt:  time.Now().Format(time.RFC3339),
			RuntimeMs:    time.Since(startedAt).Milliseconds(),
			TimeRange:    report.TimeRange,
		},
		Data: report,
	})
}

// 跨渠道提示词统计不进入磁盘缓存；Web 面板会频繁按 provider 刷新，给一层短时内存缓存。
func cachedPromptCompareReport(config Config, tf TimeFilter, preset string, project string, rawStart string, rawEnd string, force bool) *cliPromptCompareReport {
	key := fmt.Sprintf(
		"%s|%t|%s|%t|%s|%s|%s|%s",
		config.DataDir,
		config.DataDirExplicit,
		config.Provider,
		config.ProviderExplicit,
		preset,
		strings.TrimSpace(rawStart),
		strings.TrimSpace(rawEnd),
		strings.TrimSpace(project),
	)
	now := time.Now()
	promptCompareCacheMu.Lock()
	for cacheKey, entry := range promptCompareCache {
		if now.After(entry.expiresAt) {
			delete(promptCompareCache, cacheKey)
		}
	}
	if !force {
		if entry, ok := promptCompareCache[key]; ok && now.Before(entry.expiresAt) {
			report := entry.report
			promptCompareCacheMu.Unlock()
			return report
		}
	}
	promptCompareCacheMu.Unlock()

	report := buildPromptCompareReport(config, tf, preset, project)
	promptCompareCacheMu.Lock()
	promptCompareCache[key] = promptCompareCacheEntry{report: report, expiresAt: now.Add(promptCompareCacheTTL)}
	promptCompareCacheMu.Unlock()
	return report
}

func promptCompareTargets(config Config) []humanExportTarget {
	if config.DataDirExplicit {
		return []humanExportTarget{{resolveProvider(config.Provider, config.DataDir), config.DataDir}}
	}
	var targets []humanExportTarget
	for _, provider := range allMergeProviderList {
		if dir := defaultDataDirForProvider(provider); dirExists(dir) {
			targets = append(targets, humanExportTarget{provider, dir})
		}
	}
	return targets
}

func buildPromptCompareReport(config Config, tf TimeFilter, preset string, project string) *cliPromptCompareReport {
	msgs, _, err := collectHumanMessages(promptCompareTargets(config), tf)
	report := &cliPromptCompareReport{
		TimeRange: buildTimeRangeInfo(tf, preset),
		Filter:    cliPromptCompareFilter{Project: strings.TrimSpace(project)},
		Channels:  []cliPromptCompareChannel{},
		Daily:     []cliPromptCompareDay{},
	}
	if err != nil {
		report.scanError = err.Error()
		report.Insights = locale(cfg.Language).buildPromptCompareInsights(report)
		return report
	}

	projectFilter := ""
	if strings.TrimSpace(project) != "" {
		projectFilter = canonicalProjectPath(project)
	}
	daily := map[string]map[string]int{}
	totals := map[string]int{}
	for _, msg := range msgs {
		provider := msg.Provider
		if msg.Subagent {
			provider += ":sub"
		}
		if projectFilter != "" {
			canonical := canonicalProjectPath(msg.Project)
			if !strings.Contains(strings.ToLower(canonical), strings.ToLower(projectFilter)) {
				continue
			}
		}
		t, err := time.Parse(time.RFC3339, msg.Time)
		if err != nil {
			continue
		}
		date := t.Local().Format("2006-01-02")
		if daily[date] == nil {
			daily[date] = map[string]int{}
		}
		daily[date][provider]++
		totals[provider]++
		report.Total++
	}

	dates := make([]string, 0, len(daily))
	for date := range daily {
		dates = append(dates, date)
	}
	sort.Strings(dates)
	for _, date := range dates {
		counts := daily[date]
		total := 0
		for _, count := range counts {
			total += count
		}
		report.Daily = append(report.Daily, cliPromptCompareDay{Date: date, Total: total, Counts: counts})
	}
	if len(dates) > 0 {
		latest := dates[len(dates)-1]
		report.LatestDate = latest
		report.LatestCount = report.Daily[len(report.Daily)-1].Total
	}
	for provider, count := range totals {
		report.Channels = append(report.Channels, cliPromptCompareChannel{Provider: provider, Count: count})
	}
	sort.Slice(report.Channels, func(i, j int) bool {
		if report.Channels[i].Count != report.Channels[j].Count {
			return report.Channels[i].Count > report.Channels[j].Count
		}
		return report.Channels[i].Provider < report.Channels[j].Provider
	})
	report.Insights = locale(cfg.Language).buildPromptCompareInsights(report)
	return report
}

func (lang locale) buildPromptCompareInsights(report *cliPromptCompareReport) []string {
	if report.scanError != "" {
		return []string{lang.text("提示词统计失败：") + report.scanError}
	}
	insights := make([]string, 0, 3)
	if report.Total == 0 {
		return append(insights, lang.text("当前筛选下没有跨渠道人类提示词记录。"))
	}
	insights = append(insights, lang.text("当前筛选下共有 ")+formatInt(report.Total)+lang.text(" 条人类提示词。"))
	if report.LatestDate != "" {
		insights = append(insights, report.LatestDate+lang.text(" 共 ")+formatInt(report.LatestCount)+lang.text(" 条。"))
	}
	if len(report.Channels) > 0 {
		top := report.Channels[0]
		insights = append(insights, lang.text("最多渠道是 ")+lang.promptChannelLabel(top.Provider)+lang.text("，共 ")+formatInt(top.Count)+lang.text(" 条。"))
	}
	return insights
}

func (lang locale) promptChannelLabel(provider string) string {
	base, _, isSub := strings.Cut(provider, ":")
	label := providerTitle(base)
	if isSub {
		return label + lang.text(" 子代理")
	}
	return label
}
