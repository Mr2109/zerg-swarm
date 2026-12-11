package main_test

// cli_gap_idea_idea1_test.go —— IDEA-1 片判据（2026-12-10 · Mr2109 拍「意见池准入」）
//
// 本片只做「命令面扩容」：名字面登记 6 枚值旗标 + `--check` 声明 + `--observed` 别名防呆。
// 三条判据必须同时成立，否则下一片（L1 闸）会建在流沙上：
//  ① 七枚名字**真的可见**（名字表是唯一真源 —— 不登记即「未知旗标 2」= 新旗标等于不可用）；
//  ② `--symptom` 与 `--observed` 同给且值不同 ⇒ **rc=2**（防「以为改了一个、其实另一个生效」）；
//  ③ `--check` ⇒ **rc=0 且池件一个字节不动**（sha256 前后相同）。
// 判据用例都走 `t59Env` 的临时状态目录，不碰真池。

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func idea1PoolSHA(t *testing.T, state string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(state, "zerg-cli-gap-candidates.jsonl"))
	if err != nil {
		if os.IsNotExist(err) {
			return "absent" // 池件还没建 ⇒ 也算一种稳定态
		}
		t.Fatalf("读池件失败：%v", err)
	}
	return fmt.Sprintf("%x", sha256.Sum256(b))
}

// TestIdea1_FlagsAreDeclared —— ① 七枚旗标必须写进 usage 串（门判据乙：用法串与名字表同改）。
func TestIdea1_FlagsAreDeclared(t *testing.T) {
	f := &t59Fake{}
	t59Env(t, f)
	_, out, errb := t59Run(t, "gap", "idea", "add", "--help")
	all := out + errb
	for _, fl := range []string{"--tags", "--observed", "--expected", "--anchor-rev", "--expect-fail", "--expect-pass", "--check"} {
		if !strings.Contains(all, fl) {
			t.Fatalf("用法面缺 %s —— 名字表登记了但用法串没写（门判据乙会判红）:\n%s", fl, all)
		}
	}
}

// TestIdea1_SymptomObservedConflictIsUsageError —— ② 同给且值不同 ⇒ rc=2，且话里点明「同一格」。
func TestIdea1_SymptomObservedConflictIsUsageError(t *testing.T) {
	f := &t59Fake{}
	state := t59Env(t, f)
	before := idea1PoolSHA(t, state)
	rc, _, errb := t59Run(t, "gap", "idea", "add", "--symptom", "甲现象", "--observed", "乙现象", "--yes")
	if rc != 2 {
		t.Fatalf("别名冲突应退 2，实得 %d\n%s", rc, errb)
	}
	if !strings.Contains(errb, "同一格") {
		t.Fatalf("拒执话术应点明「同一格」便于模型看懂，实得:\n%s", errb)
	}
	if after := idea1PoolSHA(t, state); after != before {
		t.Fatalf("用法错却在池面写了东西：%s → %s", before, after)
	}
}

// TestIdea1_SymptomObservedSameValueAccepted —— ② 反向：同值 ⇒ 不拒（否则「写法重复」被误伤）。
func TestIdea1_SymptomObservedSameValueAccepted(t *testing.T) {
	f := &t59Fake{}
	state := t59Env(t, f)
	if rc, _, errb := t59Run(t, "gap", "idea", "add", "--symptom", "同一句", "--observed", "同一句", "--yes"); rc != 0 {
		t.Fatalf("同值应放行（rc=0），实得 %d\n%s", rc, errb)
	}
	if rows := t59Pool(t, state); len(rows) != 1 {
		t.Fatalf("应落 1 行，实得 %d 行", len(rows))
	}
}

// TestIdea1_CheckModeWritesNothing —— ③ `--check` ⇒ rc=0 且池 sha256 前后相同（只念不写）。
func TestIdea1_CheckModeWritesNothing(t *testing.T) {
	f := &t59Fake{}
	state := t59Env(t, f)
	before := idea1PoolSHA(t, state)
	rc, out, errb := t59Run(t, "gap", "idea", "add", "--check", "--symptom", "预判这一句")
	if rc != 0 {
		t.Fatalf("--check 应退 0，实得 %d\n%s", rc, errb)
	}
	if after := idea1PoolSHA(t, state); after != before {
		t.Fatalf("--check 动了池面：%s → %s", before, after)
	}
	if !strings.Contains(out, "check:") {
		t.Fatalf("--check 应在 stdout 回显预判（便于上层做准入），实得:\n%s", out)
	}
}
