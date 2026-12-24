package main

import (
	"net/http"
	"time"
)

// handleCommandCompareAPI 返回跨渠道命令失败率分层（provider × 项目 × 模型 × 命令族）。
// 复用 Web 的 providerCachePool，避免每个请求重复加载/构建缓存。
func handleCommandCompareAPI(w http.ResponseWriter, r *http.Request) {
	filter, err := parseAnalysisFilter(r)
	if err != nil {
		sendInteractiveError(w, err.Error(), http.StatusBadRequest)
		return
	}
	startedAt := time.Now()
	report, err := buildCommandCompareReportWithLoader(cfg, filter.TimeFilter, filter.Preset, cliCommandCompareFilter{
		Project: filter.Project,
		Model:   filter.Model,
		Family:  filter.Family,
	}, func(sub Config) (*CacheFile, error) {
		return providerCacheForConfig(sub, false)
	})
	if err != nil {
		sendInteractiveError(w, err.Error(), http.StatusInternalServerError)
		return
	}
	sendJSON(w, interactiveAPIResponse{
		Success: true,
		Meta: apiMeta{
			Source:       "cache",
			CacheVersion: CacheVersion,
			GeneratedAt:  time.Now().Format(time.RFC3339),
			RuntimeMs:    time.Since(startedAt).Milliseconds(),
			TimeRange:    report.TimeRange,
		},
		Data: report,
	})
}
