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
