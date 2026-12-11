// token_class.go —— 令牌的**档位**（queue-class 的凭证侧：签发时定档 · 运行期不可自升）。
//
// 口径（与 internal/prioqueue 的三档权重 200/120/60 一一对齐）：
//
//	① 每枚令牌在**签发那一刻**定档：interactive / cocoon / batch（三档闭集）；
//	   没点名 ⇒ batch（后台批量档）。
//	② 档位跟令牌走，**运行期改不动**：请求只能持平或自降，升档一律拒。判定只有
//	   一处实现 = prioqueue.AuthorizeRequest（✗ 本件不另写一套比较 —— 两处各写一遍
//	   必然写歪一处）。
//	③ **五不进**照旧（不进 argv / URL / 日志 / 聊天 / 入库）：记录里只落 sha256
//	   摘要与 8 位短 id；日志唯一形 = `🔑 token <短 id> class=<档>`。
//	④ 鉴权**不放宽**：共用令牌（cfg.Auth.Token）照旧是必过项；登记册令牌是**额外**
//	   的合法值，两路都是一次等值比较（摘要用常数时间比）。
package api

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/Mr2109/zerg-swarm/core/internal/prioqueue"
)

const (
	// TokenClassDefault —— 签发时没点名档位 ⇒ batch（后台批量档）。
	TokenClassDefault = "batch"
	// tokenShortIDLen —— 短 id 长度（日志/表格用；由令牌摘要派生，不含令牌值）。
	tokenShortIDLen = 8
	// tokenBytes —— 令牌熵（32 字节 = 256 bit，base64url 后 43 字符）。
	tokenBytes = 32
	// tokenRegistryFileMode —— 登记册落盘权限（只本人可读：摘要在册即可被冒名比对，
	// 写面必须收紧；✗ 不要 0644）。
	tokenRegistryFileMode = 0o600
)

var (
	// ErrTokenClassClosedSet —— 档位不在三档闭集内（写错必须拒，✗ 不许静默降档）。
	ErrTokenClassClosedSet = errors.New("令牌档位只认 interactive / cocoon / batch")
	// ErrTokenClassExplicit —— 降档必须**显式**给 class（空值不算「降档」）。
	ErrTokenClassExplicit = errors.New("改档必须显式给 class（空值不改）")
	// ErrTokenRegistryNil —— 登记册未初始化（fail-closed）。
	ErrTokenRegistryNil = errors.New("令牌档位登记册未初始化")
	// ErrTokenRand —— 随机源读失败 ⇒ 必须拒发（弱随机令牌等于没有令牌）。
	ErrTokenRand = errors.New("令牌随机源不可用")
)

// TokenRecord —— 一枚签发出去的令牌的**记录**。★ 只有摘要，永不含令牌值。
type TokenRecord struct {
	ID       string    `json:"id"`     // 8 位短 id（= 摘要前 8 位 hex）
	Digest   string    `json:"digest"` // sha256(令牌值) 的 hex —— 五不进：只存摘要
	Class    string    `json:"class"`  // interactive | cocoon | batch（签发时定档）
	IssuedAt time.Time `json:"issued_at"`
	IssuedBy string    `json:"issued_by"`
}

// TokenIssueLogLine —— 签发/改档留痕的**唯一形**（✗ 不拼接令牌值 —— 五不进之日志）。
func TokenIssueLogLine(rec TokenRecord) string {
	return "🔑 token " + rec.ID + " class=" + rec.Class
}

// ShortTokenID —— 令牌值的 8 位短 id（摘要前 8 位 hex；不反推得出令牌）。
func ShortTokenID(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])[:tokenShortIDLen]
}

// tokenDigest —— 令牌值的 sha256（hex 全长）。
func tokenDigest(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// normalizeTokenClass —— 签发入参 → 归一化档位字面量。
//
// 空 ⇒ batch（① 缺省档）；闭集外必须**拒**（✗ 不回落 —— 静默降档会让签错档的人
// 以为签成了）。★ 不直接调 prioqueue.ParseClass 处理空串：那里空串是 cocoon
// （任务侧的缺省），与令牌侧的缺省（batch）是两件事。
func normalizeTokenClass(class string) (string, error) {
	c := strings.ToLower(strings.TrimSpace(class))
	if c == "" {
		return TokenClassDefault, nil
	}
	cls, err := prioqueue.ParseClass(c)
	if err != nil {
		return "", fmt.Errorf("%w（收到 %q）", ErrTokenClassClosedSet, class)
	}
	return cls.String(), nil
}

// TokenRegistry —— 令牌登记册（签发时定档 · 运行期只许降档）。
//
// ★ 并发安全；★ 只存摘要；★ 件读不到/坏掉 ⇒ Load 报错由调用方**关掉登记册**
// （fail-closed：宁可只用共用令牌，也不许拿一份读不全的册子放行）。
type TokenRegistry struct {
	mu      sync.RWMutex
	path    string
	records []TokenRecord
}

// NewTokenRegistry —— 只造壳不读盘（读盘走 Load；path 空 = 纯内存册，测试用）。
func NewTokenRegistry(path string) *TokenRegistry { return &TokenRegistry{path: path} }

// Load —— 读盘。件不存在 ⇒ 空册（还没签过，不是错误）。
func (r *TokenRegistry) Load() error {
	if r == nil {
		return ErrTokenRegistryNil
	}
	if strings.TrimSpace(r.path) == "" {
		return nil
	}
	raw, err := os.ReadFile(r.path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	var doc struct {
		Tokens []TokenRecord `json:"tokens"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return fmt.Errorf("令牌登记册解析失败（%s）：%w", r.path, err)
	}
	// 存量条目归一：缺 class 的旧条目按签发缺省补 batch；闭集外的档位一律拒载
	// （fail-closed —— 认不出的档位不许当 cocoon 混过去）。
	recs := make([]TokenRecord, 0, len(doc.Tokens))
	for _, rec := range doc.Tokens {
		cls, cerr := normalizeTokenClass(rec.Class)
		if cerr != nil {
			return fmt.Errorf("令牌 %s 的档位不认识：%w", rec.ID, cerr)
		}
		rec.Class = cls
		if rec.ID == "" && rec.Digest != "" {
			rec.ID = rec.Digest[:tokenShortIDLen]
		}
		recs = append(recs, rec)
	}
	r.mu.Lock()
	r.records = recs
	r.mu.Unlock()
	return nil
}

// saveLocked —— 落盘（调用方持写锁）。先写同目录临时件再 rename：半截册子比没有册子更危险。
func (r *TokenRegistry) saveLocked() error {
	if strings.TrimSpace(r.path) == "" {
		return nil
	}
	doc := struct {
		Tokens []TokenRecord `json:"tokens"`
	}{Tokens: r.records}
	buf, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return err
	}
	dir := filepath.Dir(r.path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".tokens-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName) // 已 rename 成功时这是一次 no-op（✗ 不删真件）
	if _, err := tmp.Write(buf); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(tokenRegistryFileMode); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, r.path)
}

// Issue —— 签一枚新令牌：定档（缺省 batch）→ 造 32 字节随机值 → 只把摘要入册。
//
// 返回的 value 是**唯一一次**能拿到令牌值的地方（调用方负责交给用户；✗ 不落日志）。
func (r *TokenRegistry) Issue(class, by string) (value string, rec TokenRecord, err error) {
	if r == nil {
		return "", TokenRecord{}, ErrTokenRegistryNil
	}
	cls, err := normalizeTokenClass(class)
	if err != nil {
		return "", TokenRecord{}, err
	}
	buf := make([]byte, tokenBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", TokenRecord{}, fmt.Errorf("%w：%v", ErrTokenRand, err)
	}
	value = base64.RawURLEncoding.EncodeToString(buf)
	rec = TokenRecord{
		ID:       ShortTokenID(value),
		Digest:   tokenDigest(value),
		Class:    cls,
		IssuedAt: time.Now().UTC(),
		IssuedBy: by,
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.records = append(r.records, rec)
	if err := r.saveLocked(); err != nil {
		r.records = r.records[:len(r.records)-1] // 落盘失败 ⇒ 册子回滚（内存与盘同态）
		return "", TokenRecord{}, err
	}
	// 留痕唯一形（✗ 不拼令牌值 —— 五不进之日志）：签发是 class 的**唯一**来源。
	log.Printf("%s · 签发人=%s", TokenIssueLogLine(rec), by)
	return value, rec, nil
}

// Lookup —— 令牌值 → 记录（常数时间比摘要；未在册 ⇒ false）。
func (r *TokenRegistry) Lookup(token string) (TokenRecord, bool) {
	if r == nil || token == "" {
		return TokenRecord{}, false
	}
	d := tokenDigest(token)
	r.mu.RLock()
	defer r.mu.RUnlock()
	for _, rec := range r.records {
		if subtle.ConstantTimeCompare([]byte(rec.Digest), []byte(d)) == 1 {
			return rec, true
		}
	}
	return TokenRecord{}, false
}

// LookupByID —— 短 id → 记录（人面改档用；★ 短 id 只是定位，不是凭证）。
func (r *TokenRegistry) LookupByID(id string) (TokenRecord, bool) {
	if r == nil || strings.TrimSpace(id) == "" {
		return TokenRecord{}, false
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	for _, rec := range r.records {
		if rec.ID == id {
			return rec, true
		}
	}
	return TokenRecord{}, false
}

// ClassOf —— 令牌值 → 档位（未在册 ⇒ cocoon 的零值 + false；调用方必须看 ok）。
func (r *TokenRegistry) ClassOf(token string) (prioqueue.Class, bool) {
	rec, ok := r.Lookup(token)
	if !ok {
		return prioqueue.ClassCocoon, false
	}
	return prioqueue.ClassOrDefault(rec.Class), true
}

// Records —— 现读快照（人面列表用；★ 只有摘要与档位，没有令牌值）。
func (r *TokenRegistry) Records() []TokenRecord {
	if r == nil {
		return nil
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]TokenRecord, len(r.records))
	copy(out, r.records)
	return out
}

// SetClass —— 按短 id 改档：**只许持平或自降**（自升 ⇒ prioqueue.ErrClassImmutable）。
//
// ★ 「降档需显式 --class」的落点：class 空 ⇒ ErrTokenClassExplicit（✗ 不把空当降档）。
// ★ 要升档只有一条路：人（或高权面）**重新签一枚** —— 运行期请求拿不到这条路。
func (r *TokenRegistry) SetClass(id, class string) (TokenRecord, error) {
	if r == nil {
		return TokenRecord{}, ErrTokenRegistryNil
	}
	if strings.TrimSpace(class) == "" {
		return TokenRecord{}, ErrTokenClassExplicit
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return TokenRecord{}, errors.New("令牌短 id 为空")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	for i := range r.records {
		if r.records[i].ID != id {
			continue
		}
		cls, err := prioqueue.AuthorizeRequest(r.records[i].Class, class)
		if err != nil {
			return r.records[i], err
		}
		before := r.records[i].Class
		r.records[i].Class = cls.String()
		if err := r.saveLocked(); err != nil {
			r.records[i].Class = before
			return r.records[i], err
		}
		// 降档也要留痕（★ 只有降档走得到这里；升档在 AuthorizeRequest 就被拒了）。
		log.Printf("%s · 改档 %s → %s", TokenIssueLogLine(r.records[i]), before, r.records[i].Class)
		return r.records[i], nil
	}
	return TokenRecord{}, fmt.Errorf("查不到令牌短 id %q", id)
}

// ── 请求上下文：档位从鉴权中间件带到提交面 ──────────────────────────

// tokenClassCtxKey —— 私有键型（✗ 不用字符串键：别的包塞同名字符串就能伪造档位）。
type tokenClassCtxKey struct{}

// withTokenClass —— 把**签发时冻结的档**挂到本次请求上（只有鉴权中间件调）。
func withTokenClass(r *http.Request, class string) *http.Request {
	return r.WithContext(context.WithValue(r.Context(), tokenClassCtxKey{}, class))
}

// TokenClassFromRequest —— 本次请求的令牌档。空 = 共用令牌 / 未登记（沿用旧口径：
// class 只能由茧下发），所以存量调用方零感知。
func TokenClassFromRequest(r *http.Request) string {
	if r == nil {
		return ""
	}
	v, _ := r.Context().Value(tokenClassCtxKey{}).(string)
	return v
}
