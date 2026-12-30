package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"
)

const repeatThreshold = 3

// Keep single failures until the requested days and incremental snapshots have been merged.
type CommandFailureEvent struct {
	SessionID, AgentID, Model, Project, Command string
	Digest                                      [32]byte
	At                                          time.Time
}

type RepeatedCommandFailure struct {
	Command     string    `json:"command"`
	Fingerprint string    `json:"fingerprint"`
	SessionID   string    `json:"session_id"`
	AgentID     string    `json:"agent_id,omitempty"`
	Model       string    `json:"model,omitempty"`
	Project     string    `json:"project,omitempty"`
	Count       int       `json:"failure_count"`
	First       time.Time `json:"first_failure"`
	Last        time.Time `json:"last_failure"`
	SpanMs      int64     `json:"span_ms"`
}

var executableLabel = regexp.MustCompile(`^[a-zA-Z0-9_.-]{1,48}$`)

func recordCommandFailure(agg *ProjectAggregate, call pendingToolCall, at time.Time) {
	if call.CommandName == "" || call.SessionID == "" || at.IsZero() {
		return
	}
	var in struct{ Command, Cmd string }
	if json.Unmarshal(call.Input, &in) != nil {
		return
	}
	cmd := strings.TrimSpace(firstNonEmpty(in.Command, in.Cmd))
	if cmd == "" {
		return
	}
	name := call.CommandName
	if !executableLabel.MatchString(name) {
		name = "shell"
	}
	if call.CompoundCommand {
		name += " (复合命令)"
	}
	agg.CommandFailures = append(agg.CommandFailures, CommandFailureEvent{
		SessionID: call.SessionID, AgentID: call.AgentID, Model: call.Model, Project: call.Project,
		Command: name, Digest: sha256.Sum256([]byte(cmd)), At: at,
	})
}

func repeatedCommandFailures(events []CommandFailureEvent) []RepeatedCommandFailure {
	groups := make(map[CommandFailureEvent]*RepeatedCommandFailure)
	for _, e := range events {
		at := e.At
		e.At = time.Time{}
		r := groups[e]
		if r == nil {
			r = &RepeatedCommandFailure{Command: e.Command, Fingerprint: fmt.Sprintf("%x", e.Digest[:6]), SessionID: e.SessionID, AgentID: e.AgentID, Model: e.Model, Project: e.Project, First: at, Last: at}
			groups[e] = r
		}
		r.Count++
		if at.Before(r.First) {
			r.First = at
		}
		if at.After(r.Last) {
			r.Last = at
		}
	}
	var out []RepeatedCommandFailure
	for _, r := range groups {
		if r.Count < repeatThreshold {
			continue
		}
		r.SpanMs = r.Last.Sub(r.First).Milliseconds()
		out = append(out, *r)
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Count != b.Count {
			return a.Count > b.Count
		}
		if !a.Last.Equal(b.Last) {
			return a.Last.After(b.Last)
		}
		return a.SessionID+"\x00"+a.AgentID+"\x00"+a.Model+"\x00"+a.Project+"\x00"+a.Fingerprint < b.SessionID+"\x00"+b.AgentID+"\x00"+b.Model+"\x00"+b.Project+"\x00"+b.Fingerprint
	})
	return out
}

func (r RepeatedCommandFailure) summary(provider string) string {
	return locale(cfg.Language).repeatSummary(r, provider)
}
func (lang locale) repeatSummary(r RepeatedCommandFailure, provider string) string {
	return fmt.Sprintf(lang.text("%s [%s] 失败 %d 次，首末间隔 %s · %s / %s · 会话 %s"), lang.commandLabel(r.Command), r.Fingerprint, r.Count, time.Duration(r.SpanMs)*time.Millisecond, firstNonEmpty(r.AgentID, provider), r.Model, r.SessionID)
}
