package main

import (
	"sort"
	"strings"
)

// roundTripMs 是本次 assistant 响应与上一条 message 行的时间差（ms）。
// <=0 表示无法测量（该 session 首请求、或间隔异常被排除），此时不累加耗时。
func recordCostUsageLocked(agg *ProjectAggregate, msg AssistantMessage, record ProjectRecord, projectName string, roundTripMs int64) {
	if msg.Model == "" {
		return
	}

	serverToolUseRequests := msg.Usage.ServerToolUse.WebSearchRequests + msg.Usage.ServerToolUse.WebFetchRequests
	totalTokens := msg.Usage.InputTokens +
		msg.Usage.OutputTokens +
		msg.Usage.CacheReadInputTokens +
		msg.Usage.CacheCreationInputTokens

	// Claude usage 的 input 不含缓存 token，分母要把读/写都补上。
	cacheInputTokens := msg.Usage.InputTokens + msg.Usage.CacheReadInputTokens + msg.Usage.CacheCreationInputTokens

	modelStat := ensureCostModelStat(agg, msg.Model)
	modelStat.RequestCount++
	modelStat.InputTokens += msg.Usage.InputTokens
	modelStat.OutputTokens += msg.Usage.OutputTokens
	modelStat.CacheReadTokens += msg.Usage.CacheReadInputTokens
	modelStat.CacheCreationTokens += msg.Usage.CacheCreationInputTokens
	oneHourTokens := msg.Usage.CacheCreation.Ephemeral1hInputTokens
	if oneHourTokens > msg.Usage.CacheCreationInputTokens {
		oneHourTokens = msg.Usage.CacheCreationInputTokens
	}
	modelStat.CacheCreation1hTokens += oneHourTokens
	modelStat.CacheInputTokens += cacheInputTokens
	modelStat.ServerToolUseRequests += serverToolUseRequests
	modelStat.TotalTokens += totalTokens
	modelStat.Credits += msg.Usage.Credits
	modelStat.ContextRatioSum += msg.Usage.ContextUsageRatio
	recordContextRatio(agg, msg.Usage.ContextUsageRatio)
	if roundTripMs > 0 {
		modelStat.TotalRoundTripMs += roundTripMs
	}
	recordContextTokenUsage(agg, cacheInputTokens, msg.Usage.CacheReadInputTokens, 0, totalTokens)

	projectStat := ensureCostProjectStat(agg, projectName)
	projectStat.RequestCount++
	projectStat.InputTokens += msg.Usage.InputTokens
	projectStat.OutputTokens += msg.Usage.OutputTokens
	projectStat.CacheReadTokens += msg.Usage.CacheReadInputTokens
	projectStat.CacheCreationTokens += msg.Usage.CacheCreationInputTokens
	projectStat.CacheInputTokens += cacheInputTokens
	projectStat.TotalTokens += totalTokens
	projectStat.Credits += msg.Usage.Credits
	if roundTripMs > 0 {
		projectStat.TotalRoundTripMs += roundTripMs
	}

	if record.SessionID != "" {
		sessionStat := ensureCostSessionStat(agg, record.SessionID, projectName)
		sessionStat.RequestCount++
		sessionStat.InputTokens += msg.Usage.InputTokens
		sessionStat.OutputTokens += msg.Usage.OutputTokens
		sessionStat.CacheReadTokens += msg.Usage.CacheReadInputTokens
		sessionStat.CacheCreationTokens += msg.Usage.CacheCreationInputTokens
		sessionStat.CacheInputTokens += cacheInputTokens
		sessionStat.TotalTokens += totalTokens
		sessionStat.Credits += msg.Usage.Credits
		if roundTripMs > 0 {
			sessionStat.TotalRoundTripMs += roundTripMs
		}
		if sessionStat.Model == "" {
			sessionStat.Model = msg.Model
		} else if sessionStat.Model != msg.Model {
			sessionStat.Model = "mixed"
		}
	}
	addSessionCostUsageLocked(agg, record, projectName, msg.Usage.InputTokens, msg.Usage.OutputTokens, totalTokens)

	agentStat := ensureCostAgentStat(agg, record.AgentID, record.IsSidechain)
	agentStat.RequestCount++
	agentStat.InputTokens += msg.Usage.InputTokens
	agentStat.OutputTokens += msg.Usage.OutputTokens
	agentStat.CacheReadTokens += msg.Usage.CacheReadInputTokens
	agentStat.CacheCreationTokens += msg.Usage.CacheCreationInputTokens
	agentStat.CacheInputTokens += cacheInputTokens
	agentStat.TotalTokens += totalTokens
	agentStat.Credits += msg.Usage.Credits
	if roundTripMs > 0 {
		agentStat.TotalRoundTripMs += roundTripMs
	}
}

// recordContextRatio 记录上下文占用峰值。峰值是单调量，可安全跨文件/跨渠道合并；
// 压缩次数由解析循环里的回落检测负责，不在这里累加。
func recordContextRatio(agg *ProjectAggregate, ratio float64) {
	if ratio <= 0 {
		return
	}
	stats := ensureContextStats(agg)
	if ratio > stats.PeakContextRatio {
		stats.PeakContextRatio = ratio
	}
}

func ensureCostModelStat(agg *ProjectAggregate, model string) *CostModelStat {
	if agg.CostModelStats == nil {
		agg.CostModelStats = make(map[string]*CostModelStat)
	}
	if model == "" {
		model = "unknown"
	}
	if agg.CostModelStats[model] == nil {
		agg.CostModelStats[model] = &CostModelStat{Model: model}
	}
	return agg.CostModelStats[model]
}

func ensureCostProjectStat(agg *ProjectAggregate, project string) *CostProjectStat {
	if agg.CostProjectStats == nil {
		agg.CostProjectStats = make(map[string]*CostProjectStat)
	}
	if project == "" {
		project = "Unknown"
	}
	if agg.CostProjectStats[project] == nil {
		agg.CostProjectStats[project] = &CostProjectStat{Project: project}
	}
	return agg.CostProjectStats[project]
}

func ensureCostSessionStat(agg *ProjectAggregate, sessionID, project string) *CostSessionStat {
	if agg.CostSessionStats == nil {
		agg.CostSessionStats = make(map[string]*CostSessionStat)
	}
	if sessionID == "" {
		sessionID = "unknown"
	}
	if agg.CostSessionStats[sessionID] == nil {
		agg.CostSessionStats[sessionID] = &CostSessionStat{SessionID: sessionID, Project: project}
	}
	if agg.CostSessionStats[sessionID].Project == "" {
		agg.CostSessionStats[sessionID].Project = project
	}
	return agg.CostSessionStats[sessionID]
}

func ensureCostAgentStat(agg *ProjectAggregate, agentID string, isSidechain bool) *CostAgentStat {
	if agg.CostAgentStats == nil {
		agg.CostAgentStats = make(map[string]*CostAgentStat)
	}
	if agentID == "" {
		if isSidechain {
			agentID = "sidechain:unknown"
		} else {
			agentID = "main"
		}
	}
	if agg.CostAgentStats[agentID] == nil {
		agg.CostAgentStats[agentID] = &CostAgentStat{AgentID: agentID, IsSidechain: isSidechain}
	}
	if isSidechain {
		agg.CostAgentStats[agentID].IsSidechain = true
	}
	return agg.CostAgentStats[agentID]
}

func mergeCostModelStat(dst *CostModelStat, src *CostModelStat) {
	dst.RequestCount += src.RequestCount
	dst.InputTokens += src.InputTokens
	dst.OutputTokens += src.OutputTokens
	dst.CacheReadTokens += src.CacheReadTokens
	dst.CacheCreationTokens += src.CacheCreationTokens
	dst.CacheCreation1hTokens += src.CacheCreation1hTokens
	dst.CacheInputTokens += src.CacheInputTokens
	dst.ServerToolUseRequests += src.ServerToolUseRequests
	dst.TotalTokens += src.TotalTokens
	dst.Credits += src.Credits
	dst.ContextRatioSum += src.ContextRatioSum
	// EstInputTokens 是渲染层派生值，不参与合并——合并的是解析层原料。
	dst.TotalRoundTripMs += src.TotalRoundTripMs
	dst.TotalTTFTMs += src.TotalTTFTMs
}

func mergeCostProjectStat(dst *CostProjectStat, src *CostProjectStat) {
	dst.RequestCount += src.RequestCount
	dst.InputTokens += src.InputTokens
	dst.OutputTokens += src.OutputTokens
	dst.CacheReadTokens += src.CacheReadTokens
	dst.CacheCreationTokens += src.CacheCreationTokens
	dst.CacheInputTokens += src.CacheInputTokens
	dst.TotalTokens += src.TotalTokens
	dst.Credits += src.Credits
	dst.TotalRoundTripMs += src.TotalRoundTripMs
}

func mergeCostSessionStat(dst *CostSessionStat, src *CostSessionStat) {
	dst.RequestCount += src.RequestCount
	dst.InputTokens += src.InputTokens
	dst.OutputTokens += src.OutputTokens
	dst.CacheReadTokens += src.CacheReadTokens
	dst.CacheCreationTokens += src.CacheCreationTokens
	dst.CacheInputTokens += src.CacheInputTokens
	dst.TotalTokens += src.TotalTokens
	dst.Credits += src.Credits
	dst.TotalRoundTripMs += src.TotalRoundTripMs
}

func mergeCostAgentStat(dst *CostAgentStat, src *CostAgentStat) {
	dst.RequestCount += src.RequestCount
	dst.InputTokens += src.InputTokens
	dst.OutputTokens += src.OutputTokens
	dst.CacheReadTokens += src.CacheReadTokens
	dst.CacheCreationTokens += src.CacheCreationTokens
	dst.CacheInputTokens += src.CacheInputTokens
	dst.TotalTokens += src.TotalTokens
	dst.Credits += src.Credits
	dst.TotalRoundTripMs += src.TotalRoundTripMs
}

func (agg *ProjectAggregate) finalizeCostAnalysis() {
	analysis := &CostAnalysisData{
		ByModel:        make([]CostModelStat, 0, len(agg.CostModelStats)),
		ByProject:      make([]CostProjectStat, 0, len(agg.CostProjectStats)),
		BySession:      make([]CostSessionStat, 0, len(agg.CostSessionStats)),
		ByAgent:        make([]CostAgentStat, 0, len(agg.CostAgentStats)),
		BudgetTimeline: append([]BudgetTimelineItem(nil), agg.BudgetTimeline...),
	}

	// 定价规则加载失败时跳过成本计算（cost 保持 0），不影响其他统计。
	rules, _ := currentPricingRules()
	if rules != nil {
		analysis.Currency = rules.Currency
	}

	cacheInputTotal := 0
	for _, stat := range agg.CostModelStats {
		statCopy := *stat
		if statCopy.RequestCount > 0 {
			statCopy.AvgOutputTokens = float64(statCopy.OutputTokens) / float64(statCopy.RequestCount)
			if statCopy.TotalRoundTripMs > 0 {
				statCopy.AvgRoundTripMs = float64(statCopy.TotalRoundTripMs) / float64(statCopy.RequestCount)
				statCopy.OutputTokensPerSec = float64(statCopy.OutputTokens) / (float64(statCopy.TotalRoundTripMs) / 1000.0)
			}
			if statCopy.TotalTTFTMs > 0 {
				statCopy.AvgTTFTMs = float64(statCopy.TotalTTFTMs) / float64(statCopy.RequestCount)
			}
		}
		if statCopy.CacheInputTokens > 0 {
			statCopy.CacheReadRatio = float64(statCopy.CacheReadTokens) / float64(statCopy.CacheInputTokens) * 100
		}
		cacheInputTotal += statCopy.CacheInputTokens
		if price, ok := rules.matchPrice(statCopy.Model); ok {
			inputTokensForCost := statCopy.InputTokens
			if price.CacheReadInInput {
				inputTokensForCost -= statCopy.CacheReadTokens
			}
			if inputTokensForCost < 0 {
				inputTokensForCost = 0
			}
			cacheCreationPrice := price.CacheCreation
			cacheCreation1hPrice := price.CacheCreation1h
			if !price.CacheCreationPrice {
				cacheCreationPrice = 0
				cacheCreation1hPrice = 0
			}
			oneHourTokens := statCopy.CacheCreation1hTokens
			if oneHourTokens > statCopy.CacheCreationTokens {
				oneHourTokens = statCopy.CacheCreationTokens
			}
			fiveMinuteTokens := statCopy.CacheCreationTokens - oneHourTokens
			inputCost := float64(inputTokensForCost) * price.Input / 1e6
			outputCost := float64(statCopy.OutputTokens) * price.Output / 1e6
			cacheReadCost := float64(statCopy.CacheReadTokens) * price.CacheRead / 1e6
			cacheCreationCost := (float64(fiveMinuteTokens)*cacheCreationPrice + float64(oneHourTokens)*cacheCreation1hPrice) / 1e6
			totalCost := inputCost + outputCost + cacheReadCost + cacheCreationCost
			if strings.EqualFold(price.Currency, "USD") {
				statCopy.InputCostUSD = inputCost
				statCopy.OutputCostUSD = outputCost
				statCopy.CacheReadCostUSD = cacheReadCost
				statCopy.CacheCreationCostUSD = cacheCreationCost
				statCopy.CostUSD = totalCost
				analysis.Totals.InputCostUSD += statCopy.InputCostUSD
				analysis.Totals.OutputCostUSD += statCopy.OutputCostUSD
				analysis.Totals.CacheReadCostUSD += statCopy.CacheReadCostUSD
				analysis.Totals.CacheCreationCostUSD += statCopy.CacheCreationCostUSD
				analysis.Totals.CostUSD += statCopy.CostUSD
				if analysis.Currency == "" || analysis.Currency == rules.Currency {
					analysis.Currency = "USD"
				}
			} else {
				statCopy.InputCostCNY = inputCost
				statCopy.OutputCostCNY = outputCost
				statCopy.CacheReadCostCNY = cacheReadCost
				statCopy.CacheCreationCostCNY = cacheCreationCost
				statCopy.CostCNY = totalCost
				analysis.Totals.InputCostCNY += statCopy.InputCostCNY
				analysis.Totals.OutputCostCNY += statCopy.OutputCostCNY
				analysis.Totals.CacheReadCostCNY += statCopy.CacheReadCostCNY
				analysis.Totals.CacheCreationCostCNY += statCopy.CacheCreationCostCNY
				analysis.Totals.CostCNY += statCopy.CostCNY
			}
		}
		analysis.Totals.InputTokens += statCopy.InputTokens
		analysis.Totals.OutputTokens += statCopy.OutputTokens
		analysis.Totals.CacheReadInputTokens += statCopy.CacheReadTokens
		analysis.Totals.CacheCreationInputTokens += statCopy.CacheCreationTokens
		analysis.Totals.ServerToolUseRequests += statCopy.ServerToolUseRequests
		analysis.Totals.TotalTokens += statCopy.TotalTokens
		analysis.Totals.Credits += statCopy.Credits
		analysis.Totals.RequestCount += statCopy.RequestCount
		analysis.Totals.TotalRoundTripMs += statCopy.TotalRoundTripMs
		analysis.ByModel = append(analysis.ByModel, statCopy)
	}
	analysis.Totals.BillableInputTokens = analysis.Totals.InputTokens + analysis.Totals.CacheCreationInputTokens
	if cacheInputTotal > 0 {
		analysis.Totals.CacheReadRatio = float64(analysis.Totals.CacheReadInputTokens) / float64(cacheInputTotal) * 100
	}
	if analysis.Totals.RequestCount > 0 && analysis.Totals.TotalRoundTripMs > 0 {
		analysis.Totals.AvgRoundTripMs = float64(analysis.Totals.TotalRoundTripMs) / float64(analysis.Totals.RequestCount)
		analysis.Totals.OutputTokensPerSec = float64(analysis.Totals.OutputTokens) / (float64(analysis.Totals.TotalRoundTripMs) / 1000.0)
	}
	if agg.ContextStats != nil {
		context := *agg.ContextStats
		context.TotalInputTokens = analysis.Totals.InputTokens
		context.TotalCacheCreationTokens = analysis.Totals.CacheCreationInputTokens
		if context.TokenEvents > 0 {
			// 平均输入按完整 prompt（未缓存输入 + 缓存读 + 缓存写）计算，跨 provider 可比。
			context.AvgInputTokens = float64(cacheInputTotal) / float64(context.TokenEvents)
			context.AvgReasoningTokens = float64(context.TotalReasoningTokens) / float64(context.TokenEvents)
		}
		if cacheInputTotal > 0 {
			context.CacheHitRate = float64(context.TotalCachedInputTokens) / float64(cacheInputTotal) * 100
		}
		if analysis.Totals.OutputTokens > 0 {
			context.ReasoningOutputRatio = float64(context.TotalReasoningTokens) / float64(analysis.Totals.OutputTokens) * 100
		}
		analysis.Context = &context
	}

	sort.Slice(analysis.ByModel, func(i, j int) bool {
		if analysis.ByModel[i].TotalTokens != analysis.ByModel[j].TotalTokens {
			return analysis.ByModel[i].TotalTokens > analysis.ByModel[j].TotalTokens
		}
		// Qoder 的 token 恒 0：同分时按估算输入的原料（ratio 和）降序，
		// 与渲染层的 EstInputTokens 排序一致，避免按 map 随机序输出。
		if analysis.ByModel[i].ContextRatioSum != analysis.ByModel[j].ContextRatioSum {
			return analysis.ByModel[i].ContextRatioSum > analysis.ByModel[j].ContextRatioSum
		}
		return analysis.ByModel[i].Model < analysis.ByModel[j].Model
	})

	for _, stat := range agg.CostProjectStats {
		statCopy := *stat
		if statCopy.CacheInputTokens > 0 {
			statCopy.CacheReadRatio = float64(statCopy.CacheReadTokens) / float64(statCopy.CacheInputTokens) * 100
		}
		analysis.ByProject = append(analysis.ByProject, statCopy)
	}
	sort.Slice(analysis.ByProject, func(i, j int) bool {
		if analysis.ByProject[i].TotalTokens == analysis.ByProject[j].TotalTokens {
			return analysis.ByProject[i].Project < analysis.ByProject[j].Project
		}
		return analysis.ByProject[i].TotalTokens > analysis.ByProject[j].TotalTokens
	})

	for _, stat := range agg.CostSessionStats {
		statCopy := *stat
		if statCopy.CacheInputTokens > 0 {
			statCopy.CacheReadRatio = float64(statCopy.CacheReadTokens) / float64(statCopy.CacheInputTokens) * 100
		}
		analysis.BySession = append(analysis.BySession, statCopy)
	}
	sort.Slice(analysis.BySession, func(i, j int) bool {
		if analysis.BySession[i].TotalTokens == analysis.BySession[j].TotalTokens {
			return analysis.BySession[i].SessionID < analysis.BySession[j].SessionID
		}
		return analysis.BySession[i].TotalTokens > analysis.BySession[j].TotalTokens
	})

	for _, stat := range agg.CostAgentStats {
		statCopy := *stat
		if statCopy.CacheInputTokens > 0 {
			statCopy.CacheReadRatio = float64(statCopy.CacheReadTokens) / float64(statCopy.CacheInputTokens) * 100
		}
		analysis.ByAgent = append(analysis.ByAgent, statCopy)
	}
	sort.Slice(analysis.ByAgent, func(i, j int) bool {
		if analysis.ByAgent[i].TotalTokens == analysis.ByAgent[j].TotalTokens {
			return analysis.ByAgent[i].AgentID < analysis.ByAgent[j].AgentID
		}
		return analysis.ByAgent[i].TotalTokens > analysis.ByAgent[j].TotalTokens
	})

	sort.Slice(analysis.BudgetTimeline, func(i, j int) bool {
		return analysis.BudgetTimeline[i].Timestamp < analysis.BudgetTimeline[j].Timestamp
	})
	if len(analysis.ByProject) > 50 {
		analysis.ByProject = analysis.ByProject[:50]
	}
	if len(analysis.BySession) > 50 {
		analysis.BySession = analysis.BySession[:50]
	}
	if len(analysis.ByAgent) > 50 {
		analysis.ByAgent = analysis.ByAgent[:50]
	}
	if len(analysis.BudgetTimeline) > 200 {
		analysis.BudgetTimeline = analysis.BudgetTimeline[:200]
	}

	agg.CostAnalysis = analysis
}
