//go:build linux

package main

import (
	"os"
	"path/filepath"
	"testing"
)

// ★ 白名单判据必须是「按路径段」，不是字符串前缀：/home/u/.zerg/eggs-evil 不算在 /home/u/.zerg/eggs 下。
func TestUnderRoot_SegmentWise(t *testing.T) {
	cases := []struct {
		p, root string
		want    bool
	}{
		{"/home/u/.zerg/eggs/a.egg", "/home/u/.zerg/eggs", true},
		{"/home/u/.zerg/eggs", "/home/u/.zerg/eggs", true},
		{"/home/u/.zerg/eggs-evil/a.egg", "/home/u/.zerg/eggs", false},
		{"/etc/passwd", "/home/u/.zerg/eggs", false},
		{"/home/u/.zerg/eggs/../secrets", "/home/u/.zerg/eggs", false},
	}
	for _, c := range cases {
		if got := UnderRoot(c.p, c.root); got != c.want {
			t.Fatalf("UnderRoot(%q,%q)=%v 期望 %v", c.p, c.root, got, c.want)
		}
	}
}

// ★ 任何一段是符号链接都要被拒（防越界）。
func TestPathHasSymlink(t *testing.T) {
	base := t.TempDir()
	real := filepath.Join(base, "real")
	if err := os.MkdirAll(real, 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(base, "link")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	if PathHasSymlink(real) {
		t.Fatal("普通目录被误判成含链")
	}
	if !PathHasSymlink(filepath.Join(link, "x.egg")) {
		t.Fatal("含链路径没被识别")
	}
}

// ★ 无 setuid 权限时必须明确拒（不许静默当成功）。
func TestDoMount_RefusesWhenNotRoot(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root 环境下跳过")
	}
	if err := doMount("/tmp/x.egg", "/tmp/x"); err == nil {
		t.Fatal("非 root 调 doMount 应报错")
	}
}
