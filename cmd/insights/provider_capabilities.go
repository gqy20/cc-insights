package main

// ProviderCapabilities 描述某渠道日志能提供的口径，用于区分“数值为 0”和“源数据没有该字段”。
type ProviderCapabilities struct {
	Provider               string `json:"provider"`
	Label                  string `json:"label"`
	ConfirmedFailureSignal string `json:"confirmed_failure_signal"`
	FailureNote            string `json:"failure_note,omitempty"`
	CacheRead              bool   `json:"cache_read"`
	CacheWrite             bool   `json:"cache_write"`
	CacheNote              string `json:"cache_note,omitempty"`
}

func providerCapabilitiesFor(provider string) ProviderCapabilities {
	return locale(cfg.Language).providerCapabilitiesFor(provider)
}

func (lang locale) providerCapabilitiesFor(provider string) ProviderCapabilities {
	p := Provider(provider)
	base := ProviderCapabilities{Provider: string(p), Label: providerTitle(string(p))}
	switch p {
	case ProviderClaude:
		base.ConfirmedFailureSignal = "tool_result.is_error"
		base.CacheRead = true
		base.CacheWrite = true
	case ProviderCodex:
		base.ConfirmedFailureSignal = lang.text("exec_command_end exit_code/status、item_completed 结构化字段")
		base.CacheRead = true
		base.CacheWrite = false
		base.CacheNote = lang.text("日志只上报 cached_input_tokens，源数据没有缓存写字段")
	case ProviderOpenCode:
		base.ConfirmedFailureSignal = "part.state.status=error / state.error / metadata.exit"
		base.CacheRead = true
		base.CacheWrite = true
	case ProviderPi:
		base.ConfirmedFailureSignal = "toolResult.isError"
		base.CacheRead = true
		base.CacheWrite = true
	case ProviderZcode:
		base.ConfirmedFailureSignal = "tool_usage.status/error_type/exit_code"
		base.CacheRead = true
		base.CacheWrite = true
	case ProviderQoder:
		base.ConfirmedFailureSignal = lang.text("tool_result.is_error（Claude 兼容 schema）")
		base.CacheRead = false
		base.CacheWrite = false
		base.CacheNote = lang.text("官方不下发 token，缓存字段恒为 0；消耗以 credits 展示")
	case ProviderDsh:
		base.ConfirmedFailureSignal = lang.text("tool/result.message.isError、顶层 error.name/code")
		base.FailureNote = lang.text("pwsh 的非零退出码不一定写入 isError，确认失败率可能偏保守")
		base.CacheRead = true
		base.CacheWrite = false
		base.CacheNote = lang.text("原始 usage 只有 input/output/cacheRead/total，无缓存写字段")
	case ProviderAll:
		base.ConfirmedFailureSignal = lang.text("按各渠道各自的结构化失败信号")
		base.CacheRead = true
		base.CacheWrite = false
		base.CacheNote = lang.text("合并视图包含未提供缓存写字段的渠道（如 Codex/DSH），缓存写不完整")
	default:
		base.ConfirmedFailureSignal = "unknown"
		base.CacheRead = false
		base.CacheWrite = false
		base.CacheNote = lang.text("未知渠道，字段口径未确认")
	}
	return base
}

func providerCapabilitiesList(providers []string) []ProviderCapabilities {
	return locale(cfg.Language).providerCapabilitiesList(providers)
}

func (lang locale) providerCapabilitiesList(providers []string) []ProviderCapabilities {
	out := make([]ProviderCapabilities, 0, len(providers))
	for _, provider := range providers {
		out = append(out, lang.providerCapabilitiesFor(provider))
	}
	return out
}
