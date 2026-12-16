// batch_manifest_test.go —— 批E **件面清单**（`docs/zh/清单-批E件面.tsv`）的数据契约定向单测。
//
// 背景：缺口 GAP-20261027-03「批次壳件无件面」—— 壳件 `task-1790623297915640000`（片 GE-1）正文只写
// 「10 条/≈9 件/P0 2 · 验绿面在仓外」，条目清单与验绿面都在仓外 ⇒ 既不能按条派工、也不能按条销案；
// 且这类壳件在队列里与有件面的任务长得一样（读不报错 ⇒ 静默）。
// 拍板处置（gap notes 第 1 条）：不立 `gap batch` 命令面，改按**清单入库（tsv 入 docs）**；
// 判据（第 3 条）：`zerg code find 批E --path docs` 命中。
//
// 本件守的是入库后**不许被掏成假绿**：声明 10 条 vs 可追溯 1 条的黑洞必须在表里留一行显式占位，
// 判定列必须是红，「未入册」行必须写清为什么不可派工且不许挂证据。✗ 禁恒绿：好件必过、
// 五种掏空必红、缺件必报（三态都有，任一态被写死即失败）。
//
// 用例名：TestBemManifestItemFace（定向：`go test ./cmd/zerg -run TestBem`）。
package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	bemRel  = "docs/zh/清单-批E件面.tsv"
	bemThat = "task-1790623297915640000" // 批E 壳件（GE-1）
	bemItem = "-138"                     // 唯一可追溯条目（GE-E0）
	bemTask = "task-1790623992465285000"
	bemGap  = "（未入册）"
	bemRed  = "红·条目缺清单"
)

var bemCols = []string{"批次", "批名", "声明条数", "声明件数", "P0", "壳件任务", "片", "任务id", "条目号", "状态", "产物", "证据", "判定", "备注"}

// bemParse 按 TSV 切行；单元格数必须逐行等于表头（多一个制表符 = 结构坏了，不是渲染问题）。
func bemParse(data string) (header []string, rows [][]string, err error) {
	lines := strings.Split(strings.TrimRight(data, "\n"), "\n")
	if len(lines) == 0 || lines[0] == "" {
		return nil, nil, fmt.Errorf("清单为空：零行")
	}
	header = strings.Split(lines[0], "\t")
	for i, ln := range lines[1:] {
		if ln == "" {
			continue
		}
		cells := strings.Split(ln, "\t")
		if len(cells) != len(header) {
			return nil, nil, fmt.Errorf("第 %d 行列数 %d ≠ 表头 %d（含游离制表符？）", i+2, len(cells), len(header))
		}
		rows = append(rows, cells)
	}
	return header, rows, nil
}

// bemValidate 是**唯一判据**：真件过、掏空件必红。返回 nil = 这份清单仍守得住缺口的口径。
func bemValidate(data string) error {
	header, rows, err := bemParse(data)
	if err != nil {
		return err
	}
	if len(header) != len(bemCols) {
		return fmt.Errorf("表头列数 %d ≠ 契约 %d", len(header), len(bemCols))
	}
	for i, c := range bemCols {
		if header[i] != c {
			return fmt.Errorf("表头第 %d 列 = %q ≠ 契约 %q", i+1, header[i], c)
		}
	}
	if len(rows) < 3 {
		return fmt.Errorf("行数 %d < 3：壳件行 + 条目行 + 未入册占位行 三行缺一", len(rows))
	}
	idx := map[string]int{}
	for i, c := range header {
		idx[c] = i
	}
	get := func(r []string, k string) string { return r[idx[k]] }

	var shell, item, stub int
	declared := ""
	for _, r := range rows {
		if get(r, "批次") != "GE" {
			return fmt.Errorf("批次 = %q ≠ GE（本册只收批E）", get(r, "批次"))
		}
		if get(r, "壳件任务") != bemThat {
			return fmt.Errorf("壳件任务 = %q ≠ %q", get(r, "壳件任务"), bemThat)
		}
		d := get(r, "声明条数")
		if declared == "" {
			declared = d
		}
		if d != declared {
			return fmt.Errorf("声明条数逐行不一：%q vs %q", d, declared)
		}
		if !strings.Contains(get(r, "判定"), "红") {
			return fmt.Errorf("判定 = %q 不含「红」：声明 10 ≠ 可追溯 1 的批不许判绿", get(r, "判定"))
		}
		switch no := get(r, "条目号"); no {
		case "（壳件·无条目）":
			shell++
			if get(r, "任务id") != bemThat {
				return fmt.Errorf("壳件行的任务id = %q ≠ %q", get(r, "任务id"), bemThat)
			}
		case bemGap:
			stub++
			note := get(r, "备注")
			if !strings.Contains(note, "9 条") {
				return fmt.Errorf("未入册行没写清缺几条：备注 = %q", note)
			}
			if !strings.Contains(note, "不可派工") {
				return fmt.Errorf("未入册行没写清后果（不可派工）：备注 = %q", note)
			}
			if get(r, "证据") != "（无）" {
				return fmt.Errorf("未入册行不许挂证据（会冒充已验）：证据 = %q", get(r, "证据"))
			}
		default:
			item++
			if no != bemItem {
				return fmt.Errorf("条目号 = %q ≠ 唯一可追溯条目 %q", no, bemItem)
			}
			if get(r, "任务id") != bemTask || get(r, "片") != "GE-E0" {
				return fmt.Errorf("条目行落点错：任务id=%q 片=%q", get(r, "任务id"), get(r, "片"))
			}
		}
	}
	if shell != 1 || item != 1 || stub != 1 {
		return fmt.Errorf("行型配比 = 壳件 %d / 条目 %d / 未入册 %d ≠ 1/1/1", shell, item, stub)
	}
	if declared != "10" {
		return fmt.Errorf("声明条数 = %q ≠ 10（壳件原话：10 条/≈9 件/P0 2）", declared)
	}
	// 口径红线：声明数必须严格大于可追溯行数，否则「未入册」占位就不该在 —— 两者互相验伪。
	if item >= 10 {
		return fmt.Errorf("可追溯 %d 条已达声明 10 条：未入册占位行应删（口径自相矛盾）", item)
	}
	return nil
}

func bemRead(t *testing.T) string {
	t.Helper()
	root := repoRoot()
	if root == "" {
		root = filepath.Join("..", "..", "..")
	}
	b, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(bemRel)))
	if err != nil {
		t.Fatalf("件面清单读不到（%s）：%v", bemRel, err)
	}
	return string(b)
}

// TestBemManifestItemFace ① 正控：真件必过 · ② 负控：五种掏空必红 · ③ 缺件必报。
func TestBemManifestItemFace(t *testing.T) {
	data := bemRead(t)
	if err := bemValidate(data); err != nil {
		t.Fatalf("真件应过而不过：%v", err)
	}

	cases := []struct{ name, from, to string }{
		{"判定改绿", bemRed, "绿·全条落地"},
		{"声明数改 0", "\t10\t9\t2\t", "\t0\t9\t2\t"},
		{"未入册行挂证据", "\t未入册\t—\t（无）\t", "\t未入册\t—\t判定表\t"},
		{"抹掉不可派工", "不可派工", "待排"},
		{"壳件 id 改错", "\tGE-1\t" + bemThat, "\tGE-1\ttask-1790623297915640001"},
	}
	for _, c := range cases {
		bad := strings.Replace(data, c.from, c.to, 1)
		if bad == data {
			t.Fatalf("负控「%s」的锚点不在真件里（%q）—— 夹具与真件脱节，先修本件", c.name, c.from)
		}
		if err := bemValidate(bad); err == nil {
			t.Errorf("负控「%s」应红而绿（掏空没被守住）", c.name)
		}
	}

	// 负控：抹掉「未入册」整行 —— 10 条声明对 2 行在册，黑洞必须报。
	var keep []string
	for _, ln := range strings.Split(strings.TrimRight(data, "\n"), "\n") {
		if strings.Contains(ln, bemGap) {
			continue
		}
		keep = append(keep, ln)
	}
	if err := bemValidate(strings.Join(keep, "\n") + "\n"); err == nil {
		t.Error("负控「删未入册行」应红而绿：黑洞被抹平了")
	}

	// ③ 缺件：读不到必须报（本测试读真件已覆盖路径；这里钉住「不许把读失败当空表判过」）。
	if _, err := os.ReadFile(filepath.Join(t.TempDir(), "nope.tsv")); err == nil {
		t.Fatal("夹具异常：不存在的件读成功了")
	}
	if err := bemValidate(""); err == nil {
		t.Error("负控「空清单」应红而绿")
	}
}
