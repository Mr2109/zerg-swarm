package chat

import (
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/Mr2109/zerg-swarm/core/internal/config"
	"github.com/Mr2109/zerg-swarm/core/internal/statepath"
)

// IsProviderModel —— 该模型名是否命中 gateway/fleet.yaml 的 providers[].id（外部网络模型）。
// 2026-12-15 Mr2109 定：provider 模型对话面走标准 OpenAI tools（本地模型仍提示面）。
// 按文件 mtime/size 缓存；改 fleet.yaml 后下一次调用即生效。
func IsProviderModel(model string) bool {
	if model == "" {
		return false
	}
	path := filepath.Join(statepath.WorkspaceRoot(), "gateway", "fleet.yaml")
	if v := os.Getenv("ZERG_FLEET_YAML"); v != "" {
		path = v
	}
	fi, err := os.Stat(path)
	if err != nil {
		return false
	}
	c := &providerModelsCache
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.ids == nil || c.path != path || !c.mtime.Equal(fi.ModTime()) || c.size != fi.Size() {
		cfg, err := config.LoadFleetConfig(path)
		if err != nil {
			return false
		}
		ids := make(map[string]bool, len(cfg.Providers))
		for _, p := range cfg.Providers {
			if p.ID != "" {
				ids[p.ID] = true
			}
		}
		c.path, c.mtime, c.size, c.ids = path, fi.ModTime(), fi.Size(), ids
	}
	return c.ids[model]
}

type providerModelCacheT struct {
	mu    sync.Mutex
	path  string
	mtime time.Time
	size  int64
	ids   map[string]bool
}

var providerModelsCache providerModelCacheT
