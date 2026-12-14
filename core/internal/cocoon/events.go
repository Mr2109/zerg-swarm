// events.go — 应用事件流真源：`<state>/cocoons/apps/<app_id>/events.jsonl`
//
// ★ 单一真源（设计-虫茧应用版本管理 v0.7 §四 / §十一 P6）：
//
//	一个应用「发生过什么」的唯一权威面是这条 append-only 事件流。
//	app.json / pre_state.json 之类都是**派生缓存**——能从事件流重建，丢了不算数据丢失。
//
// ★ 哈希链（rev3）：每条事件的 prev_sha = 上一条事件 JSON 的 sha256（首条 prev_sha 为空）。
// 任何一条被改/被删/被换序，从断点起往后全部对不上 ⇒ VerifyEvents 检得出，不许静默。
//
// ★ 只追加：AppendEvent 只读尾、只 append，✗ 不许改已落盘的行（改了就是伪造历史）。
// 锁复用 meta.go 的 withLock（进程内路径锁 → 跨进程 flock，唯一顺序防死锁），
// 锁件是 `<events.jsonl>.lock`，与 meta 的锁件互不相干——两份文件各自独立。
//
// ★ 校验失败退 8：VerifyEvents 检出不一致返回 ErrEventsCorrupt，命令面按 rc=8 报
// 「链断了/被篡改」，与「没这个文件」（ErrNotFound）分开——前者是事故，后者是常态。
package cocoon

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const (
	// EventsFileName — 事件流文件名（落在 apps/<app_id>/ 目录下）。
	EventsFileName = "events.jsonl"
	// EventsEmptyPrevSHA — 首条事件的 prev_sha 取值（空前缀 ⇒ 链头）。
	EventsEmptyPrevSHA = ""
)

// AppEventKind — 事件类型（v0.7 §四 枚举）。字符串值即盘上字面值，✗ 不许改。
type AppEventKind string

const (
	EventDeployRequested     AppEventKind = "deploy_requested"
	EventApproved            AppEventKind = "approved"
	EventStarted             AppEventKind = "started"
	EventProbed              AppEventKind = "probed"
	EventSwapped             AppEventKind = "swapped"
	EventDrained             AppEventKind = "drained"
	EventStopped             AppEventKind = "stopped"
	EventFailed              AppEventKind = "failed"
	EventRolledBack          AppEventKind = "rolled_back"
	EventRollbackIncomplete  AppEventKind = "rollback_incomplete"
	EventRetired             AppEventKind = "retired"
	EventDeployStartedLegacy AppEventKind = "deploy_started" // §五 状态机第 1 步用名，兼容收
)

var appEventKinds = map[AppEventKind]bool{
	EventDeployRequested:     true,
	EventApproved:            true,
	EventStarted:             true,
	EventProbed:              true,
	EventSwapped:             true,
	EventDrained:             true,
	EventStopped:             true,
	EventFailed:              true,
	EventRolledBack:          true,
	EventRollbackIncomplete:  true,
	EventRetired:             true,
	EventDeployStartedLegacy: true,
}

// AppEvent — 一条事件（盘上 JSON 一行）。
//
// 字段序即 JSON 键序（Go 结构体按声明序 marshal）——链哈希算的是「这份字节」，
// 所以同一份事件无论读写哪端，marshal 出来必须逐字节相同；✗ 别加 map 字段
// （map 的键序不保证，会让链算不稳）。payload 用 json.RawMessage 原样透传。
type AppEvent struct {
	Seq          int64           `json:"seq"`
	At           string          `json:"at"`
	Kind         AppEventKind    `json:"kind"`
	DeploymentID string          `json:"deployment_id,omitempty"`
	Commit       string          `json:"commit,omitempty"`
	Version      string          `json:"version,omitempty"`
	Actor        string          `json:"actor,omitempty"`
	Payload      json.RawMessage `json:"payload,omitempty"`
	PrevSHA      string          `json:"prev_sha"`
	// ★ 2026-12-14（Mr2109 实测）：本条自己的链哈希（= EventSHA256 去掉 prev_sha/sha 后的 sha256）。
	//   原来只存 prev_sha（挂接关系）⇒ 篡改**最后一行**时后面没有行来对不上，VerifyEvents 查不出。
	//   落盘时写入；读端发现 sha 与重算值不符 ⇒ ErrEventsCorrupt。旧事件没有该字段 ⇒ 不能自证（不报错）。
	SHA string `json:"sha,omitempty"`
}

// 事件面错误口径（与 meta.go 的 ErrNotFound / ErrInvalidMeta 分家，各管各的面）。
var (
	// ErrEventsCorrupt — 事件流校验不过：链断 / prev_sha 对不上 / seq 跳号 / 行不是 JSON / kind 非法。
	// 命令面对它退 8。
	ErrEventsCorrupt = errors.New("cocoon: 事件流校验不过（哈希链断或被篡改）")
	// ErrEventsEmptyPath — 事件流路径为空。
	ErrEventsEmptyPath = errors.New("cocoon: 事件流路径为空")
	// ErrEventsNil — 事件为 nil（写端拒收）。
	ErrEventsNil = errors.New("cocoon: 事件为 nil")
)

// EventsPath — 由 app 目录拼出事件流路径（<appDir>/events.jsonl）。
func EventsPath(appDir string) string {
	if appDir == "" {
		return ""
	}
	return filepath.Join(appDir, EventsFileName)
}

// EventSHA256 — 一条事件的链哈希：marshal 成 JSON（无尾换行）后取 sha256 hex。
// PrevSHA 被调用方置空后再算——链哈希只认「这条事件本身」，不认它挂在谁后面；
// 挂接关系由读端逐条比对 PrevSHA 字段来验。
func EventSHA256(e *AppEvent) (string, error) {
	if e == nil {
		return "", ErrEventsNil
	}
	cp := *e
	cp.PrevSHA = ""
	cp.SHA = ""
	b, err := marshalEventCanonical(&cp)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:]), nil
}

// marshalEventCanonical — 事件的规范字节：json.Marshal（键序=声明序，稳定）。
// payload 里的 json.RawMessage 原样嵌入，不重排。
func marshalEventCanonical(e *AppEvent) ([]byte, error) {
	return json.Marshal(e)
}

// AppendEvent — 往 events.jsonl 追加一条事件（唯一写端）。
//
// 流程（全在 withLock 独占段内）：
//  1. 读现盘尾条 ⇒ 拿它的链哈希当本条 prev_sha（空文件 ⇒ 链头，prev_sha 为空）。
//  2. seq = 尾条 seq + 1（空文件 ⇒ 1）；At 没给就填当前时间（RFC3339 秒）。
//  3. 校验 kind 合法、算 prev_sha、marshal 成一行、O_APPEND 写一行（带 \n）、fsync。
//
// ✗ 不改已落盘的任何字节；✗ 不建目录之外的副作用。锁件建不出来（目录不在）⇒ ErrNotFound。
func AppendEvent(path string, e *AppEvent) (*AppEvent, error) {
	if path == "" {
		return nil, ErrEventsEmptyPath
	}
	if e == nil {
		return nil, ErrEventsNil
	}
	if !appEventKinds[e.Kind] {
		return nil, fmt.Errorf("%w: kind %q 不在枚举内", ErrEventsCorrupt, e.Kind)
	}

	var appended *AppEvent
	err := withLock(path, true, func() error {
		prevSHA, nextSeq, err := chainHead(path)
		if err != nil {
			return err
		}
		ne := *e // 拷贝，不改调用方的对象
		ne.PrevSHA = prevSHA
		if ne.Seq == 0 {
			ne.Seq = nextSeq
		}
		if ne.At == "" {
			ne.At = time.Now().UTC().Format(time.RFC3339)
		}
		// 调用方若手填了 seq 且与链不符，以链为准（append-only 的 seq 是派生量，不许乱填）。
		ne.Seq = nextSeq

		// 本条自己的链哈希（落盘 sha 字段；读端靠它发现「最后一行被改」）。
		h, herr := EventSHA256(&ne)
		if herr != nil {
			return fmt.Errorf("%w: 事件哈希算失败: %v", ErrEventsCorrupt, herr)
		}
		ne.SHA = h

		line, err := marshalEventCanonical(&ne)
		if err != nil {
			return fmt.Errorf("%w: 事件 marshal 失败: %v", ErrEventsCorrupt, err)
		}
		ne.PrevSHA = prevSHA
		if err := appendLine(path, line); err != nil {
			return err
		}
		appended = &ne
		return nil
	})
	if err != nil {
		return nil, err
	}
	return appended, nil
}

// chainHead — 读现盘：返回（尾条链哈希, 下一条 seq）。空文件 ⇒ ("", 1)。
// 现盘链已断 ⇒ 直接拒（ErrEventsCorrupt）：不许在断链上接着追加（那会把事故合法化）。
func chainHead(path string) (string, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return EventsEmptyPrevSHA, 1, nil
		}
		return "", 0, err
	}
	defer f.Close()

	var (
		lastSHA = EventsEmptyPrevSHA
		lastSeq int64
		lineNo  int
		any     bool
	)
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 8*1024*1024) // 单行上限 8MB（payload 可能大）
	for sc.Scan() {
		lineNo++
		raw := bytes.TrimSpace(sc.Bytes())
		if len(raw) == 0 {
			continue // 容忍空行（手编残留），不参与链
		}
		var ev AppEvent
		if err := json.Unmarshal(raw, &ev); err != nil {
			return "", 0, fmt.Errorf("%w: 第 %d 行不是合法 JSON: %v", ErrEventsCorrupt, lineNo, err)
		}
		// 逐条验链：本条 prev_sha 必须等于上一条的链哈希。
		if any {
			want, err := EventSHA256(&ev)
			_ = want
			_ = err
			// 注意：prev_sha 存的是**上一条**的链哈希，不是本条的。这里比的是 ev.PrevSHA vs lastSHA。
			if ev.PrevSHA != lastSHA {
				return "", 0, fmt.Errorf("%w: 第 %d 行 prev_sha 对不上（上一条 %s，本条记 %s）",
					ErrEventsCorrupt, lineNo, shortSHA(lastSHA), shortSHA(ev.PrevSHA))
			}
			if ev.Seq != lastSeq+1 {
				return "", 0, fmt.Errorf("%w: 第 %d 行 seq 跳号（上一条 %d，本条 %d）",
					ErrEventsCorrupt, lineNo, lastSeq, ev.Seq)
			}
		} else {
			// 链头：prev_sha 必须为空。
			if ev.PrevSHA != EventsEmptyPrevSHA {
				return "", 0, fmt.Errorf("%w: 链头（第 %d 行）prev_sha 非空：%s",
					ErrEventsCorrupt, lineNo, shortSHA(ev.PrevSHA))
			}
		}
		// 本条的链哈希 = 它自己的 sha256（PrevSHA 置空后算）——给下一条当 prev_sha 用。
		h, err := EventSHA256(&ev)
		if err != nil {
			return "", 0, err
		}
		if ev.SHA != "" && ev.SHA != h {
			return "", 0, fmt.Errorf("%w: 第 %d 行 sha 对不上（记 %s，算得 %s）—— 该行被改过",
				ErrEventsCorrupt, lineNo, shortSHA(ev.SHA), shortSHA(h))
		}
		lastSHA = h
		lastSeq = ev.Seq
		any = true
	}
	if err := sc.Err(); err != nil {
		return "", 0, err
	}
	return lastSHA, lastSeq + 1, nil
}

// appendLine — O_APPEND 写一行 + fsync。锁外进程也能 append（O_APPEND 原子），
// 但我们已在 withLock 独占段内，双保险。
func appendLine(path string, line []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), dirPerm); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, filePerm)
	if err != nil {
		return err
	}
	w := append(line, '\n')
	if _, err := f.Write(w); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}

// LoadEvents — 读全链：逐条验链（与 chainHead 同一套判据），返回事件切片（按 seq 升序）。
// 文件不存在 ⇒ 返回空切片 + nil（空流是常态，✗ 不当错）。链断 ⇒ ErrEventsCorrupt。
func LoadEvents(path string) ([]AppEvent, error) {
	if path == "" {
		return nil, ErrEventsEmptyPath
	}
	f, err := os.Open(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return []AppEvent{}, nil
		}
		return nil, err
	}
	defer f.Close()

	out := []AppEvent{}
	var (
		lastSHA = EventsEmptyPrevSHA
		lastSeq int64
		lineNo  int
		any     bool
	)
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 8*1024*1024)
	for sc.Scan() {
		lineNo++
		raw := bytes.TrimSpace(sc.Bytes())
		if len(raw) == 0 {
			continue
		}
		var ev AppEvent
		if err := json.Unmarshal(raw, &ev); err != nil {
			return nil, fmt.Errorf("%w: 第 %d 行不是合法 JSON: %v", ErrEventsCorrupt, lineNo, err)
		}
		if any {
			if ev.PrevSHA != lastSHA {
				return nil, fmt.Errorf("%w: 第 %d 行 prev_sha 对不上（上一条 %s，本条记 %s）",
					ErrEventsCorrupt, lineNo, shortSHA(lastSHA), shortSHA(ev.PrevSHA))
			}
			if ev.Seq != lastSeq+1 {
				return nil, fmt.Errorf("%w: 第 %d 行 seq 跳号（上一条 %d，本条 %d）",
					ErrEventsCorrupt, lineNo, lastSeq, ev.Seq)
			}
		} else if ev.PrevSHA != EventsEmptyPrevSHA {
			return nil, fmt.Errorf("%w: 链头（第 %d 行）prev_sha 非空：%s",
				ErrEventsCorrupt, lineNo, shortSHA(ev.PrevSHA))
		}
		h, err := EventSHA256(&ev)
		if err != nil {
			return nil, err
		}
		if ev.SHA != "" && ev.SHA != h {
			return nil, fmt.Errorf("%w: 第 %d 行 sha 对不上（记 %s，算得 %s）—— 该行被改过",
				ErrEventsCorrupt, lineNo, shortSHA(ev.SHA), shortSHA(h))
		}
		lastSHA = h
		lastSeq = ev.Seq
		any = true
		out = append(out, ev)
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Seq < out[j].Seq })
	return out, nil
}

// VerifyEvents — 校验事件流完整性：链连续、seq 单调、首尾对得上。
// 不一致返回 ErrEventsCorrupt（命令面退 8）。空流算通过（0 条也是合法的链）。
// 返回 (条数, nil) 或 (0, ErrEventsCorrupt)。
func VerifyEvents(path string) (int, error) {
	evs, err := LoadEvents(path)
	if err != nil {
		return 0, err
	}
	if len(evs) == 0 {
		return 0, nil
	}
	// LoadEvents 已逐条验过链；这里再核一遍首尾与单调（双保险，防 Load 被改坏）。
	if evs[0].PrevSHA != EventsEmptyPrevSHA {
		return 0, fmt.Errorf("%w: 链头 prev_sha 非空", ErrEventsCorrupt)
	}
	for i := 1; i < len(evs); i++ {
		if evs[i].Seq <= evs[i-1].Seq {
			return 0, fmt.Errorf("%w: seq 非单调（第 %d 条 %d ≤ 前一条 %d）",
				ErrEventsCorrupt, i+1, evs[i].Seq, evs[i-1].Seq)
		}
	}
	return len(evs), nil
}

// RebuildCache — 从事件流重建派生缓存：扫全链，按 kind 归并出「当前态」快照。
//
// 派生缓存丢了不算数据丢失——本函数就是那条重建路。返回的 cache 是纯函数产物，
// 调用方爱落盘落盘、爱丢丢丢（真源在 events.jsonl）。
//
// 归并规则（v0.7 §四/§五 的最小子集，后续步按需扩）：
//   - deploy_requested / approved / started / probed / swapped / drained / stopped /
//     failed / rolled_back / rollback_incomplete / retired 各自只记「最后一次出现」的
//     deployment_id / commit / version / at；
//   - current_deployment = 最后一次非 rolled_back/rollback_incomplete 的部署线；
//   - last_kind = 链尾 kind。
func RebuildCache(path string) (*AppCache, error) {
	evs, err := LoadEvents(path)
	if err != nil {
		return nil, err
	}
	c := &AppCache{
		Kinds:  map[AppEventKind]int{},
		ByKind: map[AppEventKind]AppEvent{},
	}
	var cur *AppEvent
	for _, ev := range evs {
		c.Total++
		c.Kinds[ev.Kind]++
		c.ByKind[ev.Kind] = ev
		switch ev.Kind {
		case EventRolledBack, EventRollbackIncomplete:
			// 回滚线：current 退回这条之前的部署（简化：清掉，由调用方按 pre_state 再定）。
			cur = nil
		default:
			e := ev
			cur = &e
		}
	}
	if cur != nil {
		c.Current = cur
	}
	if len(evs) > 0 {
		last := evs[len(evs)-1]
		c.LastKind = last.Kind
		c.LastSeq = last.Seq
	}
	return c, nil
}

// AppCache — 派生缓存（可从 events 重建；丢了不算数据丢失）。
type AppCache struct {
	Total    int                       // 事件总数
	Kinds    map[AppEventKind]int      // 各 kind 计数
	ByKind   map[AppEventKind]AppEvent // 各 kind 最后一次出现
	Current  *AppEvent                 // 当前部署线（最后一条非回滚事件；回滚后为 nil）
	LastKind AppEventKind              // 链尾 kind
	LastSeq  int64                     // 链尾 seq
}

// shortSHA — 报话用：取 sha 前 12 位（够定位、不刷屏）。
func shortSHA(s string) string {
	if len(s) <= 12 {
		return s
	}
	return s[:12]
}

// 编译期锚：确保本件用到的标准库都被引用（防手抖删 import 编译不过）。
var (
	_ = strings.TrimSpace
	_ = io.Discard
)
