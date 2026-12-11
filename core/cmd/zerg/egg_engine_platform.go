package main

// egg_engine_platform.go —— E5：落地时按本机平台选引擎段（task-1794382507955125000）。
//
// 病：`cmdEggLand` 的①校验只验文件完整性（sha / 跨卷 / 半成品），**不看段表里有没有本机能跑的引擎段**
// ⇒ 一枚只有 `engine/linux-amd64-rocm/…` 的蛋在 mac 上也能落地成功，等孵化才炸；
// 更糟的是静默挑 CPU 版，「看起来能用」。
//
// 判定口径（写死、可机检）：
//  1. 精确命中 `engine/<hostKey>/` ⇒ 选中
//  2. 有引擎段但没有本机的 ⇒ 拒（点名缺哪个、蛋内有哪些）
//  3. 一个引擎段都没有（老蛋 / 纯权重蛋）⇒ 放行（兼容地基）
//  4. 禁静默降级：不同 key 之间不互相顶替

import (
	"fmt"
	"os"
	"runtime"
	"sort"
	"strings"
)

// zegEggEngineKeys —— 允许的引擎平台键闭集（闭集外一律不认，✗ 猜）。
var zegEggEngineKeys = []string{
	"darwin-arm64",
	"linux-amd64-rocm",
	"linux-amd64",
}

// zegEggEngineKey 取本机平台键。ZERG_EGG_ENGINE 可覆盖（用于「我这台其实带 ROCm」这类显式声明）。
func zegEggEngineKey() string {
	if v := strings.TrimSpace(os.Getenv("ZERG_EGG_ENGINE")); v != "" {
		return v
	}
	return runtime.GOOS + "-" + runtime.GOARCH
}

// zegEggPickEngines 从段表里挑本机可用的引擎段。
//
// 返回：
//   - picked：本机可用引擎段路径
//   - all：蛋内全部引擎段路径（排序，用于点名）
//   - err：非 nil ⇒ 有引擎段但无本机可用（fail-closed）
func zegEggPickEngines(entries []zegEntryJSON, hostKey string) (picked, all []string, err error) {
	for _, e := range entries {
		if segKindOf(e.Path) != segKindEngine {
			continue
		}
		all = append(all, e.Path)
		if zegEggPathKey(e.Path) == hostKey {
			picked = append(picked, e.Path)
		}
	}
	sort.Strings(all)
	sort.Strings(picked)
	if len(all) == 0 {
		return nil, nil, nil // 无引擎段 ⇒ 老蛋/纯权重蛋，放行
	}
	if len(picked) == 0 {
		// 老布局兜底：engine/bin/…（无平台标注）。v2 及其前的蛋都是这个形状，
		// 且它**不含任何平台断言**，所以不是「降级到别的后端」⇒ 放行。
		// 但有精确命中的平台段时绝不走到这里（上面已返回），禁混用。
		if legacy := zegEggLegacyEngines(all); len(legacy) > 0 {
			return legacy, all, nil
		}
		return nil, all, fmt.Errorf("本机 %s 无可用引擎；蛋内有 %v（禁静默降级到别的后端）", hostKey, all)
	}
	return picked, all, nil
}

// zegEggLegacyEngines —— 老布局 `engine/bin/…` 的引擎段（无平台键）。
// 只在「没有任何精确命中的平台段」时兜底，不参与平台选择。
func zegEggLegacyEngines(all []string) []string {
	var out []string
	for _, p := range all {
		pp := strings.ReplaceAll(p, "\\", "/")
		if strings.HasPrefix(pp, "engine/bin/") {
			out = append(out, p)
		}
	}
	return out
}

// zegEggPathKey 取 `engine/<key>/…` 里的 <key>；不是引擎段形状 ⇒ 空串。
func zegEggPathKey(p string) string {
	p = strings.ReplaceAll(p, "\\", "/")
	if !strings.HasPrefix(p, "engine/") {
		return ""
	}
	rest := strings.TrimPrefix(p, "engine/")
	if i := strings.IndexByte(rest, '/'); i > 0 {
		return rest[:i]
	}
	return ""
}
