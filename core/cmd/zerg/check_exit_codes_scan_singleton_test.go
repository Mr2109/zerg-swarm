package main

// check_exit_codes_scan_singleton_test.go —— 真仓全树扫描的**进程内单例**（测试辅助，不是产品判据）。
//
// 病根（本件只治采集侧，不改判据）：cecCheck 的 R6 面（值无效类写成 8）走
// cecScanValueInvalid8 → cecReadScanSet **整树 os.Stat 一遍**。
// 对真仓跑一次 = 3,279 stat / 2,069 件（2026-10-27 现跑；暖态 ~1.6s，阵列排队时 ~74ms/stat ⇒ 单次 >240s）。
//
// 规矩：
//   · 同一测试进程里「同 root + 同 argv」**只真跑一次**，其余命中缓存（缓存给的是**同一份**
//     rc/stdout/stderr 字节，不是重算一遍再比）。
//   · key 必须同时含 **root（abs 化）** 与 **argv**：任一变了就重算 —— 即缓存**必须失效**。
//   · 用它换掉的只能是「取数据的方式」；断言一字不动。
//
// ★ 缓存牙口见 TestCheckExitCodesScanSingletonContract：key 少一项（跨输入复用）⇒ 该件当场红。

import (
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

type cecTRunResult struct {
	rc       int
	out, err string
}

var (
	cecTRunOnceMu    sync.Mutex
	cecTRunOnceCache = map[string]cecTRunResult{}
	cecTRunOnceCalc  = map[string]int{} // key → 真跑次数（诊断用；缓存有牙的判据读它）
)

// cecTRunOnceKey —— 缓存键：abs(root) + 全部 argv（含位置参与旗标，逐字含分隔符，避免拼接歧义）。
func cecTRunOnceKey(root string, args []string) string {
	abs, err := filepath.Abs(root)
	if err != nil {
		abs = root // 取不到绝对路径就退回原串：宁可少命中，不许多复用
	}
	return abs + "\x00" + strings.Join(args, "\x01")
}

// cecTRunOnce 与 cecTRun 同签名同语义，只在「同 key 只真跑一次」上有别。
func cecTRunOnce(t *testing.T, root string, args ...string) (int, string, string) {
	t.Helper()
	key := cecTRunOnceKey(root, args)

	cecTRunOnceMu.Lock()
	if r, hit := cecTRunOnceCache[key]; hit {
		cecTRunOnceMu.Unlock()
		return r.rc, r.out, r.err
	}
	cecTRunOnceMu.Unlock()

	// 缓存未命中才真跑（★ 不持锁跑：一次真仓扫描可能上百秒，锁住会把同包其它用例一起钉死）
	rc, out, errb := cecTRun(t, root, args...)

	cecTRunOnceMu.Lock()
	cecTRunOnceCache[key] = cecTRunResult{rc: rc, out: out, err: errb}
	cecTRunOnceCalc[key]++
	cecTRunOnceMu.Unlock()
	return rc, out, errb
}

// cecTRunOnceCalcs —— 该 key 真跑了几次（0 = 全程命中缓存）。
func cecTRunOnceCalcs(root string, args ...string) int {
	key := cecTRunOnceKey(root, args)
	cecTRunOnceMu.Lock()
	defer cecTRunOnceMu.Unlock()
	return cecTRunOnceCalc[key]
}

// cecTRunOnceForget —— 丢一个 key（夹具被改写后要重跑时用）。
func cecTRunOnceForget(root string, args ...string) {
	key := cecTRunOnceKey(root, args)
	cecTRunOnceMu.Lock()
	defer cecTRunOnceMu.Unlock()
	delete(cecTRunOnceCache, key)
}

// cecTRunOnceReset —— 清空单例（只给测试用，产品路径不调）。
func cecTRunOnceReset() {
	cecTRunOnceMu.Lock()
	defer cecTRunOnceMu.Unlock()
	cecTRunOnceCache = map[string]cecTRunResult{}
	cecTRunOnceCalc = map[string]int{}
}

// TestCheckExitCodesScanSingletonContract —— 单例的**负控**：key 少一项就必须红。
//
// 三条判据（每条都是「缓存失效」的替代事实）：
//
//	① 同 root 同 argv 两次 ⇒ 真跑 **1** 次，且两次 rc/stdout/stderr 字节全等（命中不是重算）；
//	② argv 进 key —— 同 root 换 `--json` ⇒ 必须重算，且结果**不同**（rc=2 · stdout 空）；
//	③ root 进 key —— 换 root ⇒ 必须重算，且 rc 跟着夹具变（好夹具 0 / 坏夹具 1）；
//	   再回到原 root ⇒ 仍是**原来那份**（没被上一个输入串味）。
//
// 哑化取证（故意把缓存做成不失效 ⇒ 本件红）：
//
//	把 cecTRunOnceKey 改成 `return "one"`（跨输入复用）⇒ ② 第一条
//	`rc2 == rc1` 成立 ⇒ 当场 Fatal「argv 不在 key 里」。
//
// ★ 夹具只建在 t.TempDir()，本件**不扫真仓**（单例的牙口不需要真仓来证）。
func TestCheckExitCodesScanSingletonContract(t *testing.T) {
	cecTRunOnceReset()
	t.Cleanup(cecTRunOnceReset)

	goodDir := t.TempDir()
	cecFixture(goodDir, cecOver{})
	badDir := t.TempDir()
	cecFixture(badDir, cecOver{table: cecTPtr(strings.Replace(cecGoodTable,
		"{2, \"usage\", \"用法错 / **不给结论**\", \"改用法后可重试\"},",
		"{0, \"dup\", \"重复的 0\", \"—\"},", 1))})

	// ① 同输入只扫一次
	rc1, o1, e1 := cecTRunOnce(t, goodDir)
	if rc1 != 0 {
		t.Fatalf("好夹具 rc=%d 应 0（夹具本身坏了，后面的判据无意义）", rc1)
	}
	if n := cecTRunOnceCalcs(goodDir); n != 1 {
		t.Fatalf("首跑后真跑次数=%d 应 1", n)
	}
	rc1b, o1b, e1b := cecTRunOnce(t, goodDir)
	if n := cecTRunOnceCalcs(goodDir); n != 1 {
		t.Fatalf("同 root 同 argv 第二次仍真跑了（真跑次数=%d 应 1）：单例没生效", n)
	}
	if rc1b != rc1 || o1b != o1 || e1b != e1 {
		t.Fatalf("命中给的不是同一份字节：rc %d/%d · stdout 等=%v · stderr 等=%v",
			rc1b, rc1, o1b == o1, e1b == e1)
	}

	// ② argv 进 key
	rc2, o2, e2 := cecTRunOnce(t, goodDir, "--json")
	if n := cecTRunOnceCalcs(goodDir, "--json"); n != 1 {
		t.Fatalf("换 argv 后真跑次数=%d 应 1", n)
	}
	if rc2 == rc1 || o2 == o1 {
		t.Fatalf("argv 不在 key 里（跨 argv 复用）：rc=%d 与不带 --json 的 %d 同形", rc2, rc1)
	}
	if rc2 != 2 || o2 != "" || !strings.Contains(e2, "本门无机器读面") {
		t.Fatalf("--json rc=%d stdout=%q stderr=%q（本门无机器读面 ⇒ rc=2 · 空 stdout）", rc2, o2, e2)
	}

	// ③ root 进 key
	rc3, _, _ := cecTRunOnce(t, badDir)
	if n := cecTRunOnceCalcs(badDir); n != 1 {
		t.Fatalf("换 root 后真跑次数=%d 应 1", n)
	}
	if rc3 != 1 {
		t.Fatalf("坏夹具（主表数字重复）rc=%d 应 1 —— root 不在 key 里 ⇒ 拿到了上一个 root 的结论", rc3)
	}
	rc4, o4, _ := cecTRunOnce(t, goodDir)
	if n := cecTRunOnceCalcs(goodDir); n != 1 {
		t.Fatalf("回到原 root 又真跑了（真跑次数=%d 应仍 1）", n)
	}
	if rc4 != 0 || o4 != o1 {
		t.Fatalf("原 root 的缓存被上一个 root 串味：rc=%d（应 0）stdout 等=%v", rc4, o4 == o1)
	}
}
