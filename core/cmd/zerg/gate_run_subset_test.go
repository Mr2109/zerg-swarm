// gate_run_subset_test.go —— `zerg gate run` **子集跑**的「局部」声明（T30 · 缺口 P78 · 2026-11-06）。
//
// 病（实测）：`zerg gate run --step <步名>` 只跑一两步（全档 227 步），退码 0、结尾一个 PASS
// ⇒ 输出里**没有任何「局部 / 不代表整档」的字样**，读者把这行 PASS 当整档绿（整档 = 十几分钟起）。
//
// 本件钉两格（全走合成门禁脚本 · 2 步 · 不碰真门禁）：
//
//	① 子集跑（`--step`）⇒ 结尾**必有**那一行「本趟只跑了 1 / 2 步（局部）· 不代表整档绿」，
//	   且它是**最后一行**；`--json` 面同报 `meta.partial=true`（判据与那行同源）。
//	② 整档跑（无筛选）⇒ **没有**这一行（限定语 ✗ 当常量 —— 整档跑也说「局部」= 下次没人看）。
//
// 计数/两态的白盒面（`gateRunSubsetFlag` 表、`N ≥ M` 不打、`partial=false` 的随件）见
// `gate_run_subset_internal_test.go`（`--json` 只在单步档上开 ⇒ 黑盒读不到「整档」那一态）。
package main_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// subsetGateScript —— 合成门禁脚本：2 步；`--list [--json]` 两种形态都认；`--step` 只落一行，
// 无 `--step` 落两行（整档）。`--json` 出现在被跑的 argv 里 ⇒ 必红（命令面旗标不许漏给脚本）。
const subsetGateScript = `if [ "${1:-}" = "--list" ]; then
  if [ "${2:-}" = "--json" ]; then
    printf '{"count":2,"gates_total":2,"steps":[{"scope":"gates","mode":"tri","name":"合成步甲"},{"scope":"gates","mode":"tri","name":"合成步乙"}]}\n'
    exit 0
  fi
  echo "── 步骤清单（scope 模式 名称）──"
  echo "   gates tri    合成步甲"
  echo "   gates tri    合成步乙"
  echo "共 2 步"
  exit 0
fi
case "$*" in *--json*) echo "合成脚本收到了 --json（命令面的旗标漏下来了）"; exit 2 ;; esac
out=""
step=""
while [ "$#" -gt 0 ]; do
  case "$1" in
    --outdir) out="$2"; shift 2 ;;
    --step) step="$2"; shift 2 ;;
    *) shift ;;
  esac
done
[ -n "${out}" ] || out="$(mktemp -d)"
mkdir -p "${out}"
if [ -n "${step}" ]; then
  printf 'PASS\t%s\t0\t0s\t%s/00-%s.log\n' "${step}" "${out}" "${step}" > "${out}/results.tsv"
else
  printf 'PASS\t合成步甲\t0\t0s\t%s/00-甲.log\nPASS\t合成步乙\t0\t0s\t%s/00-乙.log\n' "${out}" "${out}" > "${out}/results.tsv"
fi
echo "合成报告"
exit 0
`

// subsetRepo —— 带两步声明的合成仓（步名逐字 = `合成步甲`/`合成步乙`）。
func subsetRepo(t *testing.T) string {
	t.Helper()
	root := syntheticRepo(t, subsetGateScript)
	appendToFile(t, filepath.Join(root, "scripts", "gates", "precommit-gates.sh"),
		"\nadd_step gates \"合成步甲\" tri \"${REPO_ROOT}\" \"python3 scripts/gates/synthetic-甲.py\"\n"+
			"add_step gates \"合成步乙\" tri \"${REPO_ROOT}\" \"python3 scripts/gates/synthetic-乙.py\"\n")
	return root
}

// ① 子集跑：结尾必有一行「局部」· 且是最后一行；`--json` 面 meta.partial=true。
func TestGateRun_SubsetRunDeclaresPartial(t *testing.T) {
	bin := zergBinary(t)
	root := subsetRepo(t)
	od := filepath.Join(t.TempDir(), "g-subset")

	rc, out, errb := execCase(t, bin, root, "gate", "run", "--step", "合成步甲", "--outdir", od)
	if rc != 0 {
		t.Fatalf("子集跑（--step 单绿）⇒ 退 0，得到 %d · stderr=%s", rc, errb)
	}
	want := "⚠ 本趟只跑了 1 / 2 步（局部）· 不代表整档绿 · 整档请跑 `zerg gate run`"
	if !strings.Contains(errb, want) {
		t.Fatalf("子集跑结尾必须有「局部」声明：\n 要 %q\n 实 %q", want, errb)
	}
	// **最后一行**：这行是这一趟的收尾语，不许被别的话压在后面。
	lines := []string{}
	for _, ln := range strings.Split(strings.TrimRight(errb, "\n"), "\n") {
		if strings.TrimSpace(ln) != "" {
			lines = append(lines, ln)
		}
	}
	if len(lines) == 0 || lines[len(lines)-1] != want {
		t.Errorf("「局部」声明必须是这一趟的**最后一行**：\n 末行 %q\n 全量 %q", lines[len(lines)-1], errb)
	}
	// 机器面：`--json` 包封的 meta.partial=true（与上面那行**同源**）。
	_, js, _ := execCase(t, bin, root, "gate", "run", "--step", "合成步甲", "--json", "step,verdict,rc")
	var env struct {
		Meta map[string]any `json:"meta"`
	}
	if err := json.Unmarshal([]byte(js), &env); err != nil {
		t.Fatalf("--json 不是合法包封：%v · %q", err, js)
	}
	if env.Meta["partial"] != true {
		t.Errorf("子集跑的包封要 `meta.partial=true`（脚本 2 步只跑了 1 步）：%s", js)
	}
	// stdout 仍是脚本报告的原样转出（声明只走 stderr，不抢机器面/人面）。
	if strings.Contains(out, "不代表整档绿") {
		t.Errorf("「局部」声明是**命令面**的话 ⇒ 只许在 stderr：%q", out)
	}
}

// ② 整档跑（无筛选）：**没有**这一行。
func TestGateRun_FullRunDoesNotDeclarePartial(t *testing.T) {
	bin := zergBinary(t)
	root := subsetRepo(t)
	od := filepath.Join(t.TempDir(), "g-full")

	rc, out, errb := execCase(t, bin, root, "gate", "run", "--outdir", od)
	if rc != 0 {
		t.Fatalf("整档跑（两步全绿）⇒ 退 0，得到 %d · stderr=%s", rc, errb)
	}
	if strings.Contains(errb, "不代表整档绿") || strings.Contains(errb, "（局部）") {
		t.Errorf("整档跑**不许**出现「局部」限定语（✗ 把限定语当常量）：%q", errb)
	}
	if strings.Contains(out, "不代表整档绿") {
		t.Errorf("整档跑 stdout 也不许出现「局部」限定语：%q", out)
	}
	// 整档跑的产物是这一步的**全量账**（2 行）—— 证明这一趟确实不是子集。
	rows := strings.Count(strings.TrimRight(readFileString(t, filepath.Join(od, "results.tsv")), "\n"), "\n") + 1
	if rows != 2 {
		t.Errorf("整档跑要落 2 行结果（本趟覆盖的步数），得到 %d 行", rows)
	}
}

// readFileString —— 夹具读一件（缺件即红：本组的断言全建在它上面）。
func readFileString(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("夹具要的件读不到（%s）：%v", path, err)
	}
	return string(b)
}
