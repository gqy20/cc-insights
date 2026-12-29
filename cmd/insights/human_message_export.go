package main

import (
	"bufio"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/klauspost/compress/zstd"
)

// 人类消息导出：把各 provider 日志里真人写的那部分 user 消息整理成 JSONL，
// 供个人风格分析与微调使用。先按各 provider 自己的结构化标记判定来源
// （DSH source.kind、ZCode synthetic、Claude isMeta/isSidechain/isCompactSummary），
// 再用一层通用前缀规则剔除同一条消息里混入的系统注入。

type humanMessage struct {
	Time     string   `json:"time"`
	Provider string   `json:"provider"`
	Origin   string   `json:"origin,omitempty"`   // manual 之外还会出现 wechat 等规则标记
	Subagent bool     `json:"subagent,omitempty"` // 消息发生在子智能体会话窗口里
	Project  string   `json:"project"`
	Session  string   `json:"session"`
	Kind     string   `json:"kind"` // task | followup | correction | approval | continue
	Text     string   `json:"text"`
	Context  string   `json:"context,omitempty"` // 上一条助手回复的末尾
	Repeated bool     `json:"repeated,omitempty"`
	Redacted []string `json:"redacted,omitempty"`
}

// humanInjectedPrefixes 各 harness 注入到 user 角色里的内容开头（按各 provider 实测日志归纳）。
var humanInjectedPrefixes = []string{
	"This session is being continued", "[Request interrupted", "<system-reminder>", "<task-notification>",
	"<teammate-message", "<local-command", "<command-name>", "<command-message>", "<environment_context>",
	"<user_instructions>", "<INSTRUCTIONS>", "<permissions", "<skill", "<subagent", "<system", "<total_tokens>",
	"<task", "<ide_", "<app-context", "<collaboration", "<plugins", "<available_skills", "<send_user_message",
	"<plugin_reference", "Base directory for this skill", "Another Claude session", "# ",
}

var humanSystemReminderRe = regexp.MustCompile(`(?s)<system-reminder>.*?</system-reminder>`)

var humanSecretRules = []struct {
	kind string
	re   *regexp.Regexp
	repl string
}{
	{"secret", regexp.MustCompile(`-----BEGIN [A-Z ]*PRIVATE KEY-----[\s\S]*?(?:-----END [A-Z ]*PRIVATE KEY-----|$)`), "<redacted>"},
	{"secret", regexp.MustCompile(`\b(?:sk|ghp|gho|xox[baprs]|AKIA|ASIA)[-_][A-Za-z0-9_-]{12,}`), "<redacted>"},
	{"secret", regexp.MustCompile(`(?i)\bbearer\s+[A-Za-z0-9._\-]{16,}`), "Bearer <redacted>"},
	{"secret", regexp.MustCompile(`(?i)\b(api[_-]?key|secret|token|password|passwd|authorization)\s*[:=]\s*["']?[A-Za-z0-9_\-./+=]{12,}`), "$1=<redacted>"},
	{"email", regexp.MustCompile(`[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}`), "<email>"},
}

var humanApprovalRe = regexp.MustCompile(`^(?:(?:好的?|可以|行|ok|okay|yes|嗯+|同意|采纳|采用|接受|没问题)[，,。！!~～\s]*(?:开始[^，。]{0,8}|做吧|动手|去吧|都要做|都接受|照这个[^，。]{0,8}|按(照)?这个[^，。]{0,8})?|开始(?:吧|做|实现|改|修改|优化|处理|动手|进行|清理|补充)?|直接动手|那就[^，。]{0,10}(?:做|来|开始|按))[。！!~～\s]*$`)
var humanContinueRe = regexp.MustCompile(`^(继续|接着|go on|next)[。\s]*$`)

type humanCollector struct {
	incomplete bool
	provider   string
	subagent   bool
	tf         TimeFilter
	home       string
	seen       map[string]bool
	msgs       []humanMessage

	project, session string
	count            int // 当前会话已收集的人类消息数
	lastAssistant    string
}

func newHumanCollector(provider string, tf TimeFilter) *humanCollector {
	home, _ := os.UserHomeDir()
	return &humanCollector{provider: provider, tf: tf, home: home, seen: map[string]bool{}}
}

func (c *humanCollector) startSession(project, session string) {
	c.project, c.session, c.count, c.lastAssistant = project, session, 0, ""
}

func (c *humanCollector) setSubagent(v bool) {
	c.subagent = v
}

func (c *humanCollector) assistant(text string) {
	if strings.TrimSpace(text) != "" {
		c.lastAssistant = text
	}
}

func (c *humanCollector) user(ts time.Time, text string) {
	if ts.IsZero() {
		c.incomplete = true
		return
	}
	if !c.tf.Contains(ts) {
		return
	}
	text, human := cleanHumanText(text)
	if !human {
		return
	}
	var origin string
	var filterErr error
	text, origin, human, filterErr = applyPromptFilters(text)
	if filterErr != nil {
		Warn("提示词过滤规则应用失败，本次不启用自定义规则", "error", filterErr.Error())
		c.incomplete = true
	}
	if !human {
		return
	}
	trimmed := strings.TrimSpace(text)
	kind := "followup"
	switch {
	case c.count == 0:
		kind = "task"
	case humanApprovalRe.MatchString(trimmed):
		kind = "approval"
	case humanContinueRe.MatchString(trimmed):
		kind = "continue"
	case matchesPromptRule(text, "批评/纠偏"):
		kind = "correction"
	}
	text, redacted := redactHumanText(text, c.home)
	context, _ := redactHumanText(tailRunes(strings.TrimSpace(c.lastAssistant), 600), c.home)
	msg := humanMessage{
		Time: ts.UTC().Format(time.RFC3339), Provider: c.provider, Project: redactHome(c.project, c.home),
		Session: c.session, Kind: kind, Subagent: c.subagent, Origin: origin, Text: text, Context: context, Redacted: redacted,
	}
	if normalized := strings.Join(strings.Fields(text), " "); normalized != "" {
		msg.Repeated = c.seen[normalized]
		c.seen[normalized] = true
	}
	c.msgs = append(c.msgs, msg)
	c.count++
	c.lastAssistant = ""
}

// cleanHumanText 去掉混入的 system-reminder，并按前缀判定是否真人输入。
func cleanHumanText(text string) (string, bool) {
	cleaned := strings.TrimSpace(humanSystemReminderRe.ReplaceAllString(text, ""))
	if cleaned == "" {
		return "", false
	}
	for _, prefix := range humanInjectedPrefixes {
		if strings.HasPrefix(cleaned, prefix) {
			return "", false
		}
	}
	return cleaned, true
}

func redactHumanText(text, home string) (string, []string) {
	var kinds []string
	for _, rule := range humanSecretRules {
		if rule.re.MatchString(text) {
			text = rule.re.ReplaceAllString(text, rule.repl)
			kinds = append(kinds, rule.kind)
		}
	}
	return redactHome(text, home), kinds
}

func redactHome(text, home string) string {
	if home == "" {
		return text
	}
	if runtime.GOOS != "windows" {
		return strings.ReplaceAll(text, home, "~")
	}
	// Windows 路径大小写不敏感且正反斜杠混用（markdown 链接常见 C:/Users/...），
	// 按路径段构造不区分大小写、分隔符任意的正则整段替换。
	parts := strings.FieldsFunc(home, func(r rune) bool { return r == '\\' || r == '/' })
	if len(parts) == 0 {
		return strings.ReplaceAll(text, home, "~")
	}
	quoted := make([]string, len(parts))
	for i, part := range parts {
		quoted[i] = regexp.QuoteMeta(part)
	}
	re, err := regexp.Compile("(?i)" + strings.Join(quoted, "[/\\\\]+"))
	if err != nil {
		return strings.ReplaceAll(text, home, "~")
	}
	return re.ReplaceAllString(text, "~")
}

func tailRunes(text string, limit int) string {
	runes := []rune(text)
	if len(runes) > limit {
		return "…" + string(runes[len(runes)-limit:])
	}
	return text
}

// matchesPromptRule 复用 prompt 报告的关键词分类规则。
func matchesPromptRule(text, ruleName string) bool {
	for _, rule := range promptCategoryRules {
		if rule.name != ruleName {
			continue
		}
		for _, kw := range rule.keywords {
			if strings.Contains(text, kw) {
				return true
			}
		}
	}
	return false
}

// 按文件顺序归并，避免并发完成顺序改变同秒重复消息的保留项。
func collectSessionFiles(files []projectFileInfo, err error, scan func(path string, c *humanCollector)) ([]humanMessage, error) {
	if len(files) == 0 && err != nil {
		return nil, err
	}
	if len(files) == 0 {
		return nil, os.ErrNotExist
	}
	type result struct {
		msgs       []humanMessage
		incomplete bool
	}
	results := make([]result, len(files))
	jobs := make(chan int)
	var wg sync.WaitGroup
	for range min(runtime.GOMAXPROCS(0), 4, len(files)) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range jobs {
				c := newHumanCollector("", TimeFilter{})
				scan(files[i].AbsPath, c)
				results[i] = result{c.msgs, c.incomplete}
			}
		}()
	}
	for i := range files {
		jobs <- i
	}
	close(jobs)
	wg.Wait()
	var msgs []humanMessage
	for _, r := range results {
		if r.incomplete {
			err = errPromptScan
		}
		msgs = append(msgs, r.msgs...)
	}
	return msgs, err
}

var errPromptScan = fmt.Errorf("提示词采集不完整")

type textPart struct {
	Type string
	Text string
}

func humanTextParts(parts []textPart) string {
	var sb strings.Builder
	for _, part := range parts {
		if part.Text != "" && (part.Type == "text" || part.Type == "input_text" || part.Type == "output_text") {
			sb.WriteString(part.Text)
			sb.WriteByte('\n')
		}
	}
	return sb.String()
}

// --- Claude Code / Qoder（Claude 兼容 transcript）---

// filterHumanFiles 跳过时间范围开始前就不再修改的会话文件。append-only 会话里，
// 早于范围的记录最终仍会被逐条时间过滤，文件 mtime 只用于减少冷数据扫描。
func filterHumanFiles(files []projectFileInfo, tf TimeFilter) []projectFileInfo {
	if tf.Start == nil || len(files) == 0 {
		return files
	}
	out := make([]projectFileInfo, 0, len(files))
	for _, info := range files {
		if info.ModTime > 0 && time.Unix(info.ModTime, 0).Before(*tf.Start) {
			continue
		}
		out = append(out, info)
	}
	return out
}

func collectClaudeHumanMessages(dataDir string, tf TimeFilter, provider Provider) ([]humanMessage, error) {
	files, err := scanLogFileInfos(provider, dataDir)
	files = filterHumanFiles(files, tf)
	return collectSessionFiles(files, err, func(path string, c *humanCollector) {
		c.provider, c.tf = string(provider), tf
		f, err := os.Open(path)
		if err != nil {
			c.incomplete = true
			return
		}
		defer f.Close()
		scanner := newJSONLScanner(f)
		defer c.checkScan(scanner)
		for scanner.Scan() {
			if len(scanner.Bytes()) == 0 {
				continue
			}
			var record ProjectRecord
			if json.Unmarshal(scanner.Bytes(), &record) != nil {
				c.incomplete = true
				continue
			}
			if c.session == "" || (record.SessionID != "" && record.SessionID != c.session && !record.IsSidechain) {
				c.startSession(record.Cwd, record.SessionID)
			}
			if record.IsSidechain {
				continue
			}
			ts, _ := parseProjectRecordTimestamp(record.Timestamp)
			if record.Type == "assistant" {
				var msg AssistantMessage
				if json.Unmarshal(record.Message, &msg) == nil {
					parts := make([]textPart, 0, len(msg.Content))
					for _, part := range msg.Content {
						parts = append(parts, textPart{part.Type, part.Text})
					}
					c.assistant(humanTextParts(parts))
				}
				continue
			}
			if record.Type != "user" {
				continue
			}
			var flags struct {
				IsMeta           bool `json:"isMeta"`
				IsCompactSummary bool `json:"isCompactSummary"`
			}
			if json.Unmarshal(scanner.Bytes(), &flags) == nil && (flags.IsMeta || flags.IsCompactSummary) {
				continue
			}
			if text, ok, toolResult := extractUserPromptText(record.Message); ok && !toolResult {
				c.user(ts, text)
			}
		}
	})
}

// --- Codex / pi / DSH：逐行 JSONL ---

type codexExportItem struct {
	Type    string     `json:"type"`
	Role    string     `json:"role"`
	Content []textPart `json:"content"`
}

// agentCreatedThreads 从 Codex Desktop 的线程目录库里找出模型自建的线程（子智能体）。
// 没有该库（纯 CLI 环境）时返回空集。
func agentCreatedThreads(dataDir string) map[string]bool {
	out := map[string]bool{}
	db, err := sql.Open("sqlite", sqliteReadOnlyURI(filepath.Join(dataDir, "sqlite", "codex.db")))
	if err != nil {
		return out
	}
	defer db.Close()
	rows, err := db.Query(`select thread_id from local_thread_catalog where thread_source = 'agent_created_thread'`)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil && id != "" {
			out[id] = true
		}
	}
	return out
}

func collectCodexHumanMessages(dataDir string, tf TimeFilter) ([]humanMessage, error) {
	files, err := scanLogFileInfos(ProviderCodex, dataDir)
	files = filterHumanFiles(files, tf)
	agentThreads := agentCreatedThreads(dataDir)
	return collectSessionFiles(files, err, func(path string, c *humanCollector) {
		c.provider, c.tf = string(ProviderCodex), tf
		c.startSession("", path) // 与 parseCodexSessionFileAggregateFull 的无 ID 回退保持一致
		rc, err := openCodexRollout(path)
		if err != nil {
			c.incomplete = true
			return
		}
		defer rc.Close()
		scanner := newJSONLScanner(rc)
		defer c.checkScan(scanner)
		for scanner.Scan() {
			if len(scanner.Bytes()) == 0 {
				continue
			}
			var record struct {
				Timestamp string          `json:"timestamp"`
				Type      string          `json:"type"`
				Payload   json.RawMessage `json:"payload"`
			}
			if json.Unmarshal(scanner.Bytes(), &record) != nil {
				c.incomplete = true
				continue
			}
			if record.Type == "session_meta" {
				var meta codexSessionMeta
				if json.Unmarshal(record.Payload, &meta) != nil {
					c.incomplete = true
					continue
				}
				id := meta.sessionKey(c.session)
				if id != c.session {
					c.startSession(meta.Cwd, id)
					c.setSubagent(false)
				}
				if meta.Cwd != "" {
					c.project = meta.Cwd
				}
				c.setSubagent(c.subagent || meta.subagent(id, agentThreads))
				continue
			}
			if record.Type != "response_item" {
				continue
			}
			var item codexExportItem
			if json.Unmarshal(record.Payload, &item) != nil {
				c.incomplete = true
				continue
			}
			if item.Type != "message" {
				continue
			}
			ts, _ := parseProjectRecordTimestamp(record.Timestamp)
			switch item.Role {
			case "assistant":
				c.assistant(humanTextParts(item.Content))
			case "user":
				c.user(ts, humanTextParts(item.Content))
			}
		}
	})
}

// openCodexRollout 打开 rollout：.jsonl.zst 是单帧 zstd 整文件压缩，透明解压。
func openCodexRollout(path string) (io.ReadCloser, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	if strings.HasSuffix(path, ".zst") || strings.HasSuffix(path, ".zstd") {
		dec, err := zstd.NewReader(f, zstd.WithDecoderConcurrency(1))
		if err != nil {
			f.Close()
			return nil, err
		}
		return readCloserFunc{ReadCloser: dec.IOReadCloser(), close: func() { dec.Close(); f.Close() }}, nil
	}
	return f, nil
}

type readCloserFunc struct {
	io.ReadCloser
	close func()
}

func (r readCloserFunc) Close() error {
	r.close()
	return nil
}
func collectPiHumanMessages(dataDir string, tf TimeFilter) ([]humanMessage, error) {
	files, err := scanLogFileInfos(ProviderPi, dataDir)
	files = filterHumanFiles(files, tf)
	return collectSessionFiles(files, err, func(path string, c *humanCollector) {
		c.provider, c.tf = string(ProviderPi), tf
		c.startSession("", filepath.Base(path))
		c.forEachJSONLLine(path, func(line []byte) {
			var record piRecord
			if json.Unmarshal(line, &record) != nil {
				c.incomplete = true
				return
			}
			if record.Type == "session" {
				c.project, c.session = record.Cwd, record.ID
				return
			}
			if record.Type != "message" {
				return
			}
			ts, _ := parseProjectRecordTimestamp(record.Timestamp)
			switch record.Message.Role {
			case "assistant":
				c.assistant(piMessageText(&record.Message))
			case "user":
				c.user(ts, piMessageText(&record.Message))
			}
		})
	})
}

func collectDSHHumanMessages(dataDir string, tf TimeFilter) ([]humanMessage, error) {
	files, err := scanLogFileInfos(ProviderDsh, dataDir)
	files = filterHumanFiles(files, tf)
	return collectSessionFiles(files, err, func(path string, c *humanCollector) {
		c.provider, c.tf = string(ProviderDsh), tf
		c.startSession("", filepath.Base(filepath.Dir(path)))
		c.setSubagent(false)
		f, err := os.Open(path)
		if err != nil {
			c.incomplete = true
			return
		}
		defer f.Close()
		dec, err := zstd.NewReader(f, zstd.WithDecoderConcurrency(1))
		if err != nil {
			c.incomplete = true
			return
		}
		defer dec.Close()
		scanner := newJSONLScanner(dec.IOReadCloser())
		defer c.checkScan(scanner)
		for scanner.Scan() {
			if len(scanner.Bytes()) == 0 {
				continue
			}
			var record dshRecord
			if json.Unmarshal(scanner.Bytes(), &record) != nil {
				c.incomplete = true
				continue
			}
			if record.Type == "session" || record.Type == "session/subagent" {
				var head dshSessionHead
				if json.Unmarshal(scanner.Bytes(), &head) == nil {
					c.project, c.session = head.Cwd, head.ID
					c.setSubagent(head.DelegationDepth > 0 || head.IsSeeded || head.Type == "session/subagent")
				}
				continue
			}
			ts := time.UnixMilli(record.Time).UTC()
			switch record.Type {
			case "assistant/message":
				var msg dshAssistantMessage
				if json.Unmarshal(record.Data, &msg) == nil {
					c.assistant(dshText(msg.Message.Content))
				}
			case "user/message":
				var msg dshUserMessage
				if json.Unmarshal(record.Data, &msg) != nil || record.Time == 0 {
					c.incomplete = true
					continue
				}
				if msg.Source.Kind == "user" || msg.Source.Kind == "user-approval" {
					c.user(ts, dshText(msg.Content))
				}
			}
		}
	})
}

func (c *humanCollector) checkScan(scanner *jsonlScanner) {
	if scanner.Err() != nil || scanner.skipped {
		c.incomplete = true
	}
}

func (c *humanCollector) forEachJSONLLine(path string, fn func(line []byte)) {
	f, err := os.Open(path)
	if err != nil {
		c.incomplete = true
		return
	}
	defer f.Close()
	scanner := newJSONLScanner(f)
	defer c.checkScan(scanner)
	for scanner.Scan() {
		if len(scanner.Bytes()) == 0 {
			continue
		}
		fn(scanner.Bytes())
	}
}

// --- ZCode / OpenCode：sqlite（message + part 同构）---

// sqliteExportMessage 新版 ZCode 把 visibility 放在 metadata 下，synthetic 也可能只标在 part 上。
type sqliteExportMessage struct {
	Role       string `json:"role"`
	Agent      string `json:"agent"`
	Synthetic  bool   `json:"synthetic"`
	Visibility string `json:"visibility"`
	Metadata   struct {
		Visibility string `json:"visibility"`
	} `json:"metadata"`
}

func (m sqliteExportMessage) injected() bool {
	return m.Synthetic || m.Agent != zcodeMainAgent || m.Visibility == "model-only" || m.Metadata.Visibility == "model-only"
}

// collectSqliteHumanMessages 按会话顺序遍历 message/part 的 text 部分。
// requireRoot 为真时只认主 agent 的非 synthetic、非 model-only 消息（ZCode 用它区分子智能体收到的委派）。
func collectSqliteHumanMessages(dbPath string, tf TimeFilter, provider Provider, requireRoot bool) ([]humanMessage, error) {
	if _, err := os.Stat(dbPath); err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", sqliteReadOnlyURI(dbPath))
	if err != nil {
		return nil, err
	}
	defer db.Close()
	projects := map[string]string{}
	rows, err := db.Query(`select id, coalesce(directory, ''), coalesce(path, ''), coalesce(parent_id, '') from session`)
	if err != nil {
		return nil, err
	}
	subSessions := map[string]bool{}
	for rows.Next() {
		var id, directory, path, parent string
		if err := rows.Scan(&id, &directory, &path, &parent); err != nil {
			return nil, err
		} else {
			projects[id] = firstNonEmpty(directory, path)
			subSessions[id] = parent != ""
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	// shortcut: 同一条消息的多个 text part 在 Go 侧按 message id 合并，SQL 不做 group_concat。
	rows, err = db.Query(`select m.id, m.session_id, coalesce(m.time_created, 0), m.data, coalesce(p.data, '')
		from message m join part p on p.message_id = m.id
		where json_extract(m.data, '$.role') in ('user', 'assistant')
		  and json_extract(p.data, '$.type') = 'text'
		order by m.session_id, m.time_created, m.id, p.time_created, p.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	c := newHumanCollector(string(provider), tf)
	var currentID, currentSession string
	var currentTs int64
	var current sqliteExportMessage
	var texts []string
	flush := func() {
		if currentID == "" {
			return
		}
		text := strings.Join(texts, "\n")
		switch {
		case current.Role == "assistant":
			c.assistant(text)
		case current.Role == "user" && !(requireRoot && current.injected()):
			if currentTs == 0 {
				c.incomplete = true
			}
			c.user(time.UnixMilli(currentTs).UTC(), text)
		}
	}
	for rows.Next() {
		var id, session string
		var ts int64
		var data, partData string
		if err := rows.Scan(&id, &session, &ts, &data, &partData); err != nil {
			return nil, err
		}
		if session != currentSession {
			flush()
			currentID, texts = "", nil
			c.startSession(projects[session], session)
			c.setSubagent(subSessions[session])
			currentSession = session
		}
		if id != currentID {
			flush()
			currentID, currentTs, texts = id, ts, nil
			current = sqliteExportMessage{}
			if json.Unmarshal([]byte(data), &current) != nil {
				c.incomplete = true
			}
		}
		var part sqliteExportPart
		// part 级 synthetic 只丢该段（常见是附在真人消息后的系统提醒），其余文本保留。
		if json.Unmarshal([]byte(partData), &part) != nil {
			c.incomplete = true
			continue
		}
		if part.Type == "text" && !part.Synthetic {
			texts = append(texts, part.Text)
		}
	}
	flush()
	if c.incomplete {
		return c.msgs, errPromptScan
	}
	return c.msgs, rows.Err()
}

type sqliteExportPart struct {
	Type      string `json:"type"`
	Text      string `json:"text"`
	Synthetic bool   `json:"synthetic"`
}

func dshText(parts []dshContent) string {
	var sb strings.Builder
	for _, part := range parts {
		if part.Type == "text" {
			sb.WriteString(part.Text)
			sb.WriteByte('\n')
		}
	}
	return sb.String()
}

// --- 每天×渠道 提示词数量（rec --prompts --daily）---

type humanDailyRow struct {
	Date     string
	Provider string
	Count    int
}

// buildHumanDailyTable 按本地日期聚合。
func buildHumanDailyTable(msgs []humanMessage) []humanDailyRow {
	// 子智能体窗口里的消息单独作为一列（provider 名后缀 ":sub"），便于对比。
	m := map[string]int{}
	for _, msg := range msgs {
		if msg.Time == "" {
			continue
		}
		t, err := time.Parse(time.RFC3339, msg.Time)
		if err != nil {
			continue
		}
		p := msg.Provider
		if msg.Subagent {
			p += ":sub"
		}
		m[t.Local().Format("2006-01-02")+"\x00"+p]++
	}
	rows := make([]humanDailyRow, 0, len(m))
	for k, n := range m {
		parts := strings.SplitN(k, "\x00", 2)
		rows = append(rows, humanDailyRow{Date: parts[0], Provider: parts[1], Count: n})
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].Date != rows[j].Date {
			return rows[i].Date > rows[j].Date
		}
		return rows[i].Count > rows[j].Count
	})
	return rows
}

// displayWidth 按终端常用口径估算显示宽度（CJK 记 2，其余记 1）。
func displayWidth(s string) int {
	w := 0
	for _, r := range s {
		if unicode.Is(unicode.Han, r) || (r >= 0x3000 && r <= 0x303F) || (r >= 0xFF00 && r <= 0xFF60) {
			w += 2
		} else {
			w++
		}
	}
	return w
}

func padDisplay(s string, width int) string {
	if d := displayWidth(s); d < width {
		return s + strings.Repeat(" ", width-d)
	}
	return s
}

// printHumanDailyTable 输出 天×渠道 矩阵（列按总量排序）。
func printHumanDailyTable(w io.Writer, rows []humanDailyRow) {
	if len(rows) == 0 {
		fmt.Fprintln(w, "没有人类提示词记录。")
		return
	}
	providers := map[string]int{}
	total := 0
	for _, r := range rows {
		providers[r.Provider] += r.Count
		total += r.Count
	}
	names := make([]string, 0, len(providers))
	for p := range providers {
		names = append(names, p)
	}
	sort.Slice(names, func(i, j int) bool {
		if providers[names[i]] != providers[names[j]] {
			return providers[names[i]] > providers[names[j]]
		}
		return names[i] < names[j]
	})
	byDay := map[string]map[string]int{}
	for _, r := range rows {
		if byDay[r.Date] == nil {
			byDay[r.Date] = map[string]int{}
		}
		byDay[r.Date][r.Provider] = r.Count
	}
	dates := make([]string, 0, len(byDay))
	for d := range byDay {
		dates = append(dates, d)
	}
	sort.Sort(sort.Reverse(sort.StringSlice(dates)))
	header := padDisplay("日期", 11) + padDisplay("渠道→ 合计", 17)
	for _, p := range names {
		header += fmt.Sprintf("%12s", p)
	}
	fmt.Fprintln(w, header)
	for _, d := range dates {
		line := d + " "
		dayTotal := 0
		for _, p := range names {
			dayTotal += byDay[d][p]
		}
		line += fmt.Sprintf("%17d", dayTotal)
		for _, p := range names {
			line += fmt.Sprintf("%12d", byDay[d][p])
		}
		fmt.Fprintln(w, line)
	}
	foot := padDisplay("合计", 11) + fmt.Sprintf("%17d", total)
	for _, p := range names {
		foot += fmt.Sprintf("%12d", providers[p])
	}
	fmt.Fprintln(w, foot)
}

// exportHumanMessages 是 rec --prompts 的入口：--export 写 JSONL，--daily 打印 天×渠道 计数表。
func exportHumanMessages(config Config, tf TimeFilter, opts cliOptions) error {
	defer CloseLogger()
	msgs, counts, err := collectHumanMessages(humanExportTargets(config), tf)
	if err != nil {
		return err
	}
	if opts.Session != "" || opts.Project != "" {
		msgs = filterHumanMessages(msgs, opts)
		counts = map[string]int{}
		for _, m := range msgs {
			counts[m.Provider]++
		}
	}
	if opts.Export != "" {
		if err := writeHumanMessagesJSONL(msgs, opts.Export); err != nil {
			return err
		}
		if opts.Export != "-" {
			Info("人类消息导出完成", "path", opts.Export, "total", len(msgs), "by_provider", fmt.Sprint(counts))
		}
		return nil
	}
	printHumanDailyTable(os.Stdout, buildHumanDailyTable(msgs))
	return nil
}

// --- 汇总 ---

type humanExportTarget struct {
	provider Provider
	dataDir  string
}

func dirExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

// humanExportTargets 显式指定 provider/--data 时只导出它，否则遍历全部 provider 的默认目录。
func humanExportTargets(config Config) []humanExportTarget {
	if config.ProviderExplicit && config.Provider != ProviderAll && config.Provider != ProviderAuto || config.DataDirExplicit {
		return []humanExportTarget{{resolveProvider(config.Provider, config.DataDir), config.DataDir}}
	}
	var targets []humanExportTarget
	for _, provider := range allMergeProviderList {
		if dir := defaultDataDirForProvider(provider); dirExists(dir) {
			targets = append(targets, humanExportTarget{provider, dir})
		}
	}
	return targets
}

func collectHumanTarget(target humanExportTarget, tf TimeFilter) ([]humanMessage, error) {
	switch target.provider {
	case ProviderClaude, ProviderQoder:
		return collectClaudeHumanMessages(target.dataDir, tf, target.provider)
	case ProviderCodex:
		return collectCodexHumanMessages(target.dataDir, tf)
	case ProviderPi:
		return collectPiHumanMessages(target.dataDir, tf)
	case ProviderDsh:
		return collectDSHHumanMessages(target.dataDir, tf)
	case ProviderZcode:
		return collectSqliteHumanMessages(filepath.Join(target.dataDir, "cli", "db", "db.sqlite"), tf, target.provider, true)
	case ProviderOpenCode:
		return collectSqliteHumanMessages(openCodeDBPathForDataDir(target.dataDir), tf, target.provider, false)
	}
	return nil, errPromptScan
}

func collectHumanMessages(targets []humanExportTarget, tf TimeFilter) ([]humanMessage, map[string]int, error) {
	var msgs []humanMessage
	counts := map[string]int{}
	for _, target := range targets {
		part, err := collectHumanTarget(target, tf)
		if err == os.ErrNotExist || err == errPromptScan {
			err = nil
		} // 原始导出保留可读取的记录
		if err != nil {
			Warn("人类消息导出跳过 provider", "provider", string(target.provider), "error", err.Error())
			continue
		}
		counts[string(target.provider)] = len(part)
		msgs = append(msgs, part...)
	}
	sort.Slice(msgs, func(i, j int) bool {
		if msgs[i].Time != msgs[j].Time {
			return msgs[i].Time < msgs[j].Time
		}
		return msgs[i].Provider < msgs[j].Provider
	})
	return msgs, counts, nil
}

// writeHumanMessagesJSONL 逐行写出；out 为 "-" 时写到 stdout。
func writeHumanMessagesJSONL(msgs []humanMessage, out string) error {
	w := io.Writer(os.Stdout)
	if out != "-" {
		f, err := os.Create(out)
		if err != nil {
			return err
		}
		defer f.Close()
		bw := bufio.NewWriter(f)
		defer bw.Flush()
		w = bw
	}
	enc := json.NewEncoder(w)
	for _, msg := range msgs {
		if err := enc.Encode(msg); err != nil {
			return err
		}
	}
	return nil
}
