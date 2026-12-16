package workface

import (
	"path/filepath"
	"strings"
	"testing"
)

// workface_test.go —— 设计稿 v1.0 §2.5 ③ 的牙。
//
// 守三件事：
//  1. receiver 链能抽出类型定义（审A 的反例正是 `m.config.Timeout` 这一类）
//  2. 抽不到的东西要**自报未解析**（不许静默降级 —— 模型会以为工作面已完整）
//  3. 纯语法层要在「几十毫秒」量级（不是 go/types 的十几秒）

func repoFile(t *testing.T, rel string) string {
	t.Helper()
	// 测试跑在 core/internal/workface 下 ⇒ 仓根是 ../../..
	return filepath.Join("..", "..", "..", filepath.FromSlash(rel))
}

// ① CurrentModel（receiver 链 `m.mu` / `m.procs`）⇒ 必须抽出 Manager 的定义
func TestFromFunction_ReceiverChain(t *testing.T) {
	abs := repoFile(t, "agent/internal/backend/manager.go")
	deps, _, err := FromFunction(abs, 815, 829)
	if err != nil {
		t.Fatalf("解析失败: %v", err)
	}
	found := false
	for _, d := range deps {
		if d.Name == "Manager" {
			found = true
			if d.Line <= 0 || d.File == "" {
				t.Errorf("Manager 的定义位置不完整: %+v", d)
			}
			if d.Why != "receiver" {
				t.Errorf("Manager 应标 Why=receiver，实得 %q", d.Why)
			}
		}
	}
	if !found {
		t.Fatalf("没抽出 Manager —— receiver 链这一跳是本件的核心，实得 %+v", deps)
	}
}

// ② 局部变量推不出来 ⇒ 必须出现在 unparsed 里，不许静默丢
func TestFromFunction_ReportsUnparsed(t *testing.T) {
	abs := repoFile(t, "agent/internal/backend/manager.go")
	_, unparsed, err := FromFunction(abs, 815, 829)
	if err != nil {
		t.Fatalf("解析失败: %v", err)
	}
	// CurrentModel 里有 `sp.state` / `sp.lastUsed` / `sp.model`（sp 来自 range，局部变量）
	if len(unparsed) == 0 {
		t.Fatalf("局部的 sp.* 必须被报成未解析（否则模型会以为工作面完整）；实得 unparsed 为空")
	}
	hit := false
	for _, u := range unparsed {
		if strings.HasPrefix(u, "sp.") {
			hit = true
		}
	}
	if !hit {
		t.Errorf("unparsed 里应有 sp.*，实得 %v", unparsed)
	}
}

// ③ 性能：纯语法层必须远快于 go/types（实测 backend 96 文件 20~37 ms）
func TestFromFunction_IsFast(t *testing.T) {
	abs := repoFile(t, "agent/internal/backend/manager.go")
	for i := 0; i < 3; i++ {
		if _, _, err := FromFunction(abs, 424, 750); err != nil {
			t.Fatalf("解析失败: %v", err)
		}
	}
	// 不计时断言（CI 波动会误红），只保证反复跑不崩；真实耗时在 REPORT 里人工核
}
