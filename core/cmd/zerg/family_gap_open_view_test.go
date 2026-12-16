// family_gap_open_view_test.go —— C0 **未闭投影**的机检（设计稿 `设计-缺口账视图分离-20261104.md` §4.1 C0）。
//
// 四组硬要求（派单「必带测试」）＋ 三枚加强：
//
//	① `TestGapOpenViewFreshMatchesFullRead`   投影新鲜 ⇒ 读数与全读**逐字**（人面 / `--json` 两路 · rc/stderr 全等）
//	② `TestGapOpenViewStaleFallsBack`         改一行主账 ⇒ 自动回全读 ＋ 告警（读数仍逐字 · rc 不变）
//	③ `TestGapOpenViewMissingFallsBack`       投影缺失 ⇒ 全读 ＋ 告警（rc 不变 · 且读面不落件）
//	④ `TestGapOpenViewLedgerUnreadableRC8`    主账不可读（不在盘 / 坏行 / 读不了）⇒ 8（投影顶不了这一档）
//	⑤ `TestGapOpenExportOpenIdempotent`       幂等：第二跑**零写盘**、盘上字节与 sha256 逐字不变
//	⑥ `TestGapOpenExportOpenDirtyRefuses`     脏账不落投影（rc=1）
//	⑦ `TestGapOpenViewTamperedFallsBack`      投影件被改（混进已闭行）⇒ 读面回落全读（不洗白）
//
// 落点：`package main_test` + `zerg.RunForTest`（与 `cli_gap_test.go` 同一层 · 跑现源码、全合成盘面）。
package main_test

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	gapOpenLedgerFile = "zerg-cli-gaps.jsonl"
	gapOpenViewFile   = "zerg-cli-gaps.open.jsonl"
	gapOpenViewKind   = "zerg-cli-gaps-open/v1"
	gapOpenViewEnv    = "ZERG_GAP_VIEW"
)

type gapOpenHdr struct {
	Kind        string   `json:"_view"`
	SourceSHA   string   `json:"source_sha256"`
	SourceRows  int      `json:"source_rows"`
	SourceBytes int64    `json:"source_bytes"`
	OpenRows    int      `json:"open_rows"`
	States      []string `json:"states"`
	ScanOK      bool     `json:"scan_ok"`
	GeneratedAt string   `json:"generated_at"`
}

// gapOpenRec —— 一条合法账行（闭集内的 state/impact/prio）。
func gapOpenRec(id, state string) map[string]any {
	return map[string]any{
		"id": id, "fp": "fp-" + id, "symptom": "夹具症状（C0 投影机检）", "handmade": "夹具",
		"impact": "命令面", "prio": "P1", "state": state,
		"want_family": "gap", "want_action": "ls", "repro_cmd": "zerg gap ls",
		"verify_cmd": "zerg gap ls --state 仍缺", "found_at": "2026-11-01T00:00:00+08:00",
		"unit": "core/cmd/zerg/family_gap.go",
	}
}

// gapOpenSetup —— 夹具：30 仍缺 ＋ 4 已立项（未闭 34）· 5 已解 ＋ 2 不做（已闭 7）= 41 行。
func gapOpenSetup(t *testing.T) (dir, ledger string) {
	t.Helper()
	dir, ledger, _ = gapEnv(t)
	t.Setenv(gapOpenViewEnv, "")
	t.Setenv("ZERG_GAP_LEDGER_BORROW", "")
	var recs []map[string]any
	for i := 1; i <= 30; i++ {
		recs = append(recs, gapOpenRec(fmt.Sprintf("GAP-20261104-%03d", i), "仍缺"))
	}
	for i := 31; i <= 34; i++ {
		recs = append(recs, gapOpenRec(fmt.Sprintf("GAP-20261104-%03d", i), "已立项"))
	}
	for i := 35; i <= 39; i++ {
		recs = append(recs, gapOpenRec(fmt.Sprintf("GAP-20261104-%03d", i), "已解"))
	}
	for i := 40; i <= 41; i++ {
		recs = append(recs, gapOpenRec(fmt.Sprintf("GAP-20261104-%03d", i), "不做"))
	}
	gapOpenWriteRecs(t, ledger, recs)
	return dir, ledger
}

func gapOpenWriteRecs(t *testing.T, p string, recs []map[string]any) {
	t.Helper()
	var b strings.Builder
	for _, r := range recs {
		line, err := json.Marshal(r)
		if err != nil {
			t.Fatalf("夹具行序列化失败：%v", err)
		}
		b.Write(line)
		b.WriteByte('\n')
	}
	if err := os.WriteFile(p, []byte(b.String()), 0o644); err != nil {
		t.Fatalf("写夹具真源失败：%v", err)
	}
}

func gapOpenReadLines(t *testing.T, p string) []map[string]any {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatalf("读夹具失败 %s：%v", p, err)
	}
	var out []map[string]any
	for _, ln := range strings.Split(string(b), "\n") {
		if strings.TrimSpace(ln) == "" {
			continue
		}
		var r map[string]any
		if err := json.Unmarshal([]byte(ln), &r); err != nil {
			t.Fatalf("夹具行解不开：%v", err)
		}
		out = append(out, r)
	}
	return out
}

// gapOpenProjRows —— 投影正文（跳过首行头行）。
func gapOpenProjRows(t *testing.T, p string) []map[string]any {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatalf("读投影失败 %s：%v", p, err)
	}
	var out []map[string]any
	for i, ln := range strings.Split(string(b), "\n") {
		if i == 0 || strings.TrimSpace(ln) == "" {
			continue
		}
		var r map[string]any
		if err := json.Unmarshal([]byte(ln), &r); err != nil {
			t.Fatalf("投影第 %d 行解不开：%v", i+1, err)
		}
		out = append(out, r)
	}
	return out
}

func gapOpenSHA(t *testing.T, p string) (string, int64) {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatalf("读不了 %s：%v", p, err)
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:]), int64(len(b))
}

// gapOpenFullRead —— 全读臂（总闸关）：这就是**改动前**那条路，对拍的真值。
func gapOpenFullRead(t *testing.T, argv []string) (int, string, string) {
	t.Helper()
	t.Setenv(gapOpenViewEnv, "off")
	defer t.Setenv(gapOpenViewEnv, "")
	return gapRun(t, argv...)
}

// ① 投影新鲜 ⇒ 与全读逐字相同（人面 + `--json` 两路）。
func TestGapOpenViewFreshMatchesFullRead(t *testing.T) {
	_, ledger := gapOpenSetup(t)
	argvHuman := []string{"gap", "ls", "--state", "仍缺"}
	argvJSON := []string{"gap", "ls", "--state", "仍缺", "--json", "id,state,prio,impact"}
	rcH0, outH0, errH0 := gapOpenFullRead(t, argvHuman)
	rcJ0, outJ0, errJ0 := gapOpenFullRead(t, argvJSON)
	if rcH0 != 0 || rcJ0 != 0 {
		t.Fatalf("全读臂应 rc=0：人面 %d · json %d · err=%q", rcH0, rcJ0, errH0)
	}

	rc, out, errb := gapRun(t, "gap", "export-open", "--yes")
	if rc != 0 {
		t.Fatalf("`gap export-open` 应 rc=0，得到 %d · out=%q err=%q", rc, out, errb)
	}
	proj := filepath.Join(os.Getenv("ZERG_STATE_DIR"), gapOpenViewFile)
	raw, err := os.ReadFile(proj)
	if err != nil {
		t.Fatalf("投影件没落盘：%v", err)
	}
	var hdr gapOpenHdr
	if err := json.Unmarshal([]byte(strings.SplitN(string(raw), "\n", 2)[0]), &hdr); err != nil {
		t.Fatalf("头行解不开：%v", err)
	}
	sha, nbytes := gapOpenSHA(t, ledger)
	if hdr.SourceSHA != sha || hdr.SourceRows != 41 || hdr.OpenRows != 34 || hdr.SourceBytes != nbytes {
		t.Fatalf("头行对不上：sha=%s/%s rows=%d open=%d bytes=%d/%d",
			hdr.SourceSHA, sha, hdr.SourceRows, hdr.OpenRows, hdr.SourceBytes, nbytes)
	}
	if !hdr.ScanOK || hdr.Kind != gapOpenViewKind || hdr.GeneratedAt == "" || len(hdr.States) != 4 {
		t.Fatalf("头行缺格：%+v", hdr)
	}
	if rows := gapOpenProjRows(t, proj); len(rows) != 34 {
		t.Fatalf("投影应 34 行未闭（30 仍缺 + 4 已立项），得到 %d", len(rows))
	}

	// 投影档（总闸开）
	t.Setenv(gapOpenViewEnv, "")
	rcH, outH, errH := gapRun(t, argvHuman...)
	rcJ, outJ, errJ := gapRun(t, argvJSON...)
	if rcH != rcH0 || outH != outH0 || errH != errH0 {
		t.Fatalf("① 人面两路不逐字：rc %d/%d · 字节 %d/%d\n--- 投影 ---\n%s\n--- 全读 ---\n%s\n--- err 差 ---\n%q\n%q",
			rcH, rcH0, len(outH), len(outH0), outH, outH0, errH, errH0)
	}
	if rcJ != rcJ0 || outJ != outJ0 || errJ != errJ0 {
		t.Fatalf("① --json 两路不逐字：rc %d/%d · 字节 %d/%d\n%s\n%s", rcJ, rcJ0, len(outJ), len(outJ0), outJ, outJ0)
	}
	if strings.Contains(errH, "未闭投影不用") {
		t.Fatalf("① 新鲜档不该告警：%q", errH)
	}
}

// ② 投影过期（主账改一行）⇒ 自动回全读 ＋ 告警，读数仍与全读逐字。
func TestGapOpenViewStaleFallsBack(t *testing.T) {
	_, ledger := gapOpenSetup(t)
	if rc, _, errb := gapRun(t, "gap", "export-open", "--yes"); rc != 0 {
		t.Fatalf("落投影应 rc=0：%d %q", rc, errb)
	}
	recs := gapOpenReadLines(t, ledger)
	recs = append(recs, gapOpenRec("GAP-20261104-099", "仍缺"))
	gapOpenWriteRecs(t, ledger, recs)
	argv := []string{"gap", "ls", "--state", "仍缺"}
	rc0, out0, _ := gapOpenFullRead(t, argv)
	if rc0 != 0 || !strings.Contains(out0, "GAP-20261104-099") {
		t.Fatalf("全读臂应看见新行：rc=%d %q", rc0, out0)
	}
	rc, out, errb := gapRun(t, argv...)
	if rc != rc0 || out != out0 {
		t.Fatalf("② 过期档读数与全读不一致：rc %d/%d · 字节 %d/%d\n%s\n%s", rc, rc0, len(out), len(out0), out, out0)
	}
	if !strings.Contains(errb, "未闭投影不用") || !strings.Contains(errb, "投影过期") {
		t.Fatalf("② 过期档没告警：%q", errb)
	}
}

// ③ 投影缺失 ⇒ 全读 ＋ 告警（rc 不变 · 读面不落件）。
func TestGapOpenViewMissingFallsBack(t *testing.T) {
	dir, _ := gapOpenSetup(t)
	argv := []string{"gap", "ls", "--state", "仍缺"}
	rc0, out0, _ := gapOpenFullRead(t, argv)
	proj := filepath.Join(dir, gapOpenViewFile)
	if _, err := os.Stat(proj); err == nil {
		t.Fatalf("夹具不该有投影件")
	}
	rc, out, errb := gapRun(t, argv...)
	if rc != rc0 || out != out0 {
		t.Fatalf("③ 缺投影读数与全读不一致：rc %d/%d · %d/%d 字节", rc, rc0, len(out), len(out0))
	}
	if !strings.Contains(errb, "未闭投影不用") || !strings.Contains(errb, "投影缺失") {
		t.Fatalf("③ 缺投影没告警：%q", errb)
	}
	if _, err := os.Stat(proj); err == nil {
		t.Fatalf("③ 读面不该落投影件（写口只有 `gap export-open`）")
	}
}

// ④ 主账不可读 ⇒ rc=8（投影再"像"新鲜也不许顶）。
func TestGapOpenViewLedgerUnreadableRC8(t *testing.T) {
	t.Run("账不在盘上", func(t *testing.T) {
		dir, _, _ := gapEnv(t)
		t.Setenv(gapOpenViewEnv, "")
		t.Setenv("ZERG_GAP_LEDGER_BORROW", "")
		rc, out, errb := gapRun(t, "gap", "ls", "--state", "仍缺")
		if rc != 8 {
			t.Fatalf("账不在 ⇒ 应 rc=8，得到 %d · out=%q", rc, out)
		}
		if out != "" {
			t.Fatalf("账不在 ⇒ stdout 应零字节，得到 %q", out)
		}
		if !strings.Contains(errb, "真源不在盘上") {
			t.Fatalf("账不在 ⇒ 判词不对：%q · dir=%s", errb, dir)
		}
	})
	t.Run("账坏行（投影仍在但已过期）", func(t *testing.T) {
		_, ledger := gapOpenSetup(t)
		if rc, _, errb := gapRun(t, "gap", "export-open", "--yes"); rc != 0 {
			t.Fatalf("落投影应 rc=0：%d %q", rc, errb)
		}
		f, err := os.OpenFile(ledger, os.O_APPEND|os.O_WRONLY, 0o644)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.WriteString("{\"id\":\"GAP-20261104-XXX\" 这不是 JSON\n"); err != nil {
			t.Fatal(err)
		}
		f.Close()
		rc, out, errb := gapRun(t, "gap", "ls", "--state", "仍缺")
		if rc != 8 {
			t.Fatalf("账坏行 ⇒ 应 rc=8（投影过期不许顶），得到 %d · out=%q", rc, out)
		}
		if !strings.Contains(errb, "不是 JSON") {
			t.Fatalf("账坏行 ⇒ 判词应点名坏行：%q", errb)
		}
	})
	t.Run("账读不了（权限）", func(t *testing.T) {
		_, ledger := gapOpenSetup(t)
		if os.Geteuid() == 0 {
			t.Skip("root 不受权限位约束")
		}
		if err := os.Chmod(ledger, 0o000); err != nil {
			t.Fatal(err)
		}
		defer func() { _ = os.Chmod(ledger, 0o644) }()
		rc, _, errb := gapRun(t, "gap", "ls", "--state", "仍缺")
		if rc != 8 {
			t.Fatalf("账读不了 ⇒ 应 rc=8，得到 %d · err=%q", rc, errb)
		}
	})
}

// ⑤ 幂等：第二跑零写盘（盘上字节 ＋ sha256 逐字不变 · rc=0 · 明说未重写）。
func TestGapOpenExportOpenIdempotent(t *testing.T) {
	dir, ledger := gapOpenSetup(t)
	if rc, out, errb := gapRun(t, "gap", "export-open", "--yes"); rc != 0 {
		t.Fatalf("首跑应 rc=0：%d %q %q", rc, out, errb)
	}
	proj := filepath.Join(dir, gapOpenViewFile)
	sha1, n1 := gapOpenSHA(t, proj)
	rc, out, errb := gapRun(t, "gap", "export-open", "--yes")
	if rc != 0 {
		t.Fatalf("二跑应 rc=0：%d %q", rc, errb)
	}
	sha2, n2 := gapOpenSHA(t, proj)
	if sha1 != sha2 || n1 != n2 {
		t.Fatalf("⑤ 幂等破了：sha %s/%s · 字节 %d/%d", sha1, sha2, n1, n2)
	}
	if !strings.Contains(out, "未重写") || !strings.Contains(out, "幂等命中") {
		t.Fatalf("⑤ 二跑应明说未重写：%q", out)
	}
	recs := gapOpenReadLines(t, ledger)
	recs[0]["symptom"] = "改一个字（让整件 sha 变）"
	gapOpenWriteRecs(t, ledger, recs)
	if rc, _, _ := gapRun(t, "gap", "export-open", "--yes"); rc != 0 {
		t.Fatalf("源变后重跑应 rc=0")
	}
	if sha3, _ := gapOpenSHA(t, proj); sha3 == sha2 {
		t.Fatalf("⑤ 源变了却没重写投影")
	}
}

// ⑥ 脏账不落投影（rc=1），`gap ls` 仍走原 fail-closed（rc=1 + 点名到行）。
func TestGapOpenExportOpenDirtyRefuses(t *testing.T) {
	dir, ledger := gapOpenSetup(t)
	recs := gapOpenReadLines(t, ledger)
	recs[0]["impact"] = "乱写的面"
	gapOpenWriteRecs(t, ledger, recs)
	proj := filepath.Join(dir, gapOpenViewFile)
	rc, out, errb := gapRun(t, "gap", "export-open", "--yes")
	if rc != 1 {
		t.Fatalf("⑥ 脏账应 rc=1，得到 %d · out=%q err=%q", rc, out, errb)
	}
	if _, err := os.Stat(proj); err == nil {
		t.Fatalf("⑥ 脏账不许落投影")
	}
	if !strings.Contains(errb, "账内越界") {
		t.Fatalf("⑥ 判词没点名越界：%q", errb)
	}
	if rc, _, errb := gapRun(t, "gap", "ls", "--state", "仍缺"); rc != 1 || !strings.Contains(errb, "账内越界") {
		t.Fatalf("⑥ 脏账 `gap ls` 应 rc=1 且点名：rc=%d err=%q", rc, errb)
	}
}

// ⑦ 投影件被改（正文混进已闭行）⇒ 读面回落全读（不洗白）。
func TestGapOpenViewTamperedFallsBack(t *testing.T) {
	dir, _ := gapOpenSetup(t)
	if rc, _, errb := gapRun(t, "gap", "export-open", "--yes"); rc != 0 {
		t.Fatalf("落投影应 rc=0：%d %q", rc, errb)
	}
	proj := filepath.Join(dir, gapOpenViewFile)
	b, err := os.ReadFile(proj)
	if err != nil {
		t.Fatal(err)
	}
	parts := strings.SplitN(string(b), "\n", 2)
	closedLine, _ := json.Marshal(gapOpenRec("GAP-20261104-035", "已解"))
	if err := os.WriteFile(proj, []byte(parts[0]+"\n"+string(closedLine)+"\n"+parts[1]), 0o644); err != nil {
		t.Fatal(err)
	}
	argv := []string{"gap", "ls", "--state", "仍缺"}
	rc0, out0, _ := gapOpenFullRead(t, argv)
	rc, out, errb := gapRun(t, argv...)
	if rc != rc0 || out != out0 {
		t.Fatalf("⑦ 被改的投影不许被用：rc %d/%d · %d/%d 字节", rc, rc0, len(out), len(out0))
	}
	if !strings.Contains(errb, "未闭投影不用") {
		t.Fatalf("⑦ 被改的投影没告警：%q", errb)
	}
}
