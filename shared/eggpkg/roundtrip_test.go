// roundtrip_test.go —— 第③步：往返判据（生产写入端造蛋 → 共享读端展开 → 逐件核对）。
//
// 为什么不手搓蛋：v2 头是「8 KiB 双槽 + crc32c + 64 KiB 对齐」，手搓等于再造一份写入端（正好是本轮要消掉的病）。
// 这里改成：**由 `zerg egg pack`（core 的生产写入端）造蛋**，本测试只负责读端往返。
//
// 用法（CI/脚本里）：
//
//	ZERG_RT_EGG=/tmp/rt.egg ZERG_RT_EXPECT=models/model.gguf,SKILL.md go test ./eggpkg -run TestRoundTripWithPackedEgg -v
//
// 未给 ZERG_RT_EGG ⇒ SKIP（不伪装绿）。
package eggpkg

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRoundTripWithPackedEgg(t *testing.T) {
	egg := strings.TrimSpace(os.Getenv("ZERG_RT_EGG"))
	if egg == "" {
		t.Skip("未给 ZERG_RT_EGG（本测试需要一枚由 zerg egg pack 造出的蛋）⇒ 不判")
	}
	expect := []string{}
	for _, s := range strings.Split(os.Getenv("ZERG_RT_EXPECT"), ",") {
		if s = strings.TrimSpace(s); s != "" {
			expect = append(expect, s)
		}
	}

	dst := t.TempDir()
	res, err := ExpandEgg(egg, dst)
	if err != nil {
		t.Fatalf("共享读端展不开这枚蛋：%v", err)
	}
	if res.Files+res.Symlinks == 0 {
		t.Fatalf("展开结果 0 件（Files=%d Symlinks=%d）⇒ 读端没真干活", res.Files, res.Symlinks)
	}
	for _, rel := range expect {
		p := filepath.Join(dst, filepath.FromSlash(rel))
		if _, err := os.Stat(p); err != nil {
			t.Fatalf("期望件 %q 没被展开：%v（Files=%d Symlinks=%d）", rel, err, res.Files, res.Symlinks)
		}
	}
	t.Logf("往返通过：Segments=%d Files=%d Symlinks=%d Bytes=%d table=%s",
		res.Segments, res.Files, res.Symlinks, res.Bytes, res.TableSHA256)
}
