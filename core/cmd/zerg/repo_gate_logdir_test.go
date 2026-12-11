package main

// repo_gate_logdir_test.go —— `pruneGateLogDirs` 的四条保留规则（2026-12-08 · P0/T3 + T4 配套）。
//
// 真源（`family_repo_commit.go` 的 `pruneGateLogDirs`）口径逐条：
//
//	① 超 30 天：**一律删**（不受 keepN / 失败趟保护 —— 只剩 3 趟时这条才有牙）
//	② 按体积：只动**第 11 趟及更旧**的（最近 10 趟永不清）
//	③ 失败趟优先保留：同样超体积 ⇒ **先删成功趟**；成功趟删完仍超限才轮到失败趟
//	④ `keep`（本轮目录）与**非本前缀**目录一律不动
//
// ★ ① 与 ②③ 的优先序是**时间窗优先**：`overTTL` 命中时不再看 keepN。
//   本题原稿把「12 趟全 40 天前 ⇒ 最近 10 趟应留」写成期望 —— 那是**错的**（TTL 会全删）。

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// mkGateDir 造一枚门日志目录：`sizeMB` 用稀疏文件撑大小（瞬时、不真写盘），
// `failed` 决定 `results.tsv` 里有没有 FAIL 行（那是 `gateDirHasFail` 的唯一判据）。
func mkGateDir(t *testing.T, root, name string, sizeMB int64, age time.Duration, failed bool) string {
	t.Helper()
	p := filepath.Join(root, name)
	if err := os.MkdirAll(p, 0o755); err != nil {
		t.Fatalf("造目录 %s：%v", name, err)
	}
	f, err := os.Create(filepath.Join(p, "results.tsv"))
	if err != nil {
		t.Fatalf("造 results.tsv：%v", err)
	}
	if failed {
		if _, err := f.WriteString("FAIL\t某步\t1\t0.1s\t/tmp/x.log\n"); err != nil {
			t.Fatalf("写 FAIL 行：%v", err)
		}
	} else {
		if _, err := f.WriteString("PASS\t某步\t0\t0.1s\t/tmp/x.log\n"); err != nil {
			t.Fatalf("写 PASS 行：%v", err)
		}
	}
	_ = f.Close()
	if sizeMB > 0 {
		big, err := os.Create(filepath.Join(p, "00-step.log"))
		if err != nil {
			t.Fatalf("造大件：%v", err)
		}
		if err := big.Truncate(sizeMB << 20); err != nil {
			t.Fatalf("撑大小：%v", err)
		}
		_ = big.Close()
	}
	mod := time.Now().Add(-age)
	if err := os.Chtimes(p, mod, mod); err != nil {
		t.Fatalf("设 mtime：%v", err)
	}
	return p
}

// nameOf 造「第 n 趟」的目录名（前缀必须逐字是 `zerg-repo-commit-`，否则扫不到）。
func nameOf(n int) string {
	return "zerg-repo-commit-2026120" + string(rune('0'+n%10)) + "-000000000-" + string(rune('a'+n))
}

func exists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

// ③ 失败趟优先保留：同样超体积时，先删成功趟；删够就停，✗ 顺手把失败趟也删了。
func TestPruneGateLogDirsKeepsFailedRunFirst(t *testing.T) {
	root := t.TempDir()
	var paths []string
	// 最新 10 趟：各 1MB、新鲜 ⇒ 永不清
	for i := 0; i < 10; i++ {
		paths = append(paths, mkGateDir(t, root, nameOf(i), 1, time.Hour, false))
	}
	// 第 11 趟（较旧）：成功趟 110MB；第 12 趟（最旧）：失败趟 110MB ⇒ 合计 230MB 超 200MB
	paths = append(paths, mkGateDir(t, root, nameOf(10), 110, 2*time.Hour, false))
	paths = append(paths, mkGateDir(t, root, nameOf(11), 110, 3*time.Hour, true))

	pruneGateLogDirs(root, "")

	successOld, failedOld := paths[10], paths[11]
	if exists(successOld) {
		t.Errorf("③ 超体积时应**先删成功趟**，实测它还在：%s", filepath.Base(successOld))
	}
	if !exists(failedOld) {
		t.Errorf("③ 删掉一个成功趟后已回到上限内 ⇒ **失败趟必须留下**，实测被删了：%s", filepath.Base(failedOld))
	}
	for i := 0; i < 10; i++ {
		if !exists(paths[i]) {
			t.Errorf("② 最近 10 趟永不清，实测被删：%s", filepath.Base(paths[i]))
		}
	}
}

// ② 按体积只动第 11 趟及更旧的：12 趟全成功、全新鲜、合计超限 ⇒ 只删最旧两趟。
func TestPruneGateLogDirsNeverTouchesNewestTen(t *testing.T) {
	root := t.TempDir()
	var paths []string
	for i := 0; i < 12; i++ {
		paths = append(paths, mkGateDir(t, root, nameOf(i), 25, time.Duration(i+1)*time.Hour, false))
	}
	pruneGateLogDirs(root, "")
	for i := 0; i < 10; i++ {
		if !exists(paths[i]) {
			t.Errorf("② 最近 10 趟永不清，实测第 %d 趟被删：%s", i, filepath.Base(paths[i]))
		}
	}
	if exists(paths[10]) {
		t.Errorf("② 超体积时应删第 11 趟（全成功趟），实测还在：%s", filepath.Base(paths[10]))
	}
}

// ① 超 30 天一律删，**不受 keepN 保护**（原稿把这条期望写反了）。
func TestPruneGateLogDirsTTLWinsOverKeepN(t *testing.T) {
	root := t.TempDir()
	var paths []string
	for i := 0; i < 10; i++ {
		paths = append(paths, mkGateDir(t, root, nameOf(i), 1, time.Duration(i+1)*time.Hour, false))
	}
	// 三趟超期（40 天前）的小目录：合计体积远不到 200MB ⇒ 只有 TTL 规则能删它们
	for i := 10; i < 13; i++ {
		paths = append(paths, mkGateDir(t, root, nameOf(i), 0, 40*24*time.Hour, false))
	}
	pruneGateLogDirs(root, "")
	for i := 10; i < 13; i++ {
		if exists(paths[i]) {
			t.Errorf("① 超 30 天必须删（不受 keepN 保护），实测还在：%s", filepath.Base(paths[i]))
		}
	}
	for i := 0; i < 10; i++ {
		if !exists(paths[i]) {
			t.Errorf("① 新鲜目录不该被删：%s", filepath.Base(paths[i]))
		}
	}
}

// ④ `keep` 与本前缀无关的目录一律不动。
func TestPruneGateLogDirsHonoursKeepAndPrefix(t *testing.T) {
	root := t.TempDir()
	keep := mkGateDir(t, root, nameOf(0), 0, 40*24*time.Hour, false) // 超期但被 keep 点名
	other := filepath.Join(root, "other-dir")
	if err := os.MkdirAll(other, 0o755); err != nil {
		t.Fatalf("造非本前缀目录：%v", err)
	}
	if err := os.Chtimes(other, time.Now().Add(-40*24*time.Hour), time.Now().Add(-40*24*time.Hour)); err != nil {
		t.Fatalf("设 mtime：%v", err)
	}
	pruneGateLogDirs(root, keep)
	if !exists(keep) {
		t.Errorf("④ keep 点名的目录（本轮）即使超期也不许删")
	}
	if !exists(other) {
		t.Errorf("④ 非 `zerg-repo-commit-` 前缀的目录一律不许动")
	}
}
