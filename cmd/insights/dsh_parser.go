package main

import (
	"encoding/json"
	"io"
	"os"
	"strconv"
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
	Type string          `json:"type"`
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
		InputTokens  int `json:"inputTokens"`
		OutputTokens int `json:"outputTokens"`
		TotalTokens  int `json:"totalTokens"`
	} `json:"usage"`
}

type dshToolCall struct {
	CallID    string `json:"callId"`
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

type dshToolResult struct {
	Message struct {
		ToolCallID string       `json:"toolCallId"`
		Content    []dshContent `json:"content"`
		IsError    bool         `json:"isError"`
	} `json:"message"`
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
	for scanner.Scan() {
		var record dshRecord
		if err := json.Unmarshal(scanner.Bytes(), &record); err != nil {
			continue
		}
		timestamp := time.UnixMilli(record.Time).UTC()
		hasTimestamp := record.Time > 0

		// 会话头的字段就在行顶层（没有 data 包裹）。
		var head dshSessionHead
		if json.Unmarshal(scanner.Bytes(), &head) == nil && (head.Type == "session" || head.Type == "session/subagent") {
			if head.ID != "" {
				state.SessionID = head.ID
			}
			if head.Cwd != "" {
				state.Project = head.Cwd
			}
			if state.StartedAt.IsZero() && head.CreatedAt > 0 {
				state.StartedAt = time.UnixMilli(head.CreatedAt).UTC()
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
			recordDSHToolCall(agg, state, record.Data, timestamp)
		case "tool/result":
			recordDSHToolResult(agg, state, record.Data, timestamp)
		case "compaction/start":
			recordCodexEventType(agg, "compaction")
		case "compaction/end":
			recordCodexContextCompacted(state, timestamp, agg)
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
			TotalTokens: msg.Usage.TotalTokens,
		},
	}, timestamp)
}

func recordDSHToolCall(agg *ProjectAggregate, state *dshState, raw json.RawMessage, timestamp time.Time) {
	var call dshToolCall
	if json.Unmarshal(raw, &call) != nil || call.CallID == "" {
		return
	}
	args := json.RawMessage(call.Arguments)
	if !json.Valid(args) {
		args = json.RawMessage(strconv.Quote(call.Arguments))
	}
	recordPiToolCall(agg, state, &piContent{ID: call.CallID, Name: call.Name, Arguments: args}, timestamp)
}

func recordDSHToolResult(agg *ProjectAggregate, state *dshState, raw json.RawMessage, timestamp time.Time) {
	var result dshToolResult
	if json.Unmarshal(raw, &result) != nil {
		return
	}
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
	recordPiToolResult(agg, state, msg, timestamp)
}
