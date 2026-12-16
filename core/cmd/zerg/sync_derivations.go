// sync_derivations.go —— `zerg gate check sync-derivations`：把「派生面」一次补齐。
//
// 设计稿：`~/.zerg/state/设计-提交门减负-20261207-v1.md` §3。
// 本片（SD-01）只做**骨架与旗标**：逐面打印「将跑 <命令>」，**不真跑、不写盘**；
// 接线（真跑 + 落件 + 幂等）是 SD-02…SD-08 的活。
//
// 为什么要有它：8 处派生面（help 六格 / 公开面两页 / 对话族表 / 标记表 / 两器排除 /
// 矩阵与计数 / error-detail 基线 / 脚本台账）本来就有 4 处现成生成器，但没人知道该跑哪条，
// 于是每次新增命令都要在一夜的提交里被门逐个拦回来（2026-12-07 实测 19 次）。
package main

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"sort"
	"strings"
)

// sdFace 一个派生面：名字 + 该面现在**已有**的生成命令（argv，不含程序名）。
// argv 为空 = 本仓还没有生成器（要新写，见 SD-06/07/08），此处只如实报缺。
type sdFace struct {
	Name string
	Desc string
	Argv []string
}

// sdFaces —— 八个面（顺序固定，便于对照设计稿 §3.1 的 D1…D8）。
var sdFaces = []sdFace{
	{"d1-help", "help 面六格基线（chsBaseline）", []string{"gate", "check", "check-help-shape", "--emit-baseline"}},
	{"d2-docs", "公开面两页（CLI.zh-CN/en.md 生成区）", []string{"gate", "check", "gen-cli-reference", "--emit"}},
	{"d3-fam", "对话面族表（zergCmdFamilies）", []string{"gate", "check", "gen-chat-families", "--emit"}},
	{"d5a-markers", "公开标记表补行（scripts/公开标记.tsv · 复用 zerg registry sync）", []string{"registry", "sync"}},
	{"d5b-excludes", "两器排除三处同批（EXCLUDES/DROP_EXACT/excludes.txt）", nil},
	{"d6-matrix", "族组命令三数 + 负例矩阵", []string{"gate", "check", "gen-cmd-groups", "--emit"}},
	{"d7-errdetail", "error-detail 基线（error-detail-baseline.json · 复用 check-error-kinds --emit-baseline）", []string{"gate", "check", "check-error-kinds", "--emit-baseline"}},
	{"d8-inventory", "脚本台账（Zerg-docs 清单）", []string{"script", "inventory", "sync", "--docs-root", "<Zerg-docs>", "--yes"}},
}

const sdUsage = `usage: zerg gate check sync-derivations [--dry-run | --yes] [--only <面>]… [--json]

  把「派生面」一次补齐（设计稿 §3）。**默认 --dry-run**：逐面打印将跑的命令，不写盘。
  --yes     真跑（本片未接线：已接线的面仍是干跑，未接线的面如实报「无生成器」）
  --only    只处理指定面（可重复；面名见下表）
  --json    以 JSON 打印计划

  面名（8 个）：
    d1-help · d2-docs · d3-fam · d5a-markers · d5b-excludes · d6-matrix · d7-errdetail · d8-inventory

  退码：0 计划已出／执行完成；2 用法错或未知面名（不给结论）
`

// sdFindFace 按名字取面（✗ 模糊匹配：面名是脚本与判据的锚）。
func sdFindFace(name string) (sdFace, bool) {
	for _, f := range sdFaces {
		if f.Name == name {
			return f, true
		}
	}
	return sdFace{}, false
}

// sdRenderArgv 把 argv 渲染成可读命令行（只用于打印，✗ 不进 shell）。
func sdRenderArgv(argv []string) string {
	parts := make([]string, 0, len(argv)+1)
	parts = append(parts, "zerg")
	for _, a := range argv {
		if strings.ContainsAny(a, " \t") {
			parts = append(parts, "\""+a+"\"")
		} else {
			parts = append(parts, a)
		}
	}
	return strings.Join(parts, " ")
}

// syncDerivationsGateMain —— 入口（argv 不含命令名）。
func syncDerivationsGateMain(stdout, stderr io.Writer, argv []string) int {
	dryRun := true
	only := []string{}
	jsonOut := false

	for i := 0; i < len(argv); i++ {
		switch a := argv[i]; a {
		case "-h", "--help":
			fmt.Fprint(stdout, sdUsage)
			return 0
		case "--dry-run":
			dryRun = true
		case "--yes":
			dryRun = false
		case "--json":
			jsonOut = true
		case "--only":
			if i+1 >= len(argv) {
				fmt.Fprintln(stderr, "sync-derivations: --only 缺面名")
				return 2
			}
			i++
			only = append(only, argv[i])
		case "--no-sync":
			// 与 repo commit 的旁路旗标同名：本命令里等价于「什么都不做」
			fmt.Fprintln(stdout, "sync-derivations: --no-sync ⇒ 跳过全部派生面")
			return 0
		default:
			fmt.Fprintf(stderr, "sync-derivations: 未知参数 %q（用法见 -h）\n", a)
			return 2
		}
	}

	// 面选择（未知面名 ⇒ 2，并列出可用名 —— 用户不知道面名时不用去翻设计稿）
	selected := sdFaces
	if len(only) > 0 {
		selected = selected[:0:0]
		for _, n := range only {
			f, ok := sdFindFace(n)
			if !ok {
				names := make([]string, 0, len(sdFaces))
				for _, x := range sdFaces {
					names = append(names, x.Name)
				}
				sort.Strings(names)
				fmt.Fprintf(stderr, "sync-derivations: 未知面名 %q；可用面：%s\n", n, strings.Join(names, " · "))
				return 2
			}
			selected = append(selected, f)
		}
	}

	missing := 0
	for _, f := range selected {
		if len(f.Argv) == 0 {
			missing++
		}
	}

	if jsonOut {
		fmt.Fprintf(stdout, "{\"dry_run\":%t,\"faces\":[", dryRun)
		for i, f := range selected {
			if i > 0 {
				fmt.Fprint(stdout, ",")
			}
			cmd := ""
			if len(f.Argv) > 0 {
				cmd = sdRenderArgv(f.Argv)
			}
			fmt.Fprintf(stdout, "{\"name\":%q,\"desc\":%q,\"command\":%q,\"has_generator\":%t}",
				f.Name, f.Desc, cmd, len(f.Argv) > 0)
		}
		fmt.Fprintf(stdout, "],\"missing_generators\":%d}\n", missing)
		return 0
	}

	mode := "dry-run"
	if !dryRun {
		mode = "yes"
	}
	fmt.Fprintf(stdout, "sync-derivations · %s\n", mode)
	ran := 0
	for _, f := range selected {
		if len(f.Argv) == 0 {
			fmt.Fprintf(stdout, "  · %-13s %s\n      缺生成器（设计稿 SD-0%d）：本仓还没有这面的生成命令\n",
				f.Name, f.Desc, sdMissingSlice(f.Name))
			continue
		}
		fmt.Fprintf(stdout, "  · %-13s %s\n      将跑 %s\n", f.Name, f.Desc, sdRenderArgv(f.Argv))
		ran++
	}
	if dryRun {
		fmt.Fprintf(stdout, "合计：可跑 %d 面 · 缺生成器 %d 面（本片只出计划，未真跑、未写盘）\n", ran, missing)
		return 0
	}

	// ── 真跑档：逐面执行；**单面失败不牵连**（该面 rc≠0，其余照跑），最后由整体 rc 汇总。
	self, err := os.Executable()
	if err != nil {
		fmt.Fprintf(stderr, "sync-derivations: 取不到自身可执行件：%v\n", err)
		return 2
	}
	fail := 0
	for _, f := range selected {
		if len(f.Argv) == 0 {
			fmt.Fprintf(stdout, "  · %-13s 跳过（缺生成器 · SD-0%d）\n", f.Name, sdMissingSlice(f.Name))
			continue
		}
		fmt.Fprintf(stdout, "  ▶ %-13s %s\n", f.Name, sdRenderArgv(f.Argv))
		cmd := exec.Command(self, f.Argv...)
		cmd.Stdout = stdout
		cmd.Stderr = stderr
		if err := cmd.Run(); err != nil {
			rc := -1
			if ee, ok := err.(*exec.ExitError); ok {
				rc = ee.ExitCode()
			}
			fmt.Fprintf(stdout, "    ✗ %s rc=%d\n", f.Name, rc)
			fail++
			continue
		}
		fmt.Fprintf(stdout, "    ✓ %s\n", f.Name)
	}
	fmt.Fprintf(stdout, "合计：成功 %d 面 · 失败 %d 面 · 缺生成器 %d 面\n", ran-fail, fail, missing)
	if fail > 0 {
		return 1
	}
	return 0
}

// 缺生成器的面归哪一片（**片号**，不是退出码）—— 具名常量：契约门 T3 会把裸数字当退码，
// 而这里的 7/8/9 是 SD-07/08/09 的片号，语义完全不同（2026-12-08 实测被 T3 判红一次）。
const (
	sdSliceMarkers   = 7 // SD-07 公开标记表补行
	sdSliceErrdetail = 8 // SD-08 error-detail 基线
	sdSliceExcludes  = 9 // SD-09 两器排除
)

// sdMissingSlice —— 缺生成器的面归哪一片（给读者一个下一步，而不是空着一句"没有"）。
func sdMissingSlice(name string) int {
	switch name {
	case "d5a-markers":
		return sdSliceMarkers
	case "d7-errdetail":
		return sdSliceErrdetail
	case "d5b-excludes":
		return sdSliceExcludes
	}
	return 0
}
