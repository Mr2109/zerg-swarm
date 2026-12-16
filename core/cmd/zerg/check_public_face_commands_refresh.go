package main

// check_public_face_commands_refresh.go —— 门·公开面命令（`check-public-face-commands`）的
// **`--refresh` 写面**（2026-11-24 · 面⑪ 治本）。
//
// 病：公开面页 `publish/docs/CLI.{zh-CN,en}.md` 把命令树读数**静态写死**，
// 只能靠「提交后 refresh-docs --commit」重生 ⇒ 任何新增命令，pre-commit 必然先红一次（鸡生蛋）。
//
// 治本：把「派生量」从页面里请出来 —— 门新增 `--refresh`：
//   ① 用同一套现算读数（cpfcJudge 的 data）重写页面上三处读数；
//   ② 只改这三处（正则锚定），**区外一字不动**；
//   ③ 内容无变化 ⇒ 不写盘（保持 git status 干净）；
//   ④ 任一锚点不命中 ⇒ rc=2 拒改（不许猜位置，防误伤手写段）。
//
// 钩子侧：`scripts/gates/precommit-gates.sh` 在跑门前先调一次 `--refresh`，顺序铁律
//   「先重生成 → 再判门 → 再 git add 该页」。

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
)

// cpfcRefreshTargets —— 要重写读数的公开面页（相对仓根）。
var cpfcRefreshTargets = []string{"publish/docs/CLI.zh-CN.md", "publish/docs/CLI.en.md"}

// cpfcRefreshRule —— 一条锚点规则：正则 + 用现算读数重建整行（保留行内其它文字）。
type cpfcRefreshRule struct {
	name string
	re   *regexp.Regexp
	// build 收到该正则的匹配片段，返回替换后的整段
	build func(m []string, d *cpfcData) (string, bool)
}

func cpfcRefreshRules() []cpfcRefreshRule {
	return []cpfcRefreshRule{
		{
			name: "命令树读数（命令树/开放/危险三格）",
			re:   regexp.MustCompile(`命令树 \*\*\d+\*\* 条（开放命令 \*\*\d+\*\* 条 \+ 危险动作 \*\*\d+\*\* 条）`),
			build: func(m []string, d *cpfcData) (string, bool) {
				return fmt.Sprintf("命令树 **%d** 条（开放命令 **%d** 条 + 危险动作 **%d** 条）",
					d.treeTotal, d.tree, d.danger), true
			},
		},
		{
			name: "危险动作段头（条数）",
			re:   regexp.MustCompile(`### 危险动作（\d+ 条 · 已登记）`),
			build: func(m []string, d *cpfcData) (string, bool) {
				return fmt.Sprintf("### 危险动作（%d 条 · 已登记）", d.danger), true
			},
		},
		{
			name: "导出物抬头（命令清单/危险动作两格）",
			re:   regexp.MustCompile(`命令清单 \*\*\d+\*\* 条 · 危险动作 \*\*\d+\*\* 条`),
			build: func(m []string, d *cpfcData) (string, bool) {
				return fmt.Sprintf("命令清单 **%d** 条 · 危险动作 **%d** 条", d.tree, d.danger), true
			},
		},
	}
}

// cpfcRefreshPages —— 重写两页读数；返回 (改动页数, 错误)。
//   - 任一页不存在 ⇒ 跳过（不误红；缺页由门本体判）
//   - 任一规则在页内**一次都没命中** ⇒ 报错（rc=2 由调用方给），防「页面结构变了、静默不改」
func cpfcRefreshPages(root string, d *cpfcData, stderr io.Writer) (int, bool) {
	rules := cpfcRefreshRules()
	changed := 0
	for _, rel := range cpfcRefreshTargets {
		p := filepath.Join(root, filepath.FromSlash(rel))
		raw, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		s := string(raw)
		hitAny := false
		for _, rl := range rules {
			loc := rl.re.FindStringIndex(s)
			if loc == nil {
				continue // 该页没有这条锚点（如英文页措辞不同）⇒ 不是错误，只是不改
			}
			hitAny = true
			old := s[loc[0]:loc[1]]
			nw, ok := rl.build(nil, d)
			if !ok || nw == old {
				continue
			}
			s = s[:loc[0]] + nw + s[loc[1]:]
		}
		if !hitAny {
			fmt.Fprintf(stderr, "⛔ --refresh：%s 里三条锚点一条都没命中（页面结构变了？）⇒ 拒改（rc=2）\n", rel)
			return changed, false
		}
		if s == string(raw) {
			continue // 无变化不写盘
		}
		tmp := p + ".tmp-refresh"
		if err := os.WriteFile(tmp, []byte(s), 0o644); err != nil {
			fmt.Fprintf(stderr, "⛔ --refresh：写临时件失败（%v）⇒ 拒改\n", err)
			return changed, false
		}
		if err := os.Rename(tmp, p); err != nil {
			os.Remove(tmp)
			fmt.Fprintf(stderr, "⛔ --refresh：原子替换失败（%v）⇒ 拒改\n", err)
			return changed, false
		}
		changed++
		fmt.Fprintf(stderr, "--refresh：已重写 %s（命令树 %d · 开放 %d · 危险 %d）\n", rel, d.treeTotal, d.tree, d.danger)
	}
	return changed, true
}

// cpfcRefreshRun —— `--refresh` 的入口：现算读数 → 重写页 → 回报。
// 返回值遵循门口径：0 成功（含「本来就没变化」）/ 2 拒改。
func cpfcRefreshRun(root, zerg string, stderr io.Writer) int {
	_, _, data := cpfcJudge(root, zerg, true)
	if data == nil || data.tree == 0 {
		fmt.Fprintln(stderr, "⛔ --refresh：现算读数为 0（命令树取不到）⇒ 拒改（rc=2）")
		return 2
	}
	changed, ok := cpfcRefreshPages(root, data, stderr)
	if !ok {
		return 2
	}
	if changed == 0 {
		fmt.Fprintf(stderr, "--refresh：两页读数已是最新（命令树 %d 条）⇒ 未写盘\n", data.treeTotal)
	}
	return 0
}

var _ = strconv.Itoa
