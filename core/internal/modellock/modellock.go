// Package modellock —— 「机器→模型」锁定表的读写（2026-12-06 · 设计-设备模型锁定-v0.5 §4.1）。
//
// 形制 model-locks.v1；写口 = 命令面/API（唯一）；读侧只 Load。
// 三条口径：
//
//	① 缺件/空件 ⇒ 空表 + nil（「没锁」是正常态）；
//	② 坏件/主号不认 ⇒ error（调用方据此「忽略锁 + 告警」，不静默当无锁）；
//	③ 过期行不命中（Lookup ok=false），但行不被删（写侧才清）。
package modellock

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/Mr2109/zerg-swarm/core/internal/statepath"
)

// FileName —— 默认件名（落在状态目录下）。
const FileName = "model_locks.json"

// TableID —— 形制主号；认不出的主号一律拒（不猜、不静默降级）。
const TableID = "model-locks.v1"

// EnvPath —— 落点环境变量（测试/第二实例隔离）。
const EnvPath = "ZERG_MODEL_LOCKS"

// Lock —— 表里一行（一台机至多一行；锁两次 = 覆盖）。
type Lock struct {
	Machine   string `json:"machine"`
	Model     string `json:"model"`
	CreatedAt string `json:"created_at,omitempty"`
	By        string `json:"by,omitempty"`
	// Actor/ClientIP —— 谁写的（2026-12-06：三条"莫名锁"查不到来源 ⇒ 落审计）。
	Actor      string `json:"actor,omitempty"`
	ClientIP   string `json:"client_ip,omitempty"`
	ExpiresAt  string `json:"expires_at,omitempty"`
	TTLSeconds int64  `json:"ttl_seconds,omitempty"`
}

// Table —— 整件。
type Table struct {
	ID    string `json:"id"`
	Note  string `json:"note,omitempty"`
	Locks []Lock `json:"locks"`
}

// Path —— 落点：ZERG_MODEL_LOCKS → 缺省 <状态目录>/model_locks.json。
func Path() string {
	if p := strings.TrimSpace(os.Getenv(EnvPath)); p != "" {
		return p
	}
	return statepath.File(FileName)
}

// Load —— 只读取表。缺件/空件 ⇒ 空表 + nil；坏件/主号不认 ⇒ error。
func Load(path string) (*Table, error) {
	if strings.TrimSpace(path) == "" {
		path = Path()
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return &Table{ID: TableID}, nil
		}
		return nil, fmt.Errorf("锁表读不到（%s）：%w", path, err)
	}
	if strings.TrimSpace(string(raw)) == "" {
		return &Table{ID: TableID}, nil
	}
	var t Table
	if err := json.Unmarshal(raw, &t); err != nil {
		return nil, fmt.Errorf("锁表解读不了（%s）：%w", path, err)
	}
	if t.ID != TableID {
		return nil, fmt.Errorf("锁表主号不认（得到 %q，要 %q）", t.ID, TableID)
	}
	return &t, nil
}

// Lookup —— 查某台的锁。过期行不命中（ok=false），但不删行。
func Lookup(t *Table, machine string) (model string, expires string, ok bool) {
	if t == nil {
		return "", "", false
	}
	now := time.Now()
	for _, l := range t.Locks {
		if !strings.EqualFold(strings.TrimSpace(l.Machine), strings.TrimSpace(machine)) {
			continue
		}
		if strings.TrimSpace(l.ExpiresAt) != "" {
			if ex, err := time.Parse(time.RFC3339, l.ExpiresAt); err == nil && now.After(ex) {
				return "", l.ExpiresAt, false
			}
		}
		return l.Model, l.ExpiresAt, true
	}
	return "", "", false
}

// Save —— 唯一写口。跨进程 flock + 临时件 + fsync + rename（原子）。
func Save(path string, t *Table) error {
	if strings.TrimSpace(path) == "" {
		path = Path()
	}
	if t == nil {
		return fmt.Errorf("锁表为空")
	}
	if t.ID == "" {
		t.ID = TableID
	}
	if t.ID != TableID {
		return fmt.Errorf("锁表主号不认（得到 %q，要 %q）", t.ID, TableID)
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	lf, err := os.OpenFile(path+".lock", os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return err
	}
	defer lf.Close()
	if err := syscall.Flock(int(lf.Fd()), syscall.LOCK_EX); err != nil {
		return err
	}
	defer func() { _ = syscall.Flock(int(lf.Fd()), syscall.LOCK_UN) }()

	raw, err := json.MarshalIndent(t, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, FileName+".tmp-")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer func() { _ = os.Remove(tmpName) }()
	if _, err := tmp.Write(raw); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, path)
}
