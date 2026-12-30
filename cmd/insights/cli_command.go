package main

import (
	"fmt"
)

func buildCLICommandReport(data *DashboardData, limit int) cliCommandReport {
	return locale(cfg.Language).buildCLICommandReport(data, limit)
}

func (lang locale) buildCLICommandReport(data *DashboardData, limit int) cliCommandReport {
	report := cliCommandReport{Provider: data.Provider, TimeRange: data.TimeRange}
	if data.CommandAnalysis == nil {
		return report
	}

	report.RepeatedFailures = limitSlice(data.CommandAnalysis.RepeatedFailures, limit)
	if lang == "en" && len(report.RepeatedFailures) > 0 {
		report.RepeatedFailures = append([]RepeatedCommandFailure(nil), report.RepeatedFailures...)
		for i := range report.RepeatedFailures {
			r := &report.RepeatedFailures[i]
			r.Command = lang.commandLabel(r.Command)
		}
	}
	report.ByFamily = limitSlice(data.CommandAnalysis.BashFamilies, limit)
	report.ByCommand = limitSlice(data.CommandAnalysis.BashCommands, limit)
	report.RiskyCommands = limitSlice(data.CommandAnalysis.RiskyCommands, limit)
	report.TotalCommands = len(data.CommandAnalysis.BashCommands)
	for _, cmd := range data.CommandAnalysis.BashCommands {
		report.TotalCalls += cmd.CallCount
	}
	report.Insights = lang.buildCommandInsights(report)
	return report
}

func (lang locale) buildCommandInsights(report cliCommandReport) []string {
	if report.TotalCalls == 0 {
		return []string{lang.text("当前时间范围内没有 Bash 命令统计。")}
	}
	insights := []string{
		fmt.Sprintf(lang.text("共统计到 %s 次 Bash 调用，覆盖 %s 个具体命令。"), formatInt(report.TotalCalls), formatInt(report.TotalCommands)),
	}
	if len(report.ByFamily) > 0 {
		top := report.ByFamily[0]
		insights = append(insights, fmt.Sprintf(lang.text("最活跃的命令族是 %s，共 %s 次，失败率 %.1f%%。"), top.Family, formatInt(top.CallCount), top.FailureRate))
	}
	if len(report.RiskyCommands) > 0 {
		top := report.RiskyCommands[0]
		insights = append(insights, fmt.Sprintf(lang.text("最高风险命令是 %s，风险等级 %s。"), top.CommandName, top.RiskLevel))
	}
	return insights
}
