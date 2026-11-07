// audit.go —— 写面审计（`edit_audit.jsonl`：一行一事件 · 只追加）。
//
// 为什么单列一件：审计是**写件的前置条件**，不是写完后的附注。调用方的口径只有一句 ——
// 「`AppendAudit` 返回错误 ⇒ 目标件一个字节都不动」（没有审计的写，事后判不了「谁改的、
// 改成什么样」）。所以本件的硬约束按这条倒推：
//
//	① **一行一条 JSON**，字段名与现网 `edit_audit.jsonl` 的先例**逐字对齐**
//	  （`core/cmd/zerg/family_fs_tools.go` 的 `fsWriteAuditLine` / `fsWriteFields`），
//	  只在其上补 `fs_outcome` / `fs_source` / `fs_actor` / `fs_actor_source` /
//	  `fs_session` / `fs_plan_id` 六格 —— ✗ 自造同义新名（那样同一件账里会出现两套键）。
//	② **追加**用 `O_APPEND|O_CREATE|O_WRONLY` ＋ `0644`，一次 `Write` 写完**整行含换行**
//	  （一次调用 ⇒ 不会与别的进程/线程交错出半行）。
//	③ **跨进程排他**用 `flock(LOCK_EX)`，锁件 = `<审计件>.lock`。
//	  为什么不直接锁审计件本身：下面要按天把审计件 `rename` 走，而锁跟着 inode 走 ——
//	  rename 之后新来的进程锁的是**新 inode**，两把锁互不相识，正好在轮转窗口里放行两笔。
//	  锁件常驻不删（与 `plan_ledger` / 门锁同一套 primitive：内核 flock，不看「锁件在不在」）。
//	④ **按天轮转**（写入前判，不在写后判）：审计件 mtime 不在今天（本地时区）⇒
//	  `rename` 成 `<stem>-<YYYYMMDD>.jsonl`（日期取**该件自己的 mtime 日**，
//	  正常运行下就等于「昨天」，但比写死「昨天」正确：停机三天的账不会被改成前天的名字）。
//	  轮转失败**不阻断**这一笔写（账比档位重要）：降级继续写，原因经
//	  `LastRotationWarning()` 交出去。`AppendAudit` 的 error **只**表示「这一行没落盘」——
//	  ✗ 不许用它表示「档位没轮成」：调用方一律「有错就不写件」，会把降级误判成拒写。
//	⑤ **写不进就报错**：目录建不出 / 拿不到锁 / open 失败 / 写失败 / fsync 失败 / 关不上，全返回非 nil。
//
// 类型分工照 `plan.go` 的契约：`Receipt` 是**写了什么**（执行层填，与 `Plan` 对得上可复算），
// `Meta` 是**谁、照哪份计划**。本件只做「把它压成一行并落盘」，不改那两枚结构的形状。
package write

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
)

const (
	// AuditEvent —— 写件事件名（与现网先例逐字相同；✗ 改成 "write_file" 之类）。
	AuditEvent = "fs_file_written"

	// OutcomeOK / OutcomeFailed —— `fs_outcome` 的两枚取值（闭集）。
	//
	// 为什么这一格必须显式落盘：`fs_file_written` 只说明「打算写/已写」，可「读回对拍不等
	// 又回滚了」这种结果在旧行里只能靠 `fs_before_sha256 == fs_after_sha256` 反推 ——
	// 反推口径一改，历史行的含义就跟着变。显式一格才可机器对账。
	OutcomeOK     = "ok"
	OutcomeFailed = "failed"

	// auditFileName —— 缺省文件名（落点见 AuditPath）。
	auditFileName = "edit_audit.jsonl"
	// auditFileMode / auditDirMode —— 与现网先例同权限（0644 / 0755）。
	auditFileMode = os.FileMode(0o644)
	auditDirMode  = os.FileMode(0o755)
	// auditLockSuffix —— 排他锁件后缀（常驻 · 不删）。
	auditLockSuffix = ".lock"
	// auditDefaultCmd —— `fs_cmd` 缺省值（绝大多数写面走的都是这条正门）。
	auditDefaultCmd = "fs write"
)

// auditLine —— 落盘的**一行**（键序 = 结构体字段序 = 现网先例的键序）。
//
// ★ 字段名是**闭集**：`fs_cmd` / `fs_path` / `fs_before_sha256` / `fs_after_sha256` /
// `fs_bytes` 五格与先例逐字相同（同一件账里 ✗ 出现第二套键），后八格是本面新增的归属与结果。
// 新增一格 = 改契约，先拍后加，✗「顺手加个字段」。
//
// ★ 键序为什么重要：`edit_audit.jsonl` 读它的是门/取证/`git diff` 的人眼，键序稳定才能
// 逐字节比对（历史行与今天的行同形）；Go 的 `json.Marshal` 按结构体字段序出键 ⇒ 这枚
// 结构体的字段序就是契约本身，✗ 重排。
type auditLine struct {
	At         string `json:"at"`
	Event      string `json:"event"`
	FsCmd      string `json:"fs_cmd"`
	FsPath     string `json:"fs_path"`
	FsBefore   string `json:"fs_before_sha256"`
	FsAfter    string `json:"fs_after_sha256"`
	FsBytes    int    `json:"fs_bytes"`
	FsOutcome  string `json:"fs_outcome"`
	FsSource   string `json:"fs_source"`
	FsActor    string `json:"fs_actor"`
	FsActorSrc string `json:"fs_actor_source"`
	FsSession  string `json:"fs_session"`
	FsPlanID   string `json:"fs_plan_id"`
}

// AuditPath —— 审计落点：`$ZERG_EDIT_AUDIT` → `$ZERG_STATE_DIR/edit_audit.jsonl` →
// `~/.zerg/state/edit_audit.jsonl`（口径与 `editAuditPath()` 逐条相同）。
//
// ★ 用户名**不许写死**：`~` 一律走 `os.UserHomeDir()`（取不到 ⇒ 报错，✗ 回落到当前
// 工作目录 —— 那会把账落进仓里，下一次 `git status` 就脏）。
// ★ 两个 env 保留是给测试与多 lane（每枚 lane 自己的 `state/`）用的，✗ 不是给生产换落点。
func AuditPath() (string, error) {
	if p := strings.TrimSpace(os.Getenv("ZERG_EDIT_AUDIT")); p != "" {
		return p, nil
	}
	if d := strings.TrimSpace(os.Getenv("ZERG_STATE_DIR")); d != "" {
		return filepath.Join(d, auditFileName), nil
	}
	home, err := os.UserHomeDir()
	if err != nil || strings.TrimSpace(home) == "" {
		return "", NewSwitchToolErr(
			"audit_path_unknown",
			"解析不到审计落点（HOME 取不到）⇒ 这一行不写，调用方据此不写件",
			map[string]string{"字段": "HOME", "收到": "空", "期望": "可用的家目录"},
			[]string{"显式设 HOME，或设 ZERG_STATE_DIR 指向状态目录", "然后原样重试同一笔写"},
		)
	}
	return filepath.Join(home, ".zerg", "state", auditFileName), nil
}

// AppendAudit —— 把**这一笔写**追加成 `edit_audit.jsonl` 的一行。
//
// 调用契约（逐字）：**返回非 nil ⇒ 目标件不许写**。轮转失败**不是**错误（见包注释 ④），
// 它只经 `LastRotationWarning()` 可见。
//
// 顺序不能换：先校字段（缺格的行一律不写，✗ 写半行）→ 建目录 → 拿锁 →
// 轮转（**在锁内**判 mtime —— 否则两个进程会各轮一次、把同一段账轮成两个档）→ 追加 → fsync。
func AppendAudit(rc Receipt, meta Meta) error {
	line, err := newAuditLine(rc, meta)
	if err != nil {
		return err
	}
	path, err := AuditPath()
	if err != nil {
		return err
	}
	body, err := json.Marshal(line)
	if err != nil {
		// 结构体里全是 string/int ⇒ 实际到不了这里；留一句而不是 `_ =` 吞掉。
		return NewModifyErr("audit_marshal_failed", "审计行序列化失败 ⇒ 这一行不写",
			map[string]string{"path": line.FsPath}, []string{"上报（这是本件的 bug，不是调用方参数错）"})
	}

	if err := os.MkdirAll(filepath.Dir(path), auditDirMode); err != nil {
		return auditUnwritable(path, "审计目录建不出来 ⇒ 这一行不写（调用方据此不写件）", err)
	}

	unlock, err := lockAudit(path)
	if err != nil {
		return err
	}
	defer unlock()

	if warn := rotateAuditIfNeeded(path); warn != nil {
		// 降级：**继续写**这一笔（账比档位重要），原因留在旁路。
		noteRotationWarning(warn)
	}

	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, auditFileMode)
	if err != nil {
		return auditUnwritable(path, "审计件打不开（append）⇒ 这一行不写（调用方据此不写件）", err)
	}
	// 一次 Write 落整行（含换行）：`O_APPEND` 的原子追加只对**单次**写成立，
	// 拆成两次写就会在多进程下插进别人的半行。
	if _, err := f.Write(append(body, '\n')); err != nil {
		_ = f.Close()
		return auditUnwritable(path, "审计行写失败 ⇒ 调用方据此不写件", err)
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return auditUnwritable(path, "审计行 fsync 失败 ⇒ 这一行不算落盘（调用方据此不写件）", err)
	}
	if err := f.Close(); err != nil {
		// close 才会报的写错误（NFS/网络盘常见）同样算没落盘 —— ✗ 当它是 nil。
		return auditUnwritable(path, "审计件关闭失败（关闭时才报的写错误同样算没落盘）⇒ 调用方据此不写件", err)
	}
	return nil
}

// newAuditLine —— 校必需格 + 补缺省，并把 `Receipt`/`Meta` 映到先例的键名。
//
// 必需格照现网先例（`fsWriteAppendAudit` 的四格）：at/event/fs_path/fs_after_sha256。
// `fs_before_sha256` 允许空（新件没有前态），`fs_bytes` 允许 0（空件）。
//
// 两处映射写明白（两枚结构的字段名与本件的键名不同形，✗ 靠猜）：
//
//	· `fs_path` ← `Receipt.Rel`（**仓内相对路径**，与 `fs write` 机器面同口径 ⇒ 回读时原样
//	  喂回）；`Rel` 空而 `Path` 非空 ⇒ 用 `Path`（本包别的入口可能只有原件路径）。
//	· `fs_cmd` ← `Receipt.Source`（执行层填「哪条正门刚跑了这一笔」，如 `fs write` / `dev edit`）；
//	  空 ⇒ `fs write`。`fs_source` ← `Meta.Source`（哪条面发起），空则回落到 `Receipt.Source`。
func newAuditLine(rc Receipt, meta Meta) (auditLine, error) {
	rel := strings.TrimSpace(rc.Rel)
	if rel == "" {
		rel = strings.TrimSpace(rc.Path)
	}
	if rel == "" {
		return auditLine{}, NewModifyErr(
			"audit_path_missing",
			"审计行缺 fs_path ⇒ 这一行不许写（调用方不得写件）",
			map[string]string{"字段": "Receipt.Rel", "收到": "空", "期望": "目标件的仓内相对路径"},
			[]string{"补齐目标件相对路径后重试（✗ 拿空路径落审计）"},
		)
	}
	if strings.TrimSpace(rc.AfterSHA) == "" {
		return auditLine{}, NewModifyErr(
			"audit_after_sha_missing",
			"审计行缺 fs_after_sha256 ⇒ 这一行不许写（调用方不得写件）",
			map[string]string{"字段": "Receipt.AfterSHA", "收到": "空", "期望": "写后全文的 sha256（64 位小写 hex）"},
			[]string{"先算出写后 sha256 再落审计（✗ 先写件后补账）"},
		)
	}
	cmd := strings.TrimSpace(rc.Source)
	if cmd == "" {
		cmd = auditDefaultCmd
	}
	source := strings.TrimSpace(meta.Source)
	if source == "" {
		source = strings.TrimSpace(rc.Source)
	}
	outcome := strings.TrimSpace(rc.Outcome)
	if outcome == "" {
		outcome = OutcomeOK
	}
	return auditLine{
		At:         time.Now().Format(time.RFC3339),
		Event:      AuditEvent,
		FsCmd:      cmd,
		FsPath:     rel,
		FsBefore:   rc.BeforeSHA,
		FsAfter:    rc.AfterSHA,
		FsBytes:    rc.Bytes,
		FsOutcome:  outcome,
		FsSource:   source,
		FsActor:    meta.Actor,
		FsActorSrc: meta.ActorSource,
		FsSession:  meta.Session,
		FsPlanID:   meta.PlanID,
	}, nil
}

// auditUnwritable —— 「审计写不进」的**统一**错误形状（码固定 · 一律 switch_tool：
// 重试同一操作没用，得先去看状态目录/盘，符合本包 ErrKind 的判据）。
func auditUnwritable(path, msg string, cause error) error {
	fields := map[string]string{"path": path, "字段": "审计落点", "期望": "可写且与状态目录同盘"}
	if cause != nil {
		fields["收到"] = cause.Error()
	}
	return NewSwitchToolErr("audit_unwritable", msg+"（没有审计的写 = 事后判不了谁改的）", fields,
		[]string{"`zerg doctor`（看状态目录与审计落点）", "确认盘可写、目录属主正确后，原样重试同一笔写"})
}

// lockAudit —— 取 `<审计件>.lock` 的 `LOCK_EX`（阻塞式）。
//
// 为什么阻塞而不 `LOCK_NB`：写面是**串行收尾**的一步，排队几十微秒比「撞锁就失败」划算；
// 撞锁失败会把一次正常的写变成假的「审计写不进」。真拿不到（EBADF/ENOLCK 这类盘错）才报错。
func lockAudit(path string) (func(), error) {
	lockPath := path + auditLockSuffix
	lf, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, auditFileMode)
	if err != nil {
		return nil, auditUnwritable(lockPath, "排他锁件打不开 ⇒ 这一行不写（调用方据此不写件）", err)
	}
	if err := syscall.Flock(int(lf.Fd()), syscall.LOCK_EX); err != nil {
		_ = lf.Close()
		return nil, NewRetryErr(
			"audit_lock_failed",
			"审计排他锁拿不到 ⇒ 这一行不写（调用方据此不写件）",
			map[string]string{"lock": lockPath, "err": err.Error()},
			[]string{"稍后原样重试同一笔写（锁是瞬时的：✗ 改参数、✗ 换门）"},
		)
	}
	return func() {
		_ = syscall.Flock(int(lf.Fd()), syscall.LOCK_UN)
		_ = lf.Close()
	}, nil
}

// rotateAuditIfNeeded —— 写入**前**按天轮转（调用方已持锁）。
//
// 判据 = 该件 mtime 的**本地日** vs 今天的本地日（✗ 用 UTC：用户在东八区，23:30 写的账
// 在 UTC 还是今天，会晚一天才轮，跨天取证正好断在中间）。
// 件不存在 / 读不到 ⇒ 没东西可轮（返回 nil，不是降级）。
func rotateAuditIfNeeded(path string) error {
	st, err := os.Stat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("量审计件 mtime 失败（%s）：%w", path, err)
	}
	if sameLocalDay(st.ModTime(), time.Now()) {
		return nil
	}
	dst := rotateTarget(path, st.ModTime())
	if err := os.Rename(path, dst); err != nil {
		return fmt.Errorf("审计按天轮转失败（%s → %s）：%w", path, dst, err)
	}
	return nil
}

// sameLocalDay —— 两个时刻在**本地时区**是否同一日。
func sameLocalDay(a, b time.Time) bool {
	ay, am, ad := a.In(time.Local).Date()
	by, bm, bd := b.In(time.Local).Date()
	return ay == by && am == bm && ad == bd
}

// rotateTarget —— 轮转后的落点：`<stem>-<YYYYMMDD>.jsonl`（日期取审计件 mtime 的本地日）。
//
// 同名已在盘上（例如今天已经轮过一次旧账）⇒ 先加 mtime 的 `-HHMMSS`，再加 `-2`、`-3`…
// —— ✗ 直接覆盖：那等于把更早的账删了，而账是 append-only 的。
func rotateTarget(path string, mtime time.Time) string {
	dir := filepath.Dir(path)
	base := filepath.Base(path)
	ext := filepath.Ext(base)
	stem := strings.TrimSuffix(base, ext)
	if ext == "" {
		ext = ".jsonl"
	}
	local := mtime.In(time.Local)
	day := local.Format("20060102")
	cand := filepath.Join(dir, fmt.Sprintf("%s-%s%s", stem, day, ext))
	if !auditFileExists(cand) {
		return cand
	}
	clock := local.Format("150405")
	cand = filepath.Join(dir, fmt.Sprintf("%s-%s-%s%s", stem, day, clock, ext))
	for i := 2; auditFileExists(cand); i++ {
		cand = filepath.Join(dir, fmt.Sprintf("%s-%s-%s-%d%s", stem, day, clock, i, ext))
	}
	return cand
}

// auditFileExists —— 只回答「同名件占了没有」（✗ 拿它判「是不是今天」，那种判据要读 mtime）。
func auditFileExists(p string) bool {
	_, err := os.Lstat(p)
	return err == nil
}

// ── 轮转降级的旁路（`AppendAudit` 的 error 只讲「这一行没落盘」） ─────────────────────

var (
	rotateWarnMu  sync.Mutex
	rotateWarnErr error
)

// noteRotationWarning —— 记下这次降级，并在 stderr 留一行（管道里也看得见「档位没轮成」）。
func noteRotationWarning(err error) {
	if err == nil {
		return
	}
	rotateWarnMu.Lock()
	rotateWarnErr = err
	rotateWarnMu.Unlock()
	fmt.Fprintf(os.Stderr, "write: 审计按天轮转降级（这一笔照写 · 档位留在原处）：%v\n", err)
}

// LastRotationWarning —— 最近一次轮转降级的原因；没有 ⇒ nil。
//
// ★ 这是**降级说明的唯一出口**：`AppendAudit` 返回 nil 且这里非 nil ⇒ 账写成了、档没轮成。
// 调用方 ✗ 因为它去拒写件（档位问题是可维护项，不是数据风险）。
func LastRotationWarning() error {
	rotateWarnMu.Lock()
	defer rotateWarnMu.Unlock()
	return rotateWarnErr
}
