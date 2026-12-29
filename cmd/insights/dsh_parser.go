package main

import (
	"encoding/json"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/klauspost/compress/zstd"
)

// DeepSeek Harness 数据源：~/.dsh/sessions/<encoded-cwd>/<session-id>/session.v4.jsonl.zstd
// 文件按行追加，每行一个独立 zstd 帧：首行是会话头，其后每行 {seq,time,type,data}。
// time 为毫秒时间戳。user/message 的 data.source.kind 标注来源，
// 只有 user / user-approval 是真人输入，其余（time-context、runtime-context、
// agent-message、compact-checkpoint 等）都是 harness 或子智能体注入。
// token 用量在 assistant/message 的 usage（inputTokens/outputTokens/totalTokens）。

const dshSessionFile = "session.v4.jsonl.zstd"

type dshRecord struct {
	dshSessionHead
	Time int64           `json:"time"`
	Data json.RawMessage `json:"data"`
}

type dshSessionHead struct {
	Type            string `json:"type"`
	ID              string `json:"id"`
	Cwd             string `json:"cwd"`
	CreatedAt       int64  `json:"createdAt"`
	DelegationDepth int    `json:"delegationDepth"`
	IsSeeded        bool   `json:"isSeeded"`
	ParentSession   string `json:"parentSession"`
	Origin          string `json:"origin"`
}

func (h dshSessionHead) isHeader() bool {
	return h.Type == "session" || h.Type == "session/subagent"
}

// DSH 将父日志前缀复制到 seeded 子会话。按文件识别边界，避免并行解析和
// 增量复用依赖父文件的处理顺序。普通 end-seed 也可能出现在复制的历史中。
type dshSeedFilter struct {
	seeded    bool
	createdAt int64
	afterSeed bool
}

func (f *dshSeedFilter) skip(r dshRecord) bool {
	if r.isHeader() {
		*f = dshSeedFilter{seeded: r.IsSeeded, createdAt: r.CreatedAt}
		return false
	}
	if f.afterSeed {
		f.afterSeed = false
		// 继承段后可能紧跟父轮次的合成结束事件。
		if r.Type == "turn/end" {
			var end struct {
				Reason struct{ Kind string } `json:"reason"`
			}
			return json.Unmarshal(r.Data, &end) == nil && end.Reason.Kind == "forked"
		}
	}
	if !f.seeded {
		return false
	}
	if r.Type == "session/end-seed" {
		var end struct {
			Inherited bool `json:"inherited"`
		}
		if json.Unmarshal(r.Data, &end) == nil && end.Inherited {
			f.seeded, f.afterSeed = false, true
		}
		return true
	}
	// 兼容没有显式边界的日志，保留从子会话创建时刻开始的事件。
	if f.createdAt > 0 && r.Time >= f.createdAt {
		f.seeded = false
	}
	return f.seeded
}

type dshContent struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type dshUserMessage struct {
	Content []dshContent `json:"content"`
	Source  struct {
		Kind string `json:"kind"`
	} `json:"source"`
}

type dshAssistantMessage struct {
	Message struct {
		Content []dshContent `json:"content"`
		Source  struct {
			Provider string `json:"provider"`
			Model    string `json:"model"`
		} `json:"source"`
	} `json:"message"`
	Usage struct {
		InputTokens     int `json:"inputTokens"`
		OutputTokens    int `json:"outputTokens"`
		TotalTokens     int `json:"totalTokens"`
		CacheReadTokens int `json:"cacheReadTokens"`
	} `json:"usage"`
}

type dshToolCall struct {
	CallID    string `json:"callId"`
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

type dshToolError struct {
	Name    string `json:"name"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

type dshResultMessage struct {
	ToolCallID string       `json:"toolCallId"`
	Content    []dshContent `json:"content"`
	IsError    bool         `json:"isError"`
}

type dshToolResult struct {
	Error    dshToolError     `json:"error"`
	Message  dshResultMessage `json:"message"`
	ExitCode *int             `json:"exitCode"`
	Meta     struct {
		ExitCode *int `json:"exitCode"`
	} `json:"meta"`
}

type dshDispatch struct {
	SubCallID string          `json:"subCallId"`
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments"`
	dshResultMessage
	dshToolResult
}

type dshState = piState

// parseDSHSessionFileAggregate 全量解析一个 DSH 会话文件。
// shortcut: 不做 tail 增量（返回 nil TailState），文件变化即整体重解压；
// 帧偏移是压缩字节、解析偏移是解压字节，两者对不上，等单个会话解压超过数秒再做帧索引。
func parseDSHSessionFileAggregate(filePath string, tf TimeFilter, agg *ProjectAggregate) (int64, *SessionTailState) {
	f, err := os.Open(filePath)
	if err != nil {
		return 0, nil
	}
	defer f.Close()
	dec, err := zstd.NewReader(f, zstd.WithDecoderConcurrency(1))
	if err != nil {
		Warn("DSH zstd 解码器创建失败", "path", filePath, "error", err.Error())
		return 0, nil
	}
	defer dec.Close()
	state := dshState{
		SessionID:    filePath,
		Project:      "Unknown",
		CurrentModel: "unknown",
		PendingTools: make(map[string]*codexPendingTool),
	}
	scanDSHRecords(dec.IOReadCloser(), &state, tf, agg)
	finalizePiPendings(agg, &state)
	return 0, nil
}

func scanDSHRecords(r io.Reader, state *dshState, tf TimeFilter, agg *ProjectAggregate) {
	scanner := newJSONLScanner(r)
	seen := make(map[string]bool)
	var seed dshSeedFilter
	for scanner.Scan() {
		var record dshRecord
		if json.Unmarshal(scanner.Bytes(), &record) != nil || seed.skip(record) {
			continue
		}
		var timestamp time.Time
		hasTimestamp := record.Time > 0
		if hasTimestamp {
			timestamp = time.UnixMilli(record.Time).UTC()
		}

		// 会话头的字段就在行顶层（没有 data 包裹）。
		if head := record.dshSessionHead; head.isHeader() {
			if head.ID != "" {
				state.SessionID = head.ID
			}
			if head.Cwd != "" {
				state.Project = head.Cwd
			}
			if state.StartedAt.IsZero() && head.CreatedAt > 0 {
				state.StartedAt = time.UnixMilli(head.CreatedAt).UTC()
			}
			// 子智能体会话带 parentSession：消息归并到父会话，工具调用记 sidechain。
			if head.Type == "session/subagent" || head.Origin == "subagent" || head.DelegationDepth > 0 || head.IsSeeded {
				state.IsSidechain = true
				state.AgentID = firstNonEmpty(head.Origin, "subagent")
				if head.ParentSession != "" {
					state.SessionID = head.ParentSession
				}
			}
			recordCodexSessionSeen(agg, state, timestamp)
		}
		if hasTimestamp && !tf.Contains(timestamp) {
			continue
		}
		if !hasTimestamp && hasTimeFilter(tf) {
			continue
		}

		recordCodexEventType(agg, "dsh:"+record.Type)
		switch record.Type {
		case "user/message":
			recordDSHUserMessage(agg, state, record.Data, timestamp)
		case "assistant/message":
			recordDSHAssistantMessage(agg, state, record.Data, timestamp)
		case "tool/call":
			recordDSHToolCall(agg, state, record.Data, timestamp, seen)
		case "tool/result":
			var result dshToolResult
			if json.Unmarshal(record.Data, &result) == nil {
				recordDSHToolResult(agg, state, result, timestamp)
			}
		case "tool/ptc-dispatch-start", "tool/ptc-dispatch":
			var sub dshDispatch
			if json.Unmarshal(record.Data, &sub) != nil || sub.SubCallID == "" {
				continue
			}
			id := sub.SubCallID
			// 无 start 的完整结果也带有 name 和 arguments，可独立恢复调用。
			if !seen[id] && sub.Name != "" {
				seen[id] = true
				recordPiToolCall(agg, state, &piContent{ID: id, Name: sub.Name, Arguments: sub.Arguments}, timestamp)
			}
			if record.Type == "tool/ptc-dispatch" {
				sub.ToolCallID = id
				sub.Message = sub.dshResultMessage
				recordDSHToolResult(agg, state, sub.dshToolResult, timestamp)
			}
		case "compaction/start":
			recordCodexEventType(agg, "compaction")
		case "compaction/end":
			recordCodexContextCompacted(state, timestamp, agg)
		case "session/title":
			recordDSHSessionTitle(agg, state, record.Data, timestamp)
		case "turn/end":
			recordDSHTurnEnd(agg, state, record.Data, timestamp)
		case "assistant/attempt":
			recordDSHAssistantAttempt(agg, state, record.Data, timestamp)
		}
	}
	if err := scanner.Err(); err != nil {
		Warn("DSH session 读取失败", "path", state.SessionID, "error", err.Error())
	}
}

func recordDSHUserMessage(agg *ProjectAggregate, state *dshState, raw json.RawMessage, timestamp time.Time) {
	var msg dshUserMessage
	if json.Unmarshal(raw, &msg) != nil {
		return
	}
	switch msg.Source.Kind {
	case "user", "user-approval":
		recordCodexUserMessage(agg, state, timestamp)
	case "compact-checkpoint":
		recordCodexContextCompacted(state, timestamp, agg)
	}
}

func recordDSHAssistantMessage(agg *ProjectAggregate, state *dshState, raw json.RawMessage, timestamp time.Time) {
	var msg dshAssistantMessage
	if json.Unmarshal(raw, &msg) != nil {
		return
	}
	if msg.Message.Source.Model != "" {
		model := msg.Message.Source.Model
		if msg.Message.Source.Provider != "" {
			model = msg.Message.Source.Provider + "/" + model
		}
		state.CurrentModel = model
	}
	recordCodexAssistantMessage(agg, state, timestamp)
	recordPiTokenUsage(agg, state, codexModel(state), &piMessage{
		Provider: msg.Message.Source.Provider,
		Model:    msg.Message.Source.Model,
		Usage: &piUsage{
			Input:       msg.Usage.InputTokens,
			Output:      msg.Usage.OutputTokens,
			CacheRead:   msg.Usage.CacheReadTokens,
			TotalTokens: msg.Usage.TotalTokens,
		},
	}, timestamp)
}

func recordDSHToolCall(agg *ProjectAggregate, state *dshState, raw json.RawMessage, timestamp time.Time, seen map[string]bool) {
	var call dshToolCall
	if json.Unmarshal(raw, &call) != nil || call.CallID == "" || seen[call.CallID] {
		return
	}
	seen[call.CallID] = true
	args := json.RawMessage(call.Arguments)
	if !json.Valid(args) {
		args = json.RawMessage(strconv.Quote(call.Arguments))
	}
	recordPiToolCall(agg, state, &piContent{ID: call.CallID, Name: call.Name, Arguments: args}, timestamp)
}

func recordDSHToolResult(agg *ProjectAggregate, state *dshState, result dshToolResult, timestamp time.Time) {
	pending := state.PendingTools[result.Message.ToolCallID]
	if pending == nil {
		return
	}
	content := make([]piContent, 0, len(result.Message.Content))
	for _, part := range result.Message.Content {
		content = append(content, piContent{Type: part.Type, Text: part.Text})
	}
	msg := &piMessage{
		ToolCallID: result.Message.ToolCallID,
		IsError:    result.Message.IsError,
		Content:    content,
	}
	text := piMessageText(msg)
	classification := toolFailureClassification{}
	code := result.ExitCode
	if code == nil {
		code = result.Meta.ExitCode
	}
	if result.Error.Name != "" || result.Error.Code != "" {
		classification = classifyDSHToolError(pending.Tool, result.Error, text)
		text = firstNonEmpty(text, result.Error.Message, result.Error.Code, result.Error.Name)
	} else if code != nil && *code != 0 && pending.Tool == "Bash" {
		if !searchNoMatch(pending.pendingToolCall, code, text) {
			classification = newFailureClassification("command_failed", "bash", "exit_code_"+strconv.Itoa(*code))
			classification.Basis = "exit_code"
		}
	} else if msg.IsError {
		classification = classifyToolResult(pending.Tool, AssistantContent{
			Type:    "tool_result",
			IsError: true,
			Content: json.RawMessage(strconv.Quote(text)),
		})
		classification.Basis = "is_error"
	} else if code == nil && text != "" {
		classification = classifyToolResult(pending.Tool, AssistantContent{
			Type:    "tool_result",
			Content: json.RawMessage(strconv.Quote(text)),
		})
	}
	duration := max(int64(0), timestamp.Sub(pending.Timestamp).Milliseconds())
	classification.identifyNature(text)
	recordCodexToolResult(agg, pending, classification, previewString(text, 240), timestamp, duration)
	delete(state.PendingTools, result.Message.ToolCallID)
}

func classifyDSHToolError(tool string, dshErr dshToolError, text string) toolFailureClassification {
	lower := strings.ToLower(text)
	if category, reason, ok := classifyDetailedFailure(tool, lower); ok {
		return newFailureClassification("", category, reason)
	}
	code := strings.ToLower(strings.TrimSpace(dshErr.Code))
	name := strings.ToLower(strings.TrimSpace(dshErr.Name))
	if code == "" {
		code = name
	}
	switch {
	case code == "":
		return newFailureClassification("explicit_error", failureCategoryForTool(tool), "explicit_error")
	case strings.HasPrefix(code, "web_") || strings.HasPrefix(name, "weberror"):
		return newFailureClassification("api_failure", "web", code)
	case strings.Contains(code, "timeout") || strings.Contains(name, "timeout"):
		return newFailureClassification("timeout", "timeout", "timeout")
	case strings.Contains(code, "abort") || strings.Contains(name, "abort"):
		return newFailureClassification("explicit_error", failureCategoryForTool(tool), "aborted")
	case strings.HasPrefix(code, "fs_") || strings.HasPrefix(name, "fserror"):
		category := "file"
		if strings.Contains(code, "edit") || strings.Contains(code, "patch") {
			category = "edit"
		}
		return newFailureClassification("tool_error", category, code)
	case canonicalToolName(tool) == "Bash":
		return newFailureClassification("command_failed", "bash", code)
	default:
		return newFailureClassification("tool_error", failureCategoryForTool(tool), code)
	}
}

func recordDSHSessionTitle(agg *ProjectAggregate, state *dshState, raw json.RawMessage, timestamp time.Time) {
	var data struct {
		Title  string `json:"title"`
		Source struct {
			Kind string `json:"kind"`
		} `json:"source"`
	}
	if json.Unmarshal(raw, &data) != nil || data.Title == "" {
		return
	}
	stat := ensureSessionStat(agg, codexSessionID(state), codexProject(state))
	if stat == nil {
		return
	}
	recordSessionTimestamp(stat, timestamp)
	source := "ai-title"
	if data.Source.Kind == "user" {
		source = "custom-title"
	}
	recordSessionTitle(stat, source, data.Title)
}

func recordDSHTurnEnd(agg *ProjectAggregate, state *dshState, raw json.RawMessage, timestamp time.Time) {
	var data struct {
		Reason struct {
			Kind    string `json:"kind"`
			Failure struct {
				Code string `json:"code"`
			} `json:"failure"`
		} `json:"reason"`
	}
	if json.Unmarshal(raw, &data) != nil {
		return
	}
	stat := ensureSessionStat(agg, codexSessionID(state), codexProject(state))
	if stat == nil {
		return
	}
	recordSessionTimestamp(stat, timestamp)
	if data.Reason.Kind != "" {
		stat.Outcome = normalizeSessionOutcome(data.Reason.Kind)
		if stat.Outcome != "completed" {
			stat.StopReason = previewString(firstNonEmpty(data.Reason.Failure.Code, data.Reason.Kind), 120)
		}
	}
}

// recordDSHAssistantAttempt 记录模型尝试的失败（错误码如 RATE_LIMIT / SERVER / TRANSPORT）。
func recordDSHAssistantAttempt(agg *ProjectAggregate, state *dshState, raw json.RawMessage, timestamp time.Time) {
	var data struct {
		Stream []struct {
			Chunk struct {
				Type   string `json:"type"`
				Reason struct {
					Kind    string `json:"kind"`
					Failure struct {
						Code string `json:"code"`
					} `json:"failure"`
				} `json:"reason"`
			} `json:"chunk"`
		} `json:"stream"`
	}
	if json.Unmarshal(raw, &data) != nil {
		return
	}
	for _, item := range data.Stream {
		if item.Chunk.Type != "finish" {
			continue
		}
		code := strings.ToLower(strings.TrimSpace(item.Chunk.Reason.Failure.Code))
		if item.Chunk.Reason.Kind != "error" && code == "" {
			continue
		}
		reason := firstNonEmpty(code, "unknown")
		event := "dsh:model_error:" + reason
		agg.EventTypes[event]++
		if !timestamp.IsZero() {
			ensureDailyRuntimeAggregate(agg, timestamp.Format("2006-01-02")).EventTypes[event]++
		}
	}
}
