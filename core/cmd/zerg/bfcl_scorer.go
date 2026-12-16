// bfcl_scorer.go —— 计分件 `zerg-evals/backends/bfcl_scorer.py`（132 行）的 **Go 真搬**。
//
// 为什么有这件（M2 · AlltoGo · 第一批 · 粒 1）：
//
//	本件是 49 个 py 里少数**确定性 + 纯标准库 + 零联网 + 零兄弟件依赖**的一件：
//
//	· 输入 = `--cases` 的 JSONL ＋ `--result-dir/<task-id>/<test_id>.json` 的结果档；
//	· 输出 = 逐条打分行 ＋ 汇总段 ＋ `<task_id>_score.json`；
//	· 唯一子进程 = `[sys.executable, "-c", <生成的测试脚本>]`（执行被测生成代码 —— 语义就是
//	  「真跑一遍 Python」⇒ 本件照跑 `python3`，✗ 不把被测代码翻译成 Go，否则判的就不是同一件事）。
//
//	⇒ 同一份夹具上两态（py 原件 ⟷ 本件）的 stdout / stderr / 退码 / 计分档 **逐字节相同**。
//
// 口径差（逐一声明 · 本单现读实测）：
//
//	① argparse 面：py 用 argparse（Python 3.9.6 · `optional arguments:` 那一版）。本件手写同名
//	   usage/help/错误行；支持 `--k v` 与 `--k=v`。**不支持** argparse 的「前缀缩写」（`--cat`）——
//	   真原件也只在交互里用全名 ⇒ 该面**声明不覆盖**，非静默差异。
//	② 异常面：py 的裸回溯（`FileNotFoundError` 等）打印解释器帧 ⇒ 不可逐字复刻（帧随解释器版本漂）。
//	   本件对「读不了输入档」走 **rc=1 ＋ 具名一行**（与 py 的 rc 相同，stderr 面声明不同）。
//	③ `text=True` 的解码面：py 在读子进程输出时按 locale 严格解码（非 UTF-8 ⇒ UnicodeDecodeError
//	   ⇒ `ERROR_TYPE: 执行异常: …`）；本件按字节转串（不报解码错）。仅当被测代码吐出非法 UTF-8 时
//	   才分叉 ⇒ 声明不覆盖。
//	④ `case.get(K, d)` 遇到**显式 null** 时 py 得 `None`（f-string 印 `None`）；本件按缺省串处理。
//	   JSONL 夹具里显式 null 不是本件契约输入 ⇒ 声明不覆盖。
//
// 入口：`bfclScorerMain(stdout, stderr, argv)` · argv = **旗标段**（不含命令名 · 与 inproc 口径一致）。
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const (
	bfclScorerProg    = "bfcl_scorer.py"
	bfclScorerTimeout = 10 * time.Second
)

// bfclScorerMain —— 入口（argv 为旗标段）。
func bfclScorerMain(stdout, stderr io.Writer, argv []string) int {
	return bfclScorerRun(bfclScorerProg, stdout, stderr, argv)
}

// bfclScorerUsage —— argparse 的 usage 串（逐字 · Python 3.9 版式）。
const bfclScorerUsage = `usage: bfcl_scorer.py [-h] --category CATEGORY --cases CASES
                      [--result-dir RESULT_DIR] --task-id TASK_ID
`

// bfclScorerHelp —— `--help` 全文（逐字 · Python 3.9.6 实测）。
const bfclScorerHelp = bfclScorerUsage + `
BFCL 计分器

optional arguments:
  -h, --help            show this help message and exit
  --category CATEGORY
  --cases CASES
  --result-dir RESULT_DIR
  --task-id TASK_ID
`

// bfclArgs —— 解析后的旗标面。
type bfclArgs struct {
	category  string
	cases     string
	resultDir string
	taskID    string
}

// bfclParseArgs —— 手写 argparse 等价（全名旗标 · `--k v` / `--k=v` 两态）。
// 返回 (args, rc, done)：done=true ⇒ 调用方直接返回 rc（help / usage 错误）。
func bfclParseArgs(prog string, stdout, stderr io.Writer, argv []string) (bfclArgs, int, bool) {
	a := bfclArgs{resultDir: "data/results"}
	seen := map[string]bool{}
	for i := 0; i < len(argv); i++ {
		arg := argv[i]
		if arg == "-h" || arg == "--help" {
			fmt.Fprint(stdout, bfclScorerHelp)
			return a, 0, true
		}
		name, val, hasVal := arg, "", false
		if strings.HasPrefix(arg, "--") && strings.Contains(arg, "=") {
			if k := strings.Index(arg, "="); k >= 0 {
				name, val, hasVal = arg[:k], arg[k+1:], true
			}
		}
		switch name {
		case "--category", "--cases", "--result-dir", "--task-id":
		default:
			fmt.Fprint(stderr, bfclScorerUsage)
			fmt.Fprintf(stderr, "%s: error: unrecognized arguments: %s\n", prog, arg)
			return a, 2, true
		}
		if !hasVal {
			if i+1 >= len(argv) {
				fmt.Fprint(stderr, bfclScorerUsage)
				fmt.Fprintf(stderr, "%s: error: argument %s: expected one argument\n", prog, name)
				return a, 2, true
			}
			i++
			val = argv[i]
		}
		switch name {
		case "--category":
			a.category = val
		case "--cases":
			a.cases = val
		case "--result-dir":
			a.resultDir = val
		case "--task-id":
			a.taskID = val
		}
		seen[name] = true
	}
	var missing []string
	for _, n := range []string{"--category", "--cases", "--task-id"} {
		if !seen[n] {
			missing = append(missing, n)
		}
	}
	if len(missing) > 0 {
		fmt.Fprint(stderr, bfclScorerUsage)
		fmt.Fprintf(stderr, "%s: error: the following arguments are required: %s\n", prog, strings.Join(missing, ", "))
		return a, 2, true
	}
	return a, 0, false
}

// ── 逐字对齐 py 的语义 ──────────────────────────────────────────────────────────

// bfclExtractCode —— py `extract_code`（剥 ```python / ``` 围栏 · 逐字同序）。
func bfclExtractCode(generated string) string {
	code := strings.TrimSpace(generated)
	if strings.HasPrefix(code, "```python") {
		code = code[len("```python"):]
	}
	if strings.HasPrefix(code, "```") {
		code = code[len("```"):]
	}
	if strings.HasSuffix(code, "```") {
		code = code[:len(code)-len("```")]
	}
	return strings.TrimSpace(code)
}

// bfclTestScript —— py 的 f-string 模板（逐字符同形；`{{…}}` 是转义后的字面花括号）。
func bfclTestScript(code, testInput, expected string) string {
	return "\n" + code + "\n\ntry:\n" +
		"    inputs = " + testInput + "\n" +
		"    expected = " + expected + "\n" +
		"    result = call_add_multiply(*inputs)\n" +
		"    if result == expected:\n" +
		"        print(\"PASS\")\n" +
		"    else:\n" +
		"        print(f\"FAIL: 期望 {expected}, 得到 {result}\")\n" +
		"except Exception as e:\n" +
		"    print(f\"RUNTIME_ERROR: {e}\")\n"
}

// bfclExecuteTest —— py `execute_test`（同一个解释器真跑生成代码 · 超时 10s）。
func bfclExecuteTest(code, testInput, expected string) (string, string) {
	script := bfclTestScript(code, testInput, expected)
	ctx, cancel := context.WithTimeout(context.Background(), bfclScorerTimeout)
	defer cancel()
	var out, errb bytes.Buffer
	cmd := exec.CommandContext(ctx, "python3", "-c", script)
	cmd.Stdout = &out
	cmd.Stderr = &errb
	err := cmd.Run()
	output := strings.TrimSpace(out.String())
	switch {
	case strings.Contains(output, "PASS"):
		return "PASS", output
	case strings.Contains(output, "FAIL:"):
		return "FAIL", output
	case strings.Contains(output, "RUNTIME_ERROR:"):
		return "RUNTIME_ERROR", output
	case ctx.Err() == context.DeadlineExceeded:
		return "TIMEOUT", "执行超时"
	case err != nil:
		return "RUNTIME_ERROR", output + "\n" + strings.TrimSpace(errb.String())
	default:
		return "ERROR_TYPE", output
	}
}

// bfclScoreRecord —— 计分档 details[] 的一格（键序 = py 插入序）。
type bfclScoreRecord struct {
	TestID           string `json:"test_id"`
	Status           string `json:"status"`
	Detail           string `json:"detail"`
	GeneratedCodeLen int    `json:"generated_code_len"`
}

// bfclStats —— 统计面（键序 = py dict 插入序 · json 输出靠自定义编排放）。
type bfclStats struct {
	Pass         int
	Fail         int
	RuntimeError int
	ErrorType    int
	Timeout      int
}

func (s bfclStats) MarshalJSON() ([]byte, error) {
	var b bytes.Buffer
	b.WriteString(`{"PASS":`)
	b.WriteString(strconv.Itoa(s.Pass))
	b.WriteString(`,"FAIL":`)
	b.WriteString(strconv.Itoa(s.Fail))
	b.WriteString(`,"RUNTIME_ERROR":`)
	b.WriteString(strconv.Itoa(s.RuntimeError))
	b.WriteString(`,"ERROR_TYPE":`)
	b.WriteString(strconv.Itoa(s.ErrorType))
	b.WriteString(`,"TIMEOUT":`)
	b.WriteString(strconv.Itoa(s.Timeout))
	b.WriteString("}")
	return b.Bytes(), nil
}

// bfclAccuracy —— py 的 `round(x, 1)`（half-even ⇒ 与 round() 同档）+ JSON 侧恒留一位小数。
type bfclAccuracy float64

func (a bfclAccuracy) MarshalJSON() ([]byte, error) {
	return []byte(fmt.Sprintf("%.1f", float64(a))), nil
}

// bfclScoreFile —— 计分档（键序 = py 插入序）。
type bfclScoreFile struct {
	TaskID    string            `json:"task_id"`
	Total     int               `json:"total"`
	PassCount int               `json:"pass_count"`
	Accuracy  bfclAccuracy      `json:"accuracy"`
	Stats     bfclStats         `json:"stats"`
	Details   []bfclScoreRecord `json:"details"`
}

// bfclCase —— JSONL 里的一个用例（只抽本件真正读的四枚键）。
type bfclCase struct {
	TestID      string `json:"test_id"`
	ID          string `json:"id"`
	TestInput   string `json:"test_input"`
	ExpectedOut string `json:"expected_output_str"`
}

func (c bfclCase) testID() string {
	if c.TestID != "" {
		return c.TestID
	}
	return c.ID
}

// bfclWriteScoreJSON —— `json.dump(..., ensure_ascii=False, indent=2)`（✗ 不追加尾换行）。
func bfclWriteScoreJSON(path string, v any) error {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		return err
	}
	return os.WriteFile(path, bytes.TrimSuffix(buf.Bytes(), []byte("\n")), 0o644)
}

// bfclScorerRun —— 真身（与 py `main()` 同序同文）。
func bfclScorerRun(prog string, stdout, stderr io.Writer, argv []string) int {
	a, rc, done := bfclParseArgs(prog, stdout, stderr, argv)
	if done {
		return rc
	}

	// ① 读 cases（逐行 · 空行跳过）。
	var cases []bfclCase
	raw, err := os.ReadFile(a.cases)
	if err != nil {
		fmt.Fprintf(stderr, "FileNotFoundError: [Errno 2] No such file or directory: '%s'\n", a.cases)
		return 1
	}
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var c bfclCase
		if err := json.Unmarshal([]byte(line), &c); err != nil {
			fmt.Fprintf(stderr, "json.decoder.JSONDecodeError: %v\n", err)
			return 1
		}
		cases = append(cases, c)
	}

	// ② 产出目录（只建 --result-dir 这一层 · 与 py 的 makedirs 同）。
	if err := os.MkdirAll(a.resultDir, 0o755); err != nil {
		fmt.Fprintf(stderr, "%v\n", err)
		return 1
	}
	taskDir := filepath.Join(a.resultDir, a.taskID)

	// ③ 逐条计分。
	total := len(cases)
	details := make([]bfclScoreRecord, 0, total)
	var st bfclStats
	for _, c := range cases {
		testID := c.testID()
		testInput := c.TestInput
		if testInput == "" {
			testInput = "[]"
		}
		expected := c.ExpectedOut
		if expected == "" {
			expected = "[]"
		}
		if !strings.HasPrefix(testInput, "[") {
			testInput = "[" + testInput + "]"
		}

		rec := bfclScoreRecord{TestID: testID}
		resultFile := filepath.Join(taskDir, testID+".json")
		if _, statErr := os.Stat(resultFile); statErr != nil {
			rec.Status = "MISSING"
			rec.Detail = "结果文件不存在"
			rec.GeneratedCodeLen = 0
			// ★ py 在这一支**不**累加 stats（现读原件 79-80 行）—— 逐字保留该口径。
		} else {
			var result struct {
				GeneratedCode string `json:"generated_code"`
			}
			data, readErr := os.ReadFile(resultFile)
			if readErr != nil {
				fmt.Fprintf(stderr, "%v\n", readErr)
				return 1
			}
			if err := json.Unmarshal(data, &result); err != nil {
				fmt.Fprintf(stderr, "json.decoder.JSONDecodeError: %v\n", err)
				return 1
			}
			code := bfclExtractCode(result.GeneratedCode)
			rec.GeneratedCodeLen = len(code)
			rec.Status, rec.Detail = bfclExecuteTest(code, testInput, expected)
			switch rec.Status {
			case "PASS":
				st.Pass++
			case "FAIL":
				st.Fail++
			case "RUNTIME_ERROR":
				st.RuntimeError++
			case "ERROR_TYPE":
				st.ErrorType++
			case "TIMEOUT":
				st.Timeout++
			}
		}
		details = append(details, rec)
		fmt.Fprintf(stdout, "  [%s] %s | %s\n", rec.TestID, rec.Status, rec.Detail)
	}

	// ④ 汇总段（顺序 = py：总分 → PASS → 其余四项按 stats 插入序）。
	acc := 0.0
	if total > 0 {
		acc = float64(st.Pass) / float64(total) * 100
	}
	fmt.Fprintf(stdout, "\n===== 计分结果 =====\n")
	fmt.Fprintf(stdout, "总分: %d/%d (%.1f%%)\n", st.Pass, total, acc)
	fmt.Fprintf(stdout, "PASS: %d\n", st.Pass)
	fmt.Fprintf(stdout, "  FAIL: %d\n", st.Fail)
	fmt.Fprintf(stdout, "  RUNTIME_ERROR: %d\n", st.RuntimeError)
	fmt.Fprintf(stdout, "  ERROR_TYPE: %d\n", st.ErrorType)
	fmt.Fprintf(stdout, "  TIMEOUT: %d\n", st.Timeout)

	// ⑤ 计分档（`task_dir.split("/")[-1]` 口径 —— 只取末段）。
	taskIDFromDir := taskDir
	if k := strings.LastIndex(taskDir, "/"); k >= 0 {
		taskIDFromDir = taskDir[k+1:]
	}
	scorePath := filepath.Join(a.resultDir, taskIDFromDir+"_score.json")
	rounded := math.RoundToEven(acc*10) / 10
	sf := bfclScoreFile{
		TaskID:    taskIDFromDir,
		Total:     total,
		PassCount: st.Pass,
		Accuracy:  bfclAccuracy(rounded),
		Stats:     st,
		Details:   details,
	}
	if err := bfclWriteScoreJSON(scorePath, sf); err != nil {
		fmt.Fprintf(stderr, "%v\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "\n计分文件: %s\n", scorePath)
	return 0
}
