// memory_scrub_test.go — T12:记忆落盘前脱敏(写路径)。对照 Hermes 的差异:虫族要求在**写盘前**
// 就把凭据形态打掉,而不是等"离开 agent 前"再遮。verification 重点是"磁盘上 grep 不到原串",
// 不是"返回值里看不到"。
package memory

import (
	"os"
	"strings"
	"testing"
)

const scrubSecret = "abc123def456" // 12 位:过脱敏(≥6),但低于威胁扫描的 20 位门槛

// TestMemoryScrubAddLandsRedacted — add 落盘后,文件里查不到原串,查得到占位符。
func TestMemoryScrubAddLandsRedacted(t *testing.T) {
	s := newStore(t)
	content := "线上会话凭据 token=" + scrubSecret + " 已轮换,只记形态不再记值"

	res := s.Apply("global", TargetMemory, []Op{{Action: "add", Content: content, Source: "user"}})
	if !res.Success {
		t.Fatalf("写入应成功(脱敏不是拒写): %+v", res)
	}

	raw := readFileString(t, memPath(s, "global"))
	if strings.Contains(raw, scrubSecret) {
		t.Fatalf("磁盘上仍有凭据原串:\n%s", raw)
	}
	if !strings.Contains(raw, "[REDACTED]") {
		t.Fatalf("磁盘上应出现占位符:\n%s", raw)
	}
	// 周边文字必须保住:读回来的条目仍可读、仍是同一件事。
	if !strings.Contains(raw, "线上会话凭据") || !strings.Contains(raw, "已轮换") {
		t.Fatalf("周边文字被破坏:\n%s", raw)
	}

	// 再写一次同样的内容:幂等(脱敏后相同 → 不产生重复条目)。
	if r2 := s.Apply("global", TargetMemory, []Op{{Action: "add", Content: content}}); !r2.Success {
		t.Fatalf("重复写入应成功: %+v", r2)
	}
	if got := mustEntries(t, s, "global", TargetMemory); len(got) != 1 {
		t.Fatalf("脱敏后应幂等去重,得到 %d 条: %q", len(got), got)
	}
}

// TestMemoryScrubOldTextLegacy — 老条目(升级前落盘)带着原串时,用原串 old_text 仍能 replace,
// 且替换后的文件里彻底没有原串(老条目被整条换掉)。
func TestMemoryScrubOldTextLegacy(t *testing.T) {
	s := newStore(t)
	dir := s.ScopeDir("global")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("建目录失败: %v", err)
	}
	legacy := "运维口令 token=legacy" + "999999 已轮换"
	if err := os.WriteFile(memPath(s, "global"), []byte(legacy), 0o644); err != nil {
		t.Fatalf("铺老数据失败: %v", err)
	}

	res := s.Apply("global", TargetMemory, []Op{{
		Action:  "replace",
		OldText: "legacy999999", // 原串(模型在 Block 里看到的就是这个)
		Content: "运维口令已轮换,不再记录具体值",
	}})
	if !res.Success {
		t.Fatalf("带原串 old_text 的 replace 应命中老条目: %+v", res)
	}

	raw := readFileString(t, memPath(s, "global"))
	if strings.Contains(raw, "legacy999999") {
		t.Fatalf("老条目原串仍留在磁盘上:\n%s", raw)
	}
	if !strings.Contains(raw, "不再记录具体值") {
		t.Fatalf("新内容未落盘:\n%s", raw)
	}
}

// TestMemoryScrubErrorPathNoLeak — 失败回带(old_text 未匹配)也不能把凭据原串吐回给模型。
func TestMemoryScrubErrorPathNoLeak(t *testing.T) {
	s := newStore(t)
	secret := "tok" + "en=zz11yy22xx33"
	res := s.Apply("global", TargetMemory, []Op{{Action: "replace", OldText: secret, Content: "无关的新事实"}})
	if res.Success {
		t.Fatalf("未匹配的 old_text 应失败: %+v", res)
	}
	if strings.Contains(res.Error, "zz11yy22xx33") {
		t.Fatalf("Error 里泄露了凭据原串: %q", res.Error)
	}
	if !strings.Contains(res.Error, "[REDACTED]") {
		t.Fatalf("Error 应以占位符回显 old_text: %q", res.Error)
	}
}

// TestMemoryScrubBenignUntouched — 普通条目照旧逐字落盘(脱敏不得改动正常记忆)。
func TestMemoryScrubBenignUntouched(t *testing.T) {
	s := newStore(t)
	benign := "主控默认监听 8580,预算 2200/1375,Mr2109 偏好中文回答"
	if r := s.Apply("global", TargetMemory, []Op{{Action: "add", Content: benign}}); !r.Success {
		t.Fatalf("写入应成功: %+v", r)
	}
	if raw := readFileString(t, memPath(s, "global")); !strings.Contains(raw, benign) {
		t.Fatalf("普通条目被误伤:\n%s", raw)
	}
}
