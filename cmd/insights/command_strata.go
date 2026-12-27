package main

import (
	"sort"
	"time"
)

// CachedCommandStratum 是单个 provider cache 内预聚合的命令分层。
// Project/Model 保存原始值，查询期再做跨渠道归一，保留原始模型过滤能力。
type CachedCommandStratum struct {
	Project            string `json:"project"`
	Model              string `json:"model"`
	Family             string `json:"family"`
	CallCount          int    `json:"call_count"`
	SuccessCount       int    `json:"success_count"`
	FailureCount       int    `json:"failure_count"`
	UnattributedCount  int    `json:"unattributed_count"`
	MissingResultCount int    `json:"missing_result_count"`
}

// buildCommandStrataFromAggregate 在缓存构建期把每日项目 runtime 里的
// Bash 命令 × 模型统计压成 date → strata，避免查询期反复遍历与分类。
func buildCommandStrataFromAggregate(agg *ProjectAggregate) map[string][]CachedCommandStratum {
	out := make(map[string][]CachedCommandStratum)
	if agg == nil {
		return out
	}
	for date, projects := range agg.DailyProjectRuntime {
		if _, err := time.Parse("2006-01-02", date); err != nil {
			continue
		}
		acc := make(map[string]*CachedCommandStratum)
		for project, snapshot := range projects {
			if snapshot == nil {
				continue
			}
			canonicalProject := canonicalProjectPath(project)
			families := make(map[string]string, len(snapshot.BashCommandStats))
			for commandName, stat := range snapshot.BashCommandStats {
				families[commandName] = classifyBashCommandFamily(*stat)
			}
			for _, stat := range snapshot.BashCommandModelStats {
				if stat.CallCount == 0 {
					continue
				}
				family := families[stat.CommandName]
				if family == "" {
					family = classifyBashCommandFamily(BashCommandStat{CommandName: stat.CommandName})
				}
				key := canonicalProject + "\x00" + stat.Model + "\x00" + family
				row := acc[key]
				if row == nil {
					row = &CachedCommandStratum{
						Project: canonicalProject,
						Model:   stat.Model,
						Family:  family,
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
		if len(acc) == 0 {
			continue
		}
		strata := make([]CachedCommandStratum, 0, len(acc))
		for _, row := range acc {
			strata = append(strata, *row)
		}
		sort.Slice(strata, func(i, j int) bool {
			if strata[i].Project != strata[j].Project {
				return strata[i].Project < strata[j].Project
			}
			if strata[i].Model != strata[j].Model {
				return strata[i].Model < strata[j].Model
			}
			return strata[i].Family < strata[j].Family
		})
		out[date] = strata
	}
	return out
}
