package main

import (
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"strings"
	"time"
)

type promptTopicRule struct {
	Name    string `json:"name"`
	Pattern string `json:"pattern"`
	re      *regexp.Regexp
}

func loadPromptTopics(path string) ([]promptTopicRule, error) {
	if path == "" {
		return nil, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("%s", tr("无法读取 --topic-rules"))
	}
	var rules []promptTopicRule
	if json.Unmarshal(data, &rules) != nil || len(rules) == 0 {
		return nil, fmt.Errorf("%s", tr("--topic-rules 需要非空 JSON 数组"))
	}
	names := map[string]bool{"other": true}
	for i, r := range rules {
		re, err := regexp.Compile("(?i)" + r.Pattern)
		if !promptLabel.MatchString(r.Name) || names[r.Name] || err != nil || re.MatchString("") {
			return nil, fmt.Errorf(tr("--topic-rules 第 %d 条名称或正则无效"), i+1)
		}
		names[r.Name] = true
		rules[i].re = re
	}
	return rules, nil
}

type promptAnchor struct {
	topic string
	at    time.Time
}

func classifyPromptTopic(rules []promptTopicRule, anchors map[string]promptAnchor, m humanMessage, t time.Time, n int) (string, bool) {
	text := m.Text
	const marker = "## My request:"
	if i := strings.LastIndex(text, marker); i >= 0 {
		text = text[i+len(marker):]
	} else {
		for _, s := range []string{"## Referenced chats", "<environment_context>", "<response-annotations>"} {
			text, _, _ = strings.Cut(text, s)
		}
	}
	runes := []rune(text)
	text = strings.ToLower(string(runes[:min(len(runes), 6000)]))
	best, topic := 0, "other"
	for _, r := range rules {
		hits := map[string]bool{}
		for _, s := range r.re.FindAllString(text, -1) {
			hits[s] = true
		}
		if len(hits) > best {
			best, topic = len(hits), r.Name
		}
	}
	if m.Session != "" {
		if best > 0 {
			anchors[m.Session] = promptAnchor{topic, t}
		} else if n <= 32 && (m.Kind == "followup" || m.Kind == "continue" || m.Kind == "approval") {
			a := anchors[m.Session]
			if dt := t.Sub(a.at); dt > 0 && dt <= 30*time.Minute {
				return a.topic, true
			}
		} else {
			delete(anchors, m.Session)
		}
	}
	return topic, false
}
