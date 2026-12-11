package codeopt

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// ErrGocognitMissing is returned when the gocognit binary is not found.
var ErrGocognitMissing = errors.New("gocognit binary not found")

// CheckResult holds the outcome of a criteria check.
type CheckResult struct {
	Pass   bool              `json:"pass"`
	Items  map[string]string `json:"items"`
	Detail map[string]string `json:"detail"`
}

// CheckLOC checks whether LOC decreased (C3 gate).
func CheckLOC(before, after int) CheckResult {
	items := map[string]string{}
	detail := map[string]string{}
	if after < before {
		items["C3"] = "pass"
		detail["C3"] = fmt.Sprintf("LOC decreased: %d → %d", before, after)
		return CheckResult{Pass: true, Items: items, Detail: detail}
	}
	items["C3"] = "fail"
	detail["C3"] = fmt.Sprintf("LOC not decreased: %d → %d", before, after)
	return CheckResult{Pass: false, Items: items, Detail: detail}
}

// CognitiveProfile runs gocognit on a file and returns sum, longest function body lines, and per-function scores.
func CognitiveProfile(file string) (sum, longest int, perFunc map[string]int, err error) {
	bin, err := findGocognit()
	if err != nil {
		return 0, 0, nil, err
	}
	// gocognit 实测 flag（-h 20261211）：-over/-top/-avg/-test/-json/-d/-f；**没有 -sort**。
	// 默认输出形如 `1 api FuncName /path:35:1` —— 用 -json 更稳。
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "-json", file)
	out, err := cmd.Output()
	if err != nil {
		return 0, 0, nil, fmt.Errorf("gocognit failed: %w", err)
	}

	var rows []struct {
		Complexity int    `json:"Complexity"`
		FuncName   string `json:"FuncName"`
		PkgName    string `json:"PkgName"`
		Pos        struct {
			Filename string `json:"Filename"`
			Line     int    `json:"Line"`
			Column   int    `json:"Column"`
		} `json:"Pos"`
	}
	if err := json.Unmarshal(out, &rows); err != nil {
		// 兼容旧版纯文本输出：`<score> <pkg> <func> <path:line:col>`
		perFunc = make(map[string]int)
		for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
			if line == "" {
				continue
			}
			if sc, name, perr := parseGocognitLine(line); perr == nil {
				perFunc[name] = sc
				sum += sc
			}
		}
		if longest, lerr := longestFuncBody(file); lerr == nil {
			return sum, longest, perFunc, nil
		}
		return sum, 0, perFunc, nil
	}

	perFunc = make(map[string]int, len(rows))
	for _, r := range rows {
		perFunc[r.FuncName] = r.Complexity
		sum += r.Complexity
	}
	longest, err = longestFuncBody(file)
	if err != nil {
		return sum, 0, perFunc, fmt.Errorf("longest func body: %w", err)
	}
	return sum, longest, perFunc, nil
}

// CheckC7 checks cognitive complexity gates (F1: sum must not increase; F2: longest must not increase).
func CheckC7(beforeSum, afterSum, beforeLongest, afterLongest int) CheckResult {
	items := map[string]string{}
	detail := map[string]string{}
	pass := true
	if afterSum > beforeSum {
		items["C7-F1"] = "fail"
		detail["C7-F1"] = fmt.Sprintf("sum increased: %d → %d", beforeSum, afterSum)
		pass = false
	} else {
		items["C7-F1"] = "pass"
		detail["C7-F1"] = fmt.Sprintf("sum ok: %d → %d", beforeSum, afterSum)
	}
	if afterLongest > beforeLongest {
		items["C7-F2"] = "fail"
		detail["C7-F2"] = fmt.Sprintf("longest increased: %d → %d", beforeLongest, afterLongest)
		pass = false
	} else {
		items["C7-F2"] = "pass"
		detail["C7-F2"] = fmt.Sprintf("longest ok: %d → %d", beforeLongest, afterLongest)
	}
	return CheckResult{Pass: pass, Items: items, Detail: detail}
}

// FunctionCoverage runs go test -coverprofile on pkg and returns coverage percentage for symbol.
func FunctionCoverage(dir, pkg, symbol string) (float64, error) {
	tmp := filepath.Join(os.TempDir(), fmt.Sprintf("cover_%d.txt", time.Now().UnixNano()))
	defer os.Remove(tmp)

	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "go", "test", "-coverprofile="+tmp, pkg)
	cmd.Dir = dir
	if err := cmd.Run(); err != nil {
		if ctx.Err() == context.DeadlineExceeded {
			return 0, errors.New("go test timed out (120s)")
		}
		return 0, fmt.Errorf("go test failed: %w", err)
	}

	// 「go tool cover -func」要在模块上下文里跑（cmd.Dir=dir），否则解析不到包路径 ⇒ exit 2。
	coverCmd := exec.CommandContext(ctx, "go", "tool", "cover", "-func="+tmp)
	coverCmd.Dir = dir
	out, err := coverCmd.Output()
	if err != nil {
		return 0, fmt.Errorf("go tool cover failed: %w", err)
	}
	for _, line := range strings.Split(string(out), "\n") {
		if strings.Contains(line, symbol) {
			parts := strings.Fields(line)
			if len(parts) >= 2 {
				pctStr := strings.TrimSuffix(parts[len(parts)-1], "%")
				var pct float64
				if _, err := fmt.Sscanf(pctStr, "%f", &pct); err == nil {
					return pct, nil
				}
			}
		}
	}
	return 0, fmt.Errorf("symbol %q not found in coverage profile", symbol)
}

func CheckC11(cov float64) CheckResult {
	items := map[string]string{}
	detail := map[string]string{}
	if cov > 0 {
		items["C11"] = "pass"
		detail["C11"] = fmt.Sprintf("coverage %.1f%% > 0", cov)
		return CheckResult{Pass: true, Items: items, Detail: detail}
	}
	items["C11"] = "fail"
	detail["C11"] = "coverage is 0"
	return CheckResult{Pass: false, Items: items, Detail: detail}
}

// ── helpers ──────────────────────────────────────────────

func findGocognit() (string, error) {
	if p, err := exec.LookPath("gocognit"); err == nil {
		return p, nil
	}
	home := os.Getenv("HOME")
	if home == "" {
		home = "~"
	}
	candidate := filepath.Join(home, "go", "bin", "gocognit")
	if _, err := os.Stat(candidate); err == nil {
		return candidate, nil
	}
	return "", ErrGocognitMissing
}

func parseGocognitLine(line string) (int, string, error) {
	parts := strings.Fields(line)
	if len(parts) < 2 {
		return 0, "", errors.New("malformed line")
	}
	score, err := strconv.Atoi(parts[0])
	if err != nil {
		return 0, "", err
	}
	name := parts[len(parts)-1]
	return score, name, nil
}

func longestFuncBody(file string) (int, error) {
	src, err := os.ReadFile(file)
	if err != nil {
		return 0, err
	}
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, file, src, 0)
	if err != nil {
		return 0, err
	}
	max := 0
	for _, decl := range f.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Body == nil {
			continue
		}
		lines := countBodyLines(fn.Body)
		if lines > max {
			max = lines
		}
	}
	return max, nil
}

func countBodyLines(body *ast.BlockStmt) int {
	if body == nil {
		return 0
	}
	return len(body.List)
}
