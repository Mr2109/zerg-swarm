package backend

import (
	"errors"
	"os/exec"
	"syscall"
	"testing"
	"time"
)

// engine_exit_cause_test.go —— GAP-20261129-12 的牙。
//
// 锁三件事（都是「死因必须可读」这一条的不同形态）：
//  1. 正常退出（err==nil）⇒ exited(0)，不是 unknown
//  2. 被信号杀（SIGTERM）⇒ signaled + 信号名，这是「优雅退出」与「崩溃」的分界
//  3. 非零退出码 ⇒ exited + 真码
//
// ★ 为什么这条值得有：pc01 两次「蛋神秘消失」现场都只有 `err=waitid: no child processes`，
//   agentd 自己也不知道引擎是「自己退的」还是「被谁杀的」—— 事后只能靠人工反推。

func TestEngineExitCause_NormalExit(t *testing.T) {
	// 起一个立刻退出的进程
	cmd := exec.Command("/bin/sh", "-c", "exit 0")
	err := cmd.Run()
	if err != nil {
		t.Fatalf("准备失败：%v", err)
	}
	desc, code, sig := engineExitCause(nil)
	if desc != "exited(0)" || code != 0 || sig != "" {
		t.Fatalf("正常退出应为 exited(0)/0/\"\"，实得 %q/%d/%q", desc, code, sig)
	}
}

func TestEngineExitCause_NonZeroExit(t *testing.T) {
	cmd := exec.Command("/bin/sh", "-c", "exit 7")
	err := cmd.Run()
	if err == nil {
		t.Fatal("exit 7 应报错")
	}
	desc, code, sig := engineExitCause(err)
	if desc != "exited" || code != 7 || sig != "" {
		t.Fatalf("应为 exited/7/\"\"，实得 %q/%d/%q", desc, code, sig)
	}
}

func TestEngineExitCause_Signaled(t *testing.T) {
	cmd := exec.Command("/bin/sh", "-c", "sleep 30")
	if err := cmd.Start(); err != nil {
		t.Fatalf("起进程失败：%v", err)
	}
	// 给它一点时间真的进入 sleep，然后 SIGTERM
	time.Sleep(100 * time.Millisecond)
	if err := cmd.Process.Signal(syscallSIGTERM); err != nil {
		t.Fatalf("发信号失败：%v", err)
	}
	err := cmd.Wait()
	if err == nil {
		t.Fatal("被杀进程应报错")
	}
	desc, code, sig := engineExitCause(err)
	if desc != "signaled" {
		t.Fatalf("被信号杀应为 signaled，实得 %q（err=%v）", desc, err)
	}
	if code != -1 {
		t.Errorf("被信号杀时退出码应为 -1，实得 %d", code)
	}
	if sig == "" {
		t.Error("必须有信号名（这是「谁杀的」唯一线索）")
	}
}

func TestEngineExitCause_Unknown(t *testing.T) {
	desc, code, sig := engineExitCause(errors.New("waitid: no child processes"))
	if desc != "unknown" || code != -1 || sig != "" {
		t.Fatalf("无法判定应为 unknown/-1/\"\"，实得 %q/%d/%q", desc, code, sig)
	}
}

// syscallSIGTERM —— 测试用（darwin/linux 同值，避免在测试里到处 import syscall）。
var syscallSIGTERM = syscall.SIGTERM
