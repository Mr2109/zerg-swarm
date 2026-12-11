package codeopt

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Rollback records the original state for undo.
type Rollback struct {
	File   string `json:"file"`
	SHA256 string `json:"sha256"`
	Line   int    `json:"line"`
}

// Candidate is the JSON schema (§6.1) for a code-optimization candidate.
type Candidate struct {
	ID                   string            `json:"id"`
	UnitKey              string            `json:"unit_key"`
	File                 string            `json:"file"`
	Symbol               string            `json:"symbol"`
	PatchPath            string            `json:"patch_path"`
	LocBefore            int               `json:"loc_before"`
	LocAfter             int               `json:"loc_after"`
	ComplexityBefore     int               `json:"complexity_before"`
	ComplexityAfter      int               `json:"complexity_after"`
	FileComplexityBefore int               `json:"file_complexity_before"`
	FileComplexityAfter  int               `json:"file_complexity_after"`
	Rollback             Rollback          `json:"rollback"`
	Criteria             map[string]string `json:"criteria"`
	ValueScore           int               `json:"value_score"`
	Status               string            `json:"status"`
	CreatedAt            string            `json:"created_at"`
}

// Validate checks required fields and lists ALL missing items.
func (c Candidate) Validate() error {
	var missing []string
	if c.ID == "" {
		missing = append(missing, "id")
	}
	if c.File == "" {
		missing = append(missing, "file")
	}
	if c.Symbol == "" {
		missing = append(missing, "symbol")
	}
	if c.PatchPath == "" {
		missing = append(missing, "patch_path")
	}
	if c.Rollback.SHA256 == "" {
		missing = append(missing, "rollback.sha256")
	}
	if len(missing) > 0 {
		return fmt.Errorf("missing required fields: %s", strings.Join(missing, ", "))
	}

	// status 枚举（R2 审阅 #1）：非法状态会让状态机判断失真。
	switch c.Status {
	case "pending", "patched", "pooled", "applied", "rejected", "":
	default:
		return fmt.Errorf("invalid status %q (want pending|patched|pooled|applied|rejected)", c.Status)
	}

	// 判据字典：键必须形如 C1..C12（可带 ·F1/·F2/·F3），值必须 pass|fail|skip。
	for k, v := range c.Criteria {
		if _, ok := criteriaKeyRe[k]; !ok {
			return fmt.Errorf("unknown criteria key %q", k)
		}
		// ★ 允许带原因（"fail: ..."/"unknown: ..."）与第四态 unknown。
		// 为什么必须有 unknown：有些判据依赖本机没有的工具（如 gocognit），
		// 算不出来时写 0 或写 pass 都是造假 —— 只许如实写 unknown + 原因。
		if !(strings.HasPrefix(v, "pass") || strings.HasPrefix(v, "fail") ||
			strings.HasPrefix(v, "skip") || strings.HasPrefix(v, "unknown")) {
			return fmt.Errorf("criteria %s has invalid value %q (want pass|fail|skip|unknown，可带 ': 原因')", k, v)
		}
	}
	// pooled = 判据全绿、待人复核 ⇒ 必须 C1..C12 齐（R2 审阅 #1 / 稿 §6.1）。
	if c.Status == "pooled" {
		var absent []string
		for _, k := range criteriaRequired {
			if _, ok := c.Criteria[k]; !ok {
				absent = append(absent, k)
			}
		}
		if len(absent) > 0 {
			return fmt.Errorf("status=pooled requires criteria %s", strings.Join(absent, ", "))
		}
	}
	return nil
}

// criteriaKeyRe 是合法判据键集：C1..C12，C7 可带聚合子码 ·F1/·F2/·F3。
var criteriaKeyRe = func() map[string]struct{} {
	m := make(map[string]struct{}, 16)
	for i := 1; i <= 12; i++ {
		m[fmt.Sprintf("C%d", i)] = struct{}{}
	}
	for _, f := range []string{"C7·F1", "C7·F2", "C7·F3"} {
		m[f] = struct{}{}
	}
	return m
}()

// criteriaRequired 是 status=pooled 时必须齐的键。
var criteriaRequired = func() []string {
	out := make([]string, 0, 12)
	for i := 1; i <= 12; i++ {
		out = append(out, fmt.Sprintf("C%d", i))
	}
	return out
}()

// DedupKey returns file + "|" + symbol + "|" + sha256(patch content).
// If patch content is unreadable, falls back to patch_path.
func (c Candidate) DedupKey() string {
	content, err := os.ReadFile(c.PatchPath)
	if err != nil {
		return c.File + "|" + c.Symbol + "|" + c.PatchPath
	}
	h := sha256.Sum256(content)
	return c.File + "|" + c.Symbol + "|" + fmt.Sprintf("%x", h)
}

// SaveCandidate writes <dir>/candidates/<id>.json with stable field order.
// Overwrites existing file with same id.
func SaveCandidate(dir string, c Candidate) (string, error) {
	if err := c.Validate(); err != nil {
		return "", err
	}
	candDir := filepath.Join(dir, "candidates")
	if err := os.MkdirAll(candDir, 0755); err != nil {
		return "", err
	}
	// patch 归一化（R2 审阅 #2）：能读到就复制到 <dir>/patches/<id>.patch，
	// 让 DedupKey 永远按内容算，不因路径不同把同一候选算成两条。
	if content, rerr := os.ReadFile(c.PatchPath); rerr == nil {
		patchDir := filepath.Join(dir, "patches")
		if err := os.MkdirAll(patchDir, 0o755); err != nil {
			return "", err
		}
		canonical := filepath.Join(patchDir, c.ID+".patch")
		if err := writeFileAtomic(canonical, content); err != nil {
			return "", err
		}
		c.PatchPath = canonical
	}

	outPath := filepath.Join(candDir, c.ID+".json")
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return "", err
	}
	// 原子写（R2 审阅 #3）：tmp + rename，进程中途死不会留半截 JSON。
	if err := writeFileAtomic(outPath, data); err != nil {
		return "", err
	}
	return outPath, nil
}

// writeFileAtomic 同目录写 tmp 再 rename —— rename 在同一文件系统内是原子的。
func writeFileAtomic(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, path)
}

// LoadCandidate reads a single candidate by id.
func LoadCandidate(dir, id string) (Candidate, error) {
	path := filepath.Join(dir, "candidates", id+".json")
	data, err := os.ReadFile(path)
	if err != nil {
		return Candidate{}, err
	}
	var c Candidate
	if err := json.Unmarshal(data, &c); err != nil {
		return Candidate{}, err
	}
	return c, nil
}

// ListCandidates returns all candidates in <dir>/candidates/, sorted by id.
func ListCandidates(dir string) ([]Candidate, error) {
	candDir := filepath.Join(dir, "candidates")
	entries, err := os.ReadDir(candDir)
	if err != nil {
		return nil, err
	}
	var result []Candidate
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(candDir, e.Name()))
		if err != nil {
			continue
		}
		var c Candidate
		if err := json.Unmarshal(data, &c); err != nil {
			continue
		}
		result = append(result, c)
	}
	sort.Slice(result, func(i, j int) bool {
		return result[i].ID < result[j].ID
	})
	return result, nil
}
