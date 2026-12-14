// token.go — 应用令牌：crypto/rand 32 字节 hex 明文；盘上只存 sha256(token) 于 <cocoonRoot>/apps/<app_id>/tokens.json。
package cocoon

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"
)

// ErrTokenForbidden — 四种越权场景的统一错误。
var ErrTokenForbidden = errors.New("cocoon: token forbidden")

// AppToken — 应用令牌元数据（内存面）。
type AppToken struct {
	ID        string   `json:"id"`
	AppID     string   `json:"app_id"`
	Version   string   `json:"version"`
	Scope     []string `json:"scope"`
	CreatedAt string   `json:"created_at"`
}

// hashEntry — 落盘面（tokens.json 的 JSON 条目）：只存 hash，不存明文。
type hashEntry struct {
	Hash      string   `json:"hash"`
	AppID     string   `json:"app_id"`
	Version   string   `json:"version"`
	Scope     []string `json:"scope"`
	CreatedAt string   `json:"created_at"`
}

// TokenFilePath — 返回 <root>/apps/<app_id>/tokens.json。
func TokenFilePath(root, appID string) string {
	return filepath.Join(root, "apps", appID, "tokens.json")
}

// IssueToken — 生成 32 字节 crypto/rand → 64 字符 hex 明文；落盘只存 sha256。
func IssueToken(root, appID, version string, scope []string) (string, error) {
	if appID == "" {
		return "", ErrTokenForbidden
	}
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	token := hex.EncodeToString(b)

	h := sha256.Sum256([]byte(token))
	entry := hashEntry{
		Hash:      hex.EncodeToString(h[:]),
		AppID:     appID,
		Version:   version,
		Scope:     scope,
		CreatedAt: time.Now().UTC().Format(time.RFC3339),
	}

	path := TokenFilePath(root, appID)
	err := withLock(path, true, func() error {
		if err := os.MkdirAll(filepath.Dir(path), dirPerm); err != nil {
			return err
		}
		tokens, _ := loadTokensLocked(path)
		tokens = append(tokens, entry)
		return saveTokensLocked(path, tokens)
	})
	if err != nil {
		return "", err
	}
	return token, nil
}

// VerifyToken — 校验令牌是否属于指定 app、指定 version，且有指定 action 的权限。
// 四种越权：token 不存在、appID 不匹配、version 不匹配、action 不在 scope。
func VerifyToken(root, token, appID, version, action string) error {
	if appID == "" {
		return ErrTokenForbidden
	}
	h := sha256.Sum256([]byte(token))
	hash := hex.EncodeToString(h[:])

	path := TokenFilePath(root, appID)
	// ★ 2026-12-15（助手修）：app 目录不存在 / 没有 tokens.json 属于「token 不存在」⇒
	//   统一 ErrTokenForbidden（原来 withLock 在缺目录时抛「meta 不存在」类错，越权判不对）。
	if _, statErr := os.Stat(filepath.Dir(path)); statErr != nil {
		return ErrTokenForbidden
	}
	tokens, err := loadTokens(path)
	if err != nil {
		if errors.Is(err, ErrNotFound) || errors.Is(err, os.ErrNotExist) {
			return ErrTokenForbidden
		}
		return err
	}

	for _, e := range tokens {
		if e.Hash == hash && e.AppID == appID {
			if version != "" && e.Version != version {
				continue
			}
			for _, s := range e.Scope {
				if s == action {
					return nil
				}
			}
			return ErrTokenForbidden
		}
	}
	return ErrTokenForbidden
}

// loadTokens — 读 tokens.json（非独占段，通过 withLock 取共享锁）。
func loadTokens(path string) ([]hashEntry, error) {
	var tokens []hashEntry
	err := withLock(path, false, func() error {
		var err error
		tokens, err = loadTokensLocked(path)
		return err
	})
	return tokens, err
}

// loadTokensLocked — 在已持锁段内读 tokens.json（不重复取锁）。
func loadTokensLocked(path string) ([]hashEntry, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	var tokens []hashEntry
	if err := json.Unmarshal(data, &tokens); err != nil {
		return nil, err
	}
	return tokens, nil
}

// saveTokensLocked — 在已持锁段内原子写 tokens.json（tmp → write → fsync → rename）。
func saveTokensLocked(path string, tokens []hashEntry) error {
	data, err := json.MarshalIndent(tokens, "", "  ")
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, dirPerm); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, tmpPrefix+"*"+tmpSuffix)
	if err != nil {
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		return err
	}
	tmp.Sync()
	tmp.Close()
	return os.Rename(tmp.Name(), path)
}
