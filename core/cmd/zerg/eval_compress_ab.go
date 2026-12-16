// eval_compress_ab.go —— `zerg gate check compress-ab`：「压缩开 / 压缩关」对拍（【压缩·17】）。
//
// 病（父任务逐字）：压缩只报「MRR_rec = 1.0000」这类单臂读数 ⇒ 读不出**代价**，也没有基线：
// 不知道它省了多少 token、更不知道「不压是不是本来就满分」。本件把同一批 N 条样本跑两遍
// （off = identity、on = compress.Apply），五格并排出数。
//
// 接线面（照实）：
//   - 唯一入口 = `gateCheckGoEntry["compress-ab"]`（inproc 表一行 · `zerg gate check compress-ab`）；
//     ✗ 不进命令树（不碰 main.go 的 valueFlagName / cmdtable）、✗ 新登记面；
//   - 真身 = `internal/compress/eval` 的 SelectAB / RunAB；开臂**只经** eval.RunBatch（那才是
//     compress.Apply 的唯一入口）⇒ 本件不自己剪枝、不改阈值、不另算一套命中；
//   - 写面：只写 --out / --work 指定的**仓外**路径（缺省用系统临时目录并自动回收）；
//     落在仓内 ⇒ 退 2 拒写（「评测结果不回写仓」）。没有输出件时也能跑（--json 走 stdout）。
//
// 退码：
//
//	0  —— 真跑出读数（含「无模型端点 ⇒ ①④ 记 skip」这条：夹具面仍是测出来的）
//	2  —— 用法错（未知旗标 / N 超上限 / --out 落在仓内）
//	8  —— 不给结论（engine=summary 无摘要器 ⇒ 整批 skip；或跑批本身失败）
//
// 例：
//
//	zerg gate check compress-ab --n 10
//	zerg gate check compress-ab --n 10 --json --out /tmp/ab.json
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Mr2109/zerg-swarm/core/internal/compress/eval"
)

const abGateUsage = "zerg gate check compress-ab [--n 10] [--budget 8192] [--engine free|summary] " +
	"[--work <仓外目录>] [--out <仓外 json>] [--json]"

// evalCompressABGateMain —— inproc 入口（签名与 gateCheckGoEntry 其余项一致）。
func evalCompressABGateMain(stdout, stderr io.Writer, argv []string) int {
	cfg, rc := abParseArgv(argv, stdout, stderr)
	if rc != exitOK {
		return rc
	}

	// 落点：缺省系统临时目录（自动回收）；--work 给了就新建/复用，但**必在仓外**。
	work := cfg.work
	if work == "" {
		d, err := os.MkdirTemp("", "zerg-compress-ab-")
		if err != nil {
			fmt.Fprintf(stderr, "%s: 建临时工作目录失败：%v（不给结论）\n", progName, err)
			return exitBlocked
		}
		defer os.RemoveAll(d)
		work = d
	} else if abInsideRepo(work) {
		fmt.Fprintf(stderr, "%s: --work 落在仓内（%s）⇒ 拒跑（评测件不回写仓 · 退 2）\n", progName, work)
		return exitUsage
	}

	samples, sel, err := eval.SelectAB(cfg.n)
	if err != nil {
		fmt.Fprintf(stderr, "%s: %v\n  用法：%s\n", progName, err, abGateUsage)
		return exitUsage
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	rep, err := eval.RunAB(ctx, samples, eval.ABConfig{
		Budget: cfg.budget, Engine: cfg.engine, N: cfg.n, WorkDir: work,
		ModelAvailable: false, // ✗ 本件不探端点、不读 env：没有注入就如实记 skip
	})
	if err != nil {
		fmt.Fprintf(stderr, "%s: 对拍跑不起来：%v（不给结论 · 退 8）\n", progName, err)
		return exitBlocked
	}
	rep.Selection = sel

	// 机器面：--json ⇒ stdout；--out ⇒ 落盘（仓外）。
	body, err := json.MarshalIndent(rep, "", "  ")
	if err != nil {
		fmt.Fprintf(stderr, "%s: 报告序列化失败：%v（不给结论）\n", progName, err)
		return exitBlocked
	}
	body = append(body, '\n')
	if cfg.out != "" {
		if abInsideRepo(cfg.out) {
			fmt.Fprintf(stderr, "%s: --out 落在仓内（%s）⇒ 拒写（评测结果不回写仓 · 退 2）\n", progName, cfg.out)
			return exitUsage
		}
		if err := os.WriteFile(cfg.out, body, 0o644); err != nil {
			fmt.Fprintf(stderr, "%s: 写 %s 失败：%v（不给结论）\n", progName, cfg.out, err)
			return exitBlocked
		}
	}
	if cfg.asJSON {
		stdout.Write(body) //nolint:errcheck // 写 stdout 失败由调用方/管道收走
		fmt.Fprintln(stderr, rep.SummaryLine())
	} else {
		abPrintHuman(stdout, rep)
	}

	if rep.Skipped {
		// skip ≠ 通过：这一批次根本没读数，门面不许记绿。
		return exitBlocked
	}
	if cfg.out != "" && !cfg.asJSON {
		fmt.Fprintf(stdout, "JSON: %s\n", cfg.out)
	}
	return exitOK
}

type abFlags struct {
	n, budget int
	engine    string
	work, out string
	asJSON    bool
}

// abParseArgv —— 只认本件声明的旗标；其余一律退 2（✗ 静默吞掉拼错的旗标）。
func abParseArgv(argv []string, stdout, stderr io.Writer) (abFlags, int) {
	f := abFlags{n: eval.ABDefaultN, budget: 8192, engine: "free"}
	need := func(i int, name string) (string, int) {
		if i+1 >= len(argv) || strings.HasPrefix(argv[i+1], "--") {
			fmt.Fprintf(stderr, "%s: %s 缺值\n  用法：%s\n", progName, name, abGateUsage)
			return "", exitUsage
		}
		return argv[i+1], exitOK
	}
	for i := 0; i < len(argv); i++ {
		a := argv[i]
		// 支持 --k=v 与 --k v 两形（与 CLI 其余旗标同形）。
		name, val := a, ""
		hasEq := false
		if k, v, ok := strings.Cut(a, "="); ok && strings.HasPrefix(a, "--") {
			name, val, hasEq = k, v, true
		}
		switch name {
		case "--json":
			f.asJSON = true
		case "--n", "--budget", "--engine", "--work", "--out":
			if !hasEq {
				var rc int
				if val, rc = need(i, name); rc != exitOK {
					return f, rc
				}
				i++
			}
			switch name {
			case "--n":
				if _, err := fmt.Sscanf(val, "%d", &f.n); err != nil || f.n <= 0 {
					fmt.Fprintf(stderr, "%s: --n 要正整数，得到 %q\n", progName, val)
					return f, exitUsage
				}
			case "--budget":
				if _, err := fmt.Sscanf(val, "%d", &f.budget); err != nil || f.budget <= 0 {
					fmt.Fprintf(stderr, "%s: --budget 要正整数，得到 %q\n", progName, val)
					return f, exitUsage
				}
			case "--engine":
				if val != "free" && val != "summary" {
					fmt.Fprintf(stderr, "%s: --engine 只接 free|summary，得到 %q\n", progName, val)
					return f, exitUsage
				}
				f.engine = val
			case "--work":
				f.work = val
			case "--out":
				f.out = val
			}
		case "-h", "--help":
			fmt.Fprintf(stdout, "%s\n", abGateUsage)
			return f, exitUsage
		default:
			fmt.Fprintf(stderr, "%s: 未知旗标 %q\n  用法：%s\n", progName, a, abGateUsage)
			return f, exitUsage
		}
	}
	return f, exitOK
}

// abInsideRepo —— 从 p 所在目录向上找 .git / go.mod：命中 ⇒ 判定落在仓内（保守：宁可拒写）。
func abInsideRepo(p string) bool {
	abs, err := filepath.Abs(p)
	if err != nil {
		return true // 说不清就拒
	}
	dir := abs
	if st, err := os.Stat(abs); err == nil && !st.IsDir() {
		dir = filepath.Dir(abs)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
			return true
		}
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return true
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return false
		}
		dir = parent
	}
}

// abPrintHuman —— 人读面：摘要一行 + 两臂五格 + 对拍差（✗ 不重复打印整份 JSON）。
func abPrintHuman(w io.Writer, rep *eval.ABReport) {
	fmt.Fprintln(w, rep.SummaryLine())
	if rep.Skipped {
		return
	}
	fmt.Fprintf(w, "抽样：%s\n", rep.Selection)
	fmt.Fprintf(w, "指纹：%s · samples_sha256=%s\n", rep.Digest, rep.SamplesSHA[:16])
	for _, a := range rep.Arms {
		fmt.Fprintf(w, "── %s（compression=%s · budget=%d）\n", a.Name, a.Compression, a.Budget)
		for _, c := range a.Cells {
			val := "—"
			if c.Value != nil {
				val = fmt.Sprintf("%.4f", *c.Value)
			}
			if c.Key == "savings" {
				fmt.Fprintf(w, "   ⑤ %s：%s（%d/%d）压缩 %d/%d 次 · 释放 %d tok\n",
					c.Label, val, c.Num, c.Den, a.Savings.Compressions, a.N, a.Savings.FreedTokens)
				continue
			}
			fmt.Fprintf(w, "   %s %s：%s [%s] %s\n", abCellNo(c.Key), c.Label, val, c.Status, c.Reason)
		}
		if a.Latency.N > 0 {
			fmt.Fprintf(w, "   ④ 耗时（仅引擎段）：p50 %.3fms · p95 %.3fms · max %.3fms\n",
				a.Latency.P50MS, a.Latency.P95MS, a.Latency.MaxMS)
		}
	}
	fmt.Fprintf(w, "── 对拍 Δ（开−关）：事实 %+.4f · 约束 %+.4f · 释放 %d tok（%.1f%%）\n",
		rep.Delta.Facts, rep.Delta.Constraints, rep.Delta.FreedTokens, 100*rep.Delta.SavedRatio)
	for _, s := range rep.FixtureOnly {
		fmt.Fprintf(w, "   ! %s\n", s)
	}
}

func abCellNo(key string) string {
	switch key {
	case "completion":
		return "①"
	case "facts":
		return "②"
	case "constraints":
		return "③"
	case "turns":
		return "④"
	case "savings":
		return "⑤"
	}
	return "·"
}
