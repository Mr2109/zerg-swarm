package cocoon

// app.go — 虫茧应用（App）：事件流 + 派生缓存的读取面。
//
// ★ 真源 = events.jsonl（见 events.go）。App 是它的内存视图：
//   加载后 Events 是完整事件列表，Cache 是聚合统计（从事件流重建）。
//   app.json / pre_state.json 都是派生缓存——丢了不算数据丢失，能从事件流重建。

import (
	"path/filepath"
)

// App — 虫茧应用的完整读取结构。
type App struct {
	ID    string     `json:"id"`
	Name  string     `json:"name"`
	Dir   string     `json:"dir"` // <state>/cocoons/apps/<id>/
	Events []AppEvent `json:"events"`
	Cache  AppCache   `json:"cache"`
}

// NewApp — 构造一个新 App（不读盘）。Dir 由调用方提供。
func NewApp(id, name, dir string) *App {
	return &App{
		ID:    id,
		Name:  name,
		Dir:   dir,
		Events: []AppEvent{},
		Cache:  AppCache{Kinds: make(map[AppEventKind]int), ByKind: make(map[AppEventKind]AppEvent)},
	}
}

// LoadApp — 从 appDir 加载事件流，构建完整 App（含 Cache）。
// 如果 events.jsonl 不存在或为空，返回空 Events + 空 Cache。
func LoadApp(id, name, appDir string) (*App, error) {
	path := EventsPath(appDir)
	events, err := LoadEvents(path)
	if err != nil {
		return nil, err
	}
	app := &App{
		ID:     id,
		Name:   name,
		Dir:    appDir,
		Events: events,
	}
	// 从事件流重建 cache。
	cache, err := RebuildCache(path)
	if err != nil {
		// RebuildCache 在空文件时可能返回空 cache——不算错误。
		cache = &AppCache{Kinds: make(map[AppEventKind]int), ByKind: make(map[AppEventKind]AppEvent)}
	}
	app.Cache = *cache
	return app, nil
}

// EventsPathInApp — 便捷方法：返回 App 自身的事件流路径。
func (a *App) EventsPathInApp() string {
	return filepath.Join(a.Dir, "events.jsonl")
}

