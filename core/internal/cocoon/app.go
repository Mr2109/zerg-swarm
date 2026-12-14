package cocoon

// app.go — 虫茧应用登记面：真源 = <cocoonRoot>/apps/<app_id>/app.json
//
// ★ 硬约定：
//  ① import 不许引外部模块（只用标准库与本包内符号）；
//  ② 真源是 app.json（不是 events.jsonl）；events.jsonl 只做事件流（app verify 用）；
//  ③ app_id 只许 [a-z0-9-]；
//  ④ 写入用本包 withLock + 原子写（writeTmp → rename）。

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
)

// ── 数据结构 ─────────────────────────────────────────────────────────────

// AppVersion — 应用当前版本（commit + 语义版本）。
type AppVersion struct {
	Commit  string `json:"commit"`
	Version string `json:"version"`
}

// Entry — InUseBy 的一格：哪枚茧、哪个 commit、哪个版本。
type Entry struct {
	CocoonID string `json:"cocoon_id"`
	Commit   string `json:"commit"`
	Version  string `json:"version"`
}

// App — 一个虫茧应用的登记件（真源 <cocoonRoot>/apps/<app_id>/app.json）。
type App struct {
	AppID        string       `json:"app_id"`
	Title        string       `json:"title"`
	Repo         string       `json:"repo"`
	Branch       string       `json:"branch"`
	Current      AppVersion   `json:"current"`
	InUseBy      []Entry      `json:"in_use_by"`
	KeepVersions int          `json:"keep_versions"`
}

// ── app_id 校验 ──────────────────────────────────────────────────────────

var appIDRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*[a-z0-9]$|^[a-z0-9]$`)

// ValidAppID — app_id 只许 [a-z0-9-]（且首尾不许是连字符）。
func ValidAppID(id string) bool {
	return id != "" && appIDRe.MatchString(id)
}

// ── 路径 ─────────────────────────────────────────────────────────────────

// AppDir — <cocoonRoot>/apps/<app_id>。
func AppDir(root, appID string) string {
	return filepath.Join(root, "apps", appID)
}

// AppPath — <cocoonRoot>/apps/<app_id>/app.json。
func AppPath(root, appID string) string {
	return filepath.Join(AppDir(root, appID), "app.json")
}

// ── 读写 ─────────────────────────────────────────────────────────────────

// LoadApp — 从盘读一个应用的登记件。不存在返回 (nil, ErrNotFound)。
func LoadApp(root, appID string) (*App, error) {
	p := AppPath(root, appID)
	var a App
	err := withLock(p, false, func() error {
		data, err := os.ReadFile(p)
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return ErrNotFound
			}
			return err
		}
		return json.Unmarshal(data, &a)
	})
	if err != nil {
		return nil, err
	}
	return &a, nil
}

// SaveApp — 原子写一个应用的登记件（withLock 独占 + writeTmp + rename）。
func SaveApp(root string, a *App) error {
	if !ValidAppID(a.AppID) {
		return fmt.Errorf("cocoon: app_id 不合法 %q（只许 [a-z0-9-]）", a.AppID)
	}
	dir := AppDir(root, a.AppID)
	p := AppPath(root, a.AppID)
	data, err := json.MarshalIndent(a, "", "  ")
	if err != nil {
		return fmt.Errorf("cocoon: marshal app %s: %w", a.AppID, err)
	}
	return withLock(p, true, func() error {
		if err := os.MkdirAll(dir, dirPerm); err != nil {
			return err
		}
		tmp, err := writeTmp(dir, data)
		if err != nil {
			return err
		}
		return os.Rename(tmp, p)
	})
}

// ListApps — 列出 cocoonRoot/apps/ 下所有合法 app_id 的应用（排序后返回）。
func ListApps(root string) ([]*App, error) {
	appsDir := filepath.Join(root, "apps")
	entries, err := os.ReadDir(appsDir)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	var apps []*App
	for _, e := range entries {
		if !e.IsDir() || !ValidAppID(e.Name()) {
			continue
		}
		a, err := LoadApp(root, e.Name())
		if err != nil {
			if errors.Is(err, ErrNotFound) {
				continue
			}
			return nil, err
		}
		apps = append(apps, a)
	}
	return apps, nil
}

