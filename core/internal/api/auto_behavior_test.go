package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"
)

// auto_behavior_test.go — 片5 测试（判据 -run 'TestAutoBehaviorRegistry|TestScriptSHA256'）

// TestAutoBehaviorRegistry 断言编译期注册表：恰 11 项、ID/周期/DailyAt 逐条匹配、
// Every∧DailyAt 互斥、无 restart 类动作。
func TestAutoBehaviorRegistry(t *testing.T) {
	// 期望表：ID → {Every, DailyAt}
	type want struct {
		every   time.Duration
		dailyAt string
	}
	expected := map[string]want{
		"idea.collect":       {every: 10 * time.Minute},
		"gap.autotask":       {every: 10 * time.Minute},
		"merge.refresh":      {every: 5 * time.Minute},
		"outbox.flush":       {every: 2 * time.Minute},
		"iface.check":        {every: 30 * time.Minute},
		"receive.scan":       {every: 30 * time.Minute},
		"inspection.fill":    {every: 10 * time.Minute},
		"inspection.collect": {every: 10 * time.Minute},
		"inspection.daily":   {dailyAt: "21:00"},
		"idle.fill":          {every: 10 * time.Minute},
		"nudge.stats":        {dailyAt: "21:05"},
	}

	// 1) 恰 11 项
	if len(autoBehaviors) != 11 {
		t.Fatalf("注册表应恰 11 项，实为 %d", len(autoBehaviors))
	}

	// 2) ID 集合一致、无重复
	ids := make([]string, 0, len(autoBehaviors))
	seen := map[string]bool{}
	for _, b := range autoBehaviors {
		ids = append(ids, b.ID)
		if seen[b.ID] {
			t.Errorf("ID 重复：%s", b.ID)
		}
		seen[b.ID] = true
	}
	sort.Strings(ids)
	wantIDs := make([]string, 0, len(expected))
	for id := range expected {
		wantIDs = append(wantIDs, id)
	}
	sort.Strings(wantIDs)
	if strings.Join(ids, ",") != strings.Join(wantIDs, ",") {
		t.Errorf("ID 集合不匹配：got %v, want %v", ids, wantIDs)
	}

	// 3) 每项周期/DailyAt 匹配 + 互斥（Every>0 与 DailyAt!="" 不同时出现）
	for _, b := range autoBehaviors {
		w, ok := expected[b.ID]
		if !ok {
			t.Errorf("意外 ID：%s", b.ID)
			continue
		}
		if b.Every != w.every {
			t.Errorf("%s: Every = %v, want %v", b.ID, b.Every, w.every)
		}
		if b.DailyAt != w.dailyAt {
			t.Errorf("%s: DailyAt = %q, want %q", b.ID, b.DailyAt, w.dailyAt)
		}
		if b.Every > 0 && b.DailyAt != "" {
			t.Errorf("%s: Every 与 DailyAt 同时设置（互斥违规）", b.ID)
		}
		// 脚本路径与 sha256 非空
		if b.Script == "" {
			t.Errorf("%s: Script 为空", b.ID)
		}
		if len(b.ScriptSHA256) != 64 {
			t.Errorf("%s: ScriptSHA256 长度 %d ≠ 64", b.ID, len(b.ScriptSHA256))
		}
	}

	// 4) 互斥校验函数：Every>0 且 DailyAt!="" ⇒ 报错
	bad := Behavior{ID: "test.bad", Every: time.Minute, DailyAt: "09:00"}
	if err := validateBehavior(&bad); err == nil {
		t.Error("Every∧DailyAt 同时设置应报错，实际 nil")
	}

	// 5) 禁 restart 类动作：ID 或 Script 含 restart ⇒ 报错
	badRestartID := Behavior{ID: "core.restart", Every: time.Minute}
	if err := validateBehavior(&badRestartID); err == nil {
		t.Error("ID 含 restart 应被拒绝，实际 nil")
	}
	badRestartScript := Behavior{ID: "ok.id", Every: time.Minute, Script: "/path/core-restart.sh"}
	if err := validateBehavior(&badRestartScript); err == nil {
		t.Error("Script 含 restart 应被拒绝，实际 nil")
	}

	// 6) Timeout=0 ⇒ 置 60s
	zeroTimeout := Behavior{ID: "test.zero", Every: time.Minute}
	if err := validateBehavior(&zeroTimeout); err != nil {
		t.Fatalf("validateBehavior 意外报错: %v", err)
	}
	if zeroTimeout.Timeout != 60*time.Second {
		t.Errorf("Timeout=0 应置 60s，实为 %v", zeroTimeout.Timeout)
	}

	// 7) 整个注册表通过校验（init 不 panic 即隐含此条，显式再验一次）
	if err := ValidateAllBehaviors(); err != nil {
		t.Errorf("ValidateAllBehaviors 应通过：%v", err)
	}
}

// TestScriptSHA256 构造临时脚本件：实算哈希与注册值比对通过；篡改内容后校验拒跑。
func TestScriptSHA256(t *testing.T) {
	content := []byte("#!/bin/sh\necho hello\n")
	want := sha256.Sum256(content)
	wantHex := hex.EncodeToString(want[:])

	dir := t.TempDir()
	scriptPath := filepath.Join(dir, "test-script.sh")
	if err := os.WriteFile(scriptPath, content, 0o755); err != nil {
		t.Fatalf("写临时脚本失败: %v", err)
	}

	// 1) 哈希相符 ⇒ 校验通过
	if err := verifyScriptSHA256(scriptPath, wantHex); err != nil {
		t.Errorf("哈希相符应通过：%v", err)
	}

	// 2) 篡改内容 ⇒ 校验拒跑
	tampered := []byte("#!/bin/sh\necho tampered\n")
	if err := os.WriteFile(scriptPath, tampered, 0o755); err != nil {
		t.Fatalf("篡改临时脚本失败: %v", err)
	}
	err := verifyScriptSHA256(scriptPath, wantHex)
	if err == nil {
		t.Fatal("篡改后校验应拒跑，实际 nil")
	}
	if !strings.Contains(err.Error(), "mismatch") {
		t.Errorf("错误信息应含 mismatch：%v", err)
	}

	// 3) 文件不存在 ⇒ 报错
	missing := filepath.Join(dir, "no-such-file.sh")
	if err := verifyScriptSHA256(missing, wantHex); err == nil {
		t.Error("文件不存在应报错，实际 nil")
	}

	// 4) runBehavior：sha256 不符 ⇒ 拒跑（不执行脚本）
	tamperedBehavior := Behavior{
		ID:           "test.run",
		Every:        time.Minute,
		Script:       scriptPath,
		ScriptSHA256: wantHex, // 与篡改后内容不符
	}
	if err := runBehavior(context.Background(), tamperedBehavior); err == nil {
		t.Error("runBehavior 在 sha256 不符时应拒跑，实际 nil")
	}

	// 5) runBehavior：哈希相符 + Run==nil ⇒ 走 exec.CommandContext 执行成功
	if err := os.WriteFile(scriptPath, content, 0o755); err != nil {
		t.Fatalf("恢复临时脚本失败: %v", err)
	}
	okBehavior := Behavior{
		ID:           "test.run.ok",
		Every:        time.Minute,
		Script:       scriptPath,
		ScriptSHA256: wantHex,
	}
	if err := runBehavior(context.Background(), okBehavior); err != nil {
		t.Errorf("哈希相符 + Run==nil 应执行成功：%v", err)
	}

	// 6) runBehavior：Run!=nil ⇒ 用自定义函数，不执行脚本
	called := false
	customBehavior := Behavior{
		ID:           "test.run.custom",
		Every:        time.Minute,
		Script:       scriptPath,
		ScriptSHA256: wantHex,
		Run: func(ctx context.Context) error {
			called = true
			return nil
		},
	}
	if err := runBehavior(context.Background(), customBehavior); err != nil {
		t.Errorf("自定义 Run 应被调用且成功：%v", err)
	}
	if !called {
		t.Error("自定义 Run 未被调用")
	}
}

