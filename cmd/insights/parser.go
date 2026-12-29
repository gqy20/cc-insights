package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

var toolFailureExpr = regexp.MustCompile(`(?i)(error|failed|exception|traceback|timed out|timeout|permission denied|no such file|command failed|exit code|is_error|\"success\"\s*:\s*false|失败|错误|异常|超时|权限|不存在)`)
var strongBashFailureExpr = regexp.MustCompile(`(?im)(^|\b)(panic:|fatal:|npm err!|command not found|no such file or directory)\b|^### error\b|^error:\s`)
var exitCodeExpr = regexp.MustCompile(`(?i)(exit code|exited with code|exit status)\s+(-?\d+)`)
var httpStatusExpr = regexp.MustCompile(`\b(4\d\d|5\d\d)\b`)
var portInUseExpr = regexp.MustCompile(`(?m)port \d+ is already in use`)

const maxFailureSamples = 5000

type toolFailureClassification struct {
	Nature   string
	Kind     string
	Category string
	Reason   string
	Failed   bool
	// Suspected 疑似失败：仅凭输出文本/子串命中推断，未经 exit_code、
	// is_error、success:false 等结构化信号确认。不计入失败率，
	// 原因带 suspect_ 前缀，可在 err/why 中单独下钻。
	Suspected bool
	// Basis 判定依据（exit_code / regex_text / exit_code_text / field / substring），
	// 随失败样例输出，用于解释"为什么算失败"。
	Basis string
}

// suspectedReasonPrefix 疑似失败原因统一前缀
const suspectedReasonPrefix = "suspect_"

func parseToolResults(record ProjectRecord, timestamp time.Time, projectName string, pendingTools map[string]pendingToolCall, agg *ProjectAggregate) {
	var msg struct {
		Content json.RawMessage `json:"content"`
	}
	if err := json.Unmarshal(record.Message, &msg); err != nil {
		return
	}

	contentRaw := bytes.TrimSpace(msg.Content)
	if len(contentRaw) == 0 || contentRaw[0] != '[' {
		return
	}

	var contents []AssistantContent
	if err := json.Unmarshal(contentRaw, &contents); err != nil {
		return
	}

	for _, content := range contents {
		if content.Type != "tool_result" || content.ToolUseID == "" {
			continue
		}

		call, ok := pendingTools[content.ToolUseID]
		if !ok {
			call = pendingToolCall{
				ID:          content.ToolUseID,
				Tool:        "unknown",
				Model:       "unknown",
				Project:     projectName,
				SessionID:   record.SessionID,
				AgentID:     record.AgentID,
				IsSidechain: record.IsSidechain,
				Timestamp:   timestamp,
			}
		}
		dateKey := call.Timestamp.Format("2006-01-02")
		if call.Timestamp.IsZero() {
			dateKey = timestamp.Format("2006-01-02")
		}
		dailyAgg := ensureDailyRuntimeAggregate(agg, dateKey)
		dailyProjectAgg := ensureDailyProjectRuntimeAggregate(agg, dateKey, call.Project)
		dailySessionAgg := ensureDailySessionRuntimeAggregate(agg, dateKey, call.SessionID)

		classification := classifyToolResult(call.Tool, content)
		if content.IsError && searchNoMatch(call, nil, toolResultText(content.Content)) {
			classification = toolFailureClassification{}
		}
		preview := toolResultPreview(content.Content)

		// M5: compute duration and result size
		durationMs := timestamp.Sub(call.Timestamp).Milliseconds()
		text := toolResultText(content.Content)
		classification.identifyNature(text)
		resultSize := len(text)

		if !ok {
			addToolCallLocked(agg, call.Tool, call.Model)
			addAgentToolCallLocked(agg, call)
			addSessionToolCallLocked(agg, call)
			addToolCallLocked(dailyAgg, call.Tool, call.Model)
			addAgentToolCallLocked(dailyAgg, call)
			addSessionToolCallLocked(dailyAgg, call)
			addToolCallLocked(dailyProjectAgg, call.Tool, call.Model)
			addAgentToolCallLocked(dailyProjectAgg, call)
			addSessionToolCallLocked(dailyProjectAgg, call)
			addToolCallLocked(dailySessionAgg, call.Tool, call.Model)
			addAgentToolCallLocked(dailySessionAgg, call)
			addSessionToolCallLocked(dailySessionAgg, call)
		}
		addToolResultLocked(agg, call, classification, preview, timestamp, durationMs, resultSize)
		addToolResultLocked(dailyAgg, call, classification, preview, timestamp, durationMs, resultSize)
		addToolResultLocked(dailyProjectAgg, call, classification, preview, timestamp, durationMs, resultSize)
		addToolResultLocked(dailySessionAgg, call, classification, preview, timestamp, durationMs, resultSize)

		delete(pendingTools, content.ToolUseID)
	}
}

func addToolCallLocked(agg *ProjectAggregate, tool string, model string) {
	stat := ensureToolStat(agg, tool)
	stat.CallCount++
	modelStat := ensureToolModelStat(agg, tool, model)
	modelStat.CallCount++
}

func addToolResultLocked(agg *ProjectAggregate, call pendingToolCall, classification toolFailureClassification, preview string, timestamp time.Time, durationMs int64, resultSize int) {
	stat := ensureToolStat(agg, call.Tool)
	modelStat := ensureToolModelStat(agg, call.Tool, call.Model)
	if classification.Suspected {
		// 疑似失败：按成功记账（保持 成功+失败=调用数），但保留
		// suspect_ 原因统计与失败样例，供 err/why 单独下钻。
		stat.SuccessCount++
		modelStat.SuccessCount++
		if call.Tool == "Skill" {
			recordSkillToolResultLocked(agg, call, false, false)
		}
		recordSkillSessionToolResultLocked(agg, call, false, false)
		addAgentToolResultLocked(agg, call, false, false)
		addSessionToolResultLocked(agg, call, false, false)
		addCommandOrFileResultLocked(agg, call, false, false)
		recordFailureAnalysisLocked(agg, call, classification)
		if len(agg.FailureSamples) < maxFailureSamples {
			agg.FailureSamples = append(agg.FailureSamples, ToolFailureSample{
				Tool:           call.Tool,
				Model:          call.Model,
				Nature:         classification.Nature,
				Kind:           classification.Kind,
				Category:       classification.Category,
				Reason:         classification.Reason,
				Project:        call.Project,
				SessionID:      call.SessionID,
				Timestamp:      timestamp.Format(time.RFC3339),
				ContentPreview: preview,
				Basis:          classification.Basis,
			})
		}
		recordToolPerformanceLocked(agg, call, durationMs, resultSize, false, false)
		return
	}
	if classification.Failed {
		stat.FailureCount++
		modelStat.FailureCount++
		if call.Tool == "Skill" {
			recordSkillToolResultLocked(agg, call, true, false)
		}
		recordSkillSessionToolResultLocked(agg, call, true, false)
		addAgentToolResultLocked(agg, call, true, false)
		addSessionToolResultLocked(agg, call, true, false)
		classification.identifyNature(preview)
		if agg.FailureNatures == nil {
			agg.FailureNatures = make(map[failureNatureKey]int)
		}
		agg.FailureNatures[failureNatureKey{classification.Nature, call.Tool, call.Model, classification.Category, classification.Reason}]++
		recordCommandFailure(agg, call, timestamp)
		addCommandOrFileResultLocked(agg, call, true, false)
		recordFailureAnalysisLocked(agg, call, classification)
		// file_analysis: 按文件记录 Edit 失败原因
		if (call.Tool == "Edit" || call.Tool == "MultiEdit") && call.FileOpKey != "" {
			if parts := strings.SplitN(call.FileOpKey, "\x00", 2); len(parts) == 2 {
				recordFileEditFailureLocked(agg, parts[1], classification.Category, classification.Reason)
			}
		}
		if len(agg.FailureSamples) < maxFailureSamples {
			agg.FailureSamples = append(agg.FailureSamples, ToolFailureSample{
				Tool:           call.Tool,
				Model:          call.Model,
				Nature:         classification.Nature,
				Kind:           classification.Kind,
				Category:       classification.Category,
				Reason:         classification.Reason,
				Project:        call.Project,
				SessionID:      call.SessionID,
				Timestamp:      timestamp.Format(time.RFC3339),
				ContentPreview: preview,
				Basis:          classification.Basis,
			})
		}
		// M5: record performance for error result
		recordToolPerformanceLocked(agg, call, durationMs, resultSize, true, false)
		return
	}
	stat.SuccessCount++
	modelStat.SuccessCount++
	if call.Tool == "Skill" {
		recordSkillToolResultLocked(agg, call, false, false)
	}
	recordSkillSessionToolResultLocked(agg, call, false, false)
	addAgentToolResultLocked(agg, call, false, false)
	addSessionToolResultLocked(agg, call, false, false)
	addCommandOrFileResultLocked(agg, call, false, false)
	// M5: record performance for success result
	recordToolPerformanceLocked(agg, call, durationMs, resultSize, false, false)
}

func addMissingToolResultLocked(agg *ProjectAggregate, call pendingToolCall) {
	stat := ensureToolStat(agg, call.Tool)
	stat.MissingResultCount++
	modelStat := ensureToolModelStat(agg, call.Tool, call.Model)
	modelStat.MissingResultCount++
	if call.Tool == "Skill" {
		recordSkillToolResultLocked(agg, call, false, true)
	}
	recordSkillSessionToolResultLocked(agg, call, false, true)
	addAgentToolResultLocked(agg, call, false, true)
	addSessionToolResultLocked(agg, call, false, true)
	addCommandOrFileResultLocked(agg, call, false, true)
	// M5: record missing result
	recordToolPerformanceLocked(agg, call, -1, 0, false, true)
}

// --- file_analysis: 按文件记录 Edit 失败原因 ---

func recordFileEditFailureLocked(agg *ProjectAggregate, path, category, reason string) {
	if agg.FileEditFailures == nil {
		agg.FileEditFailures = make(map[string]*FileEditFailureAgg)
	}
	if agg.FileEditFailures[path] == nil {
		agg.FileEditFailures[path] = &FileEditFailureAgg{
			Path:         path,
			ReasonCounts: make(map[string]int),
		}
	}
	agg.FileEditFailures[path].TotalFailures++
	reasonKey := reason
	if reasonKey == "" {
		reasonKey = category
	}
	if reasonKey == "" {
		reasonKey = "unknown"
	}
	agg.FileEditFailures[path].ReasonCounts[reasonKey]++
}

// --- file_analysis: file-history-snapshot 事件 ---

func recordFileHistorySnapshotLocked(agg *ProjectAggregate, rawAttachment json.RawMessage, sessionID string) {
	var snap struct {
		Snapshot struct {
			TrackedFileBackups map[string]struct {
				BackupFileName string `json:"backupFileName"`
				Version        int    `json:"version"`
				BackupTime     string `json:"backupTime"`
			} `json:"trackedFileBackups"`
		} `json:"snapshot"`
		IsSnapshotUpdate bool `json:"isSnapshotUpdate"`
	}
	if err := json.Unmarshal(rawAttachment, &snap); err != nil {
		return
	}
	for filePath := range snap.Snapshot.TrackedFileBackups {
		if agg.FileSnapshotStats == nil {
			agg.FileSnapshotStats = make(map[string]*FileSnapshotAgg)
		}
		if agg.FileSnapshotStats[filePath] == nil {
			agg.FileSnapshotStats[filePath] = &FileSnapshotAgg{
				Path:       filePath,
				SessionSet: make(map[string]bool),
			}
		}
		s := agg.FileSnapshotStats[filePath]
		s.SnapshotCount++
		backup := snap.Snapshot.TrackedFileBackups[filePath]
		if backup.Version > s.MaxVersion {
			s.MaxVersion = backup.Version
		}
		if sessionID != "" && !s.SessionSet[sessionID] {
			s.SessionSet[sessionID] = true
		}
		if snap.IsSnapshotUpdate {
			s.IsUpdateCount++
		}
	}
}

// --- file_analysis: edited_text_file attachment ---

func recordEditedTextFileLocked(agg *ProjectAggregate, filename string, rawAttachment json.RawMessage) {
	if filename == "" || rawAttachment == nil {
		return
	}
	var edited struct {
		Snippet string `json:"snippet"`
	}
	if err := json.Unmarshal(rawAttachment, &edited); err != nil {
		return
	}
	if agg.FileEditedStats == nil {
		agg.FileEditedStats = make(map[string]*FileEditedAgg)
	}
	stat := agg.FileEditedStats[filename]
	if stat == nil {
		stat = &FileEditedAgg{Path: filename}
		agg.FileEditedStats[filename] = stat
	}
	stat.EditCount++
	lineCount := countLines(edited.Snippet)
	stat.TotalLines += lineCount
	stat.TotalChars += int64(len(edited.Snippet))
}

func countLines(s string) int {
	if s == "" {
		return 0
	}
	n := 1
	for _, ch := range s {
		if ch == '\n' {
			n++
		}
	}
	return n
}

// --- end file_analysis ---

// --- task_plan_analysis (Milestone 4): Plan event recording functions ---

// ensurePlanModeAgg lazy-init PlanModeAgg on ProjectAggregate
func ensurePlanModeAgg(agg *ProjectAggregate) *PlanModeAgg {
	if agg.PlanModeAgg == nil {
		agg.PlanModeAgg = &PlanModeAgg{
			ExitReasons:   make(map[string]int),
			PlanFilePaths: make(map[string]*PlanFileAgg),
			SessionSet:    make(map[string]bool),
		}
	}
	return agg.PlanModeAgg
}

// recordPlanModeLocked records a plan_mode entry event
func recordPlanModeLocked(agg *ProjectAggregate, planFilePath string, planExists bool, sessionID, cwd string) {
	p := ensurePlanModeAgg(agg)
	p.EntryCount++
	if sessionID != "" && !p.SessionSet[sessionID] {
		p.SessionSet[sessionID] = true
	}
	// Track referenced plan file path for uniqueness counting
	if planFilePath != "" {
		if p.PlanFilePaths[planFilePath] == nil {
			p.PlanFilePaths[planFilePath] = &PlanFileAgg{
				FilePath:    planFilePath,
				FileName:    filepath.Base(planFilePath),
				RefSessions: make(map[string]bool),
			}
		}
	}
}

// recordPlanModeExitLocked records a plan_mode_exit event
func recordPlanModeExitLocked(agg *ProjectAggregate, exitReason, sessionID string) {
	p := ensurePlanModeAgg(agg)
	p.ExitCount++
	if exitReason == "" {
		exitReason = "unknown"
	}
	p.ExitReasons[exitReason]++
}

// recordPlanModeReentryLocked records a plan_mode_reentry event
func recordPlanModeReentryLocked(agg *ProjectAggregate, sessionID string) {
	p := ensurePlanModeAgg(agg)
	p.ReentryCount++
}

// recordPlanFileReferenceLocked records a plan_file_reference (has full markdown content!)
func recordPlanFileReferenceLocked(agg *ProjectAggregate, planFilePath, planContent, sessionID string) {
	if planFilePath == "" {
		return
	}
	p := ensurePlanModeAgg(agg)
	if p.PlanFilePaths[planFilePath] == nil {
		p.PlanFilePaths[planFilePath] = &PlanFileAgg{
			FilePath:    planFilePath,
			FileName:    filepath.Base(planFilePath),
			RefSessions: make(map[string]bool),
		}
	}
	pf := p.PlanFilePaths[planFilePath]
	// Only store content once (first reference wins)
	if pf.PlanContent == "" && planContent != "" {
		pf.PlanContent = planContent
		pf.CharCount = len(planContent)
		pf.LineCount = strings.Count(planContent, "\n") + 1
		pf.HasCode = strings.Contains(planContent, "```")
		if len(planContent) > 200 {
			pf.Preview = strings.TrimSpace(planContent[:200])
		} else {
			pf.Preview = strings.TrimSpace(planContent)
		}
	}
	// Dedup ref count per session
	if sessionID != "" && !pf.RefSessions[sessionID] {
		pf.RefSessions[sessionID] = true
		pf.RefCount++
	}
}

// recordGoalStatusLocked records a goal_status event (capped at 50 to prevent unbounded growth)
func recordGoalStatusLocked(agg *ProjectAggregate, met, sentinel bool, condition, sessionID string, timestamp time.Time) {
	if agg.GoalStatusAgg == nil {
		agg.GoalStatusAgg = &GoalStatusAgg{}
	}
	agg.GoalStatusAgg.Items = append(agg.GoalStatusAgg.Items, GoalStatusItem{
		SessionID: sessionID,
		Met:       met,
		Sentinel:  sentinel,
		Condition: condition,
		Timestamp: timestamp.Format(time.RFC3339),
	})
	if len(agg.GoalStatusAgg.Items) > 50 {
		agg.GoalStatusAgg.Items = agg.GoalStatusAgg.Items[:50]
	}
}

// recordReminderLocked records task_reminder or todo_reminder frequency
func recordReminderLocked(agg *ProjectAggregate, kind, sessionID, cwd string) {
	if agg.ReminderAgg == nil {
		agg.ReminderAgg = &ReminderAgg{
			TaskSessionCounts:   make(map[string]int),
			TodoSessionCounts:   make(map[string]int),
			TaskSessionProjects: make(map[string]string),
			TodoSessionProjects: make(map[string]string),
		}
	}
	r := agg.ReminderAgg
	if kind == "task" {
		r.TaskReminderCount++
		r.TaskSessionCounts[sessionID]++
		if _, exists := r.TaskSessionProjects[sessionID]; !exists {
			r.TaskSessionProjects[sessionID] = cwd
		}
	} else {
		r.TodoReminderCount++
		r.TodoSessionCounts[sessionID]++
		if _, exists := r.TodoSessionProjects[sessionID]; !exists {
			r.TodoSessionProjects[sessionID] = cwd
		}
	}
}

// --- end task_plan_analysis ---

func recordRuntimeEventLocked(agg *ProjectAggregate, record ProjectRecord, timestamp time.Time, projectName string) {
	recordSessionRecordLocked(agg, record, timestamp, projectName)

	eventType := record.Type
	if eventType == "" {
		eventType = "unknown"
	}
	if record.IsApiErrorMessage || (record.Type == "system" && record.Subtype == "api_error") {
		eventType = "api_error:" + apiErrorEventReason(record)
	}
	if strings.HasPrefix(eventType, "api_error:") {
		if len(agg.EventSamples) < 40 {
			addEventSampleLocked(agg, eventType, projectName, record.SessionID, timestamp, string(record.Error))
		}
	}

	if eventType == "attachment" {
		var attachment struct {
			Type       string  `json:"type"`
			HookName   string  `json:"hookName"`
			HookEvent  string  `json:"hookEvent"`
			Command    string  `json:"command"`
			Stdout     string  `json:"stdout"`
			Stderr     string  `json:"stderr"`
			ExitCode   int     `json:"exitCode"`
			DurationMs int     `json:"durationMs"`
			Filename   string  `json:"filename"`
			Used       float64 `json:"used"`
			Total      float64 `json:"total"`
			Remaining  float64 `json:"remaining"`
			Skills     []struct {
				Name string `json:"name"`
				Path string `json:"path"`
			} `json:"skills"`
			Snapshot json.RawMessage `json:"snapshot"` // file-analysis: for file-history-snapshot
			// task_plan_analysis (Milestone 4): plan/task attachment fields
			PlanFilePath string `json:"planFilePath"` // plan_mode, plan_file_reference
			PlanExists   bool   `json:"planExists"`   // plan_mode
			ReminderType string `json:"reminderType"` // plan_mode
			IsSubAgent   bool   `json:"isSubAgent"`   // plan_mode
			PlanContent  string `json:"planContent"`  // plan_file_reference (full markdown!)
			ExitReason   string `json:"exitReason"`   // plan_mode_exit
			Met          bool   `json:"met"`          // goal_status
			Sentinel     bool   `json:"sentinel"`     // goal_status
			Condition    string `json:"condition"`    // goal_status
			ItemCount    int    `json:"itemCount"`    // task_reminder, todo_reminder
		}
		if err := json.Unmarshal(record.Attachment, &attachment); err == nil && attachment.Type != "" {
			eventType = "attachment:" + attachment.Type
			switch attachment.Type {
			case "hook_success", "hook_cancelled", "hook_non_blocking_error":
				recordHookEventLocked(agg, attachment.Type, attachment.HookName, attachment.HookEvent, attachment.Command, attachment.Stderr, attachment.DurationMs, record.SessionID)
				recordSessionHookLocked(agg, record.SessionID, projectName, attachment.Type, attachment.HookName, attachment.HookEvent, attachment.Stderr, attachment.DurationMs)
			case "invoked_skills":
				for _, skill := range attachment.Skills {
					recordSkillLocked(agg, skill.Name, skill.Path)
					recordSkillAttachmentInvocationLocked(agg, skill.Name, skill.Path, projectName, "", record.AgentID, record.IsSidechain)
				}
			case "skill_listing":
				recordSkillListingLocked(agg, record.Attachment)
			case "dynamic_skill":
				recordDynamicSkillLocked(agg, record.Attachment)
			case "opened_file_in_ide":
				recordOpenedFileLocked(agg, attachment.Filename)
			case "budget_usd":
				recordBudgetLocked(agg, attachment.Used, attachment.Total, attachment.Remaining, timestamp, projectName, record.SessionID)
			case "queued_command":
				// Counted through event type below.
			case "file-history-snapshot":
				recordFileHistorySnapshotLocked(agg, record.Attachment, record.SessionID)
			case "edited_text_file":
			case "plan_mode":
				recordPlanModeLocked(agg, attachment.PlanFilePath, attachment.PlanExists, record.SessionID, record.Cwd)
			case "plan_mode_exit":
				recordPlanModeExitLocked(agg, attachment.ExitReason, record.SessionID)
			case "plan_mode_reentry":
				recordPlanModeReentryLocked(agg, record.SessionID)
			case "plan_file_reference":
				recordPlanFileReferenceLocked(agg, attachment.PlanFilePath, attachment.PlanContent, record.SessionID)
			case "goal_status":
				recordGoalStatusLocked(agg, attachment.Met, attachment.Sentinel, attachment.Condition, record.SessionID, timestamp)
			case "task_reminder":
				recordReminderLocked(agg, "task", record.SessionID, record.Cwd)
			case "todo_reminder":
				recordReminderLocked(agg, "todo", record.SessionID, record.Cwd)
				recordEditedTextFileLocked(agg, attachment.Filename, record.Attachment)
			}
			if len(agg.EventSamples) < 40 && (strings.HasPrefix(attachment.Type, "hook_") || attachment.Type == "invoked_skills" || attachment.Type == "queued_command") {
				addEventSampleLocked(agg, eventType, projectName, record.SessionID, timestamp, string(record.Attachment))
			}
		}
	}

	agg.EventTypes[eventType]++
	switch eventType {
	case "attachment:queued_command":
		// Derived count comes from EventTypes in finalize.
	case "attachment:plan_mode", "attachment:plan_mode_exit":
		// Derived count comes from EventTypes in finalize.
	case "permission-mode":
		mode := record.PermissionMode
		if mode == "" {
			mode = rawStringField(record.Content, "mode")
		}
		if mode == "" {
			mode = rawStringField(record.Message, "permissionMode")
		}
		if mode == "" {
			mode = "unknown"
		}
		agg.PermissionModes[mode]++
	}

	agent := ensureAgentStat(agg, record.AgentID, record.IsSidechain)
	if (record.Type == "assistant" && !record.IsApiErrorMessage) || record.Type == "user" {
		agent.MessageCount++
	}
	if record.SessionID != "" {
		key := agent.AgentID
		if agg.AgentSessions[key] == nil {
			agg.AgentSessions[key] = make(map[string]bool)
		}
		if !agg.AgentSessions[key][record.SessionID] {
			agg.AgentSessions[key][record.SessionID] = true
			agent.SessionCount++
		}
	}
}

// apiErrorEventReason 提取 API 级失败原因：assistant 错误记录用 error 字符串，
// system/api_error 用 error 对象里的 status/message（429 归为 rate_limit）。
func apiErrorEventReason(record ProjectRecord) string {
	if len(record.Error) > 0 {
		var text string
		if json.Unmarshal(record.Error, &text) == nil {
			if v := strings.ToLower(strings.TrimSpace(text)); v != "" {
				return v
			}
		}
		var detail struct {
			Status  int    `json:"status"`
			Message string `json:"message"`
		}
		if json.Unmarshal(record.Error, &detail) == nil {
			if detail.Status == 429 {
				return "rate_limit"
			}
			if detail.Status >= 400 {
				return fmt.Sprintf("http_%d", detail.Status)
			}
			lower := strings.ToLower(detail.Message)
			switch {
			case strings.Contains(lower, "connection error") || strings.Contains(lower, "network"):
				return "network_error"
			case strings.Contains(lower, "timeout") || strings.Contains(lower, "timed out"):
				return "timeout"
			case strings.Contains(lower, "rate limit") || strings.Contains(lower, "429"):
				return "rate_limit"
			case strings.Contains(lower, "unauthorized") || strings.Contains(lower, "forbidden") || strings.Contains(lower, "auth"):
				return "auth_failed"
			}
		}
	}
	if record.ApiErrorStatus == 429 {
		return "rate_limit"
	}
	if record.ApiErrorType != "" {
		return record.ApiErrorType
	}
	if record.ApiErrorStatus >= 400 {
		return fmt.Sprintf("http_%d", record.ApiErrorStatus)
	}
	return "unknown"
}

func recordHookEventLocked(agg *ProjectAggregate, attachmentType, hookName, hookEvent, command, stderr string, durationMs int, sessionID string) {
	if hookName == "" {
		hookName = "unknown"
	}
	key := hookName + "\x00" + hookEvent
	if agg.HookStats[key] == nil {
		agg.HookStats[key] = &HookStatItem{HookName: hookName, HookEvent: hookEvent}
	}
	stat := agg.HookStats[key]
	stat.TotalCount++
	switch attachmentType {
	case "hook_success":
		stat.SuccessCount++
	case "hook_cancelled":
		stat.CancelledCount++
	default:
		stat.ErrorCount++
		if stderr != "" {
			stat.LastError = previewString(stderr, 240)
		}
	}
	if command != "" {
		stat.LastCommand = previewString(command, 160)
	}
	if durationMs > 0 {
		previous := float64(stat.TotalCount - 1)
		stat.AvgDurationMs = (stat.AvgDurationMs*previous + float64(durationMs)) / float64(stat.TotalCount)
	}
	// 记录该 hook 涉及的 session（去重），用于 hook→session 关联。
	if sessionID != "" {
		if stat.SessionIDs == nil {
			stat.SessionIDs = make(map[string]bool)
		}
		stat.SessionIDs[sessionID] = true
	}
}

func recordSkillLocked(agg *ProjectAggregate, name, path string) {
	name = normalizeSkillName(name)
	if name == "" {
		name = "unknown"
	}
	if agg.SkillStats[name] == nil {
		agg.SkillStats[name] = &SkillStatItem{Name: name, Path: path}
	}
	agg.SkillStats[name].Count++
	if agg.SkillStats[name].Path == "" {
		agg.SkillStats[name].Path = path
	}
}

func recordOpenedFileLocked(agg *ProjectAggregate, path string) {
	if path == "" {
		return
	}
	if agg.OpenedFiles[path] == nil {
		agg.OpenedFiles[path] = &FileAccessStat{Path: path}
	}
	agg.OpenedFiles[path].Count++
}

func recordBudgetLocked(agg *ProjectAggregate, used, total, remaining float64, timestamp time.Time, projectName string, sessionID string) {
	if agg.BudgetSummary == nil {
		agg.BudgetSummary = &BudgetSummary{}
	}
	agg.BudgetSummary.LatestUsed = used
	agg.BudgetSummary.LatestTotal = total
	agg.BudgetSummary.LatestRemaining = remaining
	agg.BudgetSummary.EventCount++
	if used > agg.BudgetSummary.MaxUsed {
		agg.BudgetSummary.MaxUsed = used
	}
	agg.BudgetTimeline = append(agg.BudgetTimeline, BudgetTimelineItem{
		Timestamp: timestamp.Format(time.RFC3339),
		Project:   projectName,
		SessionID: sessionID,
		Used:      used,
		Total:     total,
		Remaining: remaining,
	})
}

func addEventSampleLocked(agg *ProjectAggregate, eventType, project, sessionID string, timestamp time.Time, raw string) {
	agg.EventSamples = append(agg.EventSamples, EventSample{
		Type:           eventType,
		Project:        project,
		SessionID:      sessionID,
		Timestamp:      timestamp.Format(time.RFC3339),
		ContentPreview: previewString(raw, 240),
	})
}

func addAgentToolCallLocked(agg *ProjectAggregate, call pendingToolCall) {
	agent := ensureAgentStat(agg, call.AgentID, call.IsSidechain)
	agent.ToolCallCount++
	ensureAgentModelStat(agg, call.AgentID, call.Model, call.IsSidechain).ToolCallCount++
	if call.IsSidechain {
		return
	}
}

func addAgentToolResultLocked(agg *ProjectAggregate, call pendingToolCall, failed bool, missing bool) {
	agent := ensureAgentStat(agg, call.AgentID, call.IsSidechain)
	if failed {
		agent.ToolFailureCount++
	}
	if missing {
		agent.MissingResultCount++
	}
	mStat := ensureAgentModelStat(agg, call.AgentID, call.Model, call.IsSidechain)
	if failed {
		mStat.ToolFailureCount++
	}
	if missing {
		mStat.MissingResultCount++
	}
}

func ensureAgentStat(agg *ProjectAggregate, agentID string, isSidechain bool) *AgentStatItem {
	if agg.AgentStats == nil {
		agg.AgentStats = make(map[string]*AgentStatItem)
	}
	if agentID == "" {
		if isSidechain {
			agentID = "sidechain:unknown"
		} else {
			agentID = "main"
		}
	}
	if agg.AgentStats[agentID] == nil {
		agg.AgentStats[agentID] = &AgentStatItem{AgentID: agentID, IsSidechain: isSidechain}
	}
	if isSidechain {
		agg.AgentStats[agentID].IsSidechain = true
	}
	return agg.AgentStats[agentID]
}

func ensureAgentModelStat(agg *ProjectAggregate, agentID, model string, isSidechain bool) *AgentModelStat {
	if agg.AgentModelStats == nil {
		agg.AgentModelStats = make(map[string]*AgentModelStat)
	}
	if agentID == "" {
		if isSidechain {
			agentID = "sidechain:unknown"
		} else {
			agentID = "main"
		}
	}
	if model == "" {
		model = "unknown"
	}
	key := model + "\x00" + agentID
	if agg.AgentModelStats[key] == nil {
		agg.AgentModelStats[key] = &AgentModelStat{Model: model, AgentID: agentID, IsSidechain: isSidechain}
	}
	if isSidechain {
		agg.AgentModelStats[key].IsSidechain = true
	}
	return agg.AgentModelStats[key]
}

func ensureToolStat(agg *ProjectAggregate, tool string) *ToolStatItem {
	if agg.ToolStats == nil {
		agg.ToolStats = make(map[string]*ToolStatItem)
	}
	if tool == "" {
		tool = "unknown"
	}
	if agg.ToolStats[tool] == nil {
		agg.ToolStats[tool] = &ToolStatItem{Tool: tool}
	}
	return agg.ToolStats[tool]
}

func ensureToolModelStat(agg *ProjectAggregate, tool string, model string) *ToolModelStatItem {
	if agg.ToolModelStats == nil {
		agg.ToolModelStats = make(map[string]*ToolModelStatItem)
	}
	if tool == "" {
		tool = "unknown"
	}
	if model == "" {
		model = "unknown"
	}
	key := model + "\x00" + tool
	if agg.ToolModelStats[key] == nil {
		agg.ToolModelStats[key] = &ToolModelStatItem{Model: model, Tool: tool}
	}
	return agg.ToolModelStats[key]
}

func recordFailureAnalysisLocked(agg *ProjectAggregate, call pendingToolCall, classification toolFailureClassification) {
	ensureFailureReasonStat(agg, classification.Category, classification.Reason).Count++
	ensureFailureToolReasonStat(agg, call.Tool, classification.Category, classification.Reason).Count++
	ensureFailureModelReasonStat(agg, call.Model, classification.Category, classification.Reason).Count++
}

func ensureFailureReasonStat(agg *ProjectAggregate, category, reason string) *FailureReasonStat {
	if agg.FailureReasons == nil {
		agg.FailureReasons = make(map[string]*FailureReasonStat)
	}
	category, reason = normalizeFailureCategoryReason(category, reason)
	key := category + "\x00" + reason
	if agg.FailureReasons[key] == nil {
		agg.FailureReasons[key] = &FailureReasonStat{Category: category, Reason: reason}
	}
	return agg.FailureReasons[key]
}

func ensureFailureToolReasonStat(agg *ProjectAggregate, tool, category, reason string) *FailureToolReasonStat {
	if agg.FailureToolReasons == nil {
		agg.FailureToolReasons = make(map[string]*FailureToolReasonStat)
	}
	if tool == "" {
		tool = "unknown"
	}
	category, reason = normalizeFailureCategoryReason(category, reason)
	key := tool + "\x00" + category + "\x00" + reason
	if agg.FailureToolReasons[key] == nil {
		agg.FailureToolReasons[key] = &FailureToolReasonStat{Tool: tool, Category: category, Reason: reason}
	}
	return agg.FailureToolReasons[key]
}

func ensureFailureModelReasonStat(agg *ProjectAggregate, model, category, reason string) *FailureModelReasonStat {
	if agg.FailureModelReasons == nil {
		agg.FailureModelReasons = make(map[string]*FailureModelReasonStat)
	}
	if model == "" {
		model = "unknown"
	}
	category, reason = normalizeFailureCategoryReason(category, reason)
	key := model + "\x00" + category + "\x00" + reason
	if agg.FailureModelReasons[key] == nil {
		agg.FailureModelReasons[key] = &FailureModelReasonStat{Model: model, Category: category, Reason: reason}
	}
	return agg.FailureModelReasons[key]
}

func normalizeFailureCategoryReason(category, reason string) (string, string) {
	if category == "" {
		category = "unknown"
	}
	if reason == "" {
		reason = "unknown"
	}
	return category, reason
}

func classifyToolResult(tool string, content AssistantContent) toolFailureClassification {
	text := toolResultText(content.Content)
	lower := strings.ToLower(text)
	if content.IsError {
		if category, reason, ok := classifyDetailedFailure(tool, lower); ok {
			return newFailureClassification("", category, reason)
		}
		return newFailureClassification("explicit_error", failureCategoryForTool(tool), "explicit_error")
	}
	if text == "" {
		return toolFailureClassification{}
	}
	if toolResultTextIsEvidenceOnly(tool) {
		return toolFailureClassification{}
	}
	if toolResultLooksSuccessful(tool, lower) {
		return toolFailureClassification{}
	}
	// 无 is_error 时文本命中只能作为低置信度疑似信号，不计入确认失败。
	if category, reason, ok := classifyDetailedFailure(tool, lower); ok {
		return newSuspectedFailureClassification(kindFromCategoryReason(category, reason), category, reason, "regex_text")
	}
	switch {
	case strings.Contains(lower, `"success":false`) || strings.Contains(lower, `"success": false`):
		return newSuspectedFailureClassification("api_failure", "api", "success_false", "regex_text")
	case strings.Contains(lower, "timed out") || strings.Contains(lower, "timeout") || strings.Contains(lower, "超时"):
		return newSuspectedFailureClassification("timeout", "timeout", "timeout", "regex_text")
	case strings.Contains(lower, "permission denied") || strings.Contains(lower, "权限"):
		return newSuspectedFailureClassification("permission", "permission", "permission_denied", "regex_text")
	case strings.Contains(lower, "no such file") || strings.Contains(lower, "不存在"):
		return newSuspectedFailureClassification("not_found", "file", "not_found", "regex_text")
	case strings.Contains(lower, "exit code") || strings.Contains(lower, "command failed"):
		return newSuspectedFailureClassification("command_failed", "bash", "command_failed", "regex_text")
	case toolFailureExpr.MatchString(text) && allowGenericFailureText(tool):
		// 输出文本命中失败关键词：未确认的失败信号，降级为疑似，避免
		// 读日志/grep error 之类的正常调用虚高失败率。
		return newSuspectedFailureClassification("error_text", failureCategoryForTool(tool), "error_text", "regex_text")
	default:
		return toolFailureClassification{}
	}
}

func allowGenericFailureText(tool string) bool {
	switch tool {
	case "Bash", "Agent", "TaskCreate", "TaskStop", "ExitPlanMode":
		return false
	default:
		return true
	}
}

func toolResultLooksSuccessful(tool, lower string) bool {
	if strings.Contains(lower, `"success":true`) || strings.Contains(lower, `"success": true`) ||
		strings.Contains(lower, `'success':true`) || strings.Contains(lower, `'success': true`) {
		return true
	}
	switch tool {
	case "TaskOutput":
		return strings.Contains(lower, "<status>completed</status>") ||
			strings.Contains(lower, "<status>running</status>") ||
			strings.Contains(lower, "<retrieval_status>not_ready</retrieval_status>") ||
			strings.Contains(lower, `"status":"completed"`) ||
			strings.Contains(lower, `'status':'completed'`)
	case "TaskCreate":
		return strings.Contains(lower, "created successfully")
	case "TaskStop":
		return strings.Contains(lower, "successfully stopped task")
	case "ExitPlanMode":
		return strings.Contains(lower, "user has approved your plan")
	default:
		if strings.HasPrefix(tool, "mcp__MiniMax__") &&
			(strings.Contains(lower, `{'type':'text'`) || strings.Contains(lower, `{"type":"text"`)) &&
			!strings.Contains(lower, "api error") &&
			!strings.Contains(lower, "failed to perform") {
			return true
		}
		return false
	}
}

func toolResultTextIsEvidenceOnly(tool string) bool {
	switch tool {
	case "Read", "Glob", "Grep", "LS", "NotebookRead":
		return true
	default:
		return false
	}
}

func newFailureClassification(kind, category, reason string) toolFailureClassification {
	if category == "" {
		category = "unknown"
	}
	if reason == "" {
		reason = kind
	}
	if kind == "" {
		kind = kindFromCategoryReason(category, reason)
	}
	return toolFailureClassification{
		Kind:     kind,
		Category: category,
		Reason:   reason,
		Failed:   true,
	}
}

// newSuspectedFailureClassification 构造疑似失败分类：reason 加 suspect_ 前缀，
// 不计入失败率，仅供 err/why 下钻。
func newSuspectedFailureClassification(kind, category, reason, basis string) toolFailureClassification {
	c := newFailureClassification(kind, category, suspectedReasonPrefix+reason)
	c.Suspected = true
	c.Basis = basis
	return c
}

// isSuspectedFailureReason 判断失败原因是否为疑似分类
func isSuspectedFailureReason(reason string) bool {
	return strings.HasPrefix(reason, suspectedReasonPrefix)
}

func classifyDetailedFailure(tool string, lower string) (string, string, bool) {
	if category, reason, ok := classifyCommonFailure(lower); ok {
		return category, reason, true
	}

	switch {
	case canonicalToolName(tool) == "Bash":
		return classifyBashFailure(lower)
	case tool == "TaskOutput":
		return classifyTaskOutputFailure(lower)
	case tool == "Edit" || tool == "MultiEdit" || tool == "Write" || tool == "Read":
		return classifyFileToolFailure(lower)
	case strings.HasPrefix(tool, "mcp__"):
		return classifyMCPFailure(lower)
	case strings.Contains(strings.ToLower(tool), "web"):
		return classifyWebFailure(lower)
	default:
		return "", "", false
	}
}

func classifyCommonFailure(lower string) (string, string, bool) {
	switch {
	case strings.Contains(lower, "api error") && (strings.Contains(lower, "速率限制") || strings.Contains(lower, "rate limit") || strings.Contains(lower, "token plan")):
		return "rate_limit", "rate_limit_429", true
	case strings.Contains(lower, "permission denied") || strings.Contains(lower, "operation not permitted") || strings.Contains(lower, "权限"):
		return "permission", "permission_denied", true
	case strings.Contains(lower, "timed out") || strings.Contains(lower, "timeout") || strings.Contains(lower, "deadline exceeded") || strings.Contains(lower, "超时"):
		return "timeout", "timeout", true
	case strings.Contains(lower, "rate limit") || strings.Contains(lower, "too many requests") || strings.Contains(lower, "429") || strings.Contains(lower, "速率限制") || strings.Contains(lower, "已达到 token plan"):
		return "rate_limit", "rate_limit_429", true
	case strings.Contains(lower, "unauthorized") || strings.Contains(lower, "forbidden") || strings.Contains(lower, "invalid api key") || strings.Contains(lower, "authentication"):
		return "auth", "auth_error", true
	case strings.Contains(lower, "new_sensitive") || strings.Contains(lower, "image sensitive") || strings.Contains(lower, "safety filter"):
		return "policy", "safety_filter", true
	case strings.Contains(lower, "executable doesn't exist") && strings.Contains(lower, "playwright"):
		return "dependency", "missing_browser", true
	case strings.Contains(lower, "model not found") || strings.Contains(lower, "unknown model"):
		return "model", "model_not_found", true
	default:
		return "", "", false
	}
}

func classifyTaskOutputFailure(lower string) (string, string, bool) {
	switch {
	case strings.Contains(lower, "<status>failed</status>") || strings.Contains(lower, `"status":"failed"`) || strings.Contains(lower, `'status':'failed'`):
		return "task", "task_failed", true
	default:
		return "", "", false
	}
}

func classifyBashFailure(lower string) (string, string, bool) {
	if matches := exitCodeExpr.FindStringSubmatch(lower); len(matches) == 3 {
		return "bash", "exit_code_" + matches[2], true
	}
	switch {
	case strings.Contains(lower, "error collecting") || strings.Contains(lower, "importerror") || strings.Contains(lower, "modulenotfounderror"):
		return "bash", "python_import_error", true
	case strings.Contains(lower, "traceback (most recent call last)") || strings.Contains(lower, "jsondecodeerror:") || strings.Contains(lower, "attributeerror:"):
		return "python", "runtime_error", true
	case strings.Contains(lower, "missingdependencyexception") || strings.Contains(lower, "missing dependency"):
		return "dependency", "missing_dependency", true
	case strings.Contains(lower, "paramfile") && (strings.Contains(lower, "unable to open") || strings.Contains(lower, "not been read correctly") || strings.Contains(lower, "not set to a valid")):
		return "config", "invalid_config", true
	case strings.Contains(lower, "typeerror:") && (strings.Contains(lower, "page.") || strings.Contains(lower, "playwright") || strings.Contains(lower, " is not a function") || strings.Contains(lower, "undefined")):
		return "javascript", "type_error", true
	case strings.Contains(lower, "referenceerror:"):
		return "javascript", "reference_error", true
	case strings.Contains(lower, "page._evaluatefunction") || strings.Contains(lower, "current page snapshot") || strings.Contains(lower, "not well-serializable"):
		return "browser", "playwright_error", true
	case strings.Contains(lower, "syntaxerror") || strings.Contains(lower, "unexpected token"):
		return "bash", "syntax_error", true
	case strings.Contains(lower, "tls connect error") || strings.Contains(lower, "could not resolve host") || strings.Contains(lower, "failed to get runs"):
		return "network", "network_error", true
	case portInUseExpr.MatchString(lower):
		return "network", "port_in_use", true
	case strings.Contains(lower, "npm err!"):
		return "javascript", "npm_error", true
	case strings.Contains(lower, "command not found"):
		return "bash", "command_not_found", true
	case strings.Contains(lower, "no such file or directory") || strings.Contains(lower, "could not find") || strings.Contains(lower, "未找到"):
		return "bash", "not_found", true
	case strings.Contains(lower, "test failed") || strings.Contains(lower, "tests failed") || strings.Contains(lower, "failing tests") || strings.Contains(lower, "failed tests") || strings.Contains(lower, "(fail)"):
		return "bash", "test_failure", true
	case strings.Contains(lower, "unknown flag") || strings.Contains(lower, "not a valid target directory or subcommand") || strings.Contains(lower, "missing_run_selector"):
		return "bash", "usage_error", true
	case strings.Contains(lower, "killed") || strings.Contains(lower, "signal: killed"):
		return "bash", "killed", true
	case strings.Contains(lower, "command failed"):
		return "bash", "command_failed", true
	case strongBashFailureExpr.MatchString(lower):
		return "bash", "error_text", true
	default:
		return "", "", false
	}
}

func classifyFileToolFailure(lower string) (string, string, bool) {
	switch {
	case strings.Contains(lower, "old_string") || strings.Contains(lower, "old string") || strings.Contains(lower, "string to replace") || strings.Contains(lower, "no match") || strings.Contains(lower, "not found in file"):
		return "edit", "old_string_mismatch", true
	case strings.Contains(lower, "no such file") || strings.Contains(lower, "file not found") || strings.Contains(lower, "cannot find") || strings.Contains(lower, "不存在"):
		return "file", "not_found", true
	case strings.Contains(lower, "is a directory") || strings.Contains(lower, "not a file"):
		return "file", "not_regular_file", true
	case strings.Contains(lower, "binary file") || strings.Contains(lower, "invalid utf") || strings.Contains(lower, "encoding"):
		return "file", "encoding_or_binary", true
	default:
		return "", "", false
	}
}

func classifyMCPFailure(lower string) (string, string, bool) {
	if category, reason, ok := classifyWebFailure(lower); ok {
		return category, reason, true
	}
	switch {
	case strings.Contains(lower, "failed to perform search"):
		return "mcp", "search_failed", true
	case strings.Contains(lower, "schema") || strings.Contains(lower, "invalid params") || strings.Contains(lower, "validation"):
		return "mcp", "schema_error", true
	case strings.Contains(lower, "connection refused") || strings.Contains(lower, "connection reset") || strings.Contains(lower, "econnreset") || strings.Contains(lower, "enotfound"):
		return "mcp", "network_error", true
	case strings.Contains(lower, "tool not found") || strings.Contains(lower, "method not found"):
		return "mcp", "tool_not_found", true
	default:
		return "", "", false
	}
}

func classifyWebFailure(lower string) (string, string, bool) {
	switch {
	case strings.Contains(lower, "dns") || strings.Contains(lower, "no such host") || strings.Contains(lower, "enotfound"):
		return "web", "dns_error", true
	case strings.Contains(lower, "tls") || strings.Contains(lower, "certificate") || strings.Contains(lower, "x509"):
		return "web", "tls_error", true
	case strings.Contains(lower, "network") || strings.Contains(lower, "connection refused") || strings.Contains(lower, "connection reset") || strings.Contains(lower, "econnreset"):
		return "web", "network_error", true
	}
	if matches := httpStatusExpr.FindStringSubmatch(lower); len(matches) == 2 {
		return "web", "http_" + matches[1], true
	}
	return "", "", false
}

func failureCategoryForTool(tool string) string {
	switch {
	case canonicalToolName(tool) == "Bash":
		return "bash"
	case tool == "Edit" || tool == "MultiEdit":
		return "edit"
	case tool == "Read" || tool == "Write":
		return "file"
	case strings.HasPrefix(tool, "mcp__"):
		return "mcp"
	case strings.Contains(strings.ToLower(tool), "web"):
		return "web"
	default:
		return "tool"
	}
}

func kindFromCategoryReason(category, reason string) string {
	switch reason {
	case "not_found":
		return "not_found"
	case "permission_denied":
		return "permission"
	case "timeout":
		return "timeout"
	case "command_failed":
		return "command_failed"
	case "success_false":
		return "api_failure"
	case "error_text":
		return "error_text"
	case "explicit_error":
		return "explicit_error"
	}
	if reason == "" {
		return category
	}
	if category == "" || strings.HasPrefix(reason, category+"_") {
		return reason
	}
	return category + "_" + reason
}

func toolResultPreview(raw json.RawMessage) string {
	text := toolResultText(raw)
	return previewString(text, 240)
}

func toolResultText(raw json.RawMessage) string {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 {
		return ""
	}

	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		return s
	}
	return string(raw)
}

// === M5: Tool Performance & Quality Analysis ===

const maxSlowCalls = 20 // Top-N slowest calls to retain globally

// buildToolPerfCategoryKey constructs the M5 category key and display parts.
// Returns (categoryKey, baseTool, subKey, sampleInput)
func buildToolPerfCategoryKey(call pendingToolCall) (string, string, string, string) {
	switch call.Tool {
	case "Bash":
		subKey := bashPerformanceSubKey(call)
		if subKey == "" {
			subKey = "unknown"
		}
		sampleInput := ""
		if len(call.Input) > 0 {
			var input struct {
				Command string `json:"command"`
			}
			if json.Unmarshal(call.Input, &input) == nil && input.Command != "" {
				sampleInput = previewString(input.Command, 120)
			}
		}
		return "Bash\x00" + subKey, "Bash", subKey, sampleInput
	case "Read", "Edit", "Write", "MultiEdit":
		if call.FileOpKey != "" {
			parts := strings.SplitN(call.FileOpKey, "\x00", 2)
			subKey := ""
			if len(parts) == 2 {
				subKey = parts[1]
			}
			sampleInput := truncatePath(subKey)
			return call.FileOpKey, call.Tool, subKey, sampleInput
		}
		return call.Tool + "\x00", call.Tool, "", ""
	default:
		// MCP tools like mcp__jina__web_search are already granular enough
		return call.Tool + "\x00", call.Tool, "", ""
	}
}

func truncatePath(path string) string {
	if len(path) <= 80 {
		return path
	}
	return "..." + path[len(path)-77:]
}

func bashPerformanceSubKey(call pendingToolCall) string {
	if len(call.ChainCommands) > 1 {
		return "chain"
	}
	return call.CommandName
}

func ensureToolPerfAgg(agg *ProjectAggregate, categoryKey string) *ToolPerfAgg {
	if agg.ToolPerfStats == nil {
		agg.ToolPerfStats = make(map[string]*ToolPerfAgg)
	}
	if agg.ToolPerfStats[categoryKey] == nil {
		agg.ToolPerfStats[categoryKey] = &ToolPerfAgg{
			MinDurationMs: math.MaxInt64,
		}
	}
	return agg.ToolPerfStats[categoryKey]
}

// recordToolPerformanceLocked records one paired tool_use->tool_result event.
func recordToolPerformanceLocked(agg *ProjectAggregate, call pendingToolCall, durationMs int64, resultSize int, isError bool, isMissing bool) {
	categoryKey, baseTool, _, sampleInput := buildToolPerfCategoryKey(call)
	stat := ensureToolPerfAgg(agg, categoryKey)

	stat.CallCount++
	switch {
	case isMissing:
		stat.MissingCount++
	case isError:
		stat.ErrorCount++
	default:
		stat.SuccessCount++
	}

	resident := !isMissing && residentProcess(call, durationMs)
	if resident {
		stat.ResidentCount++
		stat.ResidentDurationMs += durationMs
	} else if durationMs >= 0 {
		stat.TotalDurationMs += durationMs
		if durationMs < stat.MinDurationMs {
			stat.MinDurationMs = durationMs
		}
		if durationMs > stat.MaxDurationMs {
			stat.MaxDurationMs = durationMs
		}
	}

	stat.TotalResultSize += int64(resultSize)
	if resultSize == 0 {
		stat.EmptyResults++
	}

	if stat.SampleInput == "" && sampleInput != "" {
		stat.SampleInput = sampleInput
	}

	// Maintain global slowest-calls Top-N (only for paired calls with valid duration)
	if durationMs >= 0 && !isMissing && !resident {
		recordSlowCallLocked(agg, call, baseTool, categoryKey, durationMs, isError, resultSize)
	}
}

func recordSlowCallLocked(agg *ProjectAggregate, call pendingToolCall, baseTool, categoryKey string, durationMs int64, isError bool, resultSize int) {
	item := ToolSlowCallItem{
		Tool:        call.Tool,
		Category:    formatCategoryDisplay(baseTool, categoryKey),
		Project:     call.Project,
		SessionID:   call.SessionID,
		Model:       call.Model,
		AgentID:     call.AgentID,
		IsSidechain: call.IsSidechain,
		DurationMs:  durationMs,
		IsError:     isError,
		ResultSize:  resultSize,
		Timestamp:   call.Timestamp.Format(time.RFC3339),
		SampleInput: extractSampleInputForSlow(call),
		Segments:    extractSegmentsForSlow(call),
	}

	if len(agg.SlowestCalls) < maxSlowCalls {
		agg.SlowestCalls = append(agg.SlowestCalls, item)
		sortSlowCallsDesc(agg.SlowestCalls)
	} else if durationMs > agg.SlowestCalls[len(agg.SlowestCalls)-1].DurationMs {
		agg.SlowestCalls[len(agg.SlowestCalls)-1] = item
		sortSlowCallsDesc(agg.SlowestCalls)
	}
}

func sortSlowCallsDesc(calls []ToolSlowCallItem) {
	sort.Slice(calls, func(i, j int) bool {
		return calls[i].DurationMs > calls[j].DurationMs
	})
}

func formatCategoryDisplay(baseTool, categoryKey string) string {
	idx := strings.IndexByte(categoryKey, '\x00')
	if idx < 0 {
		return baseTool
	}
	subKey := categoryKey[idx+1:]
	if subKey == "" {
		return baseTool
	}
	return baseTool + ":" + subKey
}

func extractSampleInputForSlow(call pendingToolCall) string {
	if call.CommandName != "" {
		var input struct {
			Command string `json:"command"`
		}
		if json.Unmarshal(call.Input, &input) == nil && input.Command != "" {
			return previewString(input.Command, 120)
		}
	}
	if call.FileOpKey != "" {
		parts := strings.SplitN(call.FileOpKey, "\x00", 2)
		if len(parts) == 2 {
			return truncatePath(parts[1])
		}
	}
	return ""
}

func extractSegmentsForSlow(call pendingToolCall) string {
	if call.Tool != "Bash" || len(call.Input) == 0 {
		return ""
	}
	var input struct {
		Command string `json:"command"`
	}
	if json.Unmarshal(call.Input, &input) != nil || strings.TrimSpace(input.Command) == "" {
		return ""
	}
	segments := extractShellSegments(input.Command)
	if len(segments) <= 1 {
		return ""
	}
	names := make([]string, 0, len(segments))
	for _, segment := range segments {
		name := bashCommandName(segment)
		if name == "" {
			continue
		}
		names = append(names, name)
	}
	if len(names) == 0 {
		return ""
	}
	return previewString(strings.Join(names, " -> "), 160)
}
