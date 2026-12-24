package main

import "testing"

func TestCanonicalToolNameAndFilter(t *testing.T) {
	if got := canonicalToolName("exec_command"); got != "Bash" {
		t.Fatalf("canonicalToolName(exec_command) = %q, want Bash", got)
	}
	if got := canonicalToolName("pwsh"); got != "Bash" {
		t.Fatalf("canonicalToolName(pwsh) = %q, want Bash", got)
	}
	if !matchToolFilter("Bash", "exec_command") {
		t.Fatal("matchToolFilter(Bash, exec_command) = false, want true")
	}
	if !matchToolFilter("exec_command", "Bash") {
		t.Fatal("matchToolFilter(exec_command, Bash) = false, want true")
	}
	if !matchToolFilter("Bash", "powershell") {
		t.Fatal("matchToolFilter(Bash, powershell) = false, want true")
	}
	if matchToolFilter("Bash", "Read") {
		t.Fatal("matchToolFilter(Bash, Read) = true, want false")
	}
}

func TestFailureCategoryForCanonicalCommandTools(t *testing.T) {
	for _, tool := range []string{"Bash", "exec_command", "pwsh", "powershell"} {
		if got := failureCategoryForTool(tool); got != "bash" {
			t.Errorf("failureCategoryForTool(%q) = %q, want bash", tool, got)
		}
	}
}
