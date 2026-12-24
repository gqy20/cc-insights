package main

import "strings"

// canonicalToolName 统一跨渠道命令类工具名；其余工具保持原名。
// Codex 用 exec_command，DSH 用 pwsh/powershell，pi/opencode 用小写 bash。
func canonicalToolName(tool string) string {
	switch strings.ToLower(strings.TrimSpace(tool)) {
	case "bash", "exec_command", "shell", "shell_command", "pwsh", "powershell", "cmd":
		return "Bash"
	default:
		return strings.TrimSpace(tool)
	}
}

// matchToolFilter 工具过滤同时匹配原始名与规范化名，让 `--tool Bash` 能命中 Codex exec_command。
func matchToolFilter(filter, value string) bool {
	if matchContains(filter, value) {
		return true
	}
	cf, cv := canonicalToolName(filter), canonicalToolName(value)
	return cf != "" && strings.EqualFold(cf, cv)
}

// canonicalCommandModel 归一跨渠道模型名：去 provider/ 前缀并统一大小写，
// 使 anthropic/claude-sonnet-4-5 与 claude-sonnet-4-5、GLM-5.4 与 glm-5.4 归为同一模型。
func canonicalCommandModel(model string) string {
	m := strings.TrimSpace(model)
	if m == "" {
		return "unknown"
	}
	if i := strings.LastIndex(m, "/"); i >= 0 && i < len(m)-1 {
		m = strings.TrimSpace(m[i+1:])
	}
	m = strings.ToLower(m)
	if m == "" {
		return "unknown"
	}
	return m
}

// canonicalProjectPath 归一项目路径：保留 UNC 前缀，统一分隔符、压缩重复斜杠、
// 转换 WSL /mnt/<drive>/ 和 Git Bash /<drive>/ 为盘符路径；Windows 盘符路径统一大小写。
func canonicalProjectPath(raw string) string {
	p := strings.TrimSpace(raw)
	if p == "" {
		return "Unknown"
	}
	p = strings.ReplaceAll(p, "\\", "/")
	if strings.HasPrefix(p, "//") {
		rest := strings.Join(strings.FieldsFunc(p[2:], func(r rune) bool { return r == '/' }), "/")
		rest = strings.TrimRight(rest, "/")
		if rest == "" {
			return "//"
		}
		return strings.ToLower("//" + rest)
	}
	p = collapsePathSlashes(p)
	if len(p) > 6 && strings.EqualFold(p[:5], "/mnt/") && isASCIIAlpha(p[5]) && p[6] == '/' {
		p = strings.ToUpper(p[5:6]) + ":" + p[6:]
	} else if len(p) > 3 && p[0] == '/' && isASCIIAlpha(p[1]) && p[2] == '/' {
		p = strings.ToUpper(p[1:2]) + ":" + p[2:]
	}
	if len(p) >= 2 && isASCIIAlpha(p[0]) && p[1] == ':' {
		p = strings.ToUpper(p[:1]) + strings.ToLower(p[1:])
		p = strings.TrimRight(p, "/")
		if strings.HasSuffix(p, ":") {
			p += "/"
		}
		return p
	}
	if len(p) > 1 {
		p = strings.TrimRight(p, "/")
	}
	return p
}

func collapsePathSlashes(p string) string {
	for strings.Contains(p, "//") {
		p = strings.ReplaceAll(p, "//", "/")
	}
	return p
}

func isASCIIAlpha(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}
