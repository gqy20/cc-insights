package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/url"
	"path/filepath"
	"strings"
	"time"
)

// URL 只在解析期间存在。路径参与去重但不写入报告或索引。
type browserEvent struct {
	Identity                                  string
	At                                        time.Time
	Kind, Tool, Domain, Page, Project, Status string
}
type browserLog struct {
	project string
	events  []browserEvent
	seen    map[string]int
}

func pageKey(raw string) (string, string) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return "", ""
	}
	host := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	path := u.EscapedPath()
	if path == "" {
		path = "/"
	}
	return host, fmt.Sprintf("%x", sha256.Sum256([]byte(u.Scheme+"://"+strings.ToLower(u.Host)+path)))
}

func browserKind(name string) string {
	n := strings.ToLower(name)
	parts := strings.Split(n, "__")
	op := parts[len(parts)-1]
	switch op {
	case "web_search", "websearch", "web_search_exa":
		return "search"
	case "webfetch", "web_fetch":
		return "fetch"
	case "browser_navigate", "browser_navigate_back", "browser_navigate_forward", "browser_open", "browser_open_url":
		return "navigate"
	}
	if strings.HasPrefix(op, "browser_") {
		return "interact"
	}
	if len(parts) >= 3 {
		server := parts[len(parts)-2]
		switch server {
		case "chrome", "chrome-devtools", "chrome_devtools", "playwright", "playwright_extension", "claude_browser":
			switch op {
			case "navigate_page", "new_page", "navigate", "goto":
				return "navigate"
			}
			return "interact"
		}
	}
	return ""
}
func (s *browserLog) add(id, tool, kind, raw, status string, at time.Time) {
	if kind == "" || at.IsZero() {
		return
	}
	if id != "" {
		if i, ok := s.seen[id]; ok {
			if s.events[i].Domain == "" {
				s.events[i].Domain, s.events[i].Page = pageKey(raw)
			}
			s.finish(id, status)
			return
		}
		if s.seen == nil {
			s.seen = map[string]int{}
		}
		s.seen[id] = len(s.events)
	}
	host, key := pageKey(raw)
	var identity string
	if id != "" {
		identity = fmt.Sprintf("%x", sha256.Sum256([]byte(at.UTC().Format(time.RFC3339Nano)+"\x00"+id)))
	}
	s.events = append(s.events, browserEvent{Identity: identity, At: at, Kind: kind, Tool: tool, Domain: host, Page: key, Project: s.project, Status: browserStatus(status)})
}
func browserStatus(status string) string {
	switch strings.ToLower(status) {
	case "completed", "success", "succeeded":
		return "success"
	case "failed", "error", "cancelled", "canceled":
		return "failed"
	}
	return "unknown"
}
func (s *browserLog) finish(id, status string) {
	if i, ok := s.seen[id]; ok && browserStatus(status) != "unknown" {
		if s.events[i].Status != "failed" {
			s.events[i].Status = browserStatus(status)
		}
	}
}
func resultStatus(failed bool) string {
	if failed {
		return "failed"
	}
	return "success"
}
func (s *browserLog) call(id, name string, args json.RawMessage, status string, t time.Time) {
	kind := browserKind(name)
	if kind == "" {
		return
	}
	var input struct {
		URL    string
		Type   string
		Action string
	}
	if len(args) > 0 && args[0] == '"' {
		args = []byte(rawCodexString(args))
	}
	json.Unmarshal(args, &input)
	if strings.HasSuffix(name, "browser_tabs") && input.Action == "new" && input.URL != "" {
		kind = "navigate"
	}
	s.add(id, name, kind, input.URL, status, t)
}
func projectLabel(path string) string {
	if path == "" {
		return ""
	}
	return filepath.Base(strings.ReplaceAll(path, "\\", "/"))
}

func (s *browserLog) codex(line []byte) {
	// 先排除大段消息正文，不能把引用的网页或脚本字符串当成工具调用。
	head := line[:min(384, len(line))]
	if bytes.Contains(head, []byte("_call_output")) {
		relevant := false
		for id := range s.seen {
			if bytes.Contains(head, []byte(id)) {
				relevant = true
				break
			}
		}
		if !relevant {
			return
		}
	}
	if !bytes.Contains(head, []byte("session_meta")) && !bytes.Contains(head, []byte("turn_context")) && !bytes.Contains(head, []byte("web_search_call")) && !bytes.Contains(head, []byte("tool_call")) && !bytes.Contains(head, []byte("function_call")) && !bytes.Contains(head, []byte("item_completed")) {
		return
	}
	var r struct {
		Timestamp time.Time
		Type      string
		Payload   struct {
			Type, Name, Status, Cwd, ID      string
			CallID                           string `json:"call_id"`
			Arguments, Input, Output, Result json.RawMessage
			Action                           struct{ Type, URL string }
			Item                             struct {
				ID, Type, Server, Tool, Status string
				Arguments, Result              json.RawMessage
			}
		}
	}
	if json.Unmarshal(line, &r) != nil {
		return
	}
	p := r.Payload
	switch r.Type {
	case "session_meta", "turn_context":
		if p.Cwd != "" {
			s.project = projectLabel(p.Cwd)
		}
	case "response_item":
		switch p.Type {
		case "web_search_call":
			kind := "other_web"
			switch p.Action.Type {
			case "search", "image_query":
				kind = "search"
			case "open_page", "open":
				kind = "open"
			case "find_in_page", "find":
				kind = "find"
			}
			s.add(firstNonEmpty(p.CallID, p.ID), "web_search_call", kind, p.Action.URL, p.Status, r.Timestamp)
		case "function_call", "custom_tool_call":
			args := p.Arguments
			if len(args) == 0 {
				args = p.Input
			}
			s.call(p.CallID, p.Name, args, p.Status, r.Timestamp)
		case "function_call_output", "custom_tool_call_output":
			if _, ok := s.seen[p.CallID]; ok {
				var result struct {
					IsError bool `json:"isError"`
					Error   bool `json:"is_error"`
					Success *bool
				}
				if json.Unmarshal([]byte(rawCodexString(p.Output)), &result) == nil {
					if result.IsError || result.Error || (result.Success != nil && !*result.Success) {
						s.finish(p.CallID, "failed")
					} else if result.Success != nil {
						s.finish(p.CallID, "success")
					}
				}
			}
		}
	case "event_msg":
		if p.Type == "mcp_tool_call_end" && len(p.Result) > 0 && string(p.Result) != "null" {
			s.finish(p.CallID, resultStatus(codexResultExplicitError(p.Result)))
		}
		if p.Type == "item_completed" && p.Item.Type == "McpToolCall" {
			item := p.Item
			if codexResultExplicitError(item.Result) {
				item.Status = "failed"
			}
			s.call(item.ID, "mcp__"+item.Server+"__"+item.Tool, item.Arguments, item.Status, r.Timestamp)
		}
	}
}
func (s *browserLog) claude(line []byte) {
	if !bytes.Contains(line, []byte("tool_use")) && !bytes.Contains(line, []byte("tool_result")) {
		return
	}
	var r struct {
		Timestamp time.Time
		Cwd, Type string
		Message   struct {
			Content []struct {
				Type, Name, ID string
				ToolUseID      string `json:"tool_use_id"`
				Input          json.RawMessage
				IsError        bool `json:"is_error"`
			}
		}
	}
	if json.Unmarshal(line, &r) != nil {
		return
	}
	if r.Cwd != "" {
		s.project = projectLabel(r.Cwd)
	}
	for _, part := range r.Message.Content {
		switch part.Type {
		case "tool_use", "server_tool_use":
			if r.Type == "assistant" {
				s.call(part.ID, part.Name, part.Input, "", r.Timestamp)
			}
		case "tool_result", "web_search_tool_result", "web_fetch_tool_result":
			s.finish(part.ToolUseID, resultStatus(part.IsError))
		}
	}
}
func (s *browserLog) dsh(line []byte) {
	if !bytes.Contains(line[:min(len(line), 256)], []byte("tool/")) {
		if bytes.Contains(line[:min(len(line), 128)], []byte("session")) {
			var h dshSessionHead
			if json.Unmarshal(line, &h) == nil && h.Cwd != "" {
				s.project = projectLabel(h.Cwd)
			}
		}
		return
	}
	var r dshRecord
	if json.Unmarshal(line, &r) != nil || r.Time <= 0 {
		return
	}
	at := time.UnixMilli(r.Time).UTC()
	var res dshToolResult
	switch r.Type {
	case "tool/call":
		var call dshToolCall
		if json.Unmarshal(r.Data, &call) == nil {
			s.call(call.CallID, call.Name, []byte(call.Arguments), "", at)
		}
		return
	case "tool/result":
		if json.Unmarshal(r.Data, &res) != nil {
			return
		}
	case "tool/ptc-dispatch-start", "tool/ptc-dispatch":
		var sub dshDispatch
		if json.Unmarshal(r.Data, &sub) != nil || sub.SubCallID == "" {
			return
		}
		s.call(sub.SubCallID, sub.Name, sub.Arguments, "", at)
		if r.Type == "tool/ptc-dispatch-start" {
			return
		}
		res = sub.dshToolResult
		res.Message = sub.dshResultMessage
		res.Message.ToolCallID = sub.SubCallID
	default:
		return
	}
	s.finish(res.Message.ToolCallID, resultStatus(res.Message.IsError || res.Error.Name != "" || res.Error.Code != "" || res.ExitCode != nil && *res.ExitCode != 0))
}
func scanBrowserLog(provider Provider, path string) ([]browserEvent, error) {
	r, err := openCodexRollout(path)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	var log browserLog
	scanner := newJSONLScanner(r)
	for scanner.Scan() {
		switch provider {
		case ProviderCodex:
			log.codex(scanner.Bytes())
		case ProviderClaude:
			log.claude(scanner.Bytes())
		case ProviderDsh:
			log.dsh(scanner.Bytes())
		}
	}
	return log.events, scanner.Err()
}
