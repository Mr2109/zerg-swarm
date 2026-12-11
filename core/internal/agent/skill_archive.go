package agent

// skill_archive.go — 技能库**归档/回滚**（L10 = T10）：只移不删、先规划后执行、路径防越界。
//
// 上游：`skill_usage.go`（T8）只**标状态**（active/stale/archived + pinned），文件一个不动 ——
// 刻意留了这一层「判据先于动作」。本件就是那一步动作：把台账里 `archived` 的技能目录从
// `<SkillsDir>/<名>` 挪到 `<SkillsDir>/.archive/<名>`，并且**永远能挪回来**。
//
// 口径（逐条钉死，改任一条都要先改这里的理由）：
//   · **只移不删**：本件**没有**任何 os.RemoveAll(<技能>) 之类的语义。跨卷时会出现
//     「复制副本 → 逐件校验 → 删源」，那是**一次移动的两半**，不是删除：
//     校验没过就绝不删源；删源失败则**源与副本并存**并大声报错（宁可多一份，不可少一份）。
//     `.archive` 里的东西只能靠 `RestoreArchive` 出去，人想真删请自己 rm。
//   · **先规划后执行**：`PlanArchive` 只算「该移哪几件、从哪到哪、为什么」，**不碰盘、不写账**；
//     `ApplyArchive(plan, dryRun)` 才动手，`dryRun=true` 只回报条数。规划与执行分开的理由：
//     命令面要能先给人看清单（`zerg skill archive --dry-run`），也得能在写操作前做一次全局校验。
//   · **判据只有一处**：候选 = `effectiveSkillState(...) == archived` 且 `!pinned`（与
//     `zerg skill ls` 同一口径 —— 显式归档的、按 30 天老化到期的都算）。本件不另判年龄，
//     也不替人跑 `ApplySkillAging`：判据在台账，动作在这里。
//     pin 豁免刻意留**两处**（这里的 u.Pinned + effectiveSkillState 里的 pinned）：单去一处仍不会
//     搬走钉住的件，任一处被改坏有另一处兜住 —— 撞的是「搬错一次就不可逆」这个代价。
//   · **路径两道锁**：① 名字必须是**单段**目录名（无 `/`、无 `..`、不以 `.` 开头）；
//     ② `From`/`To` 必须与 `<SkillsDir>/<名>`、`<SkillsDir>/.archive/<名>` **逐字相符**，
//     且 realpath 之后仍在技能根/归档根之内。防的是台账被手改成 `../../etc` 这类越界值
//     （台账是运行态文件，不能当可信输入）。
//   · **不覆盖**：目标已存在 ⇒ 报错退出，不动源。技能目录撞名意味着有人手建过同名件，
//     猜一个「合并」只会毁掉其中一份。
//   · **失败回滚**：一次 `ApplyArchive` 里前面的件已移走、后面某件失败 ⇒ 把已移的挪回原位
//     再返回错误（返回 0 件）。半截状态比失败更坏：人看到「成功 3 件」会以为其余没动过。
//   · **恢复即复活**：`RestoreArchive` 挪回后把台帐置 active —— 否则下一趟 `PlanArchive`
//     会立刻把它再归档一次（「恢复」等于没恢复）。
//   · 技能扫描器（`skill_manager.go:51`）跳过 `.` 开头的目录 ⇒ `.archive` 天然不会被当成技能。

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"

	"github.com/Mr2109/zerg-swarm/core/internal/statepath"
)

const (
	// SkillArchiveSubdir — 归档子目录名（在技能根之下、以 `.` 开头：扫描器与 `zerg skill ls` 都不收它）
	SkillArchiveSubdir = ".archive"

	// 归档理由（机器面按前缀断言，别改字面）
	SkillArchiveReasonExplicit = "state=archived" // 人显式标记归档
	SkillArchiveReasonAged     = "idle>=archive"  // 闲置超过 SkillArchiveAfter
	SkillArchiveReasonRestore  = "restore"        // 仅用于日志/诊断
)

// ArchiveMove — 一次归档动作（一件技能）：从哪、到哪、为什么。
// 计划项**可以由外部（CLI/JSON）带进来**，所以 ApplyArchive 一律**重新校验**，不信字段。
type ArchiveMove struct {
	Name   string `json:"name"`   // 技能名（= 目录名）
	From   string `json:"from"`   // <SkillsDir>/<名>
	To     string `json:"to"`     // <SkillsDir>/.archive/<名>
	Reason string `json:"reason"` // 为什么归档（给人看）
}

// archiveMove — 校验通过的内部计划项（字面路径已与技能根对齐）
type archiveMove struct{ name, from, to string }

// SkillArchiveDir — 归档根（`<SkillsDir>/.archive`）。技能根解析不出来时返回空串（不猜）。
func SkillArchiveDir() string {
	root := strings.TrimSpace(statepath.SkillsDir())
	if root == "" {
		return ""
	}
	return filepath.Join(root, SkillArchiveSubdir)
}

// PlanArchive — 算出当前该归档的技能（不碰盘、不写账）。按名字升序，结果稳定可断言。
func PlanArchive() ([]ArchiveMove, error) { return PlanArchiveAt(time.Now()) }

// PlanArchiveAt — 同上，时间可注入（测试/回放）。
// 只选 `effectiveSkillState == archived` 且 `!pinned`；盘上目录不存在的条目**跳过**
// （台账可能比目录活得久 —— 手删过目录、或上一趟已移走；没有可移的东西就不该进计划）。
func PlanArchiveAt(now time.Time) ([]ArchiveMove, error) {
	root, rootReal, err := skillArchiveRoots()
	if err != nil {
		return nil, err
	}
	ledger, err := LoadSkillUsage()
	if err != nil {
		return nil, err // 坏账不猜：读不出台账就没有判据，宁可这趟不归档
	}

	names := make([]string, 0, len(ledger.Skills))
	for name := range ledger.Skills {
		names = append(names, name)
	}
	sort.Strings(names)

	plan := make([]ArchiveMove, 0, len(names))
	for _, name := range names {
		u := ledger.Skills[name]
		if u.Pinned {
			continue // 人钉住的不进归档候选（与老化同一豁免）
		}
		if effectiveSkillState(u, now) != SkillStateArchived {
			continue
		}
		if err := validateSkillArchiveName(name); err != nil {
			// 台账里出现这种名字 = 台账被手改坏了。不跳过：跳过等于把越界值当成「无事」，也等于
			// 让它永远躺在技能根里动不了。报出来让 owner 修账。
			return nil, err
		}
		from := filepath.Join(root, name)
		fromReal, err := realSkillPath(from)
		if err != nil {
			return nil, fmt.Errorf("解析技能目录失败（%s）：%w", from, err)
		}
		st, err := os.Stat(fromReal)
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				continue // 盘上没有 = 没什么可移
			}
			return nil, err
		}
		if !st.IsDir() {
			return nil, fmt.Errorf("技能 %q 在盘上不是目录（%s），拒绝归档", name, from)
		}
		if !skillPathWithin(rootReal, fromReal) {
			return nil, fmt.Errorf("技能 %q 的真实路径跑出技能根（%s ⊄ %s），拒绝归档", name, fromReal, rootReal)
		}
		plan = append(plan, ArchiveMove{
			Name:   name,
			From:   from,
			To:     filepath.Join(root, SkillArchiveSubdir, name),
			Reason: skillArchiveReason(u, now),
		})
	}
	return plan, nil
}

// ApplyArchive — 执行计划。dryRun=true 只回报「会移几件」，一个字节都不动。
// 真移时每成功一件就把台账置 archived（盘与账一起走；否则按年龄到期的件移走后台账还写着 active）。
// 返回真正（或将）移动的件数；任何一件失败 ⇒ 本趟已移的**全部挪回原位**，返回 0 + 错误。
func ApplyArchive(plan []ArchiveMove, dryRun bool) (int, error) {
	root, rootReal, err := skillArchiveRoots()
	if err != nil {
		return 0, err
	}
	archiveDir := filepath.Join(root, SkillArchiveSubdir)
	archiveReal, err := realSkillPath(archiveDir)
	if err != nil {
		return 0, fmt.Errorf("解析归档根失败（%s）：%w", archiveDir, err)
	}

	// 先整体校验，再动盘：计划里有一件越界，就不该先移走前几件再报错。
	moves := make([]archiveMove, 0, len(plan))
	for _, m := range plan {
		if err := validateSkillArchiveName(m.Name); err != nil {
			return 0, err
		}
		wantFrom := filepath.Join(root, m.Name)
		if m.From != "" && filepath.Clean(m.From) != filepath.Clean(wantFrom) {
			return 0, fmt.Errorf("计划项 %q 的来源与技能根不符：%s ≠ %s（拒绝移动任意目录）", m.Name, m.From, wantFrom)
		}
		wantTo := filepath.Join(archiveDir, m.Name)
		if m.To != "" && filepath.Clean(m.To) != filepath.Clean(wantTo) {
			return 0, fmt.Errorf("计划项 %q 的去向与归档根不符：%s ≠ %s（拒绝写到技能根之外）", m.Name, m.To, wantTo)
		}
		fromReal, err := realSkillPath(wantFrom)
		if err != nil {
			return 0, fmt.Errorf("解析技能目录失败（%s）：%w", wantFrom, err)
		}
		if !skillPathWithin(rootReal, fromReal) {
			return 0, fmt.Errorf("技能 %q 的真实路径跑出技能根（%s ⊄ %s），拒绝移动", m.Name, fromReal, rootReal)
		}
		if st, err := os.Stat(fromReal); err != nil {
			return 0, fmt.Errorf("技能 %q 不在盘上（%s）：%w", m.Name, wantFrom, err)
		} else if !st.IsDir() {
			return 0, fmt.Errorf("技能 %q 不是目录（%s），拒绝归档", m.Name, wantFrom)
		}
		toReal, err := realSkillPath(wantTo)
		if err != nil {
			return 0, fmt.Errorf("解析归档目标失败（%s）：%w", wantTo, err)
		}
		if !skillPathWithin(archiveReal, toReal) || filepath.Dir(toReal) != archiveReal {
			return 0, fmt.Errorf("归档目标 %q 必须正好落在 %s 下（实得 %s）", m.Name, archiveReal, toReal)
		}
		if _, err := os.Lstat(wantTo); err == nil {
			return 0, fmt.Errorf("归档目标已存在，拒绝覆盖：%s（源未动）", wantTo)
		} else if !errors.Is(err, fs.ErrNotExist) {
			return 0, err
		}
		moves = append(moves, archiveMove{name: m.Name, from: wantFrom, to: wantTo})
	}

	if dryRun || len(moves) == 0 {
		return len(moves), nil
	}
	if err := os.MkdirAll(archiveDir, 0o755); err != nil {
		return 0, fmt.Errorf("建归档根失败（%s）：%w", archiveDir, err)
	}

	done := make([]archiveMove, 0, len(moves))
	for _, m := range moves {
		if err := moveSkillDirNoClobber(m.from, m.to); err != nil {
			rbErr := rollbackArchiveMoves(done)
			if rbErr != nil {
				return 0, fmt.Errorf("归档 %q 失败：%w（且回滚失败：%v —— 请人工核对归档根 %s）", m.name, err, rbErr, archiveDir)
			}
			return 0, fmt.Errorf("归档 %q 失败：%w（已回滚本趟前 %d 件）", m.name, err, len(done))
		}
		done = append(done, m)
		// 台账要跟着盘走：按年龄到期的技能在台账里可能仍是 active，移走之后必须落成 archived ——
		// 否则 `zerg skill ls` 会指着一个已经不在技能根里的目录说「它是活的」。
		if err := MarkSkillState(m.name, SkillStateArchived); err != nil {
			rbErr := rollbackArchiveMoves(done)
			if rbErr != nil {
				return 0, fmt.Errorf("归档 %q 已移动但台账置 archived 失败：%w（且回滚失败：%v —— 请人工核对）", m.name, err, rbErr)
			}
			// 回滚只把目录挪回原位，台账里已落的 archived 保留：方向一致（它本来就该归档），下趟会重试。
			return 0, fmt.Errorf("归档 %q 已移动但台账置 archived 失败：%w（已回滚本趟 %d 件）", m.name, err, len(done))
		}
	}
	return len(done), nil
}

// RestoreArchive — 把 `.archive/<名>` 挪回 `<SkillsDir>/<名>`，并把台账置回 active。
// 目录已恢复而台账写不进去时**把目录挪回归档根**（不留半态）；这两步任一失败都返回错误。
func RestoreArchive(name string) error {
	root, rootReal, err := skillArchiveRoots()
	if err != nil {
		return err
	}
	if err := validateSkillArchiveName(name); err != nil {
		return err
	}
	archiveDir := filepath.Join(root, SkillArchiveSubdir)
	src := filepath.Join(archiveDir, name)
	dst := filepath.Join(root, name)

	archiveReal, err := realSkillPath(archiveDir)
	if err != nil {
		return fmt.Errorf("解析归档根失败（%s）：%w", archiveDir, err)
	}
	srcReal, err := realSkillPath(src)
	if err != nil {
		return fmt.Errorf("解析归档件失败（%s）：%w", src, err)
	}
	if !skillPathWithin(archiveReal, srcReal) || filepath.Dir(srcReal) != archiveReal {
		return fmt.Errorf("归档件 %q 的真实路径不在归档根下（%s ⊄ %s），拒绝恢复", name, srcReal, archiveReal)
	}
	if st, err := os.Stat(srcReal); err != nil {
		return fmt.Errorf("归档里没有技能 %q（%s）：%w", name, src, err)
	} else if !st.IsDir() {
		return fmt.Errorf("归档件 %q 不是目录（%s），拒绝恢复", name, src)
	}
	dstReal, err := realSkillPath(dst)
	if err != nil {
		return fmt.Errorf("解析恢复目标失败（%s）：%w", dst, err)
	}
	if !skillPathWithin(rootReal, dstReal) || filepath.Dir(dstReal) != rootReal {
		return fmt.Errorf("恢复目标 %q 必须正好落在技能根下（%s），实得 %s", name, rootReal, dstReal)
	}
	if _, err := os.Lstat(dst); err == nil {
		return fmt.Errorf("技能根已有同名件，拒绝覆盖：%s（归档件仍留在 %s）", dst, src)
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}

	if err := moveSkillDirNoClobber(src, dst); err != nil {
		return fmt.Errorf("恢复 %q 失败：%w", name, err)
	}
	// 恢复即复活：不置 active 的话下一趟 PlanArchive 会立刻把它再归档一次。
	if err := MarkSkillState(name, SkillStateActive); err != nil {
		if rbErr := moveSkillDirNoClobber(dst, src); rbErr != nil {
			return fmt.Errorf("恢复 %q 后置 active 失败：%w（且挪回归档根失败：%v —— 件已在 %s，请人工核对）", name, err, rbErr, dst)
		}
		return fmt.Errorf("恢复 %q 后置 active 失败：%w（目录已挪回归档根）", name, err)
	}
	return nil
}

// ───────────────────────── 内部件 ─────────────────────────

// skillArchiveRoots — 技能根（字面）+ 其真实路径。根解析不出来即报错：不猜、不动盘。
func skillArchiveRoots() (root, rootReal string, err error) {
	root = strings.TrimSpace(statepath.SkillsDir())
	if root == "" {
		return "", "", fmt.Errorf("技能根未解析（ZERG_SKILLS_DIR 未设且仓内 core/internal/agent/skills 不存在），拒绝归档")
	}
	st, err := os.Stat(root)
	if err != nil {
		return "", "", fmt.Errorf("技能根不可用（%s）：%w", root, err)
	}
	if !st.IsDir() {
		return "", "", fmt.Errorf("技能根不是目录（%s）", root)
	}
	rootReal, err = realSkillPath(root)
	if err != nil {
		return "", "", fmt.Errorf("解析技能根真实路径失败（%s）：%w", root, err)
	}
	return root, rootReal, nil
}

// validateSkillArchiveName — 名字必须是**单段**目录名。技能名同时是目录名，这里只做路径面裁决
// （`skill_lint.go` 的正则是内容面的事：老技能可能是下划线/大写，路径上却是合法的单段名）。
func validateSkillArchiveName(name string) error {
	switch {
	case name == "":
		return fmt.Errorf("技能名为空，拒绝归档")
	case name == "." || name == "..":
		return fmt.Errorf("非法技能名 %q（路径段不是技能）", name)
	case strings.HasPrefix(name, "."):
		return fmt.Errorf("非法技能名 %q（以 . 开头：隐藏目录不是技能，%s 也不能当名）", name, SkillArchiveSubdir)
	case strings.ContainsAny(name, `/\`):
		return fmt.Errorf("非法技能名 %q（含路径分隔符，拒绝跨目录操作）", name)
	case strings.ContainsRune(name, 0):
		return fmt.Errorf("非法技能名 %q（含 NUL）", name)
	case filepath.Base(name) != name:
		return fmt.Errorf("非法技能名 %q（不是单段目录名）", name)
	case len(name) > 128:
		return fmt.Errorf("非法技能名（长度 %d > 128）", len(name))
	}
	return nil
}

// realSkillPath — 逐段消符号链接得到真实路径；**允许尾部不存在**（目标是新建的）。
// 做法：从上往下找到第一个存在的祖先做 EvalSymlinks，再把不存在的尾巴接回去。
// 为什么不用 filepath.EvalSymlinks 直接了事：目标目录常在 `.archive` 尚未创建时被校验，
// 整串解析必然 ErrNotExist，于是「防越界」这一步就只能在真移时补 —— 太晚（那时源已动）。
func realSkillPath(p string) (string, error) {
	abs, err := filepath.Abs(p)
	if err != nil {
		return "", err
	}
	cur := abs
	var tail []string
	for depth := 0; depth < 256; depth++ {
		if resolved, err := filepath.EvalSymlinks(cur); err == nil {
			for i := len(tail) - 1; i >= 0; i-- {
				resolved = filepath.Join(resolved, tail[i])
			}
			return filepath.Clean(resolved), nil
		} else if !errors.Is(err, fs.ErrNotExist) {
			return "", err
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return "", fmt.Errorf("路径无法解析（%s）", p)
		}
		tail = append(tail, filepath.Base(cur))
		cur = parent
	}
	return "", fmt.Errorf("路径层级过深（%s）", p)
}

// skillPathWithin — target 是否**严格在** root 之内（root 自身不算；`..` 逃逸不算）。
func skillPathWithin(rootReal, targetReal string) bool {
	rel, err := filepath.Rel(rootReal, targetReal)
	if err != nil || rel == "" || rel == "." || filepath.IsAbs(rel) {
		return false
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return false
	}
	return true
}

// skillArchiveReason — 给人看的归档理由（机器面只按前缀断言）。
func skillArchiveReason(u SkillUsage, now time.Time) string {
	if u.State == SkillStateArchived {
		return SkillArchiveReasonExplicit + "（人显式标记）"
	}
	days := int(now.Sub(u.LastActivityAt).Hours() / 24)
	return fmt.Sprintf("%s（闲置 %d 天 ≥ %d 天）", SkillArchiveReasonAged, days, int(SkillArchiveAfter.Hours()/24))
}

// rollbackArchiveMoves — 把本趟已移走的件按**逆序**挪回原位。
func rollbackArchiveMoves(done []archiveMove) error {
	var firstErr error
	for i := len(done) - 1; i >= 0; i-- {
		m := done[i]
		if err := moveSkillDirNoClobber(m.to, m.from); err != nil && firstErr == nil {
			firstErr = fmt.Errorf("%s：%w", m.name, err)
		}
	}
	return firstErr
}

// moveSkillDirNoClobber — 移动一个技能目录，目标已存在即报错；同卷走 rename，跨卷走「复制 → 校验 → 删源」。
// 这是本件**唯一**会碰目录的底层原语（归档、回滚、恢复共用一套语义，避免三处各写一份）。
func moveSkillDirNoClobber(src, dst string) error {
	if _, err := os.Lstat(dst); err == nil {
		return fmt.Errorf("目标已存在，拒绝覆盖：%s", dst)
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	err := os.Rename(src, dst)
	if err == nil {
		return nil // 同卷主路：一条 rename，原子
	}
	if !errors.Is(err, syscall.EXDEV) {
		return fmt.Errorf("移动失败（%s → %s）：%w", src, dst, err)
	}
	// 跨卷：复制到目标 → 逐件校验 → 校验通过才删源（删源是**这次移动**的后半，不是删除语义）
	if err := copySkillTree(src, dst); err != nil {
		os.RemoveAll(dst) // 只清我们刚建的不完整副本；源一个字节没动
		return fmt.Errorf("跨卷复制失败（%s → %s）：%w", src, dst, err)
	}
	if err := verifySkillTree(src, dst); err != nil {
		os.RemoveAll(dst) // 校验没过 ⇒ 副本不可信，清掉；源保持原样
		return fmt.Errorf("跨卷复制校验失败（%s → %s）：%w", src, dst, err)
	}
	if err := os.RemoveAll(src); err != nil {
		// 源没删干净 ⇒ 保留已校验的副本并**大声报错**：两边都在，人可以自己收尾，数据一件不少。
		return fmt.Errorf("跨卷复制已校验但删源失败（%s 与 %s 并存，请人工确认后手删其一）：%w", src, dst, err)
	}
	return nil
}

// copySkillTree — 原样复制一棵技能目录（含子目录、权限位、符号链接本身；不跟随链接）。
func copySkillTree(src, dst string) error {
	return filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		switch {
		case d.IsDir():
			// |0700：源目录若是只读也能往里写（复制完再校正权限）
			if err := os.MkdirAll(target, info.Mode().Perm()|0o700); err != nil {
				return err
			}
			return os.Chmod(target, info.Mode().Perm())
		case info.Mode()&os.ModeSymlink != 0:
			link, err := os.Readlink(p)
			if err != nil {
				return err
			}
			return os.Symlink(link, target)
		default:
			return copySkillFile(p, target, info.Mode().Perm())
		}
	})
}

// copySkillFile — 单件复制（带 fsync：归档是「安放」，掉电后不该出现半截件）。
func copySkillFile(src, dst string, perm fs.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, perm)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	if err := out.Sync(); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// verifySkillTree — 逐件比对两棵树（类型/权限/大小/内容哈希；链接比目标串）。
func verifySkillTree(a, b string) error {
	ma, err := skillTreeManifest(a)
	if err != nil {
		return fmt.Errorf("读源清单失败：%w", err)
	}
	mb, err := skillTreeManifest(b)
	if err != nil {
		return fmt.Errorf("读副本清单失败：%w", err)
	}
	names := make([]string, 0, len(ma))
	for n := range ma {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		if got, ok := mb[n]; !ok {
			return fmt.Errorf("副本缺件：%s", n)
		} else if got != ma[n] {
			return fmt.Errorf("副本不一致：%s（源 %s / 副本 %s）", n, ma[n], got)
		}
	}
	for n := range mb {
		if _, ok := ma[n]; !ok {
			return fmt.Errorf("副本多出件：%s", n)
		}
	}
	return nil
}

// skillTreeManifest — rel → 签名串。目录 `d <perm>`；文件 `f <perm> <size> <sha256>`；链接 `l -> <target>`。
func skillTreeManifest(root string) (map[string]string, error) {
	m := map[string]string{}
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		switch {
		case d.IsDir():
			m[rel] = fmt.Sprintf("d %04o", info.Mode().Perm())
		case info.Mode()&os.ModeSymlink != 0:
			link, err := os.Readlink(p)
			if err != nil {
				return err
			}
			m[rel] = "l -> " + link
		default:
			sum, err := fileSHA256(p)
			if err != nil {
				return err
			}
			m[rel] = fmt.Sprintf("f %04o %d %s", info.Mode().Perm(), info.Size(), sum)
		}
		return nil
	})
	return m, err
}

func fileSHA256(p string) (string, error) {
	f, err := os.Open(p)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
