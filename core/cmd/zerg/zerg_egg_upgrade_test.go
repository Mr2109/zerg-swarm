package main

// zerg_egg_upgrade_test.go —— E4（升级不踩坏尾签）的接线判据。
//
// 病：`zegV2UpgradeEngine` 的追加起点 = alignUp(TableOff+TableLen)，**正是尾签块落点**；
// 正文里没有任何 strip/重签调用 ⇒ 对已签名蛋直接升级会把尾签踩成垃圾。
// 判据：升级前有尾块 ⇒ 必须抹掉（rep.SigStripped=true），升级后不得残留可读尾块。

import (
	"os"
	"path/filepath"
	"testing"
)

func TestUpgradeStripsSigBeforeAppend(t *testing.T) {
	src := t.TempDir()
	eng := filepath.Join(src, "engine", "zerg-engine")
	zegTWriteFile(t, eng, []byte("v1"))
	if err := os.Chmod(eng, 0o755); err != nil {
		t.Fatal(err)
	}

	egg := filepath.Join(t.TempDir(), "g.egg")
	if _, _, err := zegPackV2Tree(src, egg, 16384, "2026-01-01T00:00:00Z", nil, nil); err != nil {
		t.Fatalf("打蛋失败：%v", err)
	}

	// 人为挂一个尾块（不签名，只占位 —— strip/read 只认块结构）
	if err := eggSigAppendBlock(egg, []byte("DUMMY-BUNDLE-FOR-TEST")); err != nil {
		t.Fatalf("挂尾块失败：%v", err)
	}
	if _, ok, err := eggSigReadBlock(egg); err != nil || !ok {
		t.Fatalf("夹具应有可读尾块（err=%v ok=%v）", err, ok)
	}

	// 改引擎文件 ⇒ 升级产生变更
	zegTWriteFile(t, eng, []byte("v2-longer-payload"))
	if err := os.Chmod(eng, 0o755); err != nil {
		t.Fatal(err)
	}

	rep, err := zegV2UpgradeEngine(egg, src, "2026-01-01T00:01:00Z")
	if err != nil {
		t.Fatalf("升级失败：%v", err)
	}
	if !rep.SigStripped {
		t.Fatalf("升级前没抹掉旧尾签块 ⇒ 追加会踩坏尾签（rep.SigStripped=false）")
	}
	if _, ok, _ := eggSigReadBlock(egg); ok {
		t.Fatalf("升级后不该残留可读尾块（旧块应已被抹掉）")
	}
}

// TestUpgradeNoChangeReportsRealSHA —— 「零写」这条路也必须给出**真实摘要**。
//
// 病：没变化时提前 return，DataSHABefore/After 留空；CLI 拿两个空串比 ⇒ 印「一字未动」，
// 这是假绿（空 vs 空 恒等，什么也没证明）。
func TestUpgradeNoChangeReportsRealSHA(t *testing.T) {
	src := t.TempDir()
	eng := filepath.Join(src, "engine", "zerg-engine")
	zegTWriteFile(t, eng, []byte("same-bytes"))
	if err := os.Chmod(eng, 0o755); err != nil {
		t.Fatal(err)
	}
	egg := filepath.Join(t.TempDir(), "n.egg")
	if _, _, err := zegPackV2Tree(src, egg, 16384, "2026-01-01T00:00:00Z", nil, nil); err != nil {
		t.Fatalf("打蛋失败：%v", err)
	}
	rep, err := zegV2UpgradeEngine(egg, src, "2026-01-01T00:01:00Z")
	if err != nil {
		t.Fatalf("升级失败：%v", err)
	}
	if rep.Changed {
		t.Fatalf("引擎没变却报 Changed=true")
	}
	if rep.DataSHABefore == "" || rep.DataSHAAfter == "" {
		t.Fatalf("零写路径的摘要留空 ⇒ CLI 的「一字未动」是拿两个空串比出来的假绿（before=%q after=%q）",
			rep.DataSHABefore, rep.DataSHAAfter)
	}
	if rep.DataSHABefore != rep.DataSHAAfter {
		t.Fatalf("零写路径前后摘要不一致（before=%s after=%s）", rep.DataSHABefore, rep.DataSHAAfter)
	}
}
