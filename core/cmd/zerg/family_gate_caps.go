// family_gate_caps.go —— `zerg gate caps`：一条命令列出**全部判据**及其「能刷 / 能自证」的形态。
//
// 病（2026-11-21 多路对话实测）：模型要写判据命令时，得先猜「这个判据支不支持 --emit」，
// 猜错就白跑一轮；`zerg gate ls` 讲的是**步骤**不是判据，`gate check --dry-run` 只给名与件。
//
// 治法：复用 `gate check` 的**同一张名册**（`gateCheckNameRoster`，唯一真源），
// 逐条读脚本正文，看它 argparse 里认哪些旗标；进程内档（Go 实现）没有脚本可读 ⇒ 标 `(inproc)`。
//
// 口径（只读 · 零 exec）：
//   emit   —— `--emit-baseline` > `--emit` > `-`
//   verify —— `--check` > `--self-test` > `-`
//   这是**静态扫描**，不是「真跑一遍看它收不收」：脚本里声明了但实际不认的，本命令看不出来
//   （那种不一致由该判据自己的 `--self-test` 抓）。
package main

import (
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
)

var gateCapsFields = []string{"name", "file", "emit", "verify"}

// gateCapsOfFile —— 读脚本正文，判它认哪些档（静态扫描 · 见文件头口径）。
func gateCapsOfFile(path string) (emit, verify, note string) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return "-", "-", "read_failed"
	}
	s := string(raw)
	switch {
	case strings.Contains(s, "--emit-baseline"):
		emit = "emit-baseline"
	case strings.Contains(s, "--emit"):
		emit = "emit"
	default:
		emit = "-"
	}
	switch {
	case strings.Contains(s, "--check"):
		verify = "--check"
	case strings.Contains(s, "--self-test"):
		verify = "--self-test"
	default:
		verify = "-"
	}
	return emit, verify, ""
}

func cmdGateCaps(inv *invocation, stdout, stderr io.Writer) int {
	root := repoRoot()
	if strings.TrimSpace(root) == "" {
		inv.setErr("blocked", "repo_root_absent", "解析不到仓根")
		fmt.Fprintf(stderr, "%s: 解析不到仓根 ⇒ 判不了名册（退码 8）\n", progName)
		return exitBlocked
	}
	byName, inproc, _, err := gateCheckNameRoster(root)
	if err != nil {
		inv.setErr("blocked", "roster_unreadable", err.Error())
		fmt.Fprintf(stderr, "%s: 名册读不出来：%v ⇒ 不给结论（退码 8）\n", progName, err)
		return exitBlocked
	}
	inprocSet := map[string]bool{}
	for _, n := range inproc {
		inprocSet[n] = true
	}
	names := make([]string, 0, len(byName))
	for n := range byName {
		names = append(names, n)
	}
	sort.Strings(names)

	rows := make([]map[string]string, 0, len(names))
	countEmit, countVerify := 0, 0
	for _, n := range names {
		path := byName[n]
		emit, verify := "-", "-"
		if inprocSet[n] {
			emit, verify = "(inproc)", "(inproc)"
		} else if _, statErr := os.Stat(path); statErr == nil {
			e, v, _ := gateCapsOfFile(path)
			emit, verify = e, v
		}
		if emit != "-" && emit != "(inproc)" {
			countEmit++
		}
		if verify != "-" && verify != "(inproc)" {
			countVerify++
		}
		rows = append(rows, map[string]string{
			"name":   n,
			"file":   path,
			"emit":   emit,
			"verify": verify,
		})
	}
	// 人面先给一段汇总（模型读一行就知道该不该往下翻）
	fmt.Fprintf(stdout, "判据 %d 条（进程内档 %d）· 支持 --emit* 的 %d 条 · 支持 --check/--self-test 的 %d 条\n",
		len(rows), len(inproc), countEmit, countVerify)
	if rc := listCmd(inv, stdout, stderr, gateCapsFields, rows); rc != exitOK {
		return rc
	}
	return exitOK
}
