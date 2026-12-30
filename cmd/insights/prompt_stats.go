package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

var promptZone = time.FixedZone("Asia/Shanghai", 8*3600)
var promptLabel = regexp.MustCompile(`^[\pL\pN_-]{1,64}$`)

type promptSummary struct {
	Version   int                 `json:"v"`
	Device    string              `json:"device"`
	Generated string              `json:"generated_at"`
	Zone      string              `json:"tz"`
	Channels  map[Provider]string `json:"channels"`
	Rows      []*promptDay        `json:"rows"`
}

type promptDay struct {
	Device     string         `json:"device"`
	Provider   Provider       `json:"provider"`
	Date       string         `json:"date"`
	Raw        int            `json:"raw_messages"`
	Prompts    int            `json:"prompts"`
	Characters int            `json:"characters"`
	Kinds      map[string]int `json:"kinds"`
	Hourly     [24]int        `json:"hourly"`
	Topics     map[string]int `json:"topics,omitempty"`
	Inferred   map[string]int `json:"inferred,omitempty"`
}

type promptEvidence struct {
	humanMessage
	Topic    string `json:"topic,omitempty"`
	Inferred bool   `json:"inferred,omitempty"`
}

func filterHumanMessages(msgs []humanMessage, o cliOptions) []humanMessage {
	if o.Session == "" && o.Project == "" {
		return msgs
	}
	out := msgs[:0]
	for _, m := range msgs {
		if (o.Session == "" || m.Session == o.Session) && matchContains(o.Project, m.Project) {
			out = append(out, m)
		}
	}
	return out
}

func promptWindow(o cliOptions, now time.Time) (TimeFilter, error) {
	if o.Start != "" || o.End != "" {
		start, e1 := time.ParseInLocation(time.DateOnly, o.Start, promptZone)
		end, e2 := time.ParseInLocation(time.DateOnly, o.End, promptZone)
		if e1 != nil || e2 != nil || end.Before(start) {
			return TimeFilter{}, fmt.Errorf("%s", tr("请按 YYYY-MM-DD 指定有效的 --start 和 --end"))
		}
		end = end.AddDate(0, 0, 1).Add(-time.Nanosecond)
		return TimeFilter{Start: &start, End: &end}, nil
	}
	if !o.TimeRangeExplicit || o.Preset == "all" {
		return TimeFilter{}, nil
	}
	days := map[string]int{"24h": 1, "7d": 7, "30d": 30, "90d": 90}[o.Preset]
	if days == 0 {
		return TimeFilter{}, fmt.Errorf("%s", tr("无效的 --preset"))
	}
	t := now.In(promptZone)
	start := time.Date(t.Year(), t.Month(), t.Day()+1-days, 0, 0, 0, 0, promptZone)
	end := start.AddDate(0, 0, days).Add(-time.Nanosecond)
	return TimeFilter{Start: &start, End: &end}, nil
}

func runPromptExport(w io.Writer, o cliOptions) error {
	if !o.Prompts || o.PromptStats == o.PromptDetails || o.Export != "" || o.Daily {
		return fmt.Errorf("%s", tr("--prompts 需单选 --prompt-stats 或 --prompt-details，不能同时使用 --export 或 --daily"))
	}
	if o.PromptStats && (!promptLabel.MatchString(o.Device) || o.PromptContext || o.PromptKind != "" || o.PromptTopic != "" || o.InferredOnly) {
		return fmt.Errorf("%s", tr("摘要需要 --device（1–64 个字母、数字、下划线或短横线），不接受明细参数"))
	}
	single := o.ProviderExplicit && o.Provider != ProviderAll && o.Provider != ProviderAuto
	if o.DataDirExplicit && !single {
		return fmt.Errorf("%s", tr("--data 需要指定单一 --provider"))
	}
	if o.PromptDetails && (!single || o.Start == "" || o.End == "") {
		return fmt.Errorf("%s", tr("本机明细需要单一 --provider 和 --start、--end"))
	}
	if (o.PromptTopic != "" || o.InferredOnly) && o.TopicRules == "" {
		return fmt.Errorf("%s", tr("主题筛选需要 --topic-rules"))
	}
	now := time.Now().UTC()
	tf, err := promptWindow(o, now)
	if err != nil {
		return err
	}
	rules, err := loadPromptTopics(o.TopicRules)
	if err != nil {
		return err
	}
	var targets []humanExportTarget
	for _, p := range allMergeProviderList {
		if single {
			if p == o.Provider {
				targets = append(targets, humanExportTarget{p, o.DataDir})
			}
		} else {
			targets = append(targets, humanExportTarget{p, defaultDataDirForProvider(p)})
		}
	}
	if len(targets) == 0 {
		return fmt.Errorf("%s", tr("不支持该渠道"))
	}
	report := promptSummary{1, o.Device, now.Format(time.RFC3339), "+08:00", map[Provider]string{}, []*promptDay{}}
	enc := json.NewEncoder(w)
	ok := false
	for _, target := range targets {
		msgs, err := collectHumanTarget(target, TimeFilter{})
		if err != nil {
			status := "error"
			if os.IsNotExist(err) {
				status = "missing"
			}
			report.Channels[target.provider] = status
			if o.PromptDetails {
				return fmt.Errorf("%s: %s", target.provider, status)
			}
			continue
		}
		ok = true
		report.Channels[target.provider] = "ok"
		if err := report.addChannel(enc, target.provider, filterHumanMessages(msgs, o), tf, o, rules); err != nil {
			return err
		}
	}
	if o.PromptStats {
		if err := enc.Encode(report); err != nil {
			return err
		}
	}
	if !ok {
		return fmt.Errorf("%s", tr("没有成功采集的渠道"))
	}
	return nil
}

// 原始条数沿用人类消息导出口径。去重和主题推断在日期与明细筛选之前完成。
func (r *promptSummary) addChannel(enc *json.Encoder, p Provider, msgs []humanMessage, tf TimeFilter, o cliOptions, rules []promptTopicRule) error {
	sort.SliceStable(msgs, func(i, j int) bool { return msgs[i].Time < msgs[j].Time })
	anchors := map[string]promptAnchor{}
	type key struct{ provider, session, text string }
	seen := map[key]bool{}
	var last string
	var day *promptDay
	for _, m := range msgs {
		ts, err := time.Parse(time.RFC3339, m.Time)
		if err != nil {
			return err
		}
		t := ts.In(promptZone)
		if tf.End != nil && t.After(*tf.End) {
			break
		}
		inRange := tf.Contains(t)
		if inRange && o.PromptStats {
			date := t.Format(time.DateOnly)
			if day == nil || day.Date != date {
				day = &promptDay{Device: o.Device, Provider: p, Date: date, Kinds: map[string]int{}}
				if len(rules) > 0 {
					day.Topics = map[string]int{}
					day.Inferred = map[string]int{}
				}
				r.Rows = append(r.Rows, day)
			}
			day.Raw++
		}
		m.Text = strings.TrimSpace(m.Text)
		if m.Subagent || strings.HasSuffix(m.Provider, ":sub") || (m.Origin != "" && m.Origin != "manual") || m.Text == "" {
			continue
		}
		if m.Time != last {
			clear(seen)
			last = m.Time
		}
		k := key{m.Provider, m.Session, m.Text}
		if seen[k] {
			continue
		}
		seen[k] = true
		n := utf8.RuneCountInString(m.Text)
		e := promptEvidence{humanMessage: m}
		if len(rules) > 0 {
			e.Topic, e.Inferred = classifyPromptTopic(rules, anchors, m, t, n)
		}
		if !inRange {
			continue
		}
		if o.PromptDetails {
			if (o.PromptKind != "" && m.Kind != o.PromptKind) || (o.PromptTopic != "" && o.PromptTopic != e.Topic) || (o.InferredOnly && !e.Inferred) {
				continue
			}
			e.Time = t.Format(time.RFC3339)
			if !o.PromptContext {
				e.Context = ""
			}
			if err := enc.Encode(e); err != nil {
				return err
			}
			continue
		}
		day.Prompts++
		day.Characters += n
		day.Kinds[m.Kind]++
		day.Hourly[t.Hour()]++
		if e.Topic != "" {
			day.Topics[e.Topic]++
		}
		if e.Inferred {
			day.Inferred[e.Topic]++
		}
	}
	return nil
}
