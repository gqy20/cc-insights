package main

import (
	"database/sql"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestHumanCollectorFiltersAndLabels(t *testing.T) {
	c := newHumanCollector("dsh", TimeFilter{})
	c.home = ""
	c.startSession("E:\\proj", "s1")
	base := time.Date(2026, 7, 3, 10, 0, 0, 0, time.UTC)

	c.user(base, "看一下项目<system-reminder>noise</system-reminder>")
	c.assistant("这是分析结果")
	c.user(base.Add(time.Second), "继续")
	c.user(base.Add(2*time.Second), "<task-notification>done</task-notification>")
	c.user(base.Add(3*time.Second), "不对，这里错了")
	c.assistant("第二段回复 " + strings.Repeat("长", 700))
	c.user(base.Add(4*time.Second), "token: sk-abcdefghij123456789012 邮箱 a.b@example.com")
	c.user(base.Add(5*time.Second), "继续")

	if len(c.msgs) != 5 {
		t.Fatalf("collected %d, want 5: %+v", len(c.msgs), c.msgs)
	}
	first := c.msgs[0]
	if first.Text != "看一下项目" || first.Kind != "task" || first.Context != "" || first.Provider != "dsh" || first.Session != "s1" {
		t.Fatalf("first = %+v", first)
	}
	if second := c.msgs[1]; second.Kind != "continue" || !strings.HasPrefix(second.Context, "这是分析结果") {
		t.Fatalf("second = %+v", second)
	}
	if third := c.msgs[2]; third.Kind != "correction" {
		t.Fatalf("third kind = %q", third.Kind)
	}
	secret := c.msgs[3]
	if secret.Redacted == nil || len(secret.Redacted) != 2 || strings.Contains(secret.Text, "sk-abcdefghij") || strings.Contains(secret.Text, "example.com") {
		t.Fatalf("redaction = %+v text=%q", secret.Redacted, secret.Text)
	}
	if !strings.HasPrefix(secret.Context, "…") || len([]rune(secret.Context)) != 601 {
		t.Fatalf("context tail runes = %d", len([]rune(secret.Context)))
	}
	if last := c.msgs[4]; last.Kind != "continue" || !last.Repeated {
		t.Fatalf("last = %+v", last)
	}
}

func TestCollectDSHHumanMessages(t *testing.T) {
	dataDir := t.TempDir()
	writeDSHFixture(t, dataDir)
	msgs, err := collectDSHHumanMessages(dataDir, TimeFilter{})
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 2 {
		t.Fatalf("got %d human messages, want 2 (user + user-approval): %+v", len(msgs), msgs)
	}
	if msgs[0].Text != "看一下这个项目" || msgs[0].Kind != "task" || msgs[0].Session != "session-dsh-1" || msgs[0].Project != "E:\\dsh-project" {
		t.Fatalf("first = %+v", msgs[0])
	}
	if msgs[1].Kind != "approval" || msgs[1].Context != "好的" {
		t.Fatalf("second = %+v", msgs[1])
	}
}

// writeSqliteExportFixture 构造与 ZCode 同构的 message/part 库：
// synthetic、子智能体委派、part 级 synthetic 都不算真人。
func writeSqliteExportFixture(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "db.sqlite")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, q := range []string{
		"create table session (id text primary key, directory text, path text, parent_id text)",
		"create table message (id text primary key, session_id text, time_created integer, sequence integer, data text)",
		"create table part (id text primary key, message_id text, time_created integer, sequence integer, data text)",
		`insert into session values ('sess1', 'E:\proj', NULL, '')`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	rows := []struct {
		id, data string
		parts    []string
	}{
		{"m1", `{"role":"user","agent":"zcode-agent","synthetic":true}`, []string{`{"type":"text","text":"The TodoWrite tool"}`}},
		{"m2", `{"role":"user","agent":"zcode-agent"}`, []string{`{"type":"text","text":"看一下项目"}`}},
		{"m3", `{"role":"assistant","agent":"zcode-agent"}`, []string{`{"type":"text","text":"好的"}`}},
		{"m4", `{"role":"user","agent":"zcode-Explore"}`, []string{`{"type":"text","text":"You are fact-checking"}`}},
		{"m5", `{"role":"user","agent":"zcode-agent"}`, []string{`{"type":"text","text":"<system-reminder>x</system-reminder>","synthetic":true}`, `{"type":"text","text":"继续"}`}},
	}
	base := time.Date(2026, 7, 3, 10, 0, 0, 0, time.UTC).UnixMilli()
	for i, row := range rows {
		ts := base + int64(i)*1000
		if _, err := db.Exec("insert into message values (?, 'sess1', ?, ?, ?)", row.id, ts, i, row.data); err != nil {
			t.Fatal(err)
		}
		for j, part := range row.parts {
			if _, err := db.Exec("insert into part values (?, ?, ?, ?, ?)", row.id+"-"+string(rune('a'+j)), row.id, ts, j, part); err != nil {
				t.Fatal(err)
			}
		}
	}
	return path
}

func TestHumanDailyTableSubagentSplit(t *testing.T) {
	msgs := []humanMessage{
		{Time: "2026-07-03T10:00:00Z", Provider: "dsh", Text: "主窗口"},
		{Time: "2026-07-03T11:00:00Z", Provider: "dsh", Subagent: true, Text: "子窗口"},
		{Time: "2026-07-04T09:00:00Z", Provider: "dsh", Text: "第二天"},
	}
	rows := buildHumanDailyTable(msgs)
	if len(rows) != 3 {
		t.Fatalf("rows = %d, want 3: %+v", len(rows), rows)
	}
	var main, sub int
	for _, r := range rows {
		if r.Date != "2026-07-03" {
			continue
		}
		if strings.HasSuffix(r.Provider, ":sub") {
			sub = r.Count
		} else {
			main = r.Count
		}
	}
	if main != 1 || sub != 1 {
		t.Fatalf("main=%d sub=%d, want 1/1; rows=%+v", main, sub, rows)
	}
	var next int
	for _, r := range rows {
		if r.Date == "2026-07-04" {
			next = r.Count
		}
	}
	if next != 1 {
		t.Fatalf("next day = %d, want 1", next)
	}
}

func TestCollectSqliteHumanMessages(t *testing.T) {
	msgs, err := collectSqliteHumanMessages(writeSqliteExportFixture(t), TimeFilter{}, ProviderZcode, true)
	if err != nil {
		t.Fatal(err)
	}
	texts := make([]string, 0, len(msgs))
	for _, m := range msgs {
		texts = append(texts, m.Text)
	}
	if len(msgs) != 2 || texts[0] != "看一下项目" || texts[1] != "继续" {
		t.Fatalf("got %d: %v", len(msgs), texts)
	}
	if msgs[1].Project != "E:\\proj" || msgs[1].Context != "好的" || msgs[1].Kind != "continue" {
		t.Fatalf("second = %+v", msgs[1])
	}
}

func TestHumanDailyTableAlignment(t *testing.T) {
	var buf strings.Builder
	printHumanDailyTable(&buf, buildHumanDailyTable([]humanMessage{
		{Time: "2026-07-03T10:00:00Z", Provider: "codex", Text: "x"},
	}))
	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	// 表头/数据/合计列结构相同，显示宽度应一致
	w := displayWidth(lines[0])
	for _, ln := range lines[1:] {
		if displayWidth(ln) != w {
			t.Fatalf("列宽不齐: %q width %d, want %d", ln, displayWidth(ln), w)
		}
	}
}

func TestRedactHomeWindowsVariants(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("仅 Windows 生效")
	}
	home := `C:\Users\gqy17`
	cases := map[string]string{
		"看 C:\\Users\\gqy17\\projects 里的代码":      "看 ~\\projects 里的代码",
		"检查 [x](C:/Users/gqy17/Desktop/a.md) 文件": "检查 [x](~/Desktop/a.md) 文件",
		"对比 c:\\USERS\\GQY17 与别处":                "对比 ~ 与别处",
		"home 是别的词":                              "home 是别的词",
	}
	for in, want := range cases {
		if got := redactHome(in, home); got != want {
			t.Errorf("redactHome(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestPadDisplayCJK(t *testing.T) {
	// 渠道→ 显示宽 = 2+2+1 = 5，补到 12 后总宽应正好为 12
	if got := padDisplay("渠道→", 12); displayWidth(got) != 12 {
		t.Errorf("padDisplay(渠道→) = %q (bytes %d, width %d)", got, len(got), displayWidth(got))
	}
}
