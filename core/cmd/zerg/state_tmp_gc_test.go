package main_test

// state_tmp_gc_test.go —— **启动面接线**判据（缺口 `GAP-20261102-05` · P2）。
//
// 包内判据（`internal/stategc`）钉的是口径；这一格钉的是**接线**：真二进制跑一条最短命令
// （`zerg version`），`run()` 首行那一挂到底有没有把状态目录里的超龄 `.tmp-*` 收走、计数有没有落盘。
//
// 正控：48h 的 `.tmp-crash`（顶层）＋ 30h 的 `sub/.tmp-deep`（子目录）⇒ 都必须不见。
// 负控：1h 的 `.tmp-young`、`half.tmp`（后缀 `.tmp` 不在本面口径）、`notes.txt` ⇒ 一件不许少。
// 另一负控：`ZERG_STATE_TMP_GC=0` ⇒ 超龄件也一件不动（关闸真关得住）。

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// stategcWriteOld —— 造一件并把 mtime 拨到 N 前（不靠 sleep）。
func stategcWriteOld(t *testing.T, path, body string, age time.Duration) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("建父目录：%v", err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatalf("写件 %s：%v", path, err)
	}
	ts := time.Now().Add(-age)
	if err := os.Chtimes(path, ts, ts); err != nil {
		t.Fatalf("拨 mtime %s：%v", path, err)
	}
}

func TestStartupSweepsAgedStateTmp(t *testing.T) {
	bin := zergBinaryFromSource(t)
	root := gitRepo(t)
	state := t.TempDir()
	t.Setenv("ZERG_STATE_DIR", state)
	t.Setenv("ZERG_STATE_TMP_GC_INTERVAL", "0")
	t.Setenv("ZERG_STATE_TMP_GC", "1")

	dead := filepath.Join(state, ".tmp-crash")
	deep := filepath.Join(state, "sub", ".tmp-deep")
	young := filepath.Join(state, ".tmp-young")
	suffixTmp := filepath.Join(state, "half.tmp")
	plain := filepath.Join(state, "notes.txt")
	stategcWriteOld(t, dead, "half-written", 48*time.Hour)
	stategcWriteOld(t, deep, "half-written", 30*time.Hour)
	stategcWriteOld(t, young, "fresh", time.Hour)
	stategcWriteOld(t, suffixTmp, "half-written", 48*time.Hour)
	stategcWriteOld(t, plain, "keep me", 48*time.Hour)

	if rc, _, errb := execCaseAt(t, bin, root, "version"); rc != 0 {
		t.Fatalf("`zerg version` 退 %d · stderr=%s", rc, errb)
	}
	for _, p := range []string{dead, deep} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Fatalf("启动面没回收超龄 `.tmp-` 件 %s（stat err=%v）", p, err)
		}
	}
	for _, p := range []string{young, suffixTmp, plain} {
		if _, err := os.Stat(p); err != nil {
			t.Fatalf("负控件 %s 被删了 —— 判据只能是「超龄 ＋ .tmp- 前缀」：%v", p, err)
		}
	}
	raw, err := os.ReadFile(filepath.Join(state, "tmp-gc.json"))
	if err != nil {
		t.Fatalf("计数没落盘：%v", err)
	}
	var rec struct {
		Runs         int64 `json:"runs"`
		TotalRemoved int64 `json:"total_removed"`
	}
	if err := json.Unmarshal(raw, &rec); err != nil {
		t.Fatalf("计数不是合法 JSON：%v\n%s", err, raw)
	}
	// 累计读数（本趟可能不止一次入口：`--hours`/两遍身份面都会再进 run）—— 断言「一共删了 2 件」。
	if rec.Runs < 1 || rec.TotalRemoved != 2 {
		t.Fatalf("计数读数不对：runs=%d total_removed=%d（要 ≥1 / 2）\n%s", rec.Runs, rec.TotalRemoved, raw)
	}
	logRaw, err := os.ReadFile(filepath.Join(state, "tmp-gc.log"))
	if err != nil {
		t.Fatalf("逐件日志没落盘：%v", err)
	}
	if !strings.Contains(string(logRaw), dead) || !strings.Contains(string(logRaw), deep) {
		t.Fatalf("日志缺逐件点名：\n%s", logRaw)
	}
}

// 关闸负控：`ZERG_STATE_TMP_GC=0` ⇒ 超龄件也一件不动。
func TestStartupSweepDisableKnobRespected(t *testing.T) {
	bin := zergBinaryFromSource(t)
	root := gitRepo(t)
	state := t.TempDir()
	t.Setenv("ZERG_STATE_DIR", state)
	t.Setenv("ZERG_STATE_TMP_GC_INTERVAL", "0")
	t.Setenv("ZERG_STATE_TMP_GC", "0")

	keep := filepath.Join(state, ".tmp-keep")
	stategcWriteOld(t, keep, "half", 48*time.Hour)

	if rc, _, errb := execCaseAt(t, bin, root, "version"); rc != 0 {
		t.Fatalf("`zerg version` 退 %d · stderr=%s", rc, errb)
	}
	if _, err := os.Stat(keep); err != nil {
		t.Fatalf("关闸后仍删了件：%v", err)
	}
	if _, err := os.Stat(filepath.Join(state, "tmp-gc.json")); !os.IsNotExist(err) {
		t.Fatalf("关闸后不该落计数：%v", err)
	}
}
