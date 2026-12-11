// Package wscache 提供基于 路径+mtime+size 失效判据的工作集文件缓存。
//
// 缓存语义：
//   - Get 以「文件路径 + stat 得到的 mtime + size」作为缓存键。
//   - 三者任一发生变化即判失效，重新调用 load 并缓存其返回值。
//   - load 返回的 []byte 在写入缓存前做一次深拷贝，防止调用方后续
//     修改切片内容污染缓存；读取路径也返回一份拷贝，避免调用方改动。
//   - stat 出错（文件不存在/无权限等）不缓存，直接调用 load。
//
// 并发安全：内部 map 由 mutex 保护，命中/未命中计数在同一把锁下更新。
package wscache

import (
	"os"
	"strconv"
	"sync"
)

// entry 是缓存中单条表目的内部表示。key 由 path+mtime+size 派生，
// 命中路径只需比较派生出的 key 即可，无需再 stat。
type entry struct {
	key  string
	data []byte
}

// Cache 是并发安全的工作集缓存。
type Cache struct {
	mu     sync.Mutex
	items  map[string]*entry
	hits   int
	misses int
}

// New 创建并返回一个空的 Cache。
func New() *Cache {
	return &Cache{
		items: make(map[string]*entry),
	}
}

// statKey 对 path 执行 os.Stat，返回派生出的缓存键。
// stat 出错返回 ("", false)。
func statKey(path string) (string, bool) {
	fi, err := os.Stat(path)
	if err != nil {
		return "", false
	}
	return path + "|" + strconv.FormatInt(fi.ModTime().UnixNano(), 10) + "|" + strconv.FormatInt(fi.Size(), 10), true
}

// Get 查询 path 对应的内容。
//
// 返回值 (content, hit, err)：
//   - hit=true 且 content 非空：命中缓存，未调用 load。
//   - hit=false：未命中，已调用 load；content 为 load 结果的拷贝。
//   - err 非空：load 执行失败或缓存不可用。
//
// 失效判据 = 路径 + mtime + size 三者任一变化。命中/未命中计数随之更新。
func (c *Cache) Get(path string, load func() ([]byte, error)) ([]byte, bool, error) {
	key, ok := statKey(path)
	if !ok {
		// stat 出错：不缓存，直接 load。
		c.mu.Lock()
		c.misses++
		c.mu.Unlock()

		data, err := load()
		if err != nil {
			return nil, false, err
		}
		// load 成功但 stat 失败：仍不缓存（调用方下次 Get 还会走到这里）。
		return deepCopy(data), false, nil
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	if e, exists := c.items[key]; exists {
		c.hits++
		return deepCopy(e.data), true, nil
	}

	c.misses++
	data, err := load()
	if err != nil {
		return nil, false, err
	}

	// 深拷贝后入缓存，防止调用方改动污染缓存。
	c.items[key] = &entry{
		key:  key,
		data: deepCopy(data),
	}
	return deepCopy(data), false, nil
}

// Invalidate 手动使 path 对应的缓存条目失效（若存在）。
// 注意：失效仅基于当前 path 经 statKey 得到的键；若 path 当前 stat 出错，
// 其键为空、缓存中无对应条目，本调用为无副作用的 no-op。
func (c *Cache) Invalidate(path string) {
	key, ok := statKey(path)
	if !ok {
		return
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.items, key)
}

// Stats 返回累积的命中数与未命中数。
func (c *Cache) Stats() (hits, misses int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.hits, c.misses
}

// deepCopy 返回 b 的一份独立拷贝；b 为空时返回 nil。
func deepCopy(b []byte) []byte {
	if b == nil {
		return nil
	}
	out := make([]byte, len(b))
	copy(out, b)
	return out
}
