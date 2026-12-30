package main

import (
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"
)

const commandCompareCacheTTL = 5 * time.Minute
const commandCompareCacheMax = 50

type commandCompareCacheEntry struct {
	report     *cliCommandCompareReport
	generation string
	expiresAt  time.Time
	accessedAt time.Time
}

var commandCompareCacheMu sync.Mutex
var commandCompareCache = map[string]commandCompareCacheEntry{}

// handleCommandCompareAPI 返回跨渠道命令失败率分层（provider × 项目 × 模型 × 命令族）。
// 复用 Web 的 providerCachePool，避免每个请求重复加载/构建缓存。
func handleCommandCompareAPI(w http.ResponseWriter, r *http.Request) {
	filter, err := parseAnalysisFilter(r)
	if err != nil {
		sendInteractiveError(w, err.Error(), http.StatusBadRequest)
		return
	}
	startedAt := time.Now()
	force := r.URL.Query().Get("force") == "1" || strings.EqualFold(r.URL.Query().Get("force"), "true")
	compareFilter := cliCommandCompareFilter{
		Project: filter.Project,
		Model:   filter.Model,
		Family:  filter.Family,
	}
	report, cached, err := cachedCommandCompareReport(cfg, filter.TimeFilter, filter.Preset, filter.Start, filter.End, compareFilter, force)
	if err != nil {
		sendInteractiveError(w, err.Error(), http.StatusInternalServerError)
		return
	}
	localized := *report
	lang := requestLocale(r)
	localized.Capabilities = lang.providerCapabilitiesList(report.Providers)
	localized.Insights = lang.buildCommandCompareInsights(&localized)
	report = &localized
	source := "cache"
	if cached {
		source = "command-compare-cache"
	}
	sendJSON(w, interactiveAPIResponse{
		Success: true,
		Meta: apiMeta{
			Source:       source,
			CacheVersion: CacheVersion,
			GeneratedAt:  time.Now().Format(time.RFC3339),
			RuntimeMs:    time.Since(startedAt).Milliseconds(),
			TimeRange:    report.TimeRange,
		},
		Data: report,
	})
}

func cachedCommandCompareReport(config Config, tf TimeFilter, preset string, rawStart string, rawEnd string, filter cliCommandCompareFilter, force bool) (*cliCommandCompareReport, bool, error) {
	key := fmt.Sprintf(
		"%s|%t|%s|%t|%s|%s|%s|%s|%s|%s|%s",
		config.DataDir,
		config.DataDirExplicit,
		config.Provider,
		config.ProviderExplicit,
		CacheVersion,
		preset,
		strings.TrimSpace(rawStart),
		strings.TrimSpace(rawEnd),
		filter.Project,
		filter.Model,
		filter.Family,
	)
	now := time.Now()
	commandCompareCacheMu.Lock()
	for cacheKey, entry := range commandCompareCache {
		if now.After(entry.expiresAt) {
			delete(commandCompareCache, cacheKey)
		}
	}
	commandCompareCacheMu.Unlock()

	// providerCachePool 命中时这一步很轻；用它生成 sources fingerprint，避免
	// 只靠 TTL 导致 provider 缓存重载后仍返回旧分层。
	sources, err := loadCommandCompareSources(config, func(sub Config) (*CacheFile, error) {
		return providerCacheForConfig(sub, false)
	})
	if err != nil {
		return nil, false, err
	}

	if !force {
		commandCompareCacheMu.Lock()
		entry, ok := commandCompareCache[key]
		if ok && now.Before(entry.expiresAt) && entry.generation == sources.generation {
			entry.accessedAt = now
			commandCompareCache[key] = entry
			report := entry.report
			commandCompareCacheMu.Unlock()
			return report, true, nil
		}
		commandCompareCacheMu.Unlock()
	}

	report := buildCommandCompareReport(tf, preset, sources.list, sources.included, sources.skipped, filter)

	commandCompareCacheMu.Lock()
	commandCompareCache[key] = commandCompareCacheEntry{
		report:     report,
		generation: sources.generation,
		expiresAt:  now.Add(commandCompareCacheTTL),
		accessedAt: now,
	}
	if len(commandCompareCache) > commandCompareCacheMax {
		var oldestKey string
		var oldest commandCompareCacheEntry
		for cacheKey, entry := range commandCompareCache {
			if oldestKey == "" || entry.accessedAt.Before(oldest.accessedAt) {
				oldestKey = cacheKey
				oldest = entry
			}
		}
		if oldestKey != "" {
			delete(commandCompareCache, oldestKey)
		}
	}
	commandCompareCacheMu.Unlock()
	return report, false, nil
}
