package main

import (
	"flag"
	"fmt"
	"net/http"
	"os"
	"sort"
	"strings"
	"time"
)

type browserCounts struct {
	Total             int `json:"total"`
	Navigate          int `json:"navigate"`
	Interact          int `json:"interact"`
	Open              int `json:"open"`
	Find              int `json:"find"`
	Search            int `json:"search"`
	Fetch             int `json:"fetch"`
	Other             int `json:"other"`
	Success           int `json:"success"`
	Failed            int `json:"failed"`
	Unknown           int `json:"unknown"`
	NavigationSuccess int `json:"navigation_success"`
	NavigationFailed  int `json:"navigation_failed"`
	NavigationUnknown int `json:"navigation_unknown"`
}

func (c *browserCounts) add(e browserEvent) {
	c.Total++
	switch e.Kind {
	case "navigate":
		c.Navigate++
		switch e.Status {
		case "success":
			c.NavigationSuccess++
		case "failed":
			c.NavigationFailed++
		default:
			c.NavigationUnknown++
		}
	case "interact":
		c.Interact++
	case "open":
		c.Open++
	case "find":
		c.Find++
	case "fetch":
		c.Fetch++
	case "search":
		c.Search++
	default:
		c.Other++
	}
	switch e.Status {
	case "success":
		c.Success++
	case "failed":
		c.Failed++
	default:
		c.Unknown++
	}
}

type browserRecord struct {
	At       time.Time `json:"at"`
	Provider Provider  `json:"provider"`
	Project  string    `json:"project"`
	Tool     string    `json:"tool"`
	Domain   string    `json:"domain"`
	Kind     string    `json:"kind"`
	Status   string    `json:"status"`
}
type browserReport struct {
	browserCounts
	UniquePages       int                       `json:"unique_pages"`
	UniqueDomains     int                       `json:"unique_domains"`
	RepeatNavigations int                       `json:"repeat_navigations"`
	WithoutDomain     int                       `json:"without_domain"`
	Providers         map[string]*browserCounts `json:"providers"`
	Domains           map[string]*browserCounts `json:"domains"`
	Projects          map[string]*browserCounts `json:"projects"`
	Days              map[string]*browserCounts `json:"days"`
	Tools             map[string]*browserCounts `json:"tools"`
	Records           []browserRecord           `json:"records"`
}

func addBrowserGroup(m map[string]*browserCounts, key string, e browserEvent) {
	if m[key] == nil {
		m[key] = &browserCounts{}
	}
	m[key].add(e)
}
func browserStats(c Config, tf TimeFilter, domain, project string, limit int) (*browserReport, error) {
	providers := browserProviders
	if c.Provider == ProviderAll && c.DataDirExplicit {
		return nil, fmt.Errorf("%s", tr("自定义数据目录需要指定单个渠道"))
	}
	if c.Provider != ProviderAll {
		switch c.Provider {
		case ProviderClaude, ProviderCodex, ProviderDsh:
			providers = []Provider{c.Provider}
		default:
			return nil, fmt.Errorf("%s", tr("AI 浏览器统计支持 codex、claude、dsh、all"))
		}
	}
	domain = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(domain), "."))
	report := &browserReport{Providers: map[string]*browserCounts{}, Domains: map[string]*browserCounts{}, Projects: map[string]*browserCounts{}, Days: map[string]*browserCounts{}, Tools: map[string]*browserCounts{}, Records: []browserRecord{}}
	pages, hosts := map[string]bool{}, map[string]bool{}
	for _, provider := range providers {
		events, err := loadBrowserEvents(c, provider)
		if err != nil {
			return nil, err
		}
		report.Providers[string(provider)] = &browserCounts{}
		for _, e := range events {
			if !tf.Contains(e.At) || !matchContains(project, e.Project) || domain != "" && e.Domain != domain && !strings.HasSuffix(e.Domain, "."+domain) {
				continue
			}
			report.add(e)
			addBrowserGroup(report.Providers, string(provider), e)
			addBrowserGroup(report.Projects, strings.ToLower(firstNonEmpty(e.Project, tr("未记录"))), e)
			addBrowserGroup(report.Tools, e.Tool, e)
			addBrowserGroup(report.Days, e.At.Local().Format("2006-01-02"), e)
			if e.Domain != "" {
				addBrowserGroup(report.Domains, e.Domain, e)
			}
			if e.Kind == "navigate" {
				if e.Page == "" {
					report.WithoutDomain++
				} else {
					if pages[e.Page] {
						report.RepeatNavigations++
					}
					pages[e.Page] = true
					hosts[e.Domain] = true
				}
			}
			report.Records = append(report.Records, browserRecord{e.At, provider, e.Project, e.Tool, e.Domain, e.Kind, e.Status})
		}
	}
	report.UniquePages = len(pages)
	report.UniqueDomains = len(hosts)
	sort.SliceStable(report.Records, func(i, j int) bool {
		a, b := report.Records[i], report.Records[j]
		if (a.Kind == "navigate") != (b.Kind == "navigate") {
			return a.Kind == "navigate"
		}
		return a.At.After(b.At)
	})
	if len(report.Records) > limit {
		report.Records = report.Records[:limit]
	}
	return report, nil
}

var cmdNet = &Command{
	Name: "net", Short: "AI 浏览器导航、交互与联网记录",
	Long:     "仅分析智能体工具日志，默认合并 Codex、Claude Code 和 DSH。导航次数包括失败和结果未知的尝试，不包含搜索、抓取或普通交互。",
	Examples: []string{"cc-insights net -p 30d", "cc-insights net --provider codex --domain github.com -j"},
	Flags: func(fs *flag.FlagSet, o *cliOptions) {
		registerCommonAnalysisFlags(fs, o)
		fs.StringVar(&o.Domain, "domain", "", "域名及子域名")
		fs.StringVar(&o.Project, "project", "", "按项目目录名筛选")
	},
	Run: func(o cliOptions) error {
		tf, _, err := timeFilterFromCLIOptions(o)
		if err != nil {
			return err
		}
		if !o.ProviderExplicit && !o.DataDirExplicit {
			o.Provider = ProviderAll
		}
		r, err := browserStats(o.Config, tf, o.Domain, o.Project, o.Limit)
		if err != nil {
			return err
		}
		if o.Format == "json" {
			return outputCLI(r, "json", os.Stdout)
		}
		if o.Format != "table" && o.Format != "markdown" && o.Format != "md" {
			return fmt.Errorf(tr("不支持的格式 %q"), o.Format)
		}
		fmt.Printf(tr("AI 浏览器导航 %d 次（成功 %d · 失败 %d · 未知 %d）\n可识别页面 %d · 域名 %d · 重复导航 %d · 无网址 %d\n浏览器交互 %d · 搜索 %d · 联网打开 %d · 页内查找 %d · 抓取 %d · 其他联网 %d\n\n"), r.Navigate, r.NavigationSuccess, r.NavigationFailed, r.NavigationUnknown, r.UniquePages, r.UniqueDomains, r.RepeatNavigations, r.WithoutDomain, r.Interact, r.Search, r.Open, r.Find, r.Fetch, r.Other)
		fmt.Println(tr("| 渠道 | 导航 | 交互 | 搜索 | 联网打开 | 抓取 |\n|---|---:|---:|---:|---:|---:|"))
		for _, p := range browserProviders {
			if v := r.Providers[string(p)]; v != nil {
				fmt.Printf("| %s | %d | %d | %d | %d | %d |\n", p, v.Navigate, v.Interact, v.Search, v.Open, v.Fetch)
			}
		}
		var hosts []string
		for host, counts := range r.Domains {
			if counts.Navigate > 0 {
				hosts = append(hosts, host)
			}
		}
		sort.Slice(hosts, func(i, j int) bool {
			a, b := r.Domains[hosts[i]].Navigate, r.Domains[hosts[j]].Navigate
			if a == b {
				return hosts[i] < hosts[j]
			}
			return a > b
		})
		if len(hosts) > 0 {
			fmt.Println(tr("\n| 导航域名 | 尝试 | 成功 | 失败 | 未知 |\n|---|---:|---:|---:|---:|"))
			for _, host := range hosts[:min(o.Limit, len(hosts))] {
				count := r.Domains[host]
				fmt.Printf("| %s | %d | %d | %d | %d |\n", host, count.Navigate, count.NavigationSuccess, count.NavigationFailed, count.NavigationUnknown)
			}
		}
		fmt.Println(tr("\n近期记录（导航优先）"))
		for _, row := range r.Records {
			fmt.Printf("%s  %s  %s  %s  %s  %q  %q\n", row.At.Local().Format("2006-01-02 15:04"), row.Provider, row.Kind, row.Status, firstNonEmpty(row.Domain, "—"), row.Project, row.Tool)
		}
		return nil
	},
}

func handleBrowserAPI(w http.ResponseWriter, r *http.Request) {
	filter, err := parseAnalysisFilter(r)
	if err != nil {
		sendInteractiveError(w, err.Error(), 400)
		return
	}
	c := cfg
	if !c.DataDirExplicit {
		c.Provider = ProviderAll
	}
	if r.URL.Query().Get("provider") != "" {
		c.Provider = filter.Provider
	}
	report, err := browserStats(c, filter.TimeFilter, r.URL.Query().Get("domain"), filter.Project, 100)
	if err != nil {
		sendInteractiveError(w, err.Error(), 400)
		return
	}
	sendJSON(w, APIResponse{Success: true, Data: report})
}
