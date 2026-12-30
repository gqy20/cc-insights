package main

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"unicode"
)

func TestDemoIsolationAndDiagnostics(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("APPDATA", home)
	prev := cfg
	defer func() { cfg = prev }()
	var root string
	opts, err := parseCLIOptions(cmdRec, []string{"--lang", "en", "--demo"})
	if err != nil {
		t.Fatal(err)
	}
	probe := &Command{Name: "rec", Run: func(opts cliOptions) error {
		root = opts.demoRoot
		for _, p := range allMergeProviderList {
			if !strings.HasPrefix(defaultDataDirForProvider(p), root+string(os.PathSeparator)) {
				t.Fatalf("real directory for %s", p)
			}
		}
		for _, file := range qoderStateDBCandidates() {
			if !strings.HasPrefix(file, root+string(os.PathSeparator)) {
				t.Fatalf("external state database: %s", file)
			}
		}
		if cfg.Provider != ProviderCodex || !strings.HasPrefix(cfg.CacheDir, root) {
			t.Fatal("wrong demo config")
		}
		cache, err := refreshCacheForConfig(cfg, false)
		if err != nil {
			return err
		}
		data, _, err := buildRecommendationDashboardDataWithCache(cache, TimeFilter{}, "all")
		if err != nil {
			return err
		}
		rows := data.CommandAnalysis.RepeatedFailures
		if len(rows) != 1 || rows[0].Count != 3 || rows[0].SpanMs != 4000 || data.ToolPerformance.ResidentCount != 3 {
			t.Fatalf("bad demo: %+v", rows)
		}
		for _, language := range []locale{"en", "zh", "en"} {
			req := httptest.NewRequest("GET", "/api/diagnostics", nil)
			req.Header.Set("Accept-Language", string(language))
			report := requestLocale(req).buildCLIRecommendationReport(data, opts)
			b, err := json.Marshal(report)
			if err != nil {
				return err
			}
			if strings.ContainsFunc(string(b), isHanRune) != (language == "zh") {
				t.Fatalf("wrong language: %s", b)
			}
			if report.TotalFindings == 0 || report.Recommendations[0].ID != "command.repeated_failure" || report.Recommendations[0].Trigger.Value != "3" {
				t.Fatalf("diagnostics changed: %s", b)
			}
			if !strings.Contains(report.Recommendations[0].Drilldowns[0].Command, "--demo") {
				t.Fatal("drilldown left demo")
			}
		}
		return nil
	}}
	if err := runDemo(probe, opts); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(root); !os.IsNotExist(err) {
		t.Fatal("demo directory not removed")
	}
	if files, err := os.ReadDir(home); err != nil || len(files) > 0 {
		t.Fatalf("unexpected user files %v: %v", files, err)
	}
}

func TestDemoRejectsOverrides(t *testing.T) {
	for _, args := range [][]string{{"--demo", "--data", "/tmp"}, {"--demo", "--cache", "."}, {"--demo", "--provider", "dsh"}, {"--demo", "--pricing", "rules.yml"}, {"--demo", "--rules", "rules.yml"}, {"--", "--demo"}} {
		if _, err := parseCLIOptions(cmdSum, args); err == nil {
			t.Errorf("accepted %v", args)
		}
	}
	if err := runCLI([]string{"--lang=invalid", "sum", "--demo"}); err == nil {
		t.Fatal("invalid language accepted")
	}
}

func TestEnglishCatalog(t *testing.T) {
	format := regexp.MustCompile(`%[-+#0-9.]*[a-zA-Z%]`)
	for key, value := range messages {
		if value == "" || strings.ContainsFunc(value, isHanRune) || !slices.Equal(format.FindAllString(key, -1), format.FindAllString(value, -1)) {
			t.Errorf("invalid translation %q => %q", key, value)
		}
	}
	for _, cmd := range commands {
		for _, s := range []string{cmd.Short, cmd.Long} {
			if strings.ContainsFunc(locale("en").text(s), isHanRune) {
				t.Errorf("missing English help for %s", cmd.Name)
			}
		}
	}
}
func isHanRune(r rune) bool { return unicode.Is(unicode.Han, r) }
