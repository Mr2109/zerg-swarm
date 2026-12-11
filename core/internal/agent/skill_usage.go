package agent

// skill_usage.go — 技能使用台账（T8）：use / view / patch 三计数 + 生命周期状态 + pinned。
//
// 背景：core/internal/agent/skills 现 3 件，`zerg skill ls` 能读，但**没有任何使用记录** ⇒
// 判不出冷热、也没法做生命周期（谁该留、谁该沉、谁该归档）。本件补台账这一层。
//
// 口径（一条一条钉死）：
//   · 存放：statepath.File("skills-usage.json")（默认 ~/.zerg/state/，ZERG_STATE_DIR 可覆盖）。
//     为什么不放技能目录里：技能目录随 git 发布、要评审；使用计数是**运行态活数据**，
//     且第二实例（另一个 ZERG_STATE_DIR）必须天然隔离。同 tool_uses.go 的取舍。
//   · 写：**flock 独占 + 读-改-写同一 FD**（不用「整份读出来再写回去」——多进程/多协程会互相覆盖，
//     tool_uses.go 2026-09-06 已踩过这个坑：计数凭空变少）。进程内再加一层互斥：flock 管跨进程，
//     同进程里各调用各开 FD 时语义不够稳（同 tool_uses.go 2026-09-13 的结论）。
//   · 坏账不装没事：JSON 解不开就**返回错误、不写盘**（宁可这次计数失败，也不拿空账把历史抹平）。
//     缺文件 ⇒ 空账，不是错误。
//   · 生命周期：stale ≥ 14 天、archive ≥ 30 天（以 last_activity_at 为锚）。
//     **本件只标记 state，绝不移动/删除文件**——搬目录是后续件的事，先有判据再有动作。
//   · pinned 不参与老化：人钉住的技能不因时间被降级（否则「钉住」等于没钉）。
//   · 有活动即复活：RecordUse/View/Patch 把 stale/archived 拉回 active（被用过就是活的；
//     要强制归档请再次显式 MarkSkillState）。

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"syscall"
	"time"

	"github.com/Mr2109/zerg-swarm/core/internal/statepath"
)

// 生命周期阈值与状态字面量。
const (
	SkillStaleAfter   = 14 * 24 * time.Hour
	SkillArchiveAfter = 30 * 24 * time.Hour

	SkillStateActive   = "active"
	SkillStateStale    = "stale"
	SkillStateArchived = "archived"

	// skillUsageFileName — 台账文件名（落 statepath.Dir()）
	skillUsageFileName = "skills-usage.json"
	// skillUsageVersion — 台账格式版本（将来格式变了靠它判）
	skillUsageVersion = 1
)

// SkillUsage — 一条技能台账
type SkillUsage struct {
	UseCount       int       `json:"use_count"`        // 被调用/skill_load 真正用上
	ViewCount      int       `json:"view_count"`       // 只看了正文（没执行）
	PatchCount     int       `json:"patch_count"`      // 被改写（技能自进化）
	LastActivityAt time.Time `json:"last_activity_at"` // 最近任意活动；零值 = 从未活动
	State          string    `json:"state"`            // active | stale | archived
	Pinned         bool      `json:"pinned"`           // 人钉住：不老化、不进归档候选
}

// SkillUsageLedger — 整本台账
type SkillUsageLedger struct {
	Version int                   `json:"version"`
	Skills  map[string]SkillUsage `json:"skills"`
}

// SkillUsageRow — List 的一行（带派生状态与闲置时长，方便直接排给人看）
type SkillUsageRow struct {
	Name string `json:"name"`
	SkillUsage
	EffectiveState string        `json:"effective_state"` // 按当前时间算出的状态（含 pinned 豁免）
	IdleFor        time.Duration `json:"idle_for"`        // now - last_activity_at；从未活动 = 0
}

// skillUsageMu — 进程内串行（跨进程靠 flock；两层都不省）
var skillUsageMu sync.Mutex

// SkillUsagePath — 台账绝对路径（每次调用现算：ZERG_STATE_DIR 改了要立刻生效，测试才好隔离）
func SkillUsagePath() string { return statepath.File(skillUsageFileName) }

// LoadSkillUsage — 读整本台账。缺文件 ⇒ 空台账 + nil；坏 JSON ⇒ 空台账 + 错误（不假装「没有记录」）。
func LoadSkillUsage() (SkillUsageLedger, error) {
	return loadSkillUsageFrom(SkillUsagePath())
}

func loadSkillUsageFrom(path string) (SkillUsageLedger, error) {
	empty := SkillUsageLedger{Version: skillUsageVersion, Skills: map[string]SkillUsage{}}
	b, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return empty, nil // 首启：还没有台账
		}
		return empty, err
	}
	if len(b) == 0 {
		return empty, nil
	}
	var l SkillUsageLedger
	if err := json.Unmarshal(b, &l); err != nil {
		// 不静默返空：空账会被下游当成「没记录」写回去，历史就此抹平。
		return empty, fmt.Errorf("skills-usage 台账解析失败（%s）：%w", path, err)
	}
	if l.Skills == nil {
		l.Skills = map[string]SkillUsage{}
	}
	if l.Version == 0 {
		l.Version = skillUsageVersion
	}
	return l, nil
}

// SaveSkillUsage — 整本覆盖写（flock 独占）。主要给播种/修复/测试用；计数请走 Record*。
func SaveSkillUsage(l SkillUsageLedger) error {
	return withSkillUsageLock(func(cur *SkillUsageLedger) error {
		if l.Version == 0 {
			l.Version = skillUsageVersion
		}
		if l.Skills == nil {
			l.Skills = map[string]SkillUsage{}
		}
		*cur = l
		return nil
	})
}

// RecordSkillUse — use_count +1（真正用上）
func RecordSkillUse(name string) error { return recordSkillActivity(name, "use") }

// RecordSkillView — view_count +1（只读了正文）
func RecordSkillView(name string) error { return recordSkillActivity(name, "view") }

// RecordSkillPatch — patch_count +1（技能被改写）
func RecordSkillPatch(name string) error { return recordSkillActivity(name, "patch") }

func recordSkillActivity(name, kind string) error {
	if name == "" {
		return fmt.Errorf("技能名为空，拒绝记账")
	}
	return withSkillUsageLock(func(l *SkillUsageLedger) error {
		u, ok := l.Skills[name]
		if !ok {
			u.State = SkillStateActive
		}
		switch kind {
		case "use":
			u.UseCount++
		case "view":
			u.ViewCount++
		case "patch":
			u.PatchCount++
		default:
			return fmt.Errorf("未知活动类型 %q", kind)
		}
		u.LastActivityAt = time.Now()
		u.State = SkillStateActive // 被用过就是活的
		l.Skills[name] = u
		return nil
	})
}

// MarkSkillState — 显式置状态（人工意志优先于时间；state 非法即报错，不猜）。
// 台账里没有该技能时建一条空记录（钉住/归档一个还没用过的技能是正常需求）。
func MarkSkillState(name, state string) error {
	if name == "" {
		return fmt.Errorf("技能名为空")
	}
	if !validSkillState(state) {
		return fmt.Errorf("非法状态 %q（只认 active/stale/archived）", state)
	}
	return withSkillUsageLock(func(l *SkillUsageLedger) error {
		u := l.Skills[name]
		u.State = state
		l.Skills[name] = u
		return nil
	})
}

// SetSkillPinned — 钉住/解钉。钉住的技能不参与老化（ApplySkillAging 跳过）。
func SetSkillPinned(name string, pinned bool) error {
	if name == "" {
		return fmt.Errorf("技能名为空")
	}
	return withSkillUsageLock(func(l *SkillUsageLedger) error {
		u := l.Skills[name]
		u.Pinned = pinned
		if u.State == "" {
			u.State = SkillStateActive
		}
		l.Skills[name] = u
		return nil
	})
}

// ApplySkillAging — 按当前时间跑一遍老化（只改 state，不动文件）。返回被改动条数。
func ApplySkillAging() (int, error) { return ApplySkillAgingAt(time.Now()) }

// ApplySkillAgingAt — 同上，时间可注入（测试/回放用）。
// 只升不降：never 把 archived 拉回 stale。pinned 整条跳过；从未活动（零值）也无从判断，跳过。
func ApplySkillAgingAt(now time.Time) (int, error) {
	changed := 0
	err := withSkillUsageLock(func(l *SkillUsageLedger) error {
		changed = 0
		for name, u := range l.Skills {
			if u.Pinned || u.LastActivityAt.IsZero() {
				continue
			}
			target := skillStateForAge(now.Sub(u.LastActivityAt))
			cur := u.State
			if cur == "" {
				cur = SkillStateActive
			}
			if skillStateSeverity(target) > skillStateSeverity(cur) {
				u.State = target
				l.Skills[name] = u
				changed++
			}
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return changed, nil
}

// ListSkillUsage — 全量列出，按最近活动倒序（同活动时间按名字升序，保证结果稳定可断言）。
// EffectiveState 是**按当前时间算出来**的，不写盘：查一眼不必留下写操作。
func ListSkillUsage() ([]SkillUsageRow, error) { return ListSkillUsageAt(time.Now()) }

// ListSkillUsageAt — 同上，时间可注入。
func ListSkillUsageAt(now time.Time) ([]SkillUsageRow, error) {
	l, err := LoadSkillUsage()
	if err != nil {
		return nil, err
	}
	rows := make([]SkillUsageRow, 0, len(l.Skills))
	for name, u := range l.Skills {
		var idle time.Duration
		if !u.LastActivityAt.IsZero() {
			if d := now.Sub(u.LastActivityAt); d > 0 {
				idle = d
			}
		}
		rows = append(rows, SkillUsageRow{
			Name:           name,
			SkillUsage:     u,
			EffectiveState: effectiveSkillState(u, now),
			IdleFor:        idle,
		})
	}
	sort.Slice(rows, func(i, j int) bool {
		a, b := rows[i], rows[j]
		if !a.LastActivityAt.Equal(b.LastActivityAt) {
			// 零值（从未活动）自然排到最后：零值早于任何真实时间。
			return a.LastActivityAt.After(b.LastActivityAt)
		}
		return a.Name < b.Name
	})
	return rows, nil
}

// ───────────────────────── 内部件 ─────────────────────────

// withSkillUsageLock — 持 flock 独占做读-改-写，全程落在同一个 FD/同一个 inode 上。
// 不用「读路径 A、写路径 A」两次开文件：路径中途被替换时锁与写入可能不是同一个 inode。
func withSkillUsageLock(fn func(l *SkillUsageLedger) error) error {
	skillUsageMu.Lock()
	defer skillUsageMu.Unlock()

	path := SkillUsagePath()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		return err
	}
	defer syscall.Flock(int(f.Fd()), syscall.LOCK_UN)

	l, err := readLedgerLocked(f)
	if err != nil {
		return err // 坏账不写：留给人和现场，别用空账覆盖
	}
	if err := fn(&l); err != nil {
		return err
	}
	return writeLedgerLocked(f, l)
}

// readLedgerLocked — 从持锁的那个 FD 读（Seek 0 后整读）
func readLedgerLocked(f *os.File) (SkillUsageLedger, error) {
	l := SkillUsageLedger{Version: skillUsageVersion, Skills: map[string]SkillUsage{}}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return l, err
	}
	b, err := io.ReadAll(f)
	if err != nil {
		return l, err
	}
	if len(b) == 0 {
		return l, nil
	}
	if err := json.Unmarshal(b, &l); err != nil {
		return l, fmt.Errorf("skills-usage 台账解析失败（%s）：%w", f.Name(), err)
	}
	if l.Skills == nil {
		l.Skills = map[string]SkillUsage{}
	}
	if l.Version == 0 {
		l.Version = skillUsageVersion
	}
	return l, nil
}

// writeLedgerLocked — 截断 + 一次写入 + fsync（同一个 FD ⇒ 同一个 inode，锁仍有效）
func writeLedgerLocked(f *os.File, l SkillUsageLedger) error {
	b, err := json.MarshalIndent(l, "", "  ")
	if err != nil {
		return err
	}
	if err := f.Truncate(0); err != nil {
		return err
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return err
	}
	if _, err := f.Write(b); err != nil {
		return err
	}
	return f.Sync()
}

func validSkillState(s string) bool {
	switch s {
	case SkillStateActive, SkillStateStale, SkillStateArchived:
		return true
	}
	return false
}

// skillStateForAge — 纯判据：闲置多久 ⇒ 该是什么状态（不含 pinned 豁免）
func skillStateForAge(idle time.Duration) string {
	switch {
	case idle >= SkillArchiveAfter:
		return SkillStateArchived
	case idle >= SkillStaleAfter:
		return SkillStateStale
	default:
		return SkillStateActive
	}
}

// skillStateSeverity — 状态严重度（老化只升不降）
func skillStateSeverity(s string) int {
	switch s {
	case SkillStateArchived:
		return 2
	case SkillStateStale:
		return 1
	default:
		return 0
	}
}

// effectiveSkillState — 对外呈现的状态：pinned 恒 active；其余按年龄算（压过盘上旧值）。
// 从未活动过（零值）的以盘上 state 为准（人显式标记过就认它）。
func effectiveSkillState(u SkillUsage, now time.Time) string {
	if u.Pinned {
		return SkillStateActive
	}
	if u.LastActivityAt.IsZero() {
		if validSkillState(u.State) {
			return u.State
		}
		return SkillStateActive
	}
	byAge := skillStateForAge(now.Sub(u.LastActivityAt))
	if skillStateSeverity(u.State) > skillStateSeverity(byAge) {
		return u.State // 显式归档过，不因「算出来是 stale」被降级
	}
	return byAge
}
