package main

import (
	"embed"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"

	"gopkg.in/yaml.v3"
)

//go:embed rules/prompts.yml
var embeddedPromptFilters embed.FS

const defaultPromptFiltersName = "prompts.yml"

// promptFilter 用户可配置的提示词过滤规则（~/.cc-insights/prompts.yml 覆盖内置）。
type promptFilter struct {
	Name   string `yaml:"name"`
	Match  string `yaml:"match"`
	Action string `yaml:"action"` // unwrap | drop
	With   string `yaml:"with"`
	Origin string `yaml:"origin"`

	re *regexp.Regexp
}

type promptFilterConfig struct {
	Rules []promptFilter `yaml:"rules"`
}

var (
	promptFiltersMu          sync.Mutex // collectSessionFiles 多 worker 并发调用，缓存读写需加锁
	cachedPromptFiltersKey   string
	cachedPromptFiltersValue []promptFilter
)

func defaultExternalPromptFiltersPath() (string, bool) {
	homeDir, err := insightsHomeDir()
	if err != nil || homeDir == "" {
		return "", false
	}
	path := filepath.Join(homeDir, ".cc-insights", defaultPromptFiltersName)
	if info, err := os.Stat(path); err == nil && !info.IsDir() {
		return path, true
	}
	return "", false
}

func loadPromptFiltersData() (string, []byte, error) {
	if defaultPath, ok := defaultExternalPromptFiltersPath(); ok {
		data, err := os.ReadFile(defaultPath)
		if err != nil {
			return "", nil, fmt.Errorf("读取提示词过滤规则失败: %w", err)
		}
		return defaultPath, data, nil
	}
	data, err := embeddedPromptFilters.ReadFile("rules/" + defaultPromptFiltersName)
	if err != nil {
		return "", nil, fmt.Errorf("读取内置提示词过滤规则失败: %w", err)
	}
	return "embedded", data, nil
}

// currentPromptFilters 加载并编译过滤规则（结果按数据内容缓存）。
func currentPromptFilters() ([]promptFilter, error) {
	promptFiltersMu.Lock()
	defer promptFiltersMu.Unlock()
	_, data, err := loadPromptFiltersData()
	if err != nil {
		return nil, err
	}
	key := fmt.Sprint(len(data)) + ":" + fmt.Sprint(data)
	if key == cachedPromptFiltersKey {
		return cachedPromptFiltersValue, nil
	}
	var cfgPrompt promptFilterConfig
	if err := yaml.Unmarshal(data, &cfgPrompt); err != nil {
		return nil, fmt.Errorf("解析提示词过滤规则失败: %w", err)
	}
	rules := make([]promptFilter, 0, len(cfgPrompt.Rules))
	for _, rule := range cfgPrompt.Rules {
		if strings.TrimSpace(rule.Match) == "" {
			continue
		}
		re, err := regexp.Compile(rule.Match)
		if err != nil {
			return nil, fmt.Errorf("规则 %q 的正则无效: %w", rule.Name, err)
		}
		rule.re = re
		if rule.Action == "" {
			rule.Action = "drop"
		}
		rules = append(rules, rule)
	}
	cachedPromptFiltersKey = key
	cachedPromptFiltersValue = rules
	return rules, nil
}

// applyPromptFilters 依次应用用户规则；返回处理后的文本、origin 与是否保留。
func applyPromptFilters(text string) (string, string, bool, error) {
	rules, err := currentPromptFilters()
	if err != nil {
		return text, "", true, err
	}
	origin := ""
	for _, rule := range rules {
		if !rule.re.MatchString(text) {
			continue
		}
		switch rule.Action {
		case "unwrap":
			replaced := rule.re.ReplaceAllString(text, rule.With)
			if strings.TrimSpace(replaced) == "" {
				return "", origin, false, nil
			}
			if rule.Origin != "" {
				origin = rule.Origin
			}
			text = strings.TrimSpace(replaced)
		default: // drop
			return "", origin, false, nil
		}
	}
	return text, origin, true, nil
}
