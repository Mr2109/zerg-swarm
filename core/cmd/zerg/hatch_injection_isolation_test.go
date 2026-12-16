package main

import (
	"os"
	"strings"
	"testing"
)

// 水线态① 的隔离（2026-12-05 拍板 · 缺口待入账）· 两态判据（修前 RED）
//
// 病：正态①靠**包级全局** `hfePrecheck` 换入合成样本。全局被别人（负控 / 隔离档 / 并发）换回
// 「真读真盘」形态 ⇒ 正态吃宿主盘，门禁红（实测 2026-12-05 贵步门：「imagefs 已用 90.79% ≥
// 高水线 85%」把态① 打成拒孵；同一块盘上复跑又绿 ⇒ 非确定性）。
//
// 口径（Mr2109 2026-12-05 拍板）：正态一律走**注入阈值**（本地注入，经 `hfeOptions.Precheck`），
// ✗ 不许靠全局换入；真读真盘只留在负控那一侧。

func TestHfePositiveStateUsesLocalInjection(t *testing.T) {
	src, err := os.ReadFile("hatch_from_egg.go")
	if err != nil {
		t.Fatalf("读不到判据件（源码对拍）：%v", err)
	}
	s := string(src)

	i := strings.Index(s, "态①·正常卵")
	if i < 0 {
		t.Fatalf("读不到态① 锚点")
	}
	end := strings.Index(s[i:], "态②·坏卵")
	if end < 0 {
		t.Fatalf("读不到态① 段尾")
	}
	seg := s[i : i+end]
	if !strings.Contains(seg, "Precheck: hfeHealthySamples") {
		t.Errorf("态① 必须经 hfeOptions.Precheck 本地注入（实得段里没有）：\n%s", seg)
	}
	if strings.Contains(seg, "hfePrecheck = hfeHealthySamples") {
		t.Errorf("态① 不许靠全局换入（全局被换回真读 ⇒ 正态吃宿主盘）")
	}

	// 判据入口仍必须是单一入口（真运行时照旧真读真盘）：opts.Precheck 为空 ⇒ 走 hfePrecheck
	if !strings.Contains(s, "if opts.Precheck != nil") {
		t.Errorf("hatchFromEgg 必须保留单一入口：空 = 走 hfePrecheck（真读真盘）")
	}
}
