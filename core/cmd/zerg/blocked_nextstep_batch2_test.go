// blocked_nextstep_batch2_test.go —— 第二批（P87）退码 8 文案的「下一步：」判据。
//
// 判据只有一条（与 `blocked_nextstep_test.go` 同一把尺）：**rc 必须是 8，且 stderr 里
// 有一句可照抄的「下一步：…」** —— 只扔原始报错 ≠ 告诉使用者下一步查什么。
//
// 本件抽第二批的四族各一格（gap / code / skill / ci），全部切在**合成盘面**上：
// 状态目录指进 `t.TempDir()`、仓根/技能根指到空目录 ⇒ 各自走到「读不到 ⇒ 不给结论」那一路，
// 不起子进程以外的真服务、不碰真状态目录、✗ 不写任何仓内件、✗ 不跑 git 写面。
//
// 落点：`package main_test` ＋ `zerg.RunForTest` —— 跑的是**当前源码**的行为。
package main_test

import (
	"path/filepath"
	"strings"
	"testing"

	zerg "github.com/Mr2109/zerg-swarm/core/cmd/zerg"
)

// batch2Blocked —— 跑一条命令，判「rc=8 且 stderr 含『下一步：』」。
func batch2Blocked(t *testing.T, fam string, argv ...string) (string, string) {
	t.Helper()
	var out, errb strings.Builder
	rc := zerg.RunForTest(argv, &out, &errb)
	if rc != 8 {
		t.Fatalf("%s：该分支应退 8（不给结论），实得 %d · stderr=%q", fam, rc, errb.String())
	}
	if !strings.Contains(errb.String(), "下一步：") {
		t.Fatalf("%s：rc=8 却**没给下一步**（使用者不知道查什么）· stderr=%q", fam, errb.String())
	}
	t.Logf("真输出 · %s rc=%d\n%s", fam, rc, strings.ReplaceAll(errb.String(), "\n", "\n  "))
	return out.String(), errb.String()
}

// gap：缺口账真源不在盘上 ⇒ 8 + 下一步（点名真源件 + 首跑建件的写面）。
func TestNextStepGapLedgerBlocked(t *testing.T) {
	t.Setenv("ZERG_STATE_DIR", t.TempDir())
	_, errb := batch2Blocked(t, "gap", "gap", "ls")
	if !strings.Contains(errb, "zerg-cli-gaps.jsonl") {
		t.Errorf("gap：下一步该点名真源件 `zerg-cli-gaps.jsonl` · stderr=%q", errb)
	}
}

// code：`--tracked` 取不到跟踪面（非 git 根）⇒ 8 + 下一步（先看 git 面）。
func TestNextStepCodeTrackedBlocked(t *testing.T) {
	t.Setenv("ZERG_REPO", t.TempDir())
	_, errb := batch2Blocked(t, "code", "code", "find", "缺这个串", "--tracked")
	if !strings.Contains(errb, "repo status") {
		t.Errorf("code：下一步该指向 `zerg repo status` · stderr=%q", errb)
	}
}

// skill：技能根不在盘上 ⇒ 8 + 下一步（看技能根真源）。
func TestNextStepSkillRootBlocked(t *testing.T) {
	t.Setenv("ZERG_SKILLS_DIR", filepath.Join(t.TempDir(), "没有这个根"))
	_, errb := batch2Blocked(t, "skill", "skill", "ls")
	if !strings.Contains(errb, "help skill") {
		t.Errorf("skill：下一步该指向 `zerg help skill`（技能根真源与体检格）· stderr=%q", errb)
	}
}

// ci：仓根解析不到 / 声明件落点定不下来 ⇒ 8 + 下一步（先定仓根，再给 --decl）。
func TestNextStepCiGreenBlocked(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("ZERG_REPO", dir)
	_, errb := batch2Blocked(t, "ci", "ci", "green", "--run", filepath.Join(dir, "没有这个记录件.json"))
	if !strings.Contains(errb, "ZERG_REPO") && !strings.Contains(errb, "--decl") {
		t.Errorf("ci：下一步该指出仓根/声明件怎么给 · stderr=%q", errb)
	}
}
