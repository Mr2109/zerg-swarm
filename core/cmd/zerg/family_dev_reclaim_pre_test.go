package main_test

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

// 补正门的两处形态缺口（2026-12-05 活面实测 · 缺口 GAP-20261205-08）· 两态（修前 RED）
//
// 活面：`zerg dev reclaim <件> --pre <件>=<改前整件> --yes` 补了一条审计，盘上内容逐字节不变，
// 但审计行 before = 空串 sha（before_bytes=0）—— 该件本来就有内容。后果：回退口径把该件当
// 「新建」⇒ 拒退（回到改前态 = 删件），而看管档里真前态就在 rollback-keep/。
// 修法（客观、不放宽任何闸）：无审计行时前态取数优先级 = `--pre`（显式交底）→ git HEAD → 空。

func TestReclaimPreWinsWhenNoAuditLine(t *testing.T) {
	repo, state, prop, target, _, diskSHA := reclaimSynth(t)
	// 件级账里只有别的件的行 ⇒ 本件走「无审计行」那一支
	other := map[string]string{"event": "edit", "file": "other.go",
		"after_sha256": strings.Repeat("ab", 32), "before_sha256": strings.Repeat("0", 64)}
	b, _ := json.Marshal(other)
	mustWrite(t, filepath.Join(state, "edit_audit.jsonl"), string(b)+"\n")

	preFile := filepath.Join(t.TempDir(), "pre.md")
	mustWrite(t, preFile, "package main\n\n// PRE-BY--pre\n")
	preSHA2 := reclaimSHA(t, preFile)

	rc, out, errb := reclaimRun(t, repo, prop, state, "dev", "reclaim", target,
		"--proposal", "DEV-9001", "--pre", target+"="+preFile,
		"--confirm="+hostnameOf(t), "--yes")
	if rc != 0 {
		t.Fatalf("补正应退 0，得到 %d · out=%s · err=%s", rc, out, errb)
	}
	last, ok := reclaimLastLine(t, state, target)
	if !ok {
		t.Fatalf("补正后没有该件的审计行")
	}
	if last["before_sha256"] != preSHA2 {
		t.Errorf("无审计行时前态必须取 --pre 的现读 sha %s（实得 %s ⇒ 把已有件记成新件）", preSHA2, last["before_sha256"])
	}
	if last["after_sha256"] != diskSHA {
		t.Errorf("盘上内容必须逐字节不变（after 应 = %s · 实得 %s）", diskSHA, last["after_sha256"])
	}
	if got := reclaimSHA(t, filepath.Join(repo, target)); got != diskSHA {
		t.Errorf("盘上件被改了：%s ≠ %s", got, diskSHA)
	}
}

// 负控①：无审计行且无 `--pre` ⇒ 空前态照旧（不许凭空造前态）。
func TestReclaimEmptyPreStillWhenNothingGiven(t *testing.T) {
	repo, state, prop, target, _, diskSHA := reclaimSynth(t)
	other := map[string]string{"event": "edit", "file": "other.go",
		"after_sha256": strings.Repeat("ab", 32), "before_sha256": strings.Repeat("0", 64)}
	b, _ := json.Marshal(other)
	mustWrite(t, filepath.Join(state, "edit_audit.jsonl"), string(b)+"\n")
	rc, _, errb := reclaimRun(t, repo, prop, state, "dev", "reclaim", target,
		"--proposal", "DEV-9001", "--confirm="+hostnameOf(t), "--yes")
	if rc != 0 {
		t.Fatalf("空前态那一支照旧应退 0（实得 %d · err=%s）", rc, errb)
	}
	h := sha256.Sum256([]byte(""))
	empty := hex.EncodeToString(h[:])
	last, ok := reclaimLastLine(t, state, target)
	if !ok {
		t.Fatalf("没有该件的审计行")
	}
	if last["before_sha256"] != empty {
		t.Errorf("无 --pre 时前态必须仍是空串 sha %s（实得 %s）", empty, last["before_sha256"])
	}
	if got := reclaimSHA(t, filepath.Join(repo, target)); got != diskSHA {
		t.Errorf("空前态那一支不许动盘上内容：%s ≠ %s", got, diskSHA)
	}
}

// 负控②：有审计行时 `--pre` 照旧只当交叉核对（不符 ⇒ 拒 2），不许被当成前态。
func TestReclaimPreStillCheckedAgainstAuditLine(t *testing.T) {
	repo, state, prop, target, preSHA, _ := reclaimSynth(t)
	preFile := filepath.Join(t.TempDir(), "pre.md")
	mustWrite(t, preFile, "package main\n\n// WRONG\n")
	rc, _, errb := reclaimRun(t, repo, prop, state, "dev", "reclaim", target,
		"--proposal", "DEV-9001", "--pre", target+"="+preFile,
		"--confirm="+hostnameOf(t), "--yes")
	if rc != 2 {
		t.Fatalf("有审计行时 --pre 不符必须拒 2（实得 %d · err=%s）", rc, errb)
	}
	if !strings.Contains(errb, "不符") {
		t.Errorf("要逐字点名「不符」：%q", errb)
	}
	_ = preSHA
}
