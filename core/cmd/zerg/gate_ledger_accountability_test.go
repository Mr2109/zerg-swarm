// gate_ledger_accountability_test.go —— 台账**可追责三格**（`gate`/`root`/`mode`）与「负控行落仓外」的定向单测。
//
// 为什么有这件：本壳写的 `scripts/gates/judge-run-ledger.jsonl` 旧行只有六字段，**无门名 / 无 root /
// 无 mode** ⇒ 仓外负控跑（rc=1）与真仓真跑在台账里不可区分。本件断言：
//
//	① `real` 行：三格真样（gate=门名 · root=本次仓根绝对路径 · mode=real），且 negctl 件**不增行**；
//	② `negctl` 行：只落 `<状态目录>/judge-run-ledger.negctl.jsonl`，真台账**零新增**（成对负控）；
//	③ 门名取不到 ⇒ `?`（✗ 编造）；旧行（缺三键）与新行（多三键）读侧**同判绿**（`legacy` 不当 `real` 报错）。
package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// gltWriteJudge 往合成仓根写一枚判据件。
func gltWriteJudge(t *testing.T, root, name, body string) {
	t.Helper()
	p := filepath.Join(root, "scripts", name+".py")
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// gltRun 进程内跑一次转发壳（真入口 `gateCheck`）。
func gltRun(t *testing.T, root, name string) (int, string) {
	t.Helper()
	var out, errb strings.Builder
	rc := gateCheck(&invocation{orig: []string{"gate", "check", name}}, &out, &errb, root)
	return rc, errb.String()
}

// gltLastRow 读台账**最后一行**并解成对象。
func gltLastRow(t *testing.T, led string) map[string]interface{} {
	t.Helper()
	b, err := os.ReadFile(led)
	if err != nil {
		t.Fatalf("台账没写出来（%s）：%v", led, err)
	}
	lines := strings.Split(strings.TrimSpace(string(b)), "\n")
	var row map[string]interface{}
	if err := json.Unmarshal([]byte(lines[len(lines)-1]), &row); err != nil {
		t.Fatalf("台账末行不是合法 JSON：%v · %q", err, lines[len(lines)-1])
	}
	return row
}

// ① real：三格填满 ⇒ 真台账增行、negctl 件不增行。
func TestGateCheckLedgerRowRealModeCarriesGateRootMode(t *testing.T) {
	root := t.TempDir()
	state := t.TempDir()
	t.Setenv("ZERG_STATE_DIR", state)
	t.Setenv("ZERG_GATE_NEGCTL", "")
	gltWriteJudge(t, root, "glt-real", "import sys\nsys.exit(3)\n")

	rc, errb := gltRun(t, root, "glt-real")
	if rc != 3 {
		t.Fatalf("子件退 3 应原样透传，得 %d · stderr=%s", rc, errb)
	}
	row := gltLastRow(t, filepath.Join(root, "scripts", "gates", "judge-run-ledger.jsonl"))
	if row["gate"] != "glt-real" {
		t.Errorf("`gate` 要填门名：%v", row["gate"])
	}
	abs, _ := filepath.Abs(root)
	if row["root"] != abs {
		t.Errorf("`root` 要填本次仓根绝对路径（%s）：%v", abs, row["root"])
	}
	if row["mode"] != "real" {
		t.Errorf("未加 `ZERG_GATE_NEGCTL=1` ⇒ mode=real（✗ 猜）：%v", row["mode"])
	}
	if _, err := os.Stat(filepath.Join(state, "judge-run-ledger.negctl.jsonl")); !os.IsNotExist(err) {
		t.Errorf("real 行 ⇒ negctl 件不许增行：%v", err)
	}
}

// ② negctl：只落状态目录，真台账**不增行**（成对负控 · 与 ① 同一判据件/退码）。
func TestGateCheckLedgerRowNegctlStaysOutOfRepo(t *testing.T) {
	root := t.TempDir()
	state := t.TempDir()
	t.Setenv("ZERG_STATE_DIR", state)
	t.Setenv("ZERG_GATE_NEGCTL", "1")
	gltWriteJudge(t, root, "glt-neg", "import sys\nsys.exit(3)\n")

	rc, errb := gltRun(t, root, "glt-neg")
	if rc != 3 {
		t.Fatalf("负控档退码照样原样透传，得 %d · stderr=%s", rc, errb)
	}
	if _, err := os.Stat(filepath.Join(root, "scripts", "gates", "judge-run-ledger.jsonl")); !os.IsNotExist(err) {
		t.Errorf("negctl 行不许污染真台账：%v", err)
	}
	row := gltLastRow(t, filepath.Join(state, "judge-run-ledger.negctl.jsonl"))
	if row["mode"] != "negctl" || row["gate"] != "glt-neg" {
		t.Errorf("negctl 行三格不对：mode=%v gate=%v", row["mode"], row["gate"])
	}
	if rcV, ok := row["raw_rc"].(float64); !ok || rcV != 3 {
		t.Errorf("raw_rc 要装子件原样退码 3：%v", row["raw_rc"])
	}
}

// ③ 门名取不到 ⇒ `?`（✗ 编造）；旧行/新行读侧同判绿（新增键**不得**让 check-judge-ledger 红）。
func TestGateCheckLedgerGateUnknownAndReadTolerance(t *testing.T) {
	root := t.TempDir()
	t.Setenv("ZERG_GATE_NEGCTL", "")
	var errb bytes.Buffer
	gateCheckLedgerAppend(root, "", filepath.Join(root, "absent.py"), 0, "ok", true, false, "", &errb)
	row := gltLastRow(t, filepath.Join(root, "scripts", "gates", "judge-run-ledger.jsonl"))
	if row["gate"] != "?" {
		t.Fatalf("取不到门名 ⇒ `?`（✗ 编造）：%v", row["gate"])
	}

	legacy := `{"raw_rc": 0, "detail": "ok", "sha256": "aa", "head": "bb", "judge_resolved": true, "dry_run": false}`
	fresh := `{"gate": "g", "root": "/r", "mode": "negctl", "raw_rc": 1, "detail": "judge_rc", "sha256": "aa", "head": "bb", "judge_resolved": true, "dry_run": false}`
	led := filepath.Join(t.TempDir(), "judge-run-ledger.jsonl")
	if err := os.WriteFile(led, []byte(legacy+"\n"+fresh+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var out, e2 bytes.Buffer
	if rc := judgeLedgerGateMain(&out, &e2, []string{"--check", "--ledger", led}); rc != 0 {
		t.Fatalf("旧行(legacy)＋新行(多三键) 应同判绿 rc=0，得 %d · stderr=%s", rc, e2.String())
	}
}
