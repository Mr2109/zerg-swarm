// egg_multi_root_test.go —— GAP-20261123-09 的判据（裸名蛋件的多根解析）。
//
// 病（实测）：注册表写 `egg: example-35b-v2-1_5-35b-v3.egg`（裸名）⇒ 解析成 ~/.zerg/eggs/<名>，
// 而蛋库实际在 /data/models/zerg-eggs ⇒ 一次 stat 判死，换 agent 后整机模型全起不来。
//
// 判据：
//  1. 候选表第一格恒为解析根原路径（旧口径不变），其余按 eggAltRoots 追加且去重；
//  2. 解析根没有、约定根有时 ⇒ 能找到，并给出**那个**路径；
//  3. 全都没有 ⇒ 返回 false（调用方据此拒孵并列出找过的路径，✗ 静默回落）；
//  4. 候选根里撞上目录（非普通文件）⇒ 不算找到。
package backend

import (
	"os"
	"path/filepath"
	"testing"
)

func TestEggMultiRootResolve(t *testing.T) {
	alt := t.TempDir()
	old := eggAltRoots
	eggAltRoots = []string{alt, filepath.Join(alt, "missing")}
	t.Cleanup(func() { eggAltRoots = old })

	name := "example-35b-v2-1_5-35b-v3.egg"
	raw := filepath.Join(t.TempDir(), name) // 解析根里**没有**

	// ① 候选表：第一格 = 原路径；其余 = 约定根；重复根只留一次
	cands := eggCandidateFiles(raw)
	if cands[0] != filepath.Clean(raw) {
		t.Fatalf("① 第一格必须是解析根原路径 %q，实得 %q", raw, cands[0])
	}
	if len(cands) != 3 {
		t.Fatalf("① 应为 3 个候选（原路径 + 两个约定根），实得 %d：%v", len(cands), cands)
	}

	// ③ 全都没有 ⇒ false
	if p, ok := findEggFileElsewhere(raw); ok {
		t.Fatalf("③ 全都没有时应返回 false，实得 %q", p)
	}

	// ② 约定根里放一枚 ⇒ 找到
	hit := filepath.Join(alt, name)
	if err := os.WriteFile(hit, []byte("egg"), 0o644); err != nil {
		t.Fatal(err)
	}
	if p, ok := findEggFileElsewhere(raw); !ok || p != hit {
		t.Fatalf("② 应在约定根命中 %q，实得 ok=%v p=%q", hit, ok, p)
	}

	// ④ 同名**目录**不算找到
	if err := os.Remove(hit); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(hit, 0o755); err != nil {
		t.Fatal(err)
	}
	if p, ok := findEggFileElsewhere(raw); ok {
		t.Fatalf("④ 目录不算蛋件，实得 %q", p)
	}
}
