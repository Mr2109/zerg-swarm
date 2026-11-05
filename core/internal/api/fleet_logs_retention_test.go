package api

// fleet_logs_retention_test.go — 保留策略的五组判据（全部落临时库，✗ 不碰生产状态库）。
//
//	① 30 天外旧行被删（同轮保留 29 天内的行）
//	② ERROR/WARN 保 90 天（60 天仍在；91 天以上才删）
//	③ 保险丝：触发后删到目标；且「距今 < 7 天」的行一行不动
//	④ 空库 / 无到期行 ⇒ 零动作（不开事务、不报错）
//	⑤ 幂等：同一库连跑两次，第二次删 0 行、剩余集完全一致
//
// 另有 dry-run 预演判据（只数不删）—— 交付里的「应删多少行」就是这条路径算出来的。

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"
)

// retentionNow —— 固定钟，避免用例随真实时间漂移。
var retentionNow = time.Date(2026, 11, 4, 12, 0, 0, 0, time.UTC)

// retentionRow — 种一行（received_at 留空 ⇒ 有效时间退回 ts；要用收件钟的显式给）。
type retentionRow struct {
	ts         string
	level      string
	msg        string
	receivedAt string
}

// seedRetentionRows —— 直插库（绕开上报面，专测保留本身）。
func seedRetentionRows(t *testing.T, st *FleetLogStore, rows []retentionRow) {
	t.Helper()
	tx, err := st.db.Begin()
	if err != nil {
		t.Fatalf("种数据：开事务失败: %v", err)
	}
	stmt, err := tx.Prepare(`INSERT INTO logs(ts, machine, level, component, model, request_id, message, event_id, received_at)
		VALUES(?,?,?,?,?,?,?,?,?)`)
	if err != nil {
		tx.Rollback()
		t.Fatalf("种数据：预编失败: %v", err)
	}
	defer stmt.Close()
	for _, r := range rows {
		var ra any
		if r.receivedAt != "" {
			ra = r.receivedAt
		}
		if _, err := stmt.Exec(r.ts, "node-ret", r.level, "retention-test", "", "", r.msg, nil, ra); err != nil {
			tx.Rollback()
			t.Fatalf("种数据：插入失败: %v", err)
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatalf("种数据：提交失败: %v", err)
	}
}

// retentionSurvivors —— 现有行的 `level|ts` 集合（排序由 SQL 保证）。
func retentionSurvivors(t *testing.T, st *FleetLogStore) []string {
	t.Helper()
	rows, err := st.db.Query(`SELECT level || '|' || ts FROM logs ORDER BY id ASC`)
	if err != nil {
		t.Fatalf("读剩余行失败: %v", err)
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			t.Fatalf("扫描剩余行失败: %v", err)
		}
		out = append(out, s)
	}
	return out
}

func retentionLiveBytes(t *testing.T, st *FleetLogStore) int64 {
	t.Helper()
	conn, err := st.db.Conn(context.Background())
	if err != nil {
		t.Fatalf("取连接失败: %v", err)
	}
	defer conn.Close()
	b, err := fleetLogsLiveBytes(context.Background(), conn)
	if err != nil {
		t.Fatalf("读活数据字节失败: %v", err)
	}
	return b
}

func mustRunRetention(t *testing.T, st *FleetLogStore, pol FleetLogsRetentionPolicy) FleetLogsRetentionStats {
	t.Helper()
	got, err := st.RunRetention(context.Background(), retentionNow, pol)
	if err != nil {
		t.Fatalf("保留运行失败: %v", err)
	}
	return got
}

// ── ① 30 天外旧行被删 ────────────────────────────────────────────────────────────
func TestFleetLogsRetention_DeletesExpiredRows(t *testing.T) {
	st := newFleetLogsTestStore(t)
	old := func(d int) string { return retentionNow.AddDate(0, 0, -d).Format(time.RFC3339) }
	seedRetentionRows(t, st, []retentionRow{
		{ts: old(40), level: "INFO", msg: "40天前-应删"},
		{ts: old(31), level: "INFO", msg: "31天前-应删"},
		{ts: old(29), level: "INFO", msg: "29天前-应留"},
		{ts: old(3), level: "INFO", msg: "3天前-应留"},
		{ts: "T", level: "INFO", msg: "坏时间串-永不删"},
	})

	got := mustRunRetention(t, st, DefaultFleetLogsRetentionPolicy())
	if got.DeletedRows != 2 {
		t.Fatalf("应删 2 行（40/31 天前），得 %d（stats=%+v）", got.DeletedRows, got)
	}
	if got.TimeRowsDeleted != 2 || got.FuseRowsDeleted != 0 {
		t.Fatalf("删除应全部记在时间轴：time=%d fuse=%d", got.TimeRowsDeleted, got.FuseRowsDeleted)
	}
	want := []string{
		"INFO|" + old(29),
		"INFO|" + old(3),
		"INFO|T", // 坏时间串保守留存
	}
	gotSurvivors := retentionSurvivors(t, st)
	if strings.Join(gotSurvivors, ",") != strings.Join(want, ",") {
		t.Fatalf("剩余行不符：\n  期望 %v\n  实得 %v", want, gotSurvivors)
	}
}

// ── ② ERROR/WARN 保 90 天 ───────────────────────────────────────────────────────
func TestFleetLogsRetention_ErrorKept90Days(t *testing.T) {
	st := newFleetLogsTestStore(t)
	old := func(d int) string { return retentionNow.AddDate(0, 0, -d).Format(time.RFC3339) }
	seedRetentionRows(t, st, []retentionRow{
		{ts: old(60), level: "ERROR", msg: "ERROR-60天-必留"},
		{ts: old(60), level: "WARN", msg: "WARN-60天-必留"},
		{ts: old(89), level: "ERROR", msg: "ERROR-89天-必留"},
		{ts: old(60), level: "INFO", msg: "INFO-60天-应删"},
		{ts: old(91), level: "ERROR", msg: "ERROR-91天-应删"},
		{ts: old(10), level: "ERROR", msg: "ERROR-10天-必留"},
	})

	got := mustRunRetention(t, st, DefaultFleetLogsRetentionPolicy())
	if got.DeletedRows != 2 {
		t.Fatalf("应删 2 行（INFO-60d、ERROR-91d），得 %d", got.DeletedRows)
	}
	want := []string{
		"ERROR|" + old(60),
		"WARN|" + old(60),
		"ERROR|" + old(89),
		"ERROR|" + old(10),
	}
	if s := retentionSurvivors(t, st); strings.Join(s, ",") != strings.Join(want, ",") {
		t.Fatalf("90 天档不符：\n  期望 %v\n  实得 %v", want, s)
	}
}

// ── ③ 保险丝：删到目标 + 保底 7 天 ──────────────────────────────────────────────
func TestFleetLogsRetention_FuseDeletesToTarget(t *testing.T) {
	st := newFleetLogsTestStore(t)
	old := func(d int) string { return retentionNow.AddDate(0, 0, -d).Format(time.RFC3339) }

	// 2000 行 × 800 字节、都在 10 天前 ⇒ 时间轴（30 天）不碰；保险丝（7 天保底）可删。
	pad := strings.Repeat("x", 800)
	rows := make([]retentionRow, 0, 2020)
	for i := 0; i < 2000; i++ {
		rows = append(rows, retentionRow{ts: old(10), level: "INFO", msg: fmt.Sprintf("%04d-%s", i, pad)})
	}
	for i := 0; i < 20; i++ {
		rows = append(rows, retentionRow{ts: old(3), level: "INFO", msg: fmt.Sprintf("young-%02d-%s", i, pad)})
	}
	seedRetentionRows(t, st, rows)

	liveBefore := retentionLiveBytes(t, st)
	pol := DefaultFleetLogsRetentionPolicy()
	pol.FuseHighBytes = liveBefore - 1          // 必然触发
	pol.FuseTargetBytes = liveBefore - 100*4096 // 要腾出约 100 页
	pol.BatchSize = 100                         // 小批，便于在目标附近停手
	got := mustRunRetention(t, st, pol)

	if !got.FuseTriggered {
		t.Fatalf("保险丝应触发（活数据 %d B > 触发线 %d B）", liveBefore, pol.FuseHighBytes)
	}
	if got.TimeRowsDeleted != 0 {
		t.Fatalf("10 天前的行不该被时间轴删（应 0，得 %d）", got.TimeRowsDeleted)
	}
	if got.FuseRowsDeleted == 0 {
		t.Fatalf("保险丝一行没删")
	}
	if got.FuseRowsDeleted >= 2000 {
		t.Fatalf("保险丝把旧行删光了（%d 行）—— 应在目标处停手", got.FuseRowsDeleted)
	}
	if got.LiveBytesAfter > pol.FuseTargetBytes {
		t.Fatalf("活数据未降到目标：after=%d target=%d", got.LiveBytesAfter, pol.FuseTargetBytes)
	}
	if got.LiveBytesAfter >= got.LiveBytesBefore {
		t.Fatalf("活数据没降：before=%d after=%d", got.LiveBytesBefore, got.LiveBytesAfter)
	}

	// 保底：3 天前的行一行不动。
	var young int
	if err := st.db.QueryRow(`SELECT COUNT(*) FROM logs WHERE ts = ?`, old(3)).Scan(&young); err != nil {
		t.Fatal(err)
	}
	if young != 20 {
		t.Fatalf("保底 7 天被破：3 天前的行应 20 条，得 %d", young)
	}
}

// ③b 保险丝保底：目标设 0（要求删到底）也不得动 7 天内的行。
func TestFleetLogsRetention_FuseKeeps7DayFloor(t *testing.T) {
	st := newFleetLogsTestStore(t)
	old := func(d int) string { return retentionNow.AddDate(0, 0, -d).Format(time.RFC3339) }
	rows := []retentionRow{}
	for i := 0; i < 50; i++ {
		rows = append(rows, retentionRow{ts: old(10), level: "INFO", msg: fmt.Sprintf("old-%02d", i)})
	}
	for i := 0; i < 10; i++ {
		rows = append(rows, retentionRow{ts: old(3), level: "INFO", msg: fmt.Sprintf("young-%02d", i)})
		rows = append(rows, retentionRow{ts: old(6), level: "ERROR", msg: fmt.Sprintf("young-err-%02d", i)})
	}
	seedRetentionRows(t, st, rows)

	liveBefore := retentionLiveBytes(t, st)
	pol := DefaultFleetLogsRetentionPolicy()
	pol.FuseHighBytes = liveBefore - 1
	pol.FuseTargetBytes = 0
	pol.BatchSize = 7
	got := mustRunRetention(t, st, pol)

	if !got.FuseTriggered || got.FuseRowsDeleted != 50 {
		t.Fatalf("应触发保险丝并删掉 50 条 10 天前的行：triggered=%v deleted=%d", got.FuseTriggered, got.FuseRowsDeleted)
	}
	var kept int
	if err := st.db.QueryRow(`SELECT COUNT(*) FROM logs WHERE ts IN (?, ?)`, old(3), old(6)).Scan(&kept); err != nil {
		t.Fatal(err)
	}
	if kept != 20 {
		t.Fatalf("保底 7 天被破：应留 20 条（含 6 天前的 ERROR），得 %d", kept)
	}
}

// ── ④ 空库 / 无到期行 ⇒ 零动作 ──────────────────────────────────────────────────
func TestFleetLogsRetention_EmptyAndNothingExpired(t *testing.T) {
	t.Run("空库", func(t *testing.T) {
		st := newFleetLogsTestStore(t)
		got := mustRunRetention(t, st, DefaultFleetLogsRetentionPolicy())
		if got.DeletedRows != 0 || got.Batches != 0 || got.Watermark != 0 {
			t.Fatalf("空库应零动作：%+v", got)
		}
		if got.LiveBytesAfter != got.LiveBytesBefore {
			t.Fatalf("空库活数据不该变：%d→%d", got.LiveBytesBefore, got.LiveBytesAfter)
		}
	})

	t.Run("全是新行", func(t *testing.T) {
		st := newFleetLogsTestStore(t)
		seedRetentionRows(t, st, []retentionRow{
			{ts: retentionNow.AddDate(0, 0, -1).Format(time.RFC3339), level: "INFO", msg: "1天"},
			{ts: retentionNow.AddDate(0, 0, -20).Format(time.RFC3339), level: "ERROR", msg: "20天"},
		})
		before := retentionSurvivors(t, st)
		got := mustRunRetention(t, st, DefaultFleetLogsRetentionPolicy())
		if got.DeletedRows != 0 || got.Batches != 0 {
			t.Fatalf("无到期行应零动作：%+v", got)
		}
		if after := retentionSurvivors(t, st); strings.Join(after, ",") != strings.Join(before, ",") {
			t.Fatalf("无到期行却动了数据：%v → %v", before, after)
		}
	})
}

// ── ⑤ 幂等：连跑两次，第二次 0 行、结果集一致 ───────────────────────────────────
func TestFleetLogsRetention_Idempotent(t *testing.T) {
	st := newFleetLogsTestStore(t)
	old := func(d int) string { return retentionNow.AddDate(0, 0, -d).Format(time.RFC3339) }
	rows := []retentionRow{
		{ts: old(45), level: "INFO", msg: "a"},
		{ts: old(35), level: "WARN", msg: "b"},
		{ts: old(95), level: "ERROR", msg: "c"},
		{ts: old(12), level: "INFO", msg: "d"},
		{ts: old(70), level: "ERROR", msg: "e"},
	}
	seedRetentionRows(t, st, rows)

	first := mustRunRetention(t, st, DefaultFleetLogsRetentionPolicy())
	if first.DeletedRows != 2 {
		t.Fatalf("第一轮应删 2 行（INFO-45d、ERROR-95d），得 %d", first.DeletedRows)
	}
	snap := retentionSurvivors(t, st)

	second := mustRunRetention(t, st, DefaultFleetLogsRetentionPolicy())
	if second.DeletedRows != 0 || second.Batches != 0 {
		t.Fatalf("第二轮应零动作（幂等）：%+v", second)
	}
	if after := retentionSurvivors(t, st); strings.Join(after, ",") != strings.Join(snap, ",") {
		t.Fatalf("第二轮改了结果集：\n  第一轮后 %v\n  第二轮后 %v", snap, after)
	}
}

// ── 附：dry-run 只数不删（交付预演数字走这条路径） ──────────────────────────────
func TestFleetLogsRetention_DryRunCountsOnly(t *testing.T) {
	st := newFleetLogsTestStore(t)
	old := func(d int) string { return retentionNow.AddDate(0, 0, -d).Format(time.RFC3339) }
	seedRetentionRows(t, st, []retentionRow{
		{ts: old(40), level: "INFO", msg: "应删1"},
		{ts: old(33), level: "INFO", msg: "应删2"},
		{ts: old(80), level: "ERROR", msg: "应留"},
		{ts: old(2), level: "INFO", msg: "应留"},
	})
	before := retentionSurvivors(t, st)

	got, err := st.PlanRetention(context.Background(), retentionNow, DefaultFleetLogsRetentionPolicy())
	if err != nil {
		t.Fatalf("预演失败: %v", err)
	}
	if !got.DryRun {
		t.Fatalf("预演应标 DryRun")
	}
	if got.ExpiredRows != 2 {
		t.Fatalf("预演应报 2 行到期，得 %d", got.ExpiredRows)
	}
	if got.DeletedRows != 0 {
		t.Fatalf("预演不得删行，得 %d", got.DeletedRows)
	}
	if after := retentionSurvivors(t, st); strings.Join(after, ",") != strings.Join(before, ",") {
		t.Fatalf("预演动了数据：%v → %v", before, after)
	}
}

// ── 附：收件钟优先于节点钟（received_at 决定「这条算哪天」） ─────────────────────
func TestFleetLogsRetention_UsesReceivedAtFirst(t *testing.T) {
	st := newFleetLogsTestStore(t)
	// 节点钟说 60 天前，但主控 2 天前才收到 ⇒ 按 received_at 算「新」，不删。
	seedRetentionRows(t, st, []retentionRow{
		{ts: retentionNow.AddDate(0, 0, -60).Format(time.RFC3339), receivedAt: retentionNow.AddDate(0, 0, -2).Format(time.RFC3339), level: "INFO", msg: "迟到上报"},
		// 节点钟说 2 天前，主控 60 天前收到（时钟倒退）⇒ 按 received_at 算「旧」，删。
		{ts: retentionNow.AddDate(0, 0, -2).Format(time.RFC3339), receivedAt: retentionNow.AddDate(0, 0, -60).Format(time.RFC3339), level: "INFO", msg: "时钟倒退"},
	})
	got := mustRunRetention(t, st, DefaultFleetLogsRetentionPolicy())
	if got.DeletedRows != 1 {
		t.Fatalf("应按 received_at 删 1 行，得 %d", got.DeletedRows)
	}
	// 剩下的是「节点钟 60 天前、主控 2 天前才收到」那条（ts 才是 60 天前的值）。
	want := "INFO|" + retentionNow.AddDate(0, 0, -60).Format(time.RFC3339)
	if s := retentionSurvivors(t, st); len(s) != 1 || s[0] != want {
		t.Fatalf("应只剩「迟到上报」那一行（%s），得 %v", want, s)
	}
}

// 防呆：策略参数不自洽必须报错而不是静默照跑。
func TestFleetLogsRetention_RejectsBadPolicy(t *testing.T) {
	st := newFleetLogsTestStore(t)
	pol := DefaultFleetLogsRetentionPolicy()
	pol.FuseTargetBytes = pol.FuseHighBytes + 1
	if _, err := st.RunRetention(context.Background(), retentionNow, pol); err == nil {
		t.Fatalf("目标 > 触发线竟未报错")
	}
	pol = DefaultFleetLogsRetentionPolicy()
	pol.ErrorRetentionDays = pol.RetentionDays - 1
	if _, err := st.RunRetention(context.Background(), retentionNow, pol); err == nil {
		t.Fatalf("ERROR 保留期短于普通期竟未报错")
	}
}

// ── 附：环境闸（缺省真删 · DRY_RUN=1 只观察 · =off 全不动） ─────────────────────
//
// 这三条钉的是**档位默认值**：缺口 GAP-20261102-02 的验收面 =「不设任何环境变量时，
// 到期行真的被删」（缺省干跑 ⇒ 库仍只涨 ⇒ 修了等于没修）；`ZERG_FLEET_LOGS_RETENTION_DRY_RUN=1`
// 是显式 opt-in 的观察档（一行不删）；`ZERG_FLEET_LOGS_RETENTION=off` 连预演都不跑。
// 三态都走 runFleetLogsRetentionOnce —— 生产循环用的就是这一个入口（✗ 不为判据另建一条测试专用路）。

// seedRetentionGateRows —— 三态共用的一撮行：2 行 30 天外（该删）+ 1 行 2 天前（该留）。
func seedRetentionGateRows(t *testing.T, st *FleetLogStore) (before []string) {
	t.Helper()
	old := func(d int) string { return retentionNow.AddDate(0, 0, -d).Format(time.RFC3339) }
	seedRetentionRows(t, st, []retentionRow{
		{ts: old(40), level: "INFO", msg: "40天前-应删"},
		{ts: old(33), level: "INFO", msg: "33天前-应删"},
		{ts: old(2), level: "INFO", msg: "2天前-应留"},
	})
	return retentionSurvivors(t, st)
}

// countRetentionRows —— 库行数（干跑判据要「行数不变」，不只看集合）。
func countRetentionRows(t *testing.T, st *FleetLogStore) int {
	t.Helper()
	var n int
	if err := st.db.QueryRow(`SELECT COUNT(*) FROM logs`).Scan(&n); err != nil {
		t.Fatalf("数库行数失败: %v", err)
	}
	return n
}

// ① 不设任何环境变量 ⇒ 真删：缺省就把 2 行到期行删掉（**GAP-20261102-02 的验收面**）。
func TestFleetLogsRetention_EnvDefaultDeletesForReal(t *testing.T) {
	t.Setenv("ZERG_FLEET_LOGS_RETENTION", "")
	t.Setenv("ZERG_FLEET_LOGS_RETENTION_DRY_RUN", "")
	t.Setenv("ZERG_FLEET_LOGS_RETENTION_DAYS", "")
	t.Setenv("ZERG_FLEET_LOGS_RETENTION_ERROR_DAYS", "")

	if sw := fleetLogsRetentionSwitchFromEnv(); !sw.Enabled || sw.DryRun {
		t.Fatalf("缺省应为「开着 + 真删」，得 enabled=%v dry_run=%v", sw.Enabled, sw.DryRun)
	}
	if pol := fleetLogsRetentionPolicyFromEnv(); pol.DryRun {
		t.Fatalf("缺省策略应 DryRun=false（缺省干跑 ⇒ 库只涨，缺口未修）")
	}

	st := newFleetLogsTestStore(t)
	seedRetentionGateRows(t, st)

	got, ran, err := runFleetLogsRetentionOnce(context.Background(), st, retentionNow)
	if err != nil {
		t.Fatalf("缺省真删失败: %v", err)
	}
	if !ran {
		t.Fatalf("缺省档应照跑，ran=false")
	}
	if got.DryRun {
		t.Fatalf("缺省档不得标 DryRun")
	}
	if got.DeletedRows != 2 {
		t.Fatalf("缺省档应删 2 行到期行，得 %d", got.DeletedRows)
	}
	if n := countRetentionRows(t, st); n != 1 {
		t.Fatalf("删后应剩 1 行，得 %d", n)
	}
	want := "INFO|" + retentionNow.AddDate(0, 0, -2).Format(time.RFC3339)
	if after := retentionSurvivors(t, st); len(after) != 1 || after[0] != want {
		t.Fatalf("剩下的应是 2 天前那行 %q，得 %v", want, after)
	}
}

// ①-b 显式 DRY_RUN=1 ⇒ 只观察：报「本应删 2 行」，一串都不删（负控：opt-in 观察档不许真删）。
func TestFleetLogsRetention_EnvDryRunOptInCountsOnly(t *testing.T) {
	t.Setenv("ZERG_FLEET_LOGS_RETENTION", "")
	t.Setenv("ZERG_FLEET_LOGS_RETENTION_DRY_RUN", "1")
	t.Setenv("ZERG_FLEET_LOGS_RETENTION_DAYS", "")
	t.Setenv("ZERG_FLEET_LOGS_RETENTION_ERROR_DAYS", "")

	if sw := fleetLogsRetentionSwitchFromEnv(); !sw.Enabled || !sw.DryRun {
		t.Fatalf("DRY_RUN=1 应为「开着 + 只观察」，得 enabled=%v dry_run=%v", sw.Enabled, sw.DryRun)
	}

	st := newFleetLogsTestStore(t)
	before := seedRetentionGateRows(t, st)

	got, ran, err := runFleetLogsRetentionOnce(context.Background(), st, retentionNow)
	if err != nil {
		t.Fatalf("观察档失败: %v", err)
	}
	if !ran || !got.DryRun {
		t.Fatalf("观察档应照跑且标 DryRun，得 ran=%v dry_run=%v", ran, got.DryRun)
	}
	if got.ExpiredRows != 2 {
		t.Fatalf("观察档应报 2 行到期，得 %d", got.ExpiredRows)
	}
	if got.DeletedRows != 0 || got.Batches != 0 {
		t.Fatalf("观察档不得删行/开事务，得 deleted=%d batches=%d", got.DeletedRows, got.Batches)
	}
	if n := countRetentionRows(t, st); n != 3 {
		t.Fatalf("观察档后库行数应仍为 3，得 %d", n)
	}
	if after := retentionSurvivors(t, st); strings.Join(after, ",") != strings.Join(before, ",") {
		t.Fatalf("观察档动了数据：%v → %v", before, after)
	}
}

// ② 显式 ZERG_FLEET_LOGS_RETENTION=on ⇒ 真删（显式写法与缺省同义，同一撮行、同一入口）。
func TestFleetLogsRetention_EnvOnDeletesForReal(t *testing.T) {
	t.Setenv("ZERG_FLEET_LOGS_RETENTION", "on")
	t.Setenv("ZERG_FLEET_LOGS_RETENTION_DRY_RUN", "")
	t.Setenv("ZERG_FLEET_LOGS_RETENTION_DAYS", "")
	t.Setenv("ZERG_FLEET_LOGS_RETENTION_ERROR_DAYS", "")

	if sw := fleetLogsRetentionSwitchFromEnv(); !sw.Enabled || sw.DryRun {
		t.Fatalf("=on 应为「开着 + 真删」，得 enabled=%v dry_run=%v", sw.Enabled, sw.DryRun)
	}

	st := newFleetLogsTestStore(t)
	seedRetentionGateRows(t, st)

	got, ran, err := runFleetLogsRetentionOnce(context.Background(), st, retentionNow)
	if err != nil {
		t.Fatalf("真删失败: %v", err)
	}
	if !ran {
		t.Fatalf("=on 应照跑，ran=false")
	}
	if got.DryRun {
		t.Fatalf("=on 不得标 DryRun")
	}
	if got.DeletedRows != 2 {
		t.Fatalf("应删 2 行，得 %d", got.DeletedRows)
	}
	if n := countRetentionRows(t, st); n != 1 {
		t.Fatalf("删后应剩 1 行，得 %d", n)
	}
	want := "INFO|" + retentionNow.AddDate(0, 0, -2).Format(time.RFC3339)
	if after := retentionSurvivors(t, st); len(after) != 1 || after[0] != want {
		t.Fatalf("剩下的应是 2 天前那行 %q，得 %v", want, after)
	}
}

// ③ 显式 ZERG_FLEET_LOGS_RETENTION=off ⇒ 完全不动（连预演都不跑，一行没数、一行没删）。
func TestFleetLogsRetention_EnvOffDoesNothing(t *testing.T) {
	t.Setenv("ZERG_FLEET_LOGS_RETENTION", "off")
	t.Setenv("ZERG_FLEET_LOGS_RETENTION_DRY_RUN", "0") // off 压倒一切：不许被 =0 打开

	if sw := fleetLogsRetentionSwitchFromEnv(); sw.Enabled {
		t.Fatalf("=off 应整只关掉（enabled=false），得 enabled=%v dry_run=%v", sw.Enabled, sw.DryRun)
	}

	st := newFleetLogsTestStore(t)
	before := seedRetentionGateRows(t, st)

	got, ran, err := runFleetLogsRetentionOnce(context.Background(), st, retentionNow)
	if err != nil {
		t.Fatalf("=off 不得报错: %v", err)
	}
	if ran {
		t.Fatalf("=off 应连预演都不跑，ran=true")
	}
	if got.ExpiredRows != 0 || got.DeletedRows != 0 || got.Batches != 0 {
		t.Fatalf("=off 应零动作，得 expired=%d deleted=%d batches=%d", got.ExpiredRows, got.DeletedRows, got.Batches)
	}
	if n := countRetentionRows(t, st); n != 3 {
		t.Fatalf("=off 后行数应仍为 3，得 %d", n)
	}
	if after := retentionSurvivors(t, st); strings.Join(after, ",") != strings.Join(before, ",") {
		t.Fatalf("=off 动了数据：%v → %v", before, after)
	}
}

// ④ 开关矩阵（含等价写法、大小写空白、冲突裁决）—— 判据件只认 switch 这一个真源。
func TestFleetLogsRetention_EnvSwitchTable(t *testing.T) {
	cases := []struct {
		name        string
		on, dry     string
		wantEnabled bool
		wantDryRun  bool
	}{
		{"两枚都不设 ⇒ 缺省真删", "", "", true, false},
		{"=on 真删（显式同义）", "on", "", true, false},
		{"DRY_RUN=0 真删（等价写法）", "", "0", true, false},
		{"DRY_RUN=false 真删", "", "false", true, false},
		{"DRY_RUN=1 只观察", "", "1", true, true},
		{"DRY_RUN=true 只观察", "", "true", true, true},
		{"=off 整只关掉", "off", "", false, true},
		{"=off 压过 DRY_RUN=0", "off", "0", false, true},
		{"DRY_RUN=1 压过 =on（宁可少删）", "on", "1", true, true},
		{"大小写与空白都认", " ON ", "", true, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Setenv("ZERG_FLEET_LOGS_RETENTION", c.on)
			t.Setenv("ZERG_FLEET_LOGS_RETENTION_DRY_RUN", c.dry)
			sw := fleetLogsRetentionSwitchFromEnv()
			if sw.Enabled != c.wantEnabled || sw.DryRun != c.wantDryRun {
				t.Fatalf("on=%q dry=%q ⇒ enabled=%v dry_run=%v，期望 enabled=%v dry_run=%v",
					c.on, c.dry, sw.Enabled, sw.DryRun, c.wantEnabled, c.wantDryRun)
			}
			if pol := fleetLogsRetentionPolicyFromEnv(); pol.DryRun != c.wantDryRun {
				t.Fatalf("on=%q dry=%q ⇒ 策略 DryRun=%v，期望 %v", c.on, c.dry, pol.DryRun, c.wantDryRun)
			}
		})
	}
}

// ⑤ 保留天数可配（缺省 30/90）：合法值生效（真按新天数删）、非法值退回缺省、
// ERROR 期小于普通期 ⇒ 抬到普通期（✗ 不让手误把 ERROR 提前删掉）。
func TestFleetLogsRetention_EnvDaysOverride(t *testing.T) {
	t.Run("DAYS=7 真按 7 天删（10 天前的 INFO 删、3 天前的留）", func(t *testing.T) {
		t.Setenv("ZERG_FLEET_LOGS_RETENTION", "")
		t.Setenv("ZERG_FLEET_LOGS_RETENTION_DRY_RUN", "")
		t.Setenv("ZERG_FLEET_LOGS_RETENTION_DAYS", "7")
		t.Setenv("ZERG_FLEET_LOGS_RETENTION_ERROR_DAYS", "")

		if got := fleetLogsRetentionPolicyFromEnv().RetentionDays; got != 7 {
			t.Fatalf("RetentionDays 应为 7，得 %d", got)
		}
		st := newFleetLogsTestStore(t)
		old := func(d int) string { return retentionNow.AddDate(0, 0, -d).Format(time.RFC3339) }
		seedRetentionRows(t, st, []retentionRow{
			{ts: old(10), level: "INFO", msg: "超 7 天-应删"},
			{ts: old(3), level: "INFO", msg: "3 天-应留"},
			{ts: old(20), level: "ERROR", msg: "ERROR 未超 90 天-应留"},
		})
		got, ran, err := runFleetLogsRetentionOnce(context.Background(), st, retentionNow)
		if err != nil || !ran {
			t.Fatalf("跑失败: ran=%v err=%v", ran, err)
		}
		if got.DeletedRows != 1 {
			t.Fatalf("应只删 1 行（10 天前 INFO），得 %d", got.DeletedRows)
		}
		if n := countRetentionRows(t, st); n != 2 {
			t.Fatalf("应剩 2 行，得 %d", n)
		}
	})

	t.Run("非法值退回缺省（✗ 不静默变 0 天全删）", func(t *testing.T) {
		for _, bad := range []string{"abc", "0", "-3", " "} {
			t.Setenv("ZERG_FLEET_LOGS_RETENTION_DAYS", bad)
			t.Setenv("ZERG_FLEET_LOGS_RETENTION_ERROR_DAYS", "")
			if got := fleetLogsRetentionPolicyFromEnv().RetentionDays; got != fleetLogsRetentionDays {
				t.Fatalf("DAYS=%q ⇒ RetentionDays=%d，应退回缺省 %d", bad, got, fleetLogsRetentionDays)
			}
		}
	})

	t.Run("ERROR 期 < 普通期 ⇒ 抬到普通期", func(t *testing.T) {
		t.Setenv("ZERG_FLEET_LOGS_RETENTION_DAYS", "60")
		t.Setenv("ZERG_FLEET_LOGS_RETENTION_ERROR_DAYS", "10")
		pol := fleetLogsRetentionPolicyFromEnv()
		if pol.ErrorRetentionDays != 60 {
			t.Fatalf("ERROR 期应抬到 60，得 %d", pol.ErrorRetentionDays)
		}
		if err := pol.validate(); err != nil {
			t.Fatalf("抬升后策略应自洽，得 %v", err)
		}
	})
}
