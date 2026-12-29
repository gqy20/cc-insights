package main

import (
	"encoding/json"
	"path"
	"regexp"
	"strings"

	"mvdan.cc/sh/v3/syntax"
)

// 原始 argv 中的分号、管道等可能只是参数内容，不能拼成 shell 运算符。
func shellArgvText(argv []string) string {
	words := make([]string, len(argv))
	for i, arg := range argv {
		word, err := syntax.Quote(arg, syntax.LangBash)
		if err != nil {
			return ""
		}
		words[i] = word
	}
	return strings.Join(words, " ")
}

func shellCommand(call pendingToolCall) string {
	if call.Tool != "Bash" && call.Tool != "exec_command" {
		return ""
	}
	var input struct {
		Command string `json:"command"`
		Cmd     string `json:"cmd"`
	}
	if json.Unmarshal(call.Input, &input) != nil {
		return ""
	}
	return shellBody(firstNonEmpty(input.Command, input.Cmd))
}

// 只读语法树，不展开变量或执行命令。无法可靠判断退出状态时保留原始结果。
func parseShellStatements(call pendingToolCall) []*syntax.Stmt {
	if call.UnknownOperators {
		return nil
	}
	cmd := shellCommand(call)
	if cmd == "" || len(cmd) > 64<<10 {
		return nil
	}
	file, err := syntax.NewParser().Parse(strings.NewReader(cmd), "")
	if err != nil {
		return nil
	}
	dynamic := false
	syntax.Walk(file, func(node syntax.Node) bool {
		switch node.(type) {
		case *syntax.CmdSubst, *syntax.ProcSubst:
			dynamic = true
		}
		return !dynamic
	})
	if dynamic || len(file.Stmts) == 0 {
		return nil
	}
	for _, stmt := range file.Stmts[:len(file.Stmts)-1] {
		if !inspectionStep(stmt) {
			return nil
		}
	}
	return file.Stmts
}

func foreground(stmt *syntax.Stmt) bool {
	return !stmt.Background && !stmt.Coprocess && !stmt.Negated
}

func shellArgs(stmt *syntax.Stmt) []*syntax.Word {
	if c, ok := stmt.Cmd.(*syntax.CallExpr); ok && len(c.Args) > 0 {
		return c.Args
	}
	return nil
}

func shellName(args []*syntax.Word) string {
	if len(args) == 0 {
		return ""
	}
	return strings.TrimSuffix(path.Base(args[0].Lit()), ".exe")
}

// 只有明确的服务或监听入口才单列时长。长时间运行的构建、测试本身不构成证据。
func residentProcess(call pendingToolCall, durationMs int64) bool {
	if durationMs < 60_000 {
		return false
	}
	stmts := parseShellStatements(call)
	if len(stmts) == 0 {
		return false
	}
	last := stmts[len(stmts)-1]
	for foreground(last) {
		binary, ok := last.Cmd.(*syntax.BinaryCmd)
		if !ok {
			break
		}
		if binary.Op != syntax.AndStmt || !shellSetup(binary.X) {
			return false
		}
		last = binary.Y
	}
	if !foreground(last) {
		return false
	}
	args := shellArgs(last)
	if len(args) == 0 {
		return false
	}
	name := shellName(args)
	args = args[1:]
	for _, arg := range args {
		switch arg.Lit() {
		case "--help", "-h", "--version", "--once", "--watch=false":
			return false
		}
	}
	switch name {
	case "pnpm", "npm", "yarn", "bun":
		if len(args) > 0 && args[0].Lit() == "run" {
			args = args[1:]
		}
		if len(args) > 0 {
			switch args[0].Lit() {
			case "dev", "preview", "serve", "watch":
				return true
			}
		}
	case "vite":
		if len(args) == 0 {
			return true
		}
		switch args[0].Lit() {
		case "dev", "preview", "serve", "--host", "--port":
			return true
		}
		return false
	case "next":
		return len(args) > 0 && (args[0].Lit() == "dev" || args[0].Lit() == "start")
	case "python", "python3":
		return len(args) >= 2 && args[0].Lit() == "-m" && args[1].Lit() == "http.server"
	case "tail":
		return len(args) > 0 && (args[0].Lit() == "-f" || args[0].Lit() == "-F" || args[0].Lit() == "--follow")
	case "node", "tsc", "vitest":
	default:
		return false
	}
	for _, arg := range args {
		if arg.Lit() == "--watch" {
			return true
		}
	}
	return false
}

func shellSetup(stmt *syntax.Stmt) bool {
	if !foreground(stmt) || len(stmt.Redirs) > 0 {
		return false
	}
	if decl, ok := stmt.Cmd.(*syntax.DeclClause); ok {
		return decl.Variant.Value == "export"
	}
	return shellName(shellArgs(stmt)) == "cd"
}

// 白名单只接受常见的检查步骤。不能把测试、构建或未知命令失败推断为搜索未命中。
func inspectionStep(stmt *syntax.Stmt) bool {
	if !foreground(stmt) || len(stmt.Redirs) > 0 {
		return false
	}
	if binary, ok := stmt.Cmd.(*syntax.BinaryCmd); ok {
		return binary.Op == syntax.Pipe && inspectionStep(binary.X) && inspectionStep(binary.Y) ||
			binary.Op == syntax.AndStmt && shellSetup(binary.X) && inspectionStep(binary.Y)
	}
	args := shellArgs(stmt)
	switch shellName(args) {
	case "pwd", "date", "ls", "cat", "head", "tail", "wc", "sed", "cut", "ps", "echo", "printf", "rg", "grep", "sort", "uniq":
		return true
	case "git":
		return len(args) > 1 && (args[1].Lit() == "status" || args[1].Lit() == "log")
	}
	return shellSetup(stmt)
}

var searchDiagnostic = regexp.MustCompile(`(?im)(^\s*(?:rg|grep|zsh|bash|sh):|\b(?:error|fatal|failed|panic|traceback|warning):|permission denied|operation not permitted|no such file|not a directory|command not found|no matches found|cannot (?:open|access)|syntax error|invalid (?:option|argument)|(?:test|build) failed|exit (?:code|status)[: ]+\d)`)

// 仅在末段决定退出码时识别 rg/grep 未命中。前面以分号或换行分开的
// 检查步骤可能有正常输出，单条搜索则仍要求空输出或只有退出码。
func searchNoMatch(call pendingToolCall, code *int, output string) bool {
	output = strings.TrimSpace(output)
	if code == nil {
		if !rgExitOne.MatchString(output) {
			return false
		}
		output = ""
	} else if *code != 1 {
		return false
	}
	stmts := parseShellStatements(call)
	if len(stmts) == 0 || output != "" && (len(stmts) == 1 || searchDiagnostic.MatchString(output)) {
		return false
	}
	last := stmts[len(stmts)-1]
	for foreground(last) && len(last.Redirs) == 0 {
		if binary, ok := last.Cmd.(*syntax.BinaryCmd); ok {
			switch binary.Op {
			case syntax.AndStmt:
				if !shellSetup(binary.X) {
					return false
				}
			case syntax.Pipe:
				if !inspectionStep(binary.X) {
					return false
				}
			default:
				return false
			}
			last = binary.Y
			continue
		}
		args := shellArgs(last)
		name := shellName(args)
		return len(args) > 1 && (name == "rg" || name == "grep")
	}
	return false
}
