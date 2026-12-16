// Package eggrepo —— 蛋仓的最小实现（设计稿 §32 / §36.4 / §38.3 · G5 的地基）。
//
// 布局（对齐 HF 缓存语义，见 §31.2b）：
//
//	<root>/refs/<name>              一行 commit id（可移动的 alias / 分支）
//	<root>/snapshots/<commit>/tree.json   该提交的树（只放指针，不复制内容）
//	<root>/blobs/<前2hex>/<sha256>  内容寻址的对象（蛋文件本体按此落）
//	<root>/commits/<commit>.json    提交元信息（父提交 / 消息 / 时间 / 作者）
//
// 口径：
//   - **模型永不变**：同一个 model_sha 永远指向同一批 blob；改引擎/契约只增新提交。
//   - **先拉后推**：本包只提供原子写（tmp+rename）与 ref 的 CAS 更新，同步策略在上层。
//   - **冲突拒合**：CAS 失败即拒，不覆盖别人的 ref（§38.3）。
package eggrepo

import (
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

// ErrRefConflict —— ref 已被别人推进（CAS 失败）。上层必须**拒合**而不是覆盖。
var ErrRefConflict = errors.New("ref 已被并发推进（CAS 失败）⇒ 拒合")

// Repo 一个蛋仓实例。
type Repo struct {
	Root string
}

// Open 打开（必要时创建）一个蛋仓。
func Open(root string) (*Repo, error) {
	for _, d := range []string{"refs", "snapshots", "blobs", "commits"} {
		if err := os.MkdirAll(filepath.Join(root, d), 0o755); err != nil {
			return nil, err
		}
	}
	return &Repo{Root: root}, nil
}

// PutFile 把一个文件按内容寻址写进 blobs（幂等：已存在则直接返回摘要）。
func (r *Repo) PutFile(path string) (sum string, size int64, err error) {
	f, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return "", 0, err
	}
	sum = hex.EncodeToString(h.Sum(nil))
	dst := r.blobPath(sum)
	if _, statErr := os.Stat(dst); statErr == nil {
		return sum, n, nil // 幂等命中
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return "", 0, err
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return "", 0, err
	}
	tmp := dst + ".tmp"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
	if err != nil {
		return "", 0, err
	}
	if _, err := io.Copy(out, f); err != nil {
		out.Close()
		os.Remove(tmp)
		return "", 0, err
	}
	if err := out.Sync(); err != nil {
		out.Close()
		os.Remove(tmp)
		return "", 0, err
	}
	if err := out.Close(); err != nil {
		os.Remove(tmp)
		return "", 0, err
	}
	if err := os.Rename(tmp, dst); err != nil {
		os.Remove(tmp)
		return "", 0, err
	}
	return sum, n, nil
}

// CommitMeta —— 提交元信息（进 commits/<id>.json）。
type CommitMeta struct {
	Commit    string            `json:"commit"`
	Parent    string            `json:"parent,omitempty"`
	Author    string            `json:"author,omitempty"`
	Message   string            `json:"message,omitempty"`
	CreatedAt string            `json:"created_at"`
	Tree      map[string]string `json:"tree"` // 名 → blob sha（model/engine/sysroot/contract…）
}

// Commit 写一个新提交；tree 是「子树名 → blob 摘要」。返回 commit id。
//
// commit id = sha256(parent|tree 排序串|message|created_at) —— 同一输入重复提交得到同一 id（可复算）。
func (r *Repo) Commit(parent, author, message string, tree map[string]string) (string, error) {
	names := make([]string, 0, len(tree))
	for k := range tree {
		names = append(names, k)
	}
	sort.Strings(names)
	var b strings.Builder
	b.WriteString(parent)
	for _, n := range names {
		b.WriteString("|")
		b.WriteString(n)
		b.WriteString("=")
		b.WriteString(tree[n])
	}
	created := time.Now().UTC().Format(time.RFC3339)
	// ★ 只把语义输入计入 id（父 + 树 + 消息）：同一内容重复提交得到**同一 commit**，
	// 时间戳只进元数据 ⇒ 蛋仓可复算（§26 「模型不变」的另一半）。
	b.WriteString("|" + message)
	sum := sha256.Sum256([]byte(b.String()))
	id := hex.EncodeToString(sum[:])

	meta := CommitMeta{Commit: id, Parent: parent, Author: author, Message: message, CreatedAt: created, Tree: tree}
	if err := r.writeJSON(filepath.Join(r.Root, "commits", id+".json"), meta); err != nil {
		return "", err
	}
	if err := r.writeJSON(filepath.Join(r.Root, "snapshots", id, "tree.json"), meta); err != nil {
		return "", err
	}
	return id, nil
}

// Resolve 把 ref 名或 commit 前缀解析成完整 commit id。
func (r *Repo) Resolve(name string) (string, error) {
	p := filepath.Join(r.Root, "refs", name)
	if b, err := os.ReadFile(p); err == nil {
		if id := strings.TrimSpace(string(b)); id != "" {
			return id, nil
		}
	}
	// 前缀匹配
	ents, err := os.ReadDir(filepath.Join(r.Root, "commits"))
	if err != nil {
		return "", fmt.Errorf("未知 ref/commit：%s", name)
	}
	var hits []string
	for _, e := range ents {
		id := strings.TrimSuffix(e.Name(), ".json")
		if strings.HasPrefix(id, name) {
			hits = append(hits, id)
		}
	}
	switch len(hits) {
	case 1:
		return hits[0], nil
	case 0:
		return "", fmt.Errorf("未知 ref/commit：%s", name)
	default:
		return "", fmt.Errorf("commit 前缀 %s 有 %d 个候选 ⇒ 请给更长的前缀", name, len(hits))
	}
}

// SetRefCAS 把 ref 从 expectOld 推进到 newCommit；expectOld 为空表示「必须不存在」。
// 并发下失败返回 ErrRefConflict（上层拒合，不覆盖）。
func (r *Repo) SetRefCAS(name, expectOld, newCommit string) error {
	p := filepath.Join(r.Root, "refs", name)
	cur := ""
	if b, err := os.ReadFile(p); err == nil {
		cur = strings.TrimSpace(string(b))
	}
	if cur != expectOld {
		return ErrRefConflict
	}
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, []byte(newCommit+"\n"), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}

// Refs 列出所有 ref 及其 commit。
func (r *Repo) Refs() (map[string]string, error) {
	ents, err := os.ReadDir(filepath.Join(r.Root, "refs"))
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for _, e := range ents {
		if e.IsDir() || strings.HasSuffix(e.Name(), ".tmp") {
			continue
		}
		b, err := os.ReadFile(filepath.Join(r.Root, "refs", e.Name()))
		if err != nil {
			continue
		}
		out[e.Name()] = strings.TrimSpace(string(b))
	}
	return out, nil
}

// GC 删除没有被任何 ref 或 pin 引用的 blob，返回删除数。
//
// pin 传「必须保留的 blob 摘要」集合（如正在挂载的蛋、@stable 指向的树）。
func (r *Repo) GC(pin map[string]bool) (int, error) {
	keep := map[string]bool{}
	refs, _ := r.Refs()
	for _, id := range refs {
		r.collectTreeBlobs(id, keep)
	}
	for k := range pin {
		keep[k] = true
	}
	removed := 0
	err := filepath.Walk(filepath.Join(r.Root, "blobs"), func(p string, fi os.FileInfo, err error) error {
		if err != nil || fi.IsDir() {
			return err
		}
		name := fi.Name()
		if strings.HasSuffix(name, ".tmp") {
			os.Remove(p)
			removed++
			return nil
		}
		if !keep[name] {
			if os.Remove(p) == nil {
				removed++
			}
		}
		return nil
	})
	return removed, err
}

func (r *Repo) collectTreeBlobs(commit string, keep map[string]bool) {
	b, err := os.ReadFile(filepath.Join(r.Root, "commits", commit+".json"))
	if err != nil {
		return
	}
	var m CommitMeta
	if json.Unmarshal(b, &m) != nil {
		return
	}
	for _, sha := range m.Tree {
		keep[sha] = true
	}
	if m.Parent != "" {
		r.collectTreeBlobs(m.Parent, keep)
	}
}

func (r *Repo) blobPath(sum string) string {
	pre := sum
	if len(pre) > 2 {
		pre = pre[:2]
	}
	return filepath.Join(r.Root, "blobs", pre, sum)
}

func (r *Repo) writeJSON(p string, v any) error {
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}

// TreeOf 取某提交的树（名 → blob sha）。不存在返回 nil,false。
func (r *Repo) TreeOf(commit string) (map[string]string, bool) {
	b, err := os.ReadFile(filepath.Join(r.Root, "commits", commit+".json"))
	if err != nil {
		return nil, false
	}
	var m CommitMeta
	if json.Unmarshal(b, &m) != nil || m.Tree == nil {
		return nil, false
	}
	return m.Tree, true
}

// OrphanBlobs —— 列出**没有任何 ref（及其父链）引用**的 blob 文件路径。
//
// 与 GC 共用同一判据（干跑与真删必须一致，否则「说删 N 个」与「真删几个」会对不上）。
func OrphanBlobs(r *Repo) ([]string, error) {
	keep := map[string]bool{}
	refs, err := r.Refs()
	if err != nil {
		return nil, err
	}
	for _, id := range refs {
		r.collectTreeBlobs(id, keep)
	}
	var out []string
	err = filepath.Walk(filepath.Join(r.Root, "blobs"), func(p string, fi os.FileInfo, err error) error {
		if err != nil || fi.IsDir() {
			return err
		}
		if strings.HasSuffix(fi.Name(), ".tmp") || !keep[fi.Name()] {
			out = append(out, p)
		}
		return nil
	})
	return out, err
}
