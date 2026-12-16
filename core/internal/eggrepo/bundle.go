// bundle.go —— 蛋仓的「history 包」导出/导入（设计稿 §31.4 / §38.3 · G5 的最小同步载体）。
//
// 形态：单个文件，内部是一串**长度前缀 + 相对路径 + 内容**的记录（不压缩、不打 tar，
// 便于边读边校验、也便于出问题时用普通工具切开看）。
//
//	header: "ZEGBUNDLE1\n"
//	repeat: "<路径长度>\n<路径>\n<内容长度>\n<内容>"
//
// 只带 `refs/ + commits/ + snapshots/`（元数据）与调用方点名的 blob —— 大权重按需选择，
// 默认**不带 blob**（避免把 90G 权重塞进"同步包"里）。
package eggrepo

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

const bundleMagic = "ZEGBUNDLE1\n"

// BundleOptions 导出选项。
type BundleOptions struct {
	// WithBlobs 是否把 blob 一起打进去（默认 false：历史包只带元数据）。
	WithBlobs bool
	// Refs 只导这些 ref（空 = 全部）。
	Refs []string
}

// ExportBundle 把仓的元数据（+可选 blob）导成一个文件，返回写入的记录数。
func (r *Repo) ExportBundle(dst string, opt BundleOptions) (int, error) {
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
	if err != nil {
		return 0, err
	}
	defer out.Close()
	bw := bufio.NewWriter(out)
	defer bw.Flush()
	if _, err := bw.WriteString(bundleMagic); err != nil {
		return 0, err
	}

	refs, err := r.Refs()
	if err != nil {
		return 0, err
	}
	want := map[string]bool{}
	for _, n := range opt.Refs {
		want[n] = true
	}
	seen := map[string]bool{}
	n := 0
	writeRec := func(rel string, data []byte) error {
		if _, err := fmt.Fprintf(bw, "%d\n%s\n%d\n", len(rel), rel, len(data)); err != nil {
			return err
		}
		if _, err := bw.Write(data); err != nil {
			return err
		}
		n++
		return nil
	}

	for name, commit := range refs {
		if len(want) > 0 && !want[name] {
			continue
		}
		b, err := os.ReadFile(filepath.Join(r.Root, "refs", name))
		if err != nil {
			continue
		}
		if err := writeRec("refs/"+name, b); err != nil {
			return n, err
		}
		if err := r.exportCommit(commit, seen, writeRec, opt.WithBlobs); err != nil {
			return n, err
		}
	}
	return n, nil
}

func (r *Repo) exportCommit(commit string, seen map[string]bool, write func(string, []byte) error, withBlobs bool) error {
	if commit == "" || seen[commit] {
		return nil
	}
	seen[commit] = true
	raw, err := os.ReadFile(filepath.Join(r.Root, "commits", commit+".json"))
	if err != nil {
		return nil // 缺提交体：跳过（导出是尽力而为，不因一条坏记录整体失败）
	}
	if err := write("commits/"+commit+".json", raw); err != nil {
		return err
	}
	if snap, err := os.ReadFile(filepath.Join(r.Root, "snapshots", commit, "tree.json")); err == nil {
		if err := write("snapshots/"+commit+"/tree.json", snap); err != nil {
			return err
		}
	}
	var m CommitMeta
	if json.Unmarshal(raw, &m) == nil {
		if withBlobs {
			for _, sum := range m.Tree {
				p := r.blobPath(sum)
				if b, err := os.ReadFile(p); err == nil {
					if err := write("blobs/"+sum, b); err != nil {
						return err
					}
				}
			}
		}
		if m.Parent != "" {
			return r.exportCommit(m.Parent, seen, write, withBlobs)
		}
	}
	return nil
}

// ImportBundle 把包里的记录写进本仓（幂等：已有同路径同内容则跳过），返回写入条数。
//
// 冲突口径（§38.3）：**不覆盖已有 ref**；若包里的 ref 与本仓不同，返回 ErrRefConflict 让上层裁决。
func (r *Repo) ImportBundle(src string) (int, error) {
	f, err := os.Open(src)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	br := bufio.NewReader(f)
	magic, err := br.ReadString('\n')
	if err != nil || magic != bundleMagic {
		return 0, fmt.Errorf("不是蛋仓包（magic=%q）", strings.TrimSpace(magic))
	}
	n := 0
	type refRec struct{ name, commit string }
	var pending []refRec
	for {
		line, err := br.ReadString('\n')
		if err == io.EOF {
			break
		}
		if err != nil {
			return n, err
		}
		pathLen, err := strconv.Atoi(strings.TrimSpace(line))
		if err != nil || pathLen <= 0 || pathLen > 4096 {
			return n, fmt.Errorf("包格式损坏（路径长度 %q）", strings.TrimSpace(line))
		}
		rel := make([]byte, pathLen)
		if _, err := io.ReadFull(br, rel); err != nil {
			return n, err
		}
		if _, err := br.ReadString('\n'); err != nil { // 路径后的换行
			return n, err
		}
		sizeLine, err := br.ReadString('\n')
		if err != nil {
			return n, err
		}
		size, err := strconv.Atoi(strings.TrimSpace(sizeLine))
		if err != nil || size < 0 {
			return n, fmt.Errorf("包格式损坏（内容长度 %q）", strings.TrimSpace(sizeLine))
		}
		data := make([]byte, size)
		if _, err := io.ReadFull(br, data); err != nil {
			return n, err
		}
		relStr := filepath.ToSlash(string(rel))
		if strings.Contains(relStr, "..") {
			return n, fmt.Errorf("包内路径非法（含 ..）：%s", relStr)
		}
		// ref 先挂起：祖先判定要读 commits，而包里 ref 可能排在 commits 之前
		// （实测踩过：先判 ref ⇒ 读不到父提交 ⇒ 一律判成分叉）。
		if strings.HasPrefix(relStr, "refs/") {
			pending = append(pending, refRec{name: strings.TrimPrefix(relStr, "refs/"), commit: strings.TrimSpace(string(data))})
			continue
		}
		dst := filepath.Join(r.Root, filepath.FromSlash(relStr))
		if strings.HasPrefix(relStr, "blobs/") {
			// 包内 blob 平铺成 blobs/<sha>，落盘时按内容寻址分目录
			sum := filepath.Base(relStr)
			if len(sum) < 4 {
				return n, fmt.Errorf("blob 名非法：%s", sum)
			}
			dst = r.blobPath(sum)
		}
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return n, err
		}
		if err := os.WriteFile(dst, data, 0o644); err != nil {
			return n, err
		}
		n++
	}
	// 所有 commits 已就位 ⇒ 再应用 refs（四态：同值/快进/保留/拒合）。
	for _, pr := range pending {
		pp := filepath.Join(r.Root, "refs", pr.name)
		var cur string
		if b, err := os.ReadFile(pp); err == nil {
			cur = strings.TrimSpace(string(b))
		}
		switch {
		case cur == pr.commit:
			continue
		case r.isAncestor(cur, pr.commit):
			if err := os.MkdirAll(filepath.Dir(pp), 0o755); err != nil {
				return n, err
			}
			if err := os.WriteFile(pp, []byte(pr.commit+"\n"), 0o644); err != nil {
				return n, err
			}
			n++
		case r.isAncestor(pr.commit, cur):
			continue
		default:
			return n, ErrRefConflict
		}
	}
	return n, nil
}

// isAncestor 判断 a 是否是 b 的祖先（含相等）。用于「先拉后推」的快进判定。
func (r *Repo) isAncestor(a, b string) bool {
	if a == "" {
		return true // 空 = 无父，视为任何提交的祖先
	}
	if a == b {
		return true
	}
	seen := map[string]bool{}
	cur := b
	for cur != "" && !seen[cur] {
		seen[cur] = true
		raw, err := os.ReadFile(filepath.Join(r.Root, "commits", cur+".json"))
		if err != nil {
			return false
		}
		var m CommitMeta
		if json.Unmarshal(raw, &m) != nil {
			return false
		}
		cur = m.Parent
		if cur == a {
			return true
		}
	}
	return false
}
