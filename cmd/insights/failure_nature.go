package main

import "strings"

// Nature describes a confirmed failure without replacing its provider reason or exit code.
type failureNatureKey struct{ Nature, Tool, Model, Category, Reason string }

func (c *toolFailureClassification) identifyNature(text string) {
	if !c.Failed || c.Suspected || c.Nature != "" {
		return
	}
	// Bound scanning cost but retain final test and lint summaries.
	if len(text) > 8192 {
		text = text[:4096] + "\n" + text[len(text)-4096:]
	}
	s := strings.ToLower(strings.ReplaceAll(text, "\x00", ""))
	has := func(patterns ...string) bool {
		for _, p := range patterns {
			if strings.Contains(s, p) {
				return true
			}
		}
		return false
	}
	switch {
	case has("missing config value git_config_value_", "bogus format in git_config", "unable to parse command-line config", "invalid config file"):
		c.Nature = "environment"
	case has("parsererror:", "missing argument in parameter list", "missing file specification after redirection", "syntax error near unexpected token", "unexpected end of file while looking for matching"):
		c.Nature = "shell_syntax"
	case has("os error 123") && has("*", "?") || has("no matches found:", "invalid glob", "error parsing glob"):
		c.Nature = "invalid_glob"
	case has("regex parse error", "invalid regular expression", "unknown option", "unknown flag", "unexpected argument", "unrecognized arguments", "a parameter cannot be found", "cannot bind parameter", "invalid api endpoint", "could not coerce value", "invalid option"):
		c.Nature = "invalid_argument"
	case has("modulenotfounderror", "cannot find module", "cannot find package", "err_module_not_found", "command not found", "is not recognized as", "commandnotfoundexception", "missing dependency") || c.Category == "dependency":
		c.Nature = "missing_dependency"
	case has("connection refused", "connection reset", "connection timed out", "tls handshake", "schannel:", "tls connect error", "failed to connect to", "could not resolve host", "certificate verify failed", "invalid peer certificate", "network is unreachable", "dial tcp", "econnreset", "etimedout") || (has("https://") && has(" eof")) || c.Category == "network":
		c.Nature = "network"
	case c.Category == "rate_limit" || has("rate limit exceeded", "http 429", "too many requests"):
		c.Nature = "rate_limit"
	case c.Category == "permission" || has("permission denied", "access is denied", "http 401", "http 403", "authentication failed", "bad credentials", "unauthorized"):
		c.Nature = "access"
	case has("no checks reported on", "cannot cancel a workflow run that is completed") || (has("\tpending\t") && !has("\tfail\t", "\tcancel\t")):
		c.Nature = "expected_status"
	case has("cannot find path", "no such file or directory", "os error 2)", "找不到路径", "the system cannot find the file", "http 404"):
		c.Nature = "not_found"
	case has("failed (failures=", "failed (errors=", "--- fail:", "test result: failed", "assertionerror", "failed tests/", "tests failed", "test failed", "short test summary info") && !has("0 tests failed"):
		c.Nature = "test_failure"
	case has("would be reformatted", "would reformat:", "would have printed", "would have formatted", "some errors were emitted while running checks", "lint errors", "eslint:") || (has("ruff check", "biome check", "eslint ") && has("found ", "error ")):
		c.Nature = "lint_failure"
	case c.Category == "timeout" || has("deadline exceeded", "timed out", "timeout exceeded"):
		c.Nature = "timeout"
	default:
		c.Nature = "other"
	}
}

func natureCounts(stats map[failureNatureKey]int, filter AnalysisFilter) []nameCount {
	counts := map[string]int{}
	for k, n := range stats {
		if matchEqual(filter.Category, k.Category) && matchEqual(filter.Reason, k.Reason) && matchContains(filter.Model, k.Model) && matchToolFilter(filter.Tool, k.Tool) {
			counts[k.Nature] += n
		}
	}
	return topNameCounts(counts, 0)
}
