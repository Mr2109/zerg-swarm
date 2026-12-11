package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// volumeRootOf —— 取一个绝对路径所属的挂载点（`/Volumes/<名>/...` ⇒ `/Volumes/<名>`）；
// 非 /Volumes 下的路径返回 ""（视为本机常驻，不参与「卷缺席」判定）。
func volumeRootOf(p string) string {
	const pre = "/Volumes/"
	if !strings.HasPrefix(p, pre) {
		return ""
	}
	rest := p[len(pre):]
	if i := strings.IndexByte(rest, '/'); i > 0 {
		return pre + rest[:i]
	}
	return ""
}

// volumeMounted —— 该卷此刻是否挂着（目录存在且能 Stat）。
func volumeMounted(root string) bool {
	if root == "" {
		return true
	}
	st, err := os.Stat(root)
	return err == nil && st.IsDir()
}

// TestValidateRealFleet 对真实 fleet.yaml 跑校验。
//
// ★ 2026-11-23 Mr2109 定：**BXC 不是常驻盘**。判据不许依赖非常驻盘 ——
// 卷缺席时该条目的「文件存在性」无从校验，正确处置是**跳过并点数**，
// 既不是红（不是代码错），更不是绿（没验过）。跳过条数逐条打进日志，
// 让「有多少条目本次没被验」一眼可见。
func TestValidateRealFleet(t *testing.T) {
	p := fleetPath(t)
	if p == "" {
		t.Skip("未找到 fleet.yaml / fleet.example.yaml（公开快照形态）——跳过")
	}
	data, err := os.ReadFile(p)
	if err != nil {
		t.Skipf("读不到 %s: %v", p, err)
	}
	cfg, err := ParseFleetConfig(data)
	if err != nil {
		t.Fatalf("%s 解析失败: %v", filepath.Base(p), err)
	}
	if filepath.Base(p) != "fleet.yaml" {
		t.Logf("公开快照形态：%s 解析通过（%d 个模型组），跳过严格字段校验", filepath.Base(p), len(cfg.Models))
		return
	}

	total, fatal, skipped := 0, 0, 0
	skippedVolumes := map[string]int{}
	var skippedModels []string

	for name, candidates := range cfg.Models {
		total++
		if len(candidates) == 0 {
			continue
		}
		// 卷缺席 ⇒ 该模型的「文件在不在」无从校验，跳过并点数（✗ 不判失败）。
		absent := ""
		for _, c := range candidates {
			root := volumeRootOf(c.File)
			if root != "" && !volumeMounted(root) {
				absent = root
				break
			}
		}
		if absent != "" {
			skipped++
			skippedVolumes[absent]++
			skippedModels = append(skippedModels, name)
			continue
		}
		res := Validate(name, candidates[0])
		if res.HasFatal() {
			fatal++
			t.Logf("模型 %s: Fatal 错误 %v", name, collectFields(res.Errors))
		}
	}

	t.Logf("fleet.yaml 模型数: %d · 实判 %d · Fatal: %d · 卷缺席跳过: %d",
		total, total-skipped, fatal, skipped)
	for vol, n := range skippedVolumes {
		t.Logf("【REPORT·只报告】%s 未挂载（非常驻盘）⇒ 本次未校验 %d 个模型的文件存在性：%v",
			vol, n, skippedModels)
	}
	if skipped > 0 && skipped == total {
		t.Skipf("全部 %d 个模型都落在未挂载的卷上 ⇒ 本次无法校验文件存在性（不是绿）", total)
	}
	if fatal > 0 {
		t.Errorf("%d 个模型校验失败", fatal)
	}
}
