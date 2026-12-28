package main

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

func TestRepeatedCommandFailures(t *testing.T) {
	agg := newProjectAggregate()
	ts := time.Date(2026, 1, 1, 23, 59, 0, 0, time.UTC)
	call := pendingToolCall{Tool: "Bash", SessionID: "s", AgentID: "agent", Model: "m", Project: "p", Input: jsonRaw(`{"command":"gh api private-param"}`)}
	for i, minute := range []int{4, 0, 1, 2, 3, 5, 6, 7, 8, 9, 10} {
		part := newProjectAggregate()
		c := call
		switch i {
		case 3:
			c.SessionID = "other"
		case 4:
			c.AgentID = "other"
		case 5:
			c.Model = "other"
		case 6:
			c.Input = jsonRaw(`{"command":"gh api another"}`)
		case 7:
			c.Project = "other"
		case 8:
			c.SessionID = ""
		}
		recordStructuredToolInputLocked(part, &c)
		result := toolFailureClassification{Failed: i < 9, Suspected: i == 10}
		addToolResultLocked(part, c, result, "", ts.Add(time.Duration(minute)*time.Minute), 0, 0)
		mergeProjectAggregate(agg, projectFileAggregateToAggregate(aggregateToProjectFileAggregate(part)))
	}
	agg.finalize()
	rows := agg.CommandAnalysis.RepeatedFailures
	if len(rows) != 1 || rows[0].Count != 3 || rows[0].SpanMs != 240000 || rows[0].AgentID != "agent" || !rows[0].First.Equal(ts) {
		t.Fatalf("groups: %+v", rows)
	}
	data := &DashboardData{Provider: "codex", CommandAnalysis: cloneCommandAnalysis(agg.CommandAnalysis)}
	report := buildCLICommandReport(data, 10)
	report.ByFamily = nil
	report.ByCommand = nil
	report.RiskyCommands = nil
	for _, format := range []string{"json", "markdown", "table"} {
		var b bytes.Buffer
		if err := outputCLI(report, format, &b); err != nil || !strings.Contains(b.String(), rows[0].Fingerprint) || strings.Contains(b.String(), "private-param") {
			t.Fatalf("%s: %v %s", format, err, b.String())
		}
	}
	rec := buildCLIRecommendationReport(data, cliOptions{ID: "command.repeated_failure", Limit: 10})
	if len(rec.Recommendations) != 1 || rec.Recommendations[0].Trigger.Value != "3" {
		t.Fatalf("rec: %+v", rec)
	}
}
