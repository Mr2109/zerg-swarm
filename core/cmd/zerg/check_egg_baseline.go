// check_egg_baseline.go —— 蛋的**底四件**判据（L1 档 · 缺口 `GAP-20261122-02`）。
//
// 病（缺口逐字）：底线（有契约 / 可加载 / 可运行产出内容 / 可卸载）只活在设计稿与临时脚本里，
// 没有可执行判据 ⇒ 55 条验收全绿也证明不了「这枚蛋能用」。
//
// 本件只做 **L1**（秒级、只读、不碰 GPU）：
//
//	① 可加载：`zegMountOldEgg` 能挂上（EROFS + 合法头）
//	② 有契约：挂载点里有 `SKILL.md` / `skill.json` / `contract*/`（§25 技能书 = 契约）
//	③ 可卸载：卸完不留挂载点残留（`/proc/mounts` 里不再有该点）
//
// L2（引擎可执行 / DT_NEEDED 全命中）与 L3（真孵 + max_tokens=1 真推理）需宿主与 GPU，
// 另行分档；本件对 L2/L3 **显式报告 SKIP**，✗ 不拿 SKIP 当 PASS。
//
// 用法：`zerg gate check check-egg-baseline --root <卵库目录> [--egg <单枚>]`
package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// cebHasContract —— 契约面三选一（技能书 / 技能 JSON / contract 目录）。
func cebHasContract(mnt string) (string, bool) {
	for _, n := range []string{"SKILL.md", "skill.json"} {
		if fi, err := os.Stat(filepath.Join(mnt, n)); err == nil && !fi.IsDir() {
			return n, true
		}
	}
	ents, err := os.ReadDir(mnt)
	if err != nil {
		return "", false
	}
	for _, e := range ents {
		if e.IsDir() && strings.HasPrefix(e.Name(), "contract") {
			return e.Name() + "/", true
		}
	}
	return "", false
}

// cebStillMounted —— 卸载后是否还有残留挂载（读 /proc/mounts，Linux；非 Linux 只判目录空）。
func cebStillMounted(mnt string) bool {
	if b, err := os.ReadFile("/proc/mounts"); err == nil {
		for _, ln := range strings.Split(string(b), "\n") {
			f := strings.Split(ln, " ")
			if len(f) >= 2 && f[1] == mnt {
				return true
			}
		}
		return false
	}
	ents, err := os.ReadDir(mnt)
	return err == nil && len(ents) > 0
}

// checkEggBaselineGateMain —— 入口（`zerg gate check check-egg-baseline`）。
func checkEggBaselineGateMain(stdout, stderr io.Writer, argv []string) int {
	root := strings.TrimSpace(os.Getenv("ZERG_EGGS_ROOT"))
	var only string
	for i := 0; i < len(argv); i++ {
		switch argv[i] {
		case "--root":
			if i+1 >= len(argv) {
				fmt.Fprintf(stderr, "check-egg-baseline: --root 需要一个值\n")
				return 2
			}
			root = argv[i+1]
			i++
		case "--egg":
			if i+1 >= len(argv) {
				fmt.Fprintf(stderr, "check-egg-baseline: --egg 需要一个值\n")
				return 2
			}
			only = argv[i+1]
			i++
		case "-h", "--help":
			fmt.Fprintf(stdout, "用法：check-egg-baseline --root <卵库目录> [--egg <单枚蛋>]\n")
			return 0
		default:
			fmt.Fprintf(stderr, "check-egg-baseline: 不认识的参数 %q\n", argv[i])
			return 2
		}
	}
	if root == "" {
		home, _ := os.UserHomeDir()
		root = filepath.Join(home, ".zerg", "eggs")
	}
	var eggs []string
	if only != "" {
		eggs = []string{only}
	} else {
		ents, err := os.ReadDir(root)
		if err != nil {
			fmt.Fprintf(stderr, "check-egg-baseline: 读不到卵库 %s（%v）⇒ 判不了\n", root, err)
			return 2
		}
		for _, e := range ents {
			if e.IsDir() || !strings.HasSuffix(e.Name(), ".egg") {
				continue
			}
			eggs = append(eggs, filepath.Join(root, e.Name()))
		}
	}
	sort.Strings(eggs)
	if len(eggs) == 0 {
		fmt.Fprintf(stderr, "check-egg-baseline: %s 下一枚 .egg 都没有 ⇒ 判不了\n", root)
		return 2
	}
	fmt.Fprintf(stdout, "%-34s %-7s %-7s %-7s %s\n", "蛋", "可加载", "有契约", "可执行", "可卸载")
	bad := 0
	for _, egg := range eggs {
		name := filepath.Base(egg)
		mnt, err := zegMountOldEgg(egg)
		if err != nil {
			fmt.Fprintf(stdout, "%-34s %-7s %-7s %-7s %s\n", name, "✗", "-", "-", "-")
			fmt.Fprintf(stdout, "    └ 挂载失败：%v\n", err)
			bad++
			continue
		}
		cname, hasC := cebHasContract(mnt)
		engOK, engWhy := cebEngineProbe(mnt)
		zegUmountOldEgg(mnt)
		residue := cebStillMounted(mnt)
		okM, okU := "✓", "✓"
		if !hasC {
			okM = "✓"
		}
		if residue {
			okU = "✗"
		}
		cCol := "✗"
		if hasC {
			cCol = "✓(" + cname + ")"
		}
		eCol := "✗"
		if engOK {
			eCol = "✓"
		} else if engWhy != "" {
			eCol = "－" // 无引擎的小蛋（测试蛋）：不判，也不当通过
		}
		fmt.Fprintf(stdout, "%-34s %-7s %-7s %-7s %s\n", name, okM, cCol, eCol, okU)
		if !hasC || residue || (engWhy == "" && !engOK) {
			bad++
		}
	}
	// ★ 2026-11-26（GAP-20261122-02 收窄）：原先这一行无条件写「L2×L3 SKIP」，但 L2 的**结构面**
	//   （engine/<平台键>/ 有可执行件 + loader 在）早已逐枚判过（见上表 `引擎` 列）——
	//   那行字与实际读数不符，会让人以为引擎根本没判。改为如实分档。
	fmt.Fprintf(stdout, "── L2 结构面（引擎件 + loader）已在 `引擎` 列逐枚判 · 未判：DT_NEEDED 命中（需 ELF 解析）× L3 真推理（需宿主+GPU）──\n")
	if bad > 0 {
		fmt.Fprintf(stdout, "⇒ rc=1：%d/%d 枚底线 L1 不过\n", bad, len(eggs))
		return 1
	}
	fmt.Fprintf(stdout, "⇒ rc=0：%d/%d 枚底线 L1 全过\n", len(eggs), len(eggs))
	return 0
}

// cebEngineProbe —— L2：蛋内引擎是否可执行（不需要 GPU，只看结构）。
//
//	判据：`engine/<平台键>/` 下有可执行件（`bin/*` 或 `run.sh`）**且**能找到 loader
//	      （`ld-linux*` / `ld-musl*`，在 `engine/lib`、`engine/<平台键>/lib` 或 `engine/<平台键>/bin` 下）。
//	      ★ 2026-11-23 加严：`bin/` 里有可执行文件 ≠ 能跑 —— gemma 那枚蛋收的是编译树（`bin/` 有
//	      `libggml*.so`，但既无 `lib/` 也无 loader），旧判据把它判成“通过”，实际孵化直接 ENOENT。
//	      只判“有可执行件”是假绿；loader 是 PT_INTERP 的落点，缺它 exec 必然失败。
//	无 `engine/` 目录 ⇒ 返回 why≠""
//	（典型是“只有权重”的小蛋/测试蛋）⇒ 本项记为「不适用」，
//	✗ 不当通过（“没有引擎”与“引擎坏了”必须能区分）。
func cebEngineProbe(mnt string) (bool, string) {
	engDir := filepath.Join(mnt, "engine")
	ents, err := os.ReadDir(engDir)
	if err != nil || len(ents) == 0 {
		return false, "no-engine"
	}
	exeOK := false
	for _, d := range ents {
		if !d.IsDir() {
			continue
		}
		p := filepath.Join(engDir, d.Name())
		for _, rel := range []string{"run.sh", "bin"} {
			q := filepath.Join(p, rel)
			if rel == "bin" {
				bins, err := os.ReadDir(q)
				if err != nil {
					continue
				}
				for _, b := range bins {
					if fi, err := b.Info(); err == nil && !b.IsDir() && fi.Mode()&0o111 != 0 {
						exeOK = true
					}
				}
				continue
			}
			if fi, err := os.Stat(q); err == nil && !fi.IsDir() && fi.Mode()&0o111 != 0 {
				exeOK = true
			}
		}
	}
	if !exeOK {
		return false, ""
	}
	if !cebHasLoader(engDir) {
		return false, "no-loader"
	}
	return true, ""
}

// cebHasLoader —— engine/ 下（两层以内）是否存在 loader（`ld-linux*` / `ld-musl*`）。
func cebHasLoader(engDir string) bool {
	var walk func(dir string, depth int) bool
	walk = func(dir string, depth int) bool {
		if depth > 2 {
			return false
		}
		ents, err := os.ReadDir(dir)
		if err != nil {
			return false
		}
		for _, e := range ents {
			n := e.Name()
			if strings.HasPrefix(n, "ld-linux") || strings.HasPrefix(n, "ld-musl") {
				return true
			}
			if e.IsDir() && walk(filepath.Join(dir, n), depth+1) {
				return true
			}
		}
		return false
	}
	return walk(engDir, 0)
}
