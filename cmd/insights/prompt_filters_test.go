package main

import (
	"strings"
	"testing"
)

func TestApplyPromptFilters(t *testing.T) {
	// 内置规则随仓库提供，直接验证默认集的行为。
	text, origin, keep, err := applyPromptFilters("这条消息来自 owner 本人，经微信小号转发，是指挥通道里的一轮。 指令原文在下方“指令”一节，按原样理解；原文之外没有别的授权，也不要替 owner 扩大范围。 这条指令会作为任务执行。 处理完后用 wechat_send_to_owner 回复。 指令：清理冗余分支")
	if err != nil {
		t.Fatal(err)
	}
	if !keep || origin != "wechat" || !strings.Contains(text, "清理冗余分支") || strings.Contains(text, "owner 本人") {
		t.Fatalf("wechat shell: keep=%v origin=%q text=%q", keep, origin, text)
	}

	for _, bad := range []string{"仅使用 ppt_studio 打开右栏", "只用 ppt_studio 导出", "请阅读 candidates.md 和 protocol.md", "你是第一次听这份报告的科研听众", "课堂固定稿复验", "A", "B", "--- name: scientific-plotting"} {
		_, _, keep, err := applyPromptFilters(bad)
		if err != nil {
			t.Fatal(err)
		}
		if keep {
			t.Fatalf("%q 应被剔除", bad)
		}
	}

	// 正常消息不受影响。
	text2, origin2, keep2, err := applyPromptFilters("看一下当前项目，先说明")
	if err != nil || !keep2 || origin2 != "" || text2 != "看一下当前项目，先说明" {
		t.Fatalf("normal: keep=%v origin=%q text=%q err=%v", keep2, origin2, text2, err)
	}
}
