package agent

// skill_usage_test.go — 技能使用台账（T8）用例。
//
// 钉死三条契约（各自可变异自证）：
//   ① **并发不丢计数**：20 协程（外加 8 个真子进程）各记一次/多次 use ⇒ 总数**恰好**等于调用次数。
//      变异：把 withSkillUsageLock 的 flock 或进程内互斥去掉 ⇒ 计数变少（tool_uses.go 2026-09-06 的实况）。
//   ② **冷热排序**：List 按 last_activity_at 倒序，从未活动（零值）排最后。
//      变异：按 use_count 或按 map 遍历顺序返回 ⇒ 必红。
//   ③ **pinned 不老化**：40 天没动的技能该 stale/archived，但 pinned 的那条必须仍是 active；
//      同理有效状态（EffectiveState/List）也不许把它算成 stale。
//      变异：ApplySkillAgingAt 里去掉 u.Pinned 判断 ⇒ 必红。
//
// 隔离纪律：ZERG_STATE_DIR 一律指 t.TempDir()，不碰真机 ~/.zerg/state 与真技能目录。

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"sync"
	"testing"
	"time"
)

func skillUsageTestSetup(t *testing.T) {
	t.Helper()
	t.Setenv("ZERG_STATE_DIR", t.TempDir())
	if got, want := SkillUsagePath(), filepath.Join(os.Getenv("ZERG_STATE_DIR"), "skills-usage.json"); got != want {
		t.Fatalf("台账路径应落在状态目录：期望 %s，实得 %s", want, got)
	}
	// 前置：一开始没有台账 ⇒ Load 给空账且不报错（不许把「没有」当「坏了」）
	l, err := LoadSkillUsage()
	if err != nil {
		t.Fatalf("首启 Load 不该报错：%v", err)
	}
	if len(l.Skills) != 0 {
		t.Fatalf("首启应为空账，实得 %d 条", len(l.Skills))
	}
}

// TestSkillUsage_ConcurrentRecordUseNoLoss — ①：20 协程 × 1 次 RecordSkillUse ⇒ use_count 恰好 20。
func TestSkillUsage_ConcurrentRecordUseNoLoss(t *testing.T) {
	skillUsageTestSetup(t)

	const n = 20
	var wg sync.WaitGroup
	errs := make(chan error, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := RecordSkillUse("hot-skill"); err != nil {
				errs <- err
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("并发记账报错：%v", err)
	}

	l, err := LoadSkillUsage()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	u := l.Skills["hot-skill"]
	if u.UseCount != n {
		t.Fatalf("并发丢计数：20 次 RecordSkillUse 应得 use_count=20，实得 %d", u.UseCount)
	}
	if u.LastActivityAt.IsZero() {
		t.Fatal("记了账却没写 last_activity_at —— 冷热判据会全废")
	}
	if u.State != SkillStateActive {
		t.Fatalf("有活动的技能应为 active，实得 %q", u.State)
	}
}

// TestSkillUsage_CrossProcessNoLoss — ①（跨进程）：8 个子进程 × 10 次 ⇒ 恰好 80。
// 真子进程才验得到 flock 跨进程语义；单靠协程只能验到进程内互斥。
func TestSkillUsage_CrossProcessNoLoss(t *testing.T) {
	skillUsageTestSetup(t)

	self, err := os.Executable()
	if err != nil {
		t.Skipf("取不到测试二进制路径：%v", err)
	}
	const children, perChild = 8, 10
	var wg sync.WaitGroup
	fails := make(chan string, children)
	for i := 0; i < children; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			cmd := exec.Command(self, "-test.run", "^TestSkillUsageChildProc$", "-test.v=false")
			cmd.Env = append(os.Environ(),
				"ZERG_SKILLS_USAGE_CHILD=1",
				"ZERG_SKILLS_USAGE_CHILD_N="+strconv.Itoa(perChild),
				"ZERG_SKILLS_USAGE_CHILD_SKILL=cross-proc",
			)
			if out, err := cmd.CombinedOutput(); err != nil {
				fails <- "子进程失败: " + err.Error() + "\n" + string(out)
			}
		}()
	}
	wg.Wait()
	close(fails)
	for f := range fails {
		t.Fatal(f)
	}

	l, err := LoadSkillUsage()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got, want := l.Skills["cross-proc"].UseCount, children*perChild; got != want {
		t.Fatalf("跨进程丢计数：%d 个子进程 × %d 次应得 %d，实得 %d（flock 没生效）", children, perChild, want, got)
	}
}

// TestSkillUsageChildProc — 子进程入口（父测试用 ZERG_SKILLS_USAGE_CHILD=1 调起）。
// 不在该环境下必须直接退（否则被测包执行时会重复跑一遍）。
func TestSkillUsageChildProc(t *testing.T) {
	if os.Getenv("ZERG_SKILLS_USAGE_CHILD") != "1" {
		t.Skip("非子进程模式，跳过")
	}
	n, _ := strconv.Atoi(os.Getenv("ZERG_SKILLS_USAGE_CHILD_N"))
	name := os.Getenv("ZERG_SKILLS_USAGE_CHILD_SKILL")
	if n <= 0 || name == "" {
		t.Fatalf("子进程参数不全：n=%d name=%q", n, name)
	}
	for i := 0; i < n; i++ {
		if err := RecordSkillUse(name); err != nil {
			t.Fatalf("子进程记账失败：%v", err)
		}
	}
}

// TestSkillUsage_ListSortsByRecentActivity — ②：冷热排序 + 从未活动排最后 + 稳定 tie-break。
func TestSkillUsage_ListSortsByRecentActivity(t *testing.T) {
	skillUsageTestSetup(t)

	now := time.Now()
	seed := SkillUsageLedger{Version: skillUsageVersion, Skills: map[string]SkillUsage{
		"cold":  {LastActivityAt: now.Add(-10 * 24 * time.Hour), State: SkillStateActive},
		"hot":   {LastActivityAt: now.Add(-1 * time.Hour), State: SkillStateActive, UseCount: 42},
		"warm":  {LastActivityAt: now.Add(-2 * 24 * time.Hour), State: SkillStateActive},
		"never": {State: SkillStateActive},                      // 零值：从未活动
		"tie-b": {LastActivityAt: now.Add(-3 * 24 * time.Hour)}, // 与 tie-a 同刻
		"tie-a": {LastActivityAt: now.Add(-3 * 24 * time.Hour)},
	}}
	if err := SaveSkillUsage(seed); err != nil {
		t.Fatalf("Save: %v", err)
	}

	rows, err := ListSkillUsageAt(now)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	want := []string{"hot", "warm", "tie-a", "tie-b", "cold", "never"}
	if len(rows) != len(want) {
		t.Fatalf("行数应为 %d，实得 %d", len(want), len(rows))
	}
	for i, name := range want {
		if rows[i].Name != name {
			got := make([]string, len(rows))
			for j, r := range rows {
				got[j] = r.Name
			}
			t.Fatalf("排序错误：第 %d 位应为 %q，实得 %q（实际序列 %v）", i, name, rows[i].Name, got)
		}
	}
	if rows[0].UseCount != 42 {
		t.Fatalf("行应带上计数，实得 %d", rows[0].UseCount)
	}
	if rows[len(rows)-1].EffectiveState != SkillStateActive {
		t.Fatalf("从未活动的条目不该被当成 stale，实得 %q", rows[len(rows)-1].EffectiveState)
	}
}

// TestSkillUsage_StatesByAge — stale=14 天 / archive=30 天的判据 + 只升不降。
func TestSkillUsage_StatesByAge(t *testing.T) {
	skillUsageTestSetup(t)

	now := time.Now()
	seed := SkillUsageLedger{Version: skillUsageVersion, Skills: map[string]SkillUsage{
		"fresh":    {LastActivityAt: now.Add(-13 * 24 * time.Hour), State: SkillStateActive},
		"stale14":  {LastActivityAt: now.Add(-14*24*time.Hour - time.Minute), State: SkillStateActive},
		"stale20":  {LastActivityAt: now.Add(-20 * 24 * time.Hour), State: SkillStateActive},
		"archived": {LastActivityAt: now.Add(-40 * 24 * time.Hour), State: SkillStateActive},
		"manual":   {LastActivityAt: now.Add(-40 * 24 * time.Hour), State: SkillStateArchived},
	}}
	if err := SaveSkillUsage(seed); err != nil {
		t.Fatalf("Save: %v", err)
	}
	if _, err := ApplySkillAgingAt(now); err != nil {
		t.Fatalf("Aging: %v", err)
	}
	l, err := LoadSkillUsage()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	cases := map[string]string{
		"fresh":    SkillStateActive,
		"stale14":  SkillStateStale,
		"stale20":  SkillStateStale,
		"archived": SkillStateArchived,
		"manual":   SkillStateArchived,
	}
	for name, want := range cases {
		if got := l.Skills[name].State; got != want {
			t.Fatalf("%s：期望 %q，实得 %q", name, want, got)
		}
	}

	// 再有活动 ⇒ 复活（被用过就不是死的）
	if err := RecordSkillUse("archived"); err != nil {
		t.Fatalf("RecordSkillUse: %v", err)
	}
	l, _ = LoadSkillUsage()
	if got := l.Skills["archived"].State; got != SkillStateActive {
		t.Fatalf("活动后应复活为 active，实得 %q", got)
	}
}

// TestSkillUsage_PinnedNotStale — ③：pinned 不参与老化（盘上状态 + 有效状态两条路都要豁免）。
func TestSkillUsage_PinnedNotStale(t *testing.T) {
	skillUsageTestSetup(t)

	now := time.Now()
	seed := SkillUsageLedger{Version: skillUsageVersion, Skills: map[string]SkillUsage{
		"pinned-old":   {LastActivityAt: now.Add(-400 * 24 * time.Hour), State: SkillStateActive, Pinned: true},
		"pinned-ed":    {LastActivityAt: now.Add(-40 * 24 * time.Hour), State: SkillStateActive, Pinned: true},
		"unpinned-old": {LastActivityAt: now.Add(-40 * 24 * time.Hour), State: SkillStateActive},
	}}
	if err := SaveSkillUsage(seed); err != nil {
		t.Fatalf("Save: %v", err)
	}
	changed, err := ApplySkillAgingAt(now)
	if err != nil {
		t.Fatalf("Aging: %v", err)
	}
	if changed != 1 {
		t.Fatalf("应只改动 1 条（unpinned-old），实得 %d —— pinned 被老化说明豁免没生效", changed)
	}
	l, err := LoadSkillUsage()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if l.Skills["pinned-old"].State != SkillStateActive || l.Skills["pinned-ed"].State != SkillStateActive {
		t.Fatalf("pinned 不该被老化：pinned-old=%q pinned-ed=%q",
			l.Skills["pinned-old"].State, l.Skills["pinned-ed"].State)
	}
	if l.Skills["unpinned-old"].State != SkillStateArchived {
		t.Fatalf("未钉住的 40 天条目应 archived，实得 %q", l.Skills["unpinned-old"].State)
	}

	rows, err := ListSkillUsageAt(now)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	for _, r := range rows {
		if r.Pinned && r.EffectiveState != SkillStateActive {
			t.Fatalf("pinned 条目 %s 的有效状态应为 active，实得 %q", r.Name, r.EffectiveState)
		}
	}

	// 解钉 ⇒ 下一次老化照常降级（pin 不是永久免死金牌，是可撤销的）
	if err := SetSkillPinned("pinned-old", false); err != nil {
		t.Fatalf("SetSkillPinned: %v", err)
	}
	if _, err := ApplySkillAgingAt(now); err != nil {
		t.Fatalf("Aging: %v", err)
	}
	l, _ = LoadSkillUsage()
	if got := l.Skills["pinned-old"].State; got != SkillStateArchived {
		t.Fatalf("解钉后应按年龄归档，实得 %q", got)
	}
}

// TestSkillUsage_CountsAndMarkState — 三计数各走各的账；MarkSkillState 非法值必须报错。
func TestSkillUsage_CountsAndMarkState(t *testing.T) {
	skillUsageTestSetup(t)

	for i := 0; i < 3; i++ {
		if err := RecordSkillView("s"); err != nil {
			t.Fatalf("RecordSkillView: %v", err)
		}
	}
	if err := RecordSkillPatch("s"); err != nil {
		t.Fatalf("RecordSkillPatch: %v", err)
	}
	l, err := LoadSkillUsage()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	u := l.Skills["s"]
	if u.ViewCount != 3 || u.PatchCount != 1 || u.UseCount != 0 {
		t.Fatalf("三计数串账：use=%d view=%d patch=%d（应 0/3/1）", u.UseCount, u.ViewCount, u.PatchCount)
	}

	if err := MarkSkillState("s", SkillStateArchived); err != nil {
		t.Fatalf("MarkSkillState: %v", err)
	}
	l, _ = LoadSkillUsage()
	if l.Skills["s"].State != SkillStateArchived {
		t.Fatalf("显式归档未落地，实得 %q", l.Skills["s"].State)
	}
	if err := MarkSkillState("s", "zombie"); err == nil {
		t.Fatal("非法状态应报错（不许悄悄归一成一个合法值）")
	}
	if err := RecordSkillUse(""); err == nil {
		t.Fatal("空技能名应报错")
	}
}
