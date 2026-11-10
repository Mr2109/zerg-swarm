// gen_cmd_groups.go —— `zerg gate check gen-cmd-groups --emit | --check`：组映射生成件逐字节对拍。
//
// 为什么要有它（2026-11-10 起，从队列 `task-1793023652979780000` 掰出来的第一件）：
// 组表（`cmdGroupTable`）是命令面的**第二真源**，却只活在 Go 源码里 —— 冻结三格
// （族 / 组 / 命令）靠人记着改，注释已经漂过两代（`cmdgroups.go:72` 写着 68 族/177 组/361 条，
// 而冻结常量是 70/180/377）。⇒ 把它物化成生成件，`--check` 逐字节比，改表忘改数会被打红。
//
// 形态对齐同族先例 `gen-cli-reference`（同一套「--emit 落件 / --check 只判」两态 + 逐字节对拍），
// ✗ 另造新规矩。
//
// 退码：0 = 一致（或 emit 成功）· 1 = 字节不符 / 计数与冻结三格不符（漂移）· 2 = 用法错 / 读不了
// 用法：zerg gate check gen-cmd-groups [--emit | --check] [--target <相对路径>] [--print-only]
//
// ★ 干跑旗标叫 --print-only（✗ --dry-run）：父命令 `zerg gate check` 自己就吃 --dry-run，
//
//	子件根本收不到（实测：--emit --dry-run 仍照写）。
package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const gcgRel = "scripts/gates/cmd-groups.json"

const gcgUsage = "usage: zerg gate check gen-cmd-groups [--emit | --check] [--target <相对路径>] [--print-only]"

// gcgDoc —— 生成件的形状。计数与表**同源算出**（✗ 计数手填、表另算）。
type gcgDoc struct {
	Schema   string     `json:"schema"`
	Families int        `json:"families"`
	Groups   int        `json:"groups"`
	Commands int        `json:"commands"`
	Table    []gcgGroup `json:"table"`
}

type gcgGroup struct {
	ID      string   `json:"id"`
	Family  string   `json:"family"`
	Title   string   `json:"title"`
	Tier    string   `json:"tier"`
	Members []string `json:"members"`
}

// gcgBuild —— 从 cmdGroupTable 现算整份生成件（唯一真源，✗ 另抄一份表）。
func gcgBuild() gcgDoc {
	doc := gcgDoc{Schema: "zerg/cmd-groups/1", Table: make([]gcgGroup, 0, len(cmdGroupTable))}
	fams := map[string]bool{}
	cmds := 0
	for _, g := range cmdGroupTable {
		mem := append([]string{}, g.Member...)
		doc.Table = append(doc.Table, gcgGroup{ID: g.ID, Family: g.Family, Title: g.Title, Tier: g.Tier, Members: mem})
		fams[g.Family] = true
		cmds += len(mem)
	}
	doc.Families = len(fams)
	doc.Groups = len(doc.Table)
	doc.Commands = cmds
	return doc
}

// gcgMarshal —— 稳定的落盘字节（两空格缩进 + 尾换行；✗ map 序，表是切片天然有序）。
func gcgMarshal(doc gcgDoc) ([]byte, error) {
	b, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(b, '\n'), nil
}

// gcgCheckFrozen —— 生成件的三个计数必须与冻结三格相等。
//
// 这一格是「物化」的真正价值：改表忘改冻结数，或冻结数忘了表，都在这里点名。
func gcgCheckFrozen(doc gcgDoc) string {
	if doc.Families != cmdGroupsFrozenFamilies {
		return fmt.Sprintf("族数：表算 %d ≠ 冻结 %d", doc.Families, cmdGroupsFrozenFamilies)
	}
	if doc.Groups != cmdGroupsFrozenGroups {
		return fmt.Sprintf("组数：表算 %d ≠ 冻结 %d", doc.Groups, cmdGroupsFrozenGroups)
	}
	if doc.Commands != cmdGroupsFrozenCommands {
		return fmt.Sprintf("命令数：表算 %d ≠ 冻结 %d", doc.Commands, cmdGroupsFrozenCommands)
	}
	return ""
}

// gcgFirstDiff —— 首个不同字节的位置（人面定位用；✗ 只说「不一致」）。
func gcgFirstDiff(want, got []byte) string {
	n := len(want)
	if len(got) < n {
		n = len(got)
	}
	for i := 0; i < n; i++ {
		if want[i] != got[i] {
			return fmt.Sprintf("首处差异在第 %d 字节（应为 %q，实为 %q）", i, string(want[i]), string(got[i]))
		}
	}
	return fmt.Sprintf("前 %d 字节相同，长度不同（应为 %d 字节，实为 %d 字节）", n, len(want), len(got))
}

func genCmdGroupsGateMain(stdout, stderr io.Writer, argv []string) int {
	emit, check, dry := false, false, false
	target := gcgRel
	for i := 0; i < len(argv); i++ {
		switch a := argv[i]; {
		case a == "--emit":
			emit = true
		case a == "--check":
			check = true
		case a == "--print-only":
			dry = true
		case a == "--target":
			if i+1 >= len(argv) {
				fmt.Fprintf(stderr, "%s: --target 缺值\n%s\n", progName, gcgUsage)
				return exitUsage
			}
			target = argv[i+1]
			i++
		case strings.HasPrefix(a, "--target="):
			target = strings.TrimPrefix(a, "--target=")
		case a == "-h" || a == "--help":
			fmt.Fprintln(stdout, gcgUsage)
			return exitOK
		default:
			fmt.Fprintf(stderr, "%s: 未知旗标 %q\n%s\n", progName, a, gcgUsage)
			return exitUsage
		}
	}
	if emit == check {
		fmt.Fprintf(stderr, "%s: --emit 与 --check 必须二选一\n%s\n", progName, gcgUsage)
		return exitUsage
	}

	doc := gcgBuild()
	if why := gcgCheckFrozen(doc); why != "" {
		fmt.Fprintf(stderr, "✗ 生成件与冻结三格不符：%s（改表就同批改冻结数，✗ 只改一处）\n", why)
		return exitFail
	}
	body, err := gcgMarshal(doc)
	if err != nil {
		fmt.Fprintf(stderr, "%s: 生成件序列化失败：%v\n", progName, err)
		return exitUsage
	}

	if emit {
		if dry {
			fmt.Fprintf(stdout, "（干跑）将会写 %s（%d 字节 · %d 族 / %d 组 / %d 命令）；零副作用\n",
				target, len(body), doc.Families, doc.Groups, doc.Commands)
			return exitOK
		}
		abs := gcgAbs(target)
		if werr := os.MkdirAll(filepath.Dir(abs), 0o755); werr != nil {
			fmt.Fprintf(stderr, "%s: 建目录失败：%v\n", progName, werr)
			return exitUsage
		}
		if werr := os.WriteFile(abs, body, 0o644); werr != nil {
			fmt.Fprintf(stderr, "%s: 落件失败：%v\n", progName, werr)
			return exitUsage
		}
		fmt.Fprintf(stdout, "✓ 已生成 %s（%d 字节 · %d 族 / %d 组 / %d 命令）\n",
			target, len(body), doc.Families, doc.Groups, doc.Commands)
		return exitOK
	}

	abs := gcgAbs(target)
	got, rerr := os.ReadFile(abs)
	if rerr != nil {
		fmt.Fprintf(stderr, "✗ 生成件读不出来（%s）：%v\n⇒ 先 `zerg gate check gen-cmd-groups --emit` 落件\n", target, rerr)
		return exitUsage
	}
	if !bytes.Equal(got, body) {
		fmt.Fprintf(stderr, "✗ 生成件与现算不一致：%s\n  %s\n", target, gcgFirstDiff(body, got))
		return exitFail
	}
	fmt.Fprintf(stdout, "✓ 生成件一致（%d 字节 · %d 族 / %d 组 / %d 命令）\n",
		len(got), doc.Families, doc.Groups, doc.Commands)
	return exitOK
}

// gcgAbs —— 相对路径按**当前工作目录**解析（门禁一律在仓根跑；✗ 猜仓根、✗ 读环境变量）。
func gcgAbs(rel string) string {
	if filepath.IsAbs(rel) {
		return rel
	}
	wd, err := os.Getwd()
	if err != nil {
		return rel
	}
	return filepath.Join(wd, rel)
}
