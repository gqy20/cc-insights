package main

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var codexExitCodeExpr = regexp.MustCompile(`(?i)(?:exit code|exited with code|exit status)\s+(-?\d+)`)

type codexRecord[T any] struct {
	Timestamp string `json:"timestamp"`
	Type      string `json:"type"`
	Payload   T      `json:"payload"`
}

type codexSessionState struct {
	SessionID    string
	TokenTotal   int64
	Project      string
	CurrentModel string
	StartedAt    time.Time
	PendingTools map[string]*codexPendingTool
	ActivePlan   bool
	AgentID      string
	IsSidechain  bool
	ExecWrapper  *codexExecWrapper
}

// codexExecWrapper 记录新版 Codex 的 custom_tool_call name=exec 外壳：
// 子项 item_completed 先落地为独立工具调用；没有子项的纯 JS 外壳在输出时
// 按普通 exec 工具调用补记。
type codexExecWrapper struct {
	CallID     string
	Input      json.RawMessage
	Timestamp  time.Time
	Status     string
	ChildCount int
}

type codexPendingTool struct {
	pendingToolCall
	ResultRecorded     bool
	WeakResultSeen     bool
	WeakFailed         bool
	WeakPreview        string
	WeakTimestamp      time.Time
	WasMissingRecorded bool // EOF 按 missing 入账后置位：真实结果晚到时修正计数
}

type codexPatchChange struct {
	Type        string `json:"type"`
	MovePath    string `json:"move_path"`
	UnifiedDiff string `json:"unified_diff"`
	Content     string `json:"content"`
}

// parseCodexSessionFileAggregate 全量解析入口（兼容旧签名）。
func parseCodexSessionFileAggregate(filePath string, tf TimeFilter, agg *ProjectAggregate) {
	parseCodexSessionFileAggregateFull(filePath, tf, agg)
}

// scanCodexRecords 从当前位置逐行解析到 EOF，返回消费的字节数与读取错误。
// 全量解析与 tail 增量共用此核心。
func scanCodexRecords(r io.Reader, state *codexSessionState, tf TimeFilter, agg *ProjectAggregate) (int64, error) {
	scanner := newJSONLScanner(r)
	for scanner.Scan() {
		line := scanner.Bytes()
		// 前缀只用于选择解码器，实际类型以完整 JSON 解码为准。
		var record codexRecord[json.RawMessage]
		var item codexRecord[codexResponseItem]
		direct := bytes.Contains(line[:min(len(line), 128)], []byte(`"type":"response_item"`)) &&
			json.Unmarshal(line, &item) == nil && item.Type == "response_item"
		if direct {
			record.Timestamp, record.Type = item.Timestamp, item.Type
		} else if json.Unmarshal(line, &record) != nil {
			continue
		}
		timestamp, hasTimestamp := parseProjectRecordTimestamp(record.Timestamp)

		switch record.Type {
		case "session_meta":
			parseCodexSessionMeta(record.Payload, state, timestamp)
		case "turn_context":
			parseCodexTurnContext(record.Payload, state)
		}

		if (hasTimestamp && !tf.Contains(timestamp)) || (!hasTimestamp && hasTimeFilter(tf)) {
			// 时间窗口之前的用量可能在窗口内重放，只更新去重状态。
			if record.Type == "event_msg" && bytes.Contains(record.Payload, []byte("token_count")) {
				state.consumeTokenUsage(record.Payload)
			}
			continue
		}

		recordCodexEventType(agg, record.Type)
		if hasTimestamp {
			recordCodexEventType(ensureDailyRuntimeAggregate(agg, timestamp.Format("2006-01-02")), record.Type)
		}

		switch record.Type {
		case "session_meta":
			recordCodexSessionSeen(agg, state, timestamp)
		case "turn_context":
			recordCodexSessionSeen(agg, state, timestamp)
		case "response_item":
			if !direct {
				item.Payload = codexResponseItem{}
				if json.Unmarshal(record.Payload, &item.Payload) != nil {
					continue
				}
			}
			parseCodexResponseItem(item.Payload, state, timestamp, agg)
		case "event_msg":
			parseCodexEventMessage(record.Payload, state, timestamp, agg)
		case "compacted":
			// 新版 Codex 直接写顶层 compacted（替代 event_msg/context_compacted）。
			recordCodexContextCompacted(state, timestamp, agg)
		}
	}
	if err := scanner.Err(); err != nil {
		return scanner.Consumed(), err
	}
	return scanner.Consumed(), nil
}

// finalizeCodexPendings EOF 时结算未闭合的工具调用：弱结果优先，否则记 missing。
func finalizeCodexPendings(agg *ProjectAggregate, state *codexSessionState) {
	for _, pending := range state.PendingTools {
		if pending.ResultRecorded {
			continue
		}
		if pending.WeakResultSeen {
			recordCodexToolResult(agg, pending, codexWeakClassification(pending), pending.WeakPreview, pending.WeakTimestamp, 0)
			continue
		}
		recordCodexMissingTool(agg, pending.pendingToolCall)
		pending.WasMissingRecorded = true
	}
}

// --- codex tail 增量：状态快照与续解析 ---

// SessionTailState codex session 文件的续解析状态快照，用于文件增长后
// 只解析新增尾部。pendings 含已结算条目（RecordedResult 去重、
// RecordedMissing 后续真实结果到达时修正计数）。
type SessionTailState struct {
	SessionID    string
	TokenTotal   int64
	Project      string
	CurrentModel string
	StartedUnix  int64
	ActivePlan   bool
	Pendings     map[string]pendingTailSnapshot
	ExecWrapper  *execWrapperTailSnapshot
}

type execWrapperTailSnapshot struct {
	CallID      string
	Input       json.RawMessage
	StartedUnix int64
	Status      string
	ChildCount  int
}

type pendingTailSnapshot struct {
	Call              pendingToolCall
	RecordedResult    bool // 结果已入账：tail 中重复结果事件直接忽略
	RecordedMissing   bool // EOF 按 missing 入账：tail 中真实结果到达时修正
	WeakResultSeen    bool
	WeakFailed        bool
	WeakPreview       string
	WeakTimestampUnix int64
}

func snapshotSessionTailState(state *codexSessionState) *SessionTailState {
	snap := &SessionTailState{
		SessionID:    state.SessionID,
		TokenTotal:   state.TokenTotal,
		Project:      state.Project,
		CurrentModel: state.CurrentModel,
		StartedUnix:  state.StartedAt.Unix(),
		ActivePlan:   state.ActivePlan,
		Pendings:     make(map[string]pendingTailSnapshot, len(state.PendingTools)),
	}
	for id, pending := range state.PendingTools {
		snap.Pendings[id] = pendingTailSnapshot{
			Call:              pending.pendingToolCall,
			RecordedResult:    pending.ResultRecorded,
			RecordedMissing:   pending.WasMissingRecorded,
			WeakResultSeen:    pending.WeakResultSeen,
			WeakFailed:        pending.WeakFailed,
			WeakPreview:       pending.WeakPreview,
			WeakTimestampUnix: pending.WeakTimestamp.Unix(),
		}
	}
	if state.ExecWrapper != nil {
		snap.ExecWrapper = &execWrapperTailSnapshot{
			CallID:      state.ExecWrapper.CallID,
			Input:       state.ExecWrapper.Input,
			StartedUnix: state.ExecWrapper.Timestamp.Unix(),
			Status:      state.ExecWrapper.Status,
			ChildCount:  state.ExecWrapper.ChildCount,
		}
	}
	return snap
}

func restoreSessionTailState(snap *SessionTailState) *codexSessionState {
	state := &codexSessionState{
		SessionID:    snap.SessionID,
		TokenTotal:   snap.TokenTotal,
		Project:      snap.Project,
		CurrentModel: snap.CurrentModel,
		StartedAt:    time.Unix(snap.StartedUnix, 0),
		ActivePlan:   snap.ActivePlan,
		PendingTools: make(map[string]*codexPendingTool, len(snap.Pendings)),
	}
	for id, p := range snap.Pendings {
		pending := &codexPendingTool{
			pendingToolCall:    p.Call,
			ResultRecorded:     p.RecordedResult,
			WasMissingRecorded: p.RecordedMissing,
			WeakResultSeen:     p.WeakResultSeen,
			WeakFailed:         p.WeakFailed,
			WeakPreview:        p.WeakPreview,
			WeakTimestamp:      time.Unix(p.WeakTimestampUnix, 0),
		}
		// 弱结果已在 EOF 入账：置 ResultRecorded 让 tail 中的重复结果事件忽略
		// ponytail: 全量重扫时真实结果会覆盖弱结果，这里保守去重，仅边界调用有轻微偏差
		if !pending.ResultRecorded && pending.WeakResultSeen && pending.WeakTimestamp.Unix() != 0 {
			pending.ResultRecorded = true
		}
		state.PendingTools[id] = pending
	}
	if snap.ExecWrapper != nil {
		state.ExecWrapper = &codexExecWrapper{
			CallID:     snap.ExecWrapper.CallID,
			Input:      snap.ExecWrapper.Input,
			Timestamp:  time.Unix(snap.ExecWrapper.StartedUnix, 0),
			Status:     snap.ExecWrapper.Status,
			ChildCount: snap.ExecWrapper.ChildCount,
		}
	}
	return state
}

// parseCodexSessionFileTail 从 offset 续解析增长部分到 base（含已缓存数据），
// 返回新的消费偏移与状态快照。
func parseCodexSessionFileTail(filePath string, offset int64, snap *SessionTailState, tf TimeFilter, base *ProjectAggregate) (int64, *SessionTailState) {
	f, err := os.Open(filePath)
	if err != nil {
		return offset, snap
	}
	defer f.Close()
	if _, err := f.Seek(offset, io.SeekStart); err != nil {
		return offset, snap
	}
	state := restoreSessionTailState(snap)
	consumed, err := scanCodexRecords(f, state, tf, base)
	if err != nil {
		Warn("Codex JSONL tail 读取失败", "path", filePath, "error", err.Error())
	}
	finalizeCodexPendings(base, state)
	return offset + consumed, snapshotSessionTailState(state)
}

type codexSessionMeta struct {
	ID             string          `json:"id"`
	SessionID      string          `json:"session_id"`
	Timestamp      string          `json:"timestamp"`
	Cwd            string          `json:"cwd"`
	Source         json.RawMessage `json:"source"`
	ForkedFromID   string          `json:"forked_from_id"`
	AttachedThread bool            `json:"attached_thread"`
}

func (m codexSessionMeta) sessionKey(fallback string) string {
	return firstNonEmpty(strings.TrimSpace(m.ID), strings.TrimSpace(m.SessionID), fallback)
}

func (m codexSessionMeta) subagent(session string, threads map[string]bool) bool {
	var src struct {
		Subagent json.RawMessage `json:"subagent"`
	}
	_ = json.Unmarshal(m.Source, &src)
	return threads[session] || m.ForkedFromID != "" || m.AttachedThread || (len(src.Subagent) > 0 && string(src.Subagent) != "null")
}

func parseCodexSessionMeta(raw json.RawMessage, state *codexSessionState, fallback time.Time) {
	var payload codexSessionMeta
	if json.Unmarshal(raw, &payload) != nil {
		return
	}
	if id := payload.sessionKey(state.SessionID); id != state.SessionID {
		state.SessionID = id
		state.TokenTotal = 0
	}
	if payload.Cwd != "" {
		state.Project = payload.Cwd
	}
	if ts, ok := parseProjectRecordTimestamp(payload.Timestamp); ok {
		state.StartedAt = ts
	} else if !fallback.IsZero() {
		state.StartedAt = fallback
	}
}

func parseCodexTurnContext(raw json.RawMessage, state *codexSessionState) {
	var payload struct {
		Cwd   string `json:"cwd"`
		Model string `json:"model"`
	}
	if json.Unmarshal(raw, &payload) != nil {
		return
	}
	if payload.Cwd != "" {
		state.Project = payload.Cwd
	}
	if payload.Model != "" {
		state.CurrentModel = payload.Model
	}
}

type codexResponseItem struct {
	Type      string          `json:"type"`
	Role      string          `json:"role"`
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments"`
	Input     json.RawMessage `json:"input"`
	CallID    string          `json:"call_id"`
	Status    string          `json:"status"`
	Output    json.RawMessage `json:"output"`
}

func parseCodexResponseItem(payload codexResponseItem, state *codexSessionState, timestamp time.Time, agg *ProjectAggregate) {
	switch payload.Type {
	case "message":
		if payload.Role == "assistant" {
			recordCodexAssistantMessage(agg, state, timestamp)
		} else if payload.Role == "user" {
			recordCodexUserMessage(agg, state, timestamp)
		}
	case "function_call", "custom_tool_call":
		input := codexToolInputRaw(payload.Arguments, payload.Input)
		// 新版 exec 是 JS 编排外壳：子命令结果在 event_msg/item_completed，
		// 外壳本身不先记账，避免与外层调用重复计数。
		if payload.Type == "custom_tool_call" && payload.Name == "exec" {
			if active := state.ExecWrapper; active != nil && active.ChildCount == 0 {
				recordCodexToolCall(agg, state, "exec", active.CallID, active.Input, active.Timestamp)
			}
			state.ExecWrapper = &codexExecWrapper{
				CallID:    payload.CallID,
				Input:     input,
				Timestamp: timestamp,
				Status:    payload.Status,
			}
			break
		}
		recordCodexToolCall(agg, state, payload.Name, payload.CallID, input, timestamp)
		if payload.Name == "update_plan" {
			recordCodexUpdatePlanEvent(agg, state, input, timestamp)
		}
		// 新版 custom_tool_call 自带 status：failed/error 是结构化失败信号
		//（当前样本全部 completed，输出仍走弱文本路径）
		if payload.Status == "failed" || payload.Status == "error" {
			if pending := state.PendingTools[payload.CallID]; pending != nil && !pending.ResultRecorded {
				classification := newFailureClassification("tool_error", failureCategoryForTool(payload.Name), "status_failed")
				classification.Basis = "status"
				recordCodexToolResult(agg, pending, classification, "tool call status: "+payload.Status, timestamp, 0)
				delete(state.PendingTools, payload.CallID)
			}
		}
	case "web_search_call":
		recordCodexToolCall(agg, state, "web_search", payload.CallID, nil, timestamp)
	case "tool_search_call":
		recordCodexToolCall(agg, state, "tool_search", payload.CallID, nil, timestamp)
	case "tool_search_output":
		pending := state.PendingTools[payload.CallID]
		if pending == nil || pending.ResultRecorded {
			break
		}
		classification := toolFailureClassification{}
		if payload.Status == "failed" || payload.Status == "error" {
			classification = newFailureClassification("tool_error", "mcp", "tool_search_failed")
			classification.Basis = "status"
		}
		recordCodexToolResult(agg, pending, classification, "tool search status: "+payload.Status, timestamp, 0)
		delete(state.PendingTools, payload.CallID)
	case "function_call_output", "custom_tool_call_output":
		if payload.Type == "custom_tool_call_output" && state.ExecWrapper != nil && payload.CallID == state.ExecWrapper.CallID {
			wrapper := state.ExecWrapper
			state.ExecWrapper = nil
			if wrapper.ChildCount > 0 {
				// 子工具已有结构化结果，外壳输出文本不再参与失败判定。
				break
			}
			recordCodexToolCall(agg, state, "exec", wrapper.CallID, wrapper.Input, wrapper.Timestamp)
			if wrapper.Status == "failed" || wrapper.Status == "error" {
				if pending := state.PendingTools[wrapper.CallID]; pending != nil {
					classification := newFailureClassification("tool_error", failureCategoryForTool("exec"), "status_failed")
					classification.Basis = "status"
					recordCodexToolResult(agg, pending, classification, "tool call status: "+wrapper.Status, timestamp, 0)
					delete(state.PendingTools, wrapper.CallID)
				}
			} else {
				recordCodexWeakToolResult(state, wrapper.CallID, payload.Output, timestamp)
			}
			break
		}
		recordCodexWeakToolResult(state, payload.CallID, payload.Output, timestamp)
	}
}

func parseCodexEventMessage(raw json.RawMessage, state *codexSessionState, timestamp time.Time, agg *ProjectAggregate) {
	var head struct {
		Type string `json:"type"`
	}
	if json.Unmarshal(raw, &head) != nil {
		return
	}
	recordCodexEventType(agg, "event_msg:"+head.Type)
	if !timestamp.IsZero() {
		recordCodexEventType(ensureDailyRuntimeAggregate(agg, timestamp.Format("2006-01-02")), "event_msg:"+head.Type)
	}

	switch head.Type {
	case "agent_message":
		recordCodexSessionSeen(agg, state, timestamp)
	case "user_message":
		recordCodexUserMessage(agg, state, timestamp)
	case "task_started":
		recordCodexSessionSeen(agg, state, timestamp)
	case "task_complete":
		recordCodexTaskComplete(raw, state, timestamp, agg)
	case "context_compacted":
		recordCodexContextCompacted(state, timestamp, agg)
	case "token_count":
		recordCodexTokenCount(raw, state, timestamp, agg)
	case "exec_command_end":
		recordCodexExecCommandEnd(raw, state, timestamp, agg)
	case "patch_apply_end":
		recordCodexPatchApplyEnd(raw, state, timestamp, agg)
	case "mcp_tool_call_end":
		recordCodexMCPToolCallEnd(raw, state, timestamp, agg)
	case "turn_aborted":
		recordCodexTurnAborted(raw, state, timestamp, agg)
	case "item_completed":
		recordCodexItemCompleted(raw, state, timestamp, agg)
	}
}

func recordCodexAssistantMessage(agg *ProjectAggregate, state *codexSessionState, timestamp time.Time) {
	recordAssistantMessage(agg, codexProject(state), codexSessionID(state), codexModel(state), timestamp)
}

// recordAssistantMessage 各 provider 通用的 assistant 消息计数（日/时/星期/项目/session 维度）。
func recordAssistantMessage(agg *ProjectAggregate, projectName, sessionID, model string, timestamp time.Time) {
	if timestamp.IsZero() {
		return
	}
	dateKey := timestamp.Format("2006-01-02")

	if agg.ProjectStats[projectName] == nil {
		agg.ProjectStats[projectName] = &ProjectStatItem{Project: projectName}
	}
	agg.ProjectStats[projectName].MessageCount++
	weekday := int(timestamp.Weekday())
	agg.WeekdayData[(weekday+6)%7].MessageCount++
	agg.DailyActivity[dateKey]++
	if agg.DailyProjectCounts[dateKey] == nil {
		agg.DailyProjectCounts[dateKey] = make(map[string]int)
	}
	agg.DailyProjectCounts[dateKey][projectName]++
	if sessionID != "" {
		if agg.DailySessions[dateKey] == nil {
			agg.DailySessions[dateKey] = make(map[string]bool)
		}
		agg.DailySessions[dateKey][sessionID] = true
	}
	hour := timestamp.Hour()
	agg.HourlyCounts[hour]++
	dailyHourlyCounts := agg.DailyHourlyCounts[dateKey]
	dailyHourlyCounts[hour]++
	agg.DailyHourlyCounts[dateKey] = dailyHourlyCounts

	stat := ensureSessionStat(agg, sessionID, projectName)
	if stat != nil {
		recordSessionTimestamp(stat, timestamp)
		stat.AssistantMessageCount++
		stat.MessageCount++
	}
}

func recordCodexUserMessage(agg *ProjectAggregate, state *codexSessionState, timestamp time.Time) {
	stat := ensureSessionStat(agg, codexSessionID(state), codexProject(state))
	if stat == nil {
		return
	}
	recordSessionTimestamp(stat, timestamp)
	stat.UserMessageCount++
	stat.MessageCount++
}

func recordCodexSessionSeen(agg *ProjectAggregate, state *codexSessionState, timestamp time.Time) {
	stat := ensureSessionStat(agg, codexSessionID(state), codexProject(state))
	if stat == nil {
		return
	}
	if !state.StartedAt.IsZero() {
		recordSessionTimestamp(stat, state.StartedAt)
	}
	recordSessionTimestamp(stat, timestamp)
}

func recordCodexToolCall(agg *ProjectAggregate, state *codexSessionState, tool, callID string, input json.RawMessage, timestamp time.Time) {
	if callID == "" {
		callID = tool + ":" + timestamp.Format(time.RFC3339Nano)
	}
	if tool == "" {
		tool = "unknown"
	}
	call := pendingToolCall{
		ID:        callID,
		Tool:      tool,
		Model:     codexModel(state),
		Project:   codexProject(state),
		SessionID: codexSessionID(state),
		Timestamp: timestamp,
		Input:     input,
	}
	state.PendingTools[callID] = &codexPendingTool{pendingToolCall: call}
	for _, target := range codexAggregatesForCall(agg, call) {
		addToolCallLocked(target, call.Tool, call.Model)
		addAgentToolCallLocked(target, call)
		addSessionToolCallLocked(target, call)
		recordStructuredToolInputLocked(target, &call)
	}
	state.PendingTools[callID].pendingToolCall = call
}

func recordCodexWeakToolResult(state *codexSessionState, callID string, output json.RawMessage, timestamp time.Time) {
	if callID == "" {
		return
	}
	pending := state.PendingTools[callID]
	if pending == nil || pending.ResultRecorded {
		return
	}
	text := rawCodexString(output)
	pending.WeakResultSeen = true
	pending.WeakPreview = previewString(text, 240)
	pending.WeakTimestamp = timestamp
	pending.WeakFailed = codexOutputFailed(text)
}

func recordCodexExecCommandEnd(raw json.RawMessage, state *codexSessionState, timestamp time.Time, agg *ProjectAggregate) {
	var payload struct {
		CallID   string `json:"call_id"`
		Command  string `json:"command"`
		Status   string `json:"status"`
		ExitCode *int   `json:"exit_code"`
		Stdout   string `json:"stdout"`
		Stderr   string `json:"stderr"`
		Duration int64  `json:"duration"`
	}
	if json.Unmarshal(raw, &payload) != nil {
		return
	}
	pending := ensureCodexPendingForResult(state, payload.CallID, "exec_command", timestamp)
	if len(pending.Input) == 0 && payload.Command != "" {
		pending.Input = mustJSONRaw(map[string]string{"cmd": payload.Command})
		for _, target := range codexAggregatesForCall(agg, pending.pendingToolCall) {
			recordStructuredToolInputLocked(target, &pending.pendingToolCall)
		}
	}
	failed := strings.EqualFold(payload.Status, "failed") || (payload.ExitCode != nil && *payload.ExitCode != 0)
	classification := toolFailureClassification{}
	if failed && (payload.ExitCode == nil || strings.TrimSpace(payload.Stderr) != "" || !searchNoMatch(pending.pendingToolCall, payload.ExitCode, payload.Stdout)) {
		classification = newFailureClassification("command_failed", "bash", "exit_code")
	}
	text := strings.TrimSpace(payload.Stderr + "\n" + payload.Stdout)
	classification.identifyNature(text)
	preview := previewString(text, 240)
	recordCodexToolResult(agg, pending, classification, preview, timestamp, payload.Duration)
	delete(state.PendingTools, payload.CallID)
}

func recordCodexPatchApplyEnd(raw json.RawMessage, state *codexSessionState, timestamp time.Time, agg *ProjectAggregate) {
	var payload struct {
		CallID  string                      `json:"call_id"`
		Success *bool                       `json:"success"`
		Status  string                      `json:"status"`
		Stdout  string                      `json:"stdout"`
		Stderr  string                      `json:"stderr"`
		Changes map[string]codexPatchChange `json:"changes"`
	}
	if json.Unmarshal(raw, &payload) != nil {
		return
	}
	pending := ensureCodexPendingForResult(state, payload.CallID, "apply_patch", timestamp)
	failed := payload.Success != nil && !*payload.Success
	if strings.EqualFold(payload.Status, "failed") {
		failed = true
	}
	classification := toolFailureClassification{}
	if failed {
		classification = newFailureClassification("tool_error", "tool", "apply_patch_failed")
	}
	text := strings.TrimSpace(payload.Stderr + "\n" + payload.Stdout)
	classification.identifyNature(text)
	preview := previewString(text, 240)
	recordCodexPatchFileOperations(agg, pending, payload.Changes, failed)
	recordCodexToolResult(agg, pending, classification, preview, timestamp, 0)
	delete(state.PendingTools, payload.CallID)
}

func recordCodexMCPToolCallEnd(raw json.RawMessage, state *codexSessionState, timestamp time.Time, agg *ProjectAggregate) {
	var payload struct {
		CallID string          `json:"call_id"`
		Result json.RawMessage `json:"result"`
	}
	if json.Unmarshal(raw, &payload) != nil {
		return
	}
	pending := ensureCodexPendingForResult(state, payload.CallID, "mcp__unknown__unknown", timestamp)
	classification := toolFailureClassification{}
	if codexResultExplicitError(payload.Result) {
		classification = newFailureClassification("api_failure", "mcp", "mcp_error")
		classification.Basis = "field"
	} else if codexResultHasError(payload.Result) {
		// 仅命中裸 "error" 子串：字段名含 error（值可能为 null）也会中招，降级为疑似
		classification = newSuspectedFailureClassification("api_failure", "mcp", "mcp_error", "substring")
	}
	recordCodexToolResult(agg, pending, classification, toolResultPreview(payload.Result), timestamp, 0)
	delete(state.PendingTools, payload.CallID)
}

// recordCodexItemCompleted 解析新版 Codex 的 event_msg/item_completed 结构化结果。
// 直接调用的 item.id 等于 pending call_id（exec_command/apply_patch/js 等），
// 只给已有调用补结果；exec 外壳内嵌的子调用没有 pending，单独补记成对应工具调用。
func recordCodexItemCompleted(raw json.RawMessage, state *codexSessionState, timestamp time.Time, agg *ProjectAggregate) {
	var payload struct {
		Item json.RawMessage `json:"item"`
	}
	if json.Unmarshal(raw, &payload) != nil || len(payload.Item) == 0 {
		return
	}
	var head struct {
		Type string `json:"type"`
	}
	if json.Unmarshal(payload.Item, &head) != nil {
		return
	}
	switch head.Type {
	case "CommandExecution":
		recordCodexItemCommandExecution(payload.Item, state, timestamp, agg)
	case "FileChange":
		recordCodexItemFileChange(payload.Item, state, timestamp, agg)
	case "McpToolCall":
		recordCodexItemMCPToolCall(payload.Item, state, timestamp, agg)
	}
}

func recordCodexItemCommandExecution(raw json.RawMessage, state *codexSessionState, timestamp time.Time, agg *ProjectAggregate) {
	var item struct {
		ID        string   `json:"id"`
		Command   []string `json:"command"`
		ParsedCmd []struct {
			Cmd string `json:"cmd"`
		} `json:"parsed_cmd"`
		Status           string `json:"status"`
		AggregatedOutput string `json:"aggregated_output"`
		ExitCode         *int   `json:"exit_code"`
		Duration         struct {
			Secs  int64 `json:"secs"`
			Nanos int64 `json:"nanos"`
		} `json:"duration"`
	}
	if json.Unmarshal(raw, &item) != nil || item.ID == "" {
		return
	}
	var cmds []string
	for _, parsed := range item.ParsedCmd {
		if cmd := strings.TrimSpace(parsed.Cmd); cmd != "" {
			cmds = append(cmds, cmd)
		}
	}
	// parsed_cmd 会丢失 &&、管道和引号。能拿到 shell 原文时以原文为准。
	command := ""
	if n := len(item.Command); n >= 3 {
		shell := strings.TrimSuffix(strings.ToLower(filepath.Base(item.Command[0])), ".exe")
		switch shell {
		case "pwsh", "powershell", "bash", "sh", "zsh", "cmd":
			switch strings.ToLower(item.Command[n-2]) {
			case "-command", "-c", "-lc", "/c":
				command = item.Command[n-1]
			}
		}
	}
	if command == "" {
		if len(item.Command) > 0 {
			command = shellArgvText(item.Command)
		} else {
			command = strings.Join(cmds, " ; ")
		}
	}
	var input json.RawMessage
	if strings.TrimSpace(command) != "" {
		input = mustJSONRaw(map[string]string{"cmd": command})
	}
	pending := state.PendingTools[item.ID]
	if pending == nil {
		if state.ExecWrapper != nil {
			state.ExecWrapper.ChildCount++
		}
		recordCodexToolCall(agg, state, "exec_command", item.ID, input, timestamp)
		pending = state.PendingTools[item.ID]
	} else if len(pending.Input) == 0 && len(input) > 0 {
		pending.Input = input
		for _, target := range codexAggregatesForCall(agg, pending.pendingToolCall) {
			recordStructuredToolInputLocked(target, &pending.pendingToolCall)
		}
	}
	if pending == nil {
		return
	}
	pending.UnknownOperators = len(item.Command) == 0 && len(cmds) > 1
	failed := strings.EqualFold(item.Status, "failed") || (item.ExitCode != nil && *item.ExitCode != 0)
	classification := toolFailureClassification{}
	if failed && (item.ExitCode == nil || !searchNoMatch(pending.pendingToolCall, item.ExitCode, item.AggregatedOutput)) {
		if item.ExitCode != nil && *item.ExitCode != 0 {
			classification = newFailureClassification("command_failed", "bash", "exit_code_"+strconv.Itoa(*item.ExitCode))
			classification.Basis = "exit_code"
		} else {
			classification = newFailureClassification("command_failed", "bash", "command_failed")
			classification.Basis = "status"
		}
	}
	durationMs := item.Duration.Secs*1000 + item.Duration.Nanos/1_000_000
	classification.identifyNature(item.AggregatedOutput)
	preview := previewString(strings.TrimSpace(item.AggregatedOutput), 240)
	recordCodexToolResult(agg, pending, classification, preview, timestamp, durationMs)
	delete(state.PendingTools, item.ID)
}

func recordCodexItemFileChange(raw json.RawMessage, state *codexSessionState, timestamp time.Time, agg *ProjectAggregate) {
	var item struct {
		ID      string                      `json:"id"`
		Changes map[string]codexPatchChange `json:"changes"`
		Status  string                      `json:"status"`
		Stdout  string                      `json:"stdout"`
		Stderr  string                      `json:"stderr"`
	}
	if json.Unmarshal(raw, &item) != nil || item.ID == "" {
		return
	}
	pending := state.PendingTools[item.ID]
	if pending == nil {
		if state.ExecWrapper != nil {
			state.ExecWrapper.ChildCount++
		}
		recordCodexToolCall(agg, state, "apply_patch", item.ID, json.RawMessage(raw), timestamp)
		pending = state.PendingTools[item.ID]
	}
	if pending == nil {
		return
	}
	failed := strings.EqualFold(item.Status, "failed")
	classification := toolFailureClassification{}
	if failed {
		classification = newFailureClassification("tool_error", "tool", "apply_patch_failed")
		classification.Basis = "status"
	}
	preview := previewString(strings.TrimSpace(item.Stderr+"\n"+item.Stdout), 240)
	recordCodexPatchFileOperations(agg, pending, item.Changes, failed)
	recordCodexToolResult(agg, pending, classification, preview, timestamp, 0)
	delete(state.PendingTools, item.ID)
}

func recordCodexItemMCPToolCall(raw json.RawMessage, state *codexSessionState, timestamp time.Time, agg *ProjectAggregate) {
	var item struct {
		ID        string          `json:"id"`
		Server    string          `json:"server"`
		Tool      string          `json:"tool"`
		Arguments json.RawMessage `json:"arguments"`
		Status    string          `json:"status"`
		Result    json.RawMessage `json:"result"`
		Duration  struct {
			Secs  int64 `json:"secs"`
			Nanos int64 `json:"nanos"`
		} `json:"duration"`
		Error *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if json.Unmarshal(raw, &item) != nil || item.ID == "" {
		return
	}
	pending := state.PendingTools[item.ID]
	if pending == nil {
		if state.ExecWrapper != nil {
			state.ExecWrapper.ChildCount++
		}
		tool := "mcp__" + firstNonEmpty(item.Server, "unknown") + "__" + firstNonEmpty(item.Tool, "unknown")
		args := item.Arguments
		if len(args) == 0 {
			args = json.RawMessage("{}")
		}
		recordCodexToolCall(agg, state, tool, item.ID, args, timestamp)
		pending = state.PendingTools[item.ID]
	}
	if pending == nil {
		return
	}
	failed := strings.EqualFold(item.Status, "failed") || codexResultExplicitError(item.Result)
	classification := toolFailureClassification{}
	if failed {
		classification = newFailureClassification("api_failure", "mcp", "mcp_error")
		if strings.EqualFold(item.Status, "failed") {
			classification.Basis = "status"
		} else {
			classification.Basis = "field"
		}
	}
	preview := ""
	if item.Error != nil && item.Error.Message != "" {
		preview = previewString(item.Error.Message, 240)
	} else if len(item.Result) > 0 && string(item.Result) != "null" {
		preview = toolResultPreview(item.Result)
	}
	durationMs := item.Duration.Secs*1000 + item.Duration.Nanos/1_000_000
	recordCodexToolResult(agg, pending, classification, preview, timestamp, durationMs)
	delete(state.PendingTools, item.ID)
}

func recordCodexTurnAborted(raw json.RawMessage, state *codexSessionState, timestamp time.Time, agg *ProjectAggregate) {
	var payload struct {
		Reason string `json:"reason"`
	}
	if json.Unmarshal(raw, &payload) != nil {
		return
	}
	stat := ensureSessionStat(agg, codexSessionID(state), codexProject(state))
	if stat == nil {
		return
	}
	recordSessionTimestamp(stat, timestamp)
	stat.Outcome = "aborted"
	stat.StopReason = previewString(payload.Reason, 120)
}

func recordCodexTaskComplete(raw json.RawMessage, state *codexSessionState, timestamp time.Time, agg *ProjectAggregate) {
	var payload struct {
		DurationMs int64 `json:"duration_ms"`
	}
	if json.Unmarshal(raw, &payload) != nil {
		return
	}
	recordCodexSessionSeen(agg, state, timestamp)
	call := pendingToolCall{
		Project:   codexProject(state),
		SessionID: codexSessionID(state),
		Timestamp: timestamp,
	}
	for _, target := range codexAggregatesForCall(agg, call) {
		recordTurnDurationLocked(target, payload.DurationMs, 0, call.SessionID, call.Project, timestamp)
	}
	if state.ActivePlan {
		for _, target := range codexAggregatesForCall(agg, call) {
			recordPlanModeExitLocked(target, "task_complete", call.SessionID)
		}
		state.ActivePlan = false
	}
}

func recordCodexContextCompacted(state *codexSessionState, timestamp time.Time, agg *ProjectAggregate) {
	call := pendingToolCall{
		Project:   codexProject(state),
		SessionID: codexSessionID(state),
		Timestamp: timestamp,
	}
	for _, target := range codexAggregatesForCall(agg, call) {
		ensureCodexContextStats(target).ContextCompactions++
	}
}

type codexTokenUsage struct {
	InputTokens           int `json:"input_tokens"`
	CachedInputTokens     int `json:"cached_input_tokens"`
	OutputTokens          int `json:"output_tokens"`
	ReasoningOutputTokens int `json:"reasoning_output_tokens"`
	TotalTokens           int `json:"total_tokens"`
}

// 同一会话可能在限额刷新或上下文压缩后重报用量，甚至改写 last_token_usage。
// 只有相邻有效快照的正累计值相等才跳过。累计值回落和无累计值的旧日志仍按次记账。
func (state *codexSessionState) consumeTokenUsage(raw json.RawMessage) (codexTokenUsage, bool) {
	var payload struct {
		Type string `json:"type"`
		Info struct {
			LastTokenUsage  codexTokenUsage `json:"last_token_usage"`
			TotalTokenUsage struct {
				TotalTokens int64 `json:"total_tokens"`
			} `json:"total_token_usage"`
		} `json:"info"`
	}
	if json.Unmarshal(raw, &payload) != nil || payload.Type != "token_count" || payload.Info.LastTokenUsage.TotalTokens <= 0 {
		return codexTokenUsage{}, false
	}
	total := payload.Info.TotalTokenUsage.TotalTokens
	if total > 0 && total == state.TokenTotal {
		return codexTokenUsage{}, false
	}
	state.TokenTotal = total
	return payload.Info.LastTokenUsage, true
}

func recordCodexTokenCount(raw json.RawMessage, state *codexSessionState, timestamp time.Time, agg *ProjectAggregate) {
	usage, ok := state.consumeTokenUsage(raw)
	if !ok {
		return
	}
	tokens := usage.TotalTokens
	model := codexModel(state)
	dateKey := timestamp.Format("2006-01-02")
	projectName := codexProject(state)
	sessionID := codexSessionID(state)
	for _, target := range []*ProjectAggregate{
		agg,
		ensureDailyRuntimeAggregate(agg, dateKey),
		ensureDailyProjectRuntimeAggregate(agg, dateKey, projectName),
		ensureDailySessionRuntimeAggregate(agg, dateKey, sessionID),
	} {
		recordModelUsageLocked(target, model, tokens)
		recordModelTokenBreakdownLocked(target, model, usage.InputTokens, usage.CachedInputTokens, usage.OutputTokens, usage.ReasoningOutputTokens)
		recordCodexSessionTokenUsage(target, sessionID, projectName, model, timestamp, usage.InputTokens, usage.OutputTokens+usage.ReasoningOutputTokens, tokens)
		recordCodexCostUsageLocked(target, sessionID, projectName, model, usage.InputTokens, usage.CachedInputTokens, 0, usage.OutputTokens+usage.ReasoningOutputTokens, tokens, true)
		recordContextTokenUsage(target, usage.InputTokens, usage.CachedInputTokens, usage.ReasoningOutputTokens, tokens)
	}
	if agg.DailyModelCounts[dateKey] == nil {
		agg.DailyModelCounts[dateKey] = make(map[string]int)
	}
	agg.DailyModelCounts[dateKey][model]++
	if agg.DailyModelTokens[dateKey] == nil {
		agg.DailyModelTokens[dateKey] = make(map[string]int)
	}
	agg.DailyModelTokens[dateKey][model] += tokens
}

// recordCodexCostUsageLocked 供 codex/pi/opencode/zcode 共用；没有缓存写入概念的
// provider 传 cacheCreationTokens=0。cacheReadInInput 表示源数据的 inputTokens
// 是否已包含缓存读取（Codex/zcode 是，pi/opencode 否），用于统一占比分母。
func recordCodexCostUsageLocked(agg *ProjectAggregate, sessionID, projectName, model string, inputTokens, cacheReadTokens, cacheCreationTokens, outputTokens, totalTokens int, cacheReadInInput bool) {
	modelStat := ensureCostModelStat(agg, model)
	modelStat.RequestCount++
	modelStat.InputTokens += inputTokens
	modelStat.OutputTokens += outputTokens
	modelStat.CacheReadTokens += cacheReadTokens
	modelStat.CacheCreationTokens += cacheCreationTokens
	cacheInputTokens := inputTokens + cacheCreationTokens
	if !cacheReadInInput {
		cacheInputTokens += cacheReadTokens
	}
	modelStat.CacheInputTokens += cacheInputTokens
	modelStat.TotalTokens += totalTokens

	projectStat := ensureCostProjectStat(agg, projectName)
	projectStat.RequestCount++
	projectStat.InputTokens += inputTokens
	projectStat.OutputTokens += outputTokens
	projectStat.CacheReadTokens += cacheReadTokens
	projectStat.CacheCreationTokens += cacheCreationTokens
	projectStat.CacheInputTokens += cacheInputTokens
	projectStat.TotalTokens += totalTokens

	if sessionID != "" {
		sessionStat := ensureCostSessionStat(agg, sessionID, projectName)
		sessionStat.RequestCount++
		sessionStat.InputTokens += inputTokens
		sessionStat.OutputTokens += outputTokens
		sessionStat.CacheReadTokens += cacheReadTokens
		sessionStat.CacheCreationTokens += cacheCreationTokens
		sessionStat.CacheInputTokens += cacheInputTokens
		sessionStat.TotalTokens += totalTokens
		if sessionStat.Model == "" {
			sessionStat.Model = model
		} else if sessionStat.Model != model {
			sessionStat.Model = "mixed"
		}
	}
}

func recordCodexSessionTokenUsage(agg *ProjectAggregate, sessionID, projectName, model string, timestamp time.Time, inputTokens, outputTokens, totalTokens int) {
	stat := ensureSessionStat(agg, sessionID, projectName)
	if stat == nil {
		return
	}
	stat.TotalTokens += totalTokens
	stat.InputTokens += inputTokens
	stat.OutputTokens += outputTokens
	if stat.ModelsUsed == nil {
		stat.ModelsUsed = make(map[string]int)
	}
	stat.ModelsUsed[model]++
	recordSessionTimestamp(stat, timestamp)
}

func recordCodexToolResult(agg *ProjectAggregate, pending *codexPendingTool, classification toolFailureClassification, preview string, timestamp time.Time, durationMs int64) {
	if pending == nil || pending.ResultRecorded {
		return
	}
	pending.ResultRecorded = true
	resultSize := len(preview)
	for _, target := range codexAggregatesForCall(agg, pending.pendingToolCall) {
		if pending.WasMissingRecorded {
			// tail 增量：上一轮 EOF 已按 missing 入账，真实结果晚到时修正
			undoCodexMissingLocked(target, pending.pendingToolCall)
		}
		addToolResultLocked(target, pending.pendingToolCall, classification, preview, timestamp, durationMs, resultSize)
	}
}

// undoCodexMissingLocked 撤销 addMissingToolResultLocked 的核心计数。
// ponytail: 只修正 ToolStats/ToolModelStats 的 MissingResultCount，
// session/agent/skill/perf 子树的少量偏差保留（每次刷新最多受边界
// 处未闭合调用数影响，通常 0~2 个）；如需精确可做完整逆记账。
func undoCodexMissingLocked(agg *ProjectAggregate, call pendingToolCall) {
	if stat := agg.ToolStats[call.Tool]; stat != nil && stat.MissingResultCount > 0 {
		stat.MissingResultCount--
	}
	if call.Model != "" {
		key := call.Model + "\x00" + call.Tool
		if stat := agg.ToolModelStats[key]; stat != nil && stat.MissingResultCount > 0 {
			stat.MissingResultCount--
		}
	}
}

func recordCodexUpdatePlanEvent(agg *ProjectAggregate, state *codexSessionState, input json.RawMessage, timestamp time.Time) {
	if len(input) == 0 {
		return
	}
	var payload struct {
		Plan []struct {
			Step   string `json:"step"`
			Status string `json:"status"`
		} `json:"plan"`
	}
	if json.Unmarshal(input, &payload) != nil || len(payload.Plan) == 0 {
		return
	}
	call := pendingToolCall{
		Project:   codexProject(state),
		SessionID: codexSessionID(state),
		Timestamp: timestamp,
	}
	for _, target := range codexAggregatesForCall(agg, call) {
		if state.ActivePlan {
			recordPlanModeReentryLocked(target, call.SessionID)
		} else {
			recordPlanModeLocked(target, "", false, call.SessionID, call.Project)
		}
		recordCodexPlanSteps(target, payload.Plan)
	}
	state.ActivePlan = true
}

func recordCodexPatchFileOperations(agg *ProjectAggregate, pending *codexPendingTool, changes map[string]codexPatchChange, failed bool) {
	if pending == nil || len(changes) == 0 {
		return
	}
	for _, target := range codexAggregatesForCall(agg, pending.pendingToolCall) {
		for path, change := range changes {
			operation := codexPatchFileOperation(change.Type)
			recordCodexFileOperation(target, operation, path, pending.Model, failed)
			added, deleted := codexPatchLineDelta(change)
			recordCodexFileDiff(target, path, added, deleted)
			if change.MovePath != "" && change.MovePath != path {
				recordCodexFileOperation(target, "Write", change.MovePath, pending.Model, failed)
				recordCodexFileDiff(target, change.MovePath, 0, 0)
			}
		}
	}
}

func recordCodexFileOperation(agg *ProjectAggregate, operation, path, model string, failed bool) {
	if strings.TrimSpace(path) == "" {
		return
	}
	key := operation + "\x00" + path
	if agg.FileOperationStats[key] == nil {
		agg.FileOperationStats[key] = &FileOperationStat{Operation: operation, Path: path}
	}
	stat := agg.FileOperationStats[key]
	stat.CallCount++
	mStat := ensureFileOperationModelStat(agg, operation, path, model)
	mStat.CallCount++
	recordFileHotStatLocked(agg, operation, path)
	if failed {
		stat.FailureCount++
		mStat.FailureCount++
		updateFileHotResultLocked(agg, path, true, false)
		if operation == "Edit" {
			recordFileEditFailureLocked(agg, path, "tool", "apply_patch_failed")
		}
		return
	}
	stat.SuccessCount++
	mStat.SuccessCount++
	updateFileHotResultLocked(agg, path, false, false)
}

func recordCodexFileDiff(agg *ProjectAggregate, path string, addedLines, deletedLines int) {
	if strings.TrimSpace(path) == "" {
		return
	}
	if agg.FileDiffStats == nil {
		agg.FileDiffStats = make(map[string]*FileDiffAgg)
	}
	if agg.FileDiffStats[path] == nil {
		agg.FileDiffStats[path] = &FileDiffAgg{Path: path, Extension: fileExtensionLabel(path)}
	}
	stat := agg.FileDiffStats[path]
	stat.PatchEvents++
	stat.AddedLines += addedLines
	stat.DeletedLines += deletedLines
}

func recordCodexPlanSteps(agg *ProjectAggregate, steps []struct {
	Step   string `json:"step"`
	Status string `json:"status"`
}) {
	if len(steps) == 0 {
		return
	}
	if agg.PlanStepAgg == nil {
		agg.PlanStepAgg = &PlanStepAgg{
			StatusCounts: make(map[string]int),
			StepCounts:   make(map[string]*PlanStepHotAgg),
		}
	}
	agg.PlanStepAgg.UpdateEvents++
	agg.PlanStepAgg.TotalSteps += len(steps)
	if len(steps) > agg.PlanStepAgg.MaxStepsPerUpdate {
		agg.PlanStepAgg.MaxStepsPerUpdate = len(steps)
	}
	for _, step := range steps {
		status := normalizeCodexPlanStatus(step.Status)
		agg.PlanStepAgg.StatusCounts[status]++
		label := previewString(step.Step, 160)
		if label == "" {
			label = "(empty)"
		}
		if agg.PlanStepAgg.StepCounts[label] == nil {
			agg.PlanStepAgg.StepCounts[label] = &PlanStepHotAgg{Step: label}
		}
		item := agg.PlanStepAgg.StepCounts[label]
		item.Count++
		item.LastStatus = status
	}
}

// recordContextTokenUsage 记录上下文规模；inputTokens 是完整 prompt
// （未缓存输入 + 缓存读 + 缓存写），各 provider 调用前自行归一。
func recordContextTokenUsage(agg *ProjectAggregate, inputTokens, cachedInputTokens, reasoningTokens, totalTokens int) {
	context := ensureCodexContextStats(agg)
	context.TokenEvents++
	context.TotalCachedInputTokens += cachedInputTokens
	context.TotalReasoningTokens += reasoningTokens
	if inputTokens > context.MaxInputTokens {
		context.MaxInputTokens = inputTokens
	}
	if totalTokens > context.MaxTotalTokens {
		context.MaxTotalTokens = totalTokens
	}
}

func ensureCodexContextStats(agg *ProjectAggregate) *ContextAnalysisData {
	if agg.ContextStats == nil {
		agg.ContextStats = &ContextAnalysisData{}
	}
	return agg.ContextStats
}

func codexPatchFileOperation(changeType string) string {
	switch strings.ToLower(strings.TrimSpace(changeType)) {
	case "add":
		return "Write"
	case "update":
		return "Edit"
	case "delete", "remove":
		return "Write"
	case "move", "rename":
		return "Edit"
	default:
		return "Edit"
	}
}

func codexPatchLineDelta(change codexPatchChange) (int, int) {
	if change.UnifiedDiff != "" {
		return countUnifiedDiffLines(change.UnifiedDiff)
	}
	switch strings.ToLower(strings.TrimSpace(change.Type)) {
	case "add":
		return countTextLines(change.Content), 0
	case "delete", "remove":
		return 0, countTextLines(change.Content)
	default:
		return 0, 0
	}
}

func countUnifiedDiffLines(diff string) (int, int) {
	added, deleted := 0, 0
	for _, line := range strings.Split(diff, "\n") {
		switch {
		case strings.HasPrefix(line, "+++") || strings.HasPrefix(line, "---"):
			continue
		case strings.HasPrefix(line, "+"):
			added++
		case strings.HasPrefix(line, "-"):
			deleted++
		}
	}
	return added, deleted
}

func countTextLines(text string) int {
	if text == "" {
		return 0
	}
	text = strings.TrimSuffix(text, "\n")
	if text == "" {
		return 0
	}
	return strings.Count(text, "\n") + 1
}

func fileExtensionLabel(path string) string {
	ext := strings.ToLower(filepath.Ext(path))
	if ext == "" {
		return "(none)"
	}
	return ext
}

func normalizeCodexPlanStatus(status string) string {
	status = strings.ToLower(strings.TrimSpace(status))
	if status == "" {
		return "unknown"
	}
	return status
}

func recordCodexMissingTool(agg *ProjectAggregate, call pendingToolCall) {
	for _, target := range codexAggregatesForCall(agg, call) {
		addMissingToolResultLocked(target, call)
	}
}

func ensureCodexPendingForResult(state *codexSessionState, callID, fallbackTool string, timestamp time.Time) *codexPendingTool {
	if callID != "" {
		if pending := state.PendingTools[callID]; pending != nil {
			return pending
		}
	}
	call := pendingToolCall{
		ID:        callID,
		Tool:      fallbackTool,
		Model:     codexModel(state),
		Project:   codexProject(state),
		SessionID: codexSessionID(state),
		Timestamp: timestamp,
	}
	pending := &codexPendingTool{pendingToolCall: call}
	if callID != "" {
		state.PendingTools[callID] = pending
	}
	return pending
}

func codexAggregatesForCall(agg *ProjectAggregate, call pendingToolCall) []*ProjectAggregate {
	dateKey := call.Timestamp.Format("2006-01-02")
	if call.Timestamp.IsZero() {
		return []*ProjectAggregate{agg}
	}
	return []*ProjectAggregate{
		agg,
		ensureDailyRuntimeAggregate(agg, dateKey),
		ensureDailyProjectRuntimeAggregate(agg, dateKey, call.Project),
		ensureDailySessionRuntimeAggregate(agg, dateKey, call.SessionID),
	}
}

func codexArgumentsRaw(raw json.RawMessage) json.RawMessage {
	if len(raw) == 0 {
		return nil
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		trimmed := strings.TrimSpace(s)
		if json.Valid([]byte(trimmed)) {
			return json.RawMessage(trimmed)
		}
		return mustJSONRaw(map[string]string{"input": s})
	}
	return raw
}

func codexToolInputRaw(arguments, input json.RawMessage) json.RawMessage {
	if len(arguments) != 0 {
		return codexArgumentsRaw(arguments)
	}
	return codexArgumentsRaw(input)
}

func codexWeakClassification(pending *codexPendingTool) toolFailureClassification {
	if pending == nil || !pending.WeakFailed || searchNoMatch(pending.pendingToolCall, nil, pending.WeakPreview) {
		return toolFailureClassification{}
	}
	// 弱结果只有输出文本可判：关键词命中是未确认信号，降级为疑似，
	// 避免读日志/grep error 的正常调用虚高失败率。
	basis := "regex_text"
	if codexExitCodeExpr.MatchString(pending.WeakPreview) {
		basis = "exit_code_text"
	}
	return newSuspectedFailureClassification("error_text", failureCategoryForTool(pending.Tool), "error_text", basis)
}

func codexOutputFailed(text string) bool {
	matches := codexExitCodeExpr.FindStringSubmatch(text)
	if len(matches) == 2 {
		code, err := strconv.Atoi(matches[1])
		return err == nil && code != 0
	}
	return toolFailureExpr.MatchString(text)
}

func codexResultHasError(raw json.RawMessage) bool {
	lower := strings.ToLower(string(raw))
	return strings.Contains(lower, `"error"`) || strings.Contains(lower, `"is_error":true`) || strings.Contains(lower, `"success":false`)
}

// codexResultExplicitError 仅识别结构化的失败字段：is_error/success:false。
func codexResultExplicitError(raw json.RawMessage) bool {
	lower := strings.ToLower(string(raw))
	return strings.Contains(lower, `"is_error":true`) || strings.Contains(lower, `"iserror":true`) || strings.Contains(lower, `"success":false`)
}

func rawCodexString(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	return string(raw)
}

func mustJSONRaw(v interface{}) json.RawMessage {
	raw, _ := json.Marshal(v)
	return raw
}

func recordCodexEventType(agg *ProjectAggregate, eventType string) {
	if eventType == "" {
		return
	}
	if agg.EventTypes == nil {
		agg.EventTypes = make(map[string]int)
	}
	agg.EventTypes[eventType]++
}

func codexSessionID(state *codexSessionState) string {
	return firstNonEmpty(state.SessionID, "unknown")
}

func codexProject(state *codexSessionState) string {
	return firstNonEmpty(state.Project, "Unknown")
}

func codexModel(state *codexSessionState) string {
	return firstNonEmpty(state.CurrentModel, "unknown")
}
