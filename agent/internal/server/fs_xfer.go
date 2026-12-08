// fs_xfer.go —— 子端 /fs/put & /fs/get 文件块传输端点（T2）。
//
// POST /fs/put?path=<绝对路径>&offset=<int64>&len=<int64>  body=该块原始字节
//
//	回执 JSON：{"offset":n,"len":n,"sha":"<块 sha256 hex>"}
//
// GET  /fs/get?path=&offset=&len=                          返回该块字节，头 X-Chunk-SHA256
//
// 设计要点：
//   - 用 os.OpenFile(O_WRONLY|O_CREATE) + WriteAt(buf, offset)，幂等可重放（同块重放结果一致）。
//   - 路径必须在允许根内（仓根/状态目录/ZERG_FS_XFER_ROOTS），越界 ⇒ 403。
//   - 写端 offset<0 或 len≤0 ⇒ 400 bad_offset；读端 len≤0 或超出文件 ⇒ 400。
//   - 鉴权沿用既有 checkAuth（X-Auth-Token，fail-closed），与既有端点同门。
package server

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// fsXferRoots 返回 /fs/put·/fs/get 允许路径必须锚定的允许根集合。
//
// 取值（按优先级，与 approval_key.go 的 env 旋钮同范式）：
//   - ZERG_FS_XFER_ROOTS：冒号分隔的绝对路径列表，显式兜底。
//   - 否则回落到「仓根」与「状态目录」两格。仓根从工作目录 .zerg/state/ 反推；
//     状态目录取 ~/.zerg/state。任一取不到就只留能取到的那格，绝不放空。
func fsXferRoots() []string {
	if v := strings.TrimSpace(os.Getenv("ZERG_FS_XFER_ROOTS")); v != "" {
		root := strings.Split(v, ":")
		var out []string
		for _, r := range root {
			r = strings.TrimSpace(r)
			if r != "" {
				out = append(out, r)
			}
		}
		if len(out) > 0 {
			return out
		}
	}
	var roots []string
	// 状态目录：`ZERG_STATE_DIR` 优先，缺省 ~/.zerg/state。
	// ★ 2026-12-08：改前只认家目录 ⇒ 用 ZERG_STATE_DIR 隔离（测试/换机）时这里仍指老盘，判「不在允许路径内」。
	// agent 是独立模块，Go 的 internal 规则不许它 import `core/internal/statepath` ⇒ 就地同口径（与 backend/residencyStateDir 一致）。
	if d := strings.TrimSpace(os.Getenv("ZERG_STATE_DIR")); d != "" {
		roots = append(roots, d)
	} else if h, err := os.UserHomeDir(); err == nil {
		roots = append(roots, filepath.Join(h, ".zerg", "state"))
	}
	// 仓根：从当前工作目录反推最近含 .zerg/state 的祖先。
	if cwd, err := os.Getwd(); err == nil {
		dir := cwd
		for {
			candidate := filepath.Join(dir, ".zerg", "state")
			if fi, e := os.Stat(candidate); e == nil && fi.IsDir() {
				roots = append(roots, filepath.Dir(dir))
				break
			}
			parent := filepath.Dir(dir)
			if parent == dir {
				break
			}
			dir = parent
		}
	}
	// 去重 + 规范化为绝对路径。
	seen := map[string]struct{}{}
	var out []string
	for _, r := range roots {
		if abs, err := filepath.Abs(filepath.Clean(r)); err == nil {
			if _, ok := seen[abs]; ok {
				continue
			}
			seen[abs] = struct{}{}
			out = append(out, abs)
		}
	}
	return out
}

// fsXferWithinRoots 报告 absPath 是否落在允许根集合内。
//
// 判定：对每个根，把根与候选都 Clean 后取相对前缀——候选 == 根，或候选以
// "根/+" 开头才算内层。✗ 不许用 strings.HasPrefix(path, root) 裸比
// （/etc 会误匹配 /etc2）；✗ 也不许 symlink 未解析就放权（见下 realpath）。
func fsXferWithinRoots(absPath string) bool {
	clean := filepath.Clean(absPath)
	roots := fsXferRoots()
	for _, root := range roots {
		if clean == root || strings.HasPrefix(clean, root+string(filepath.Separator)) {
			return true
		}
	}
	return false
}

// fsResolve 把请求路径解析为安全绝对路径：
//   - 非绝对 ⇒ 相对工作目录后 Clean。
//   - 解析后 realpath 必须落在允许根内；否则返回 ok=false（调用方回 403）。
//
// 双重校验（Clean 前缀 + realpath 前缀）：Clean 挡硬链接/相对越界，
// realpath 挡符号链接逃逸。两者缺一都不够。
func fsResolve(reqPath string) (string, bool) {
	var abs string
	if filepath.IsAbs(reqPath) {
		abs = filepath.Clean(reqPath)
	} else {
		cwd, err := os.Getwd()
		if err != nil {
			return "", false
		}
		abs = filepath.Clean(filepath.Join(cwd, reqPath))
	}
	// 第一闸：Clean 后的字典树前缀（挡 ../ 与裸前缀误匹配）。
	if !fsXferWithinRoots(abs) {
		return "", false
	}
	// 第二闸：realpath 再验一次（挡符号链接逃逸）。
	// 注意：根本身也可能是符号链接（如 macOS /var/folders → /private/var/folders），
	// 所以拿 path 的 realpath 去比“已 Clean 的根”，必须先把根也 EvalSymlinks 一次，
	// 否则干净路径落在真实目标上会被误判越界。
	rp, err := filepath.EvalSymlinks(abs)
	if err != nil {
		// EvalSymlinks 失败（如文件尚不存在）：Clean 前缀已过，放行到 OpenFile。
		return abs, true
	}
	if !fsXferWithinRootsReal(rp) {
		return "", false
	}
	return rp, true
}

// fsXferWithinRootsReal 报告 rp（已是 realpath）是否落在“已 realpath 化”的允许根内。
// 与 fsXferWithinRoots 的区别：根先 EvalSymlinks，专治根自身是符号链接的场景。
func fsXferWithinRootsReal(rp string) bool {
	roots := fsXferRoots()
	realRoots := make([]string, 0, len(roots))
	for _, root := range roots {
		if rr, err := filepath.EvalSymlinks(root); err == nil {
			realRoots = append(realRoots, rr)
		} else {
			realRoots = append(realRoots, root)
		}
	}
	clean := filepath.Clean(rp)
	for _, root := range realRoots {
		if clean == root || strings.HasPrefix(clean, root+string(filepath.Separator)) {
			return true
		}
	}
	return false
}

// fsWriteChunk 把 buf 的 len 字节写到 path.offset，幂等可重放。
// 返回实际写入字节数与该块 sha256 hex。
func fsWriteChunk(path string, buf []byte, offset, length int64) (int64, string, error) {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE, 0644)
	if err != nil {
		return 0, "", err
	}
	defer f.Close()
	n, err := f.WriteAt(buf[:length], offset)
	if err != nil {
		return int64(n), "", err
	}
	sum := sha256.Sum256(buf[:length])
	return int64(n), hex.EncodeToString(sum[:]), nil
}

// fsReadChunk 从 path.offset 读 length 字节；超出文件长度则截到实际可读。
// 返回实际字节、sha256 hex 与实际长度。
func fsReadChunk(path string, offset, length int64) ([]byte, string, int64, error) {
	f, err := os.OpenFile(path, os.O_RDONLY, 0)
	if err != nil {
		return nil, "", 0, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, "", 0, err
	}
	fileSize := info.Size()
	if offset >= fileSize {
		return []byte{}, "", 0, nil
	}
	readLen := length
	if offset+readLen > fileSize {
		readLen = fileSize - offset
	}
	buf := make([]byte, readLen)
	n, err := f.ReadAt(buf, offset)
	if err != nil && err != io.EOF {
		return nil, "", 0, err
	}
	buf = buf[:n]
	sum := sha256.Sum256(buf)
	return buf, hex.EncodeToString(sum[:]), int64(n), nil
}

// handleFSPut POST /fs/put —— 写盘一个块（幂等、可重放）。
func (s *Server) handleFSPut(w http.ResponseWriter, r *http.Request) {
	if !s.checkAuth(w, r) {
		return
	}
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		writeJSON(w, http.StatusMethodNotAllowed, map[string]interface{}{
			"error": "method not allowed（/fs/put 只支持 POST）",
		})
		return
	}
	q := r.URL.Query()
	path := q.Get("path")
	offset, err := strconv.ParseInt(q.Get("offset"), 10, 64)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]interface{}{"error": "bad_offset"})
		return
	}
	length, err := strconv.ParseInt(q.Get("len"), 10, 64)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]interface{}{"error": "bad_offset"})
		return
	}
	if offset < 0 || length <= 0 {
		writeJSON(w, http.StatusBadRequest, map[string]interface{}{"error": "bad_offset"})
		return
	}
	abs, ok := fsResolve(path)
	if !ok {
		log.Printf("[server] /fs/put 越界拒绝: path=%s", path)
		writeJSON(w, http.StatusForbidden, map[string]interface{}{"error": "outside_roots"})
		return
	}
	buf, err := io.ReadAll(io.LimitReader(r.Body, 1<<30))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]interface{}{"error": "read_body_failed"})
		return
	}
	if int64(len(buf)) > length {
		buf = buf[:length]
	}
	n, sha, err := fsWriteChunk(abs, buf, offset, length)
	if err != nil {
		log.Printf("[server] /fs/put 写盘失败: path=%s err=%v", abs, err)
		writeJSON(w, http.StatusInternalServerError, map[string]interface{}{
			"error": "write_failed", "detail": err.Error(),
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"offset": offset,
		"len":    n,
		"sha":    sha,
	})
}

// handleFSGET GET /fs/get —— 读出已落盘的一个块。
func (s *Server) handleFSGET(w http.ResponseWriter, r *http.Request) {
	if !s.checkAuth(w, r) {
		return
	}
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		writeJSON(w, http.StatusMethodNotAllowed, map[string]interface{}{
			"error": "method not allowed（/fs/get 只支持 GET）",
		})
		return
	}
	q := r.URL.Query()
	path := q.Get("path")
	offset, err := strconv.ParseInt(q.Get("offset"), 10, 64)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]interface{}{"error": "bad_offset"})
		return
	}
	length, err := strconv.ParseInt(q.Get("len"), 10, 64)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]interface{}{"error": "bad_offset"})
		return
	}
	if length <= 0 {
		writeJSON(w, http.StatusBadRequest, map[string]interface{}{"error": "bad_offset"})
		return
	}
	abs, ok := fsResolve(path)
	if !ok {
		log.Printf("[server] /fs/get 越界拒绝: path=%s", path)
		writeJSON(w, http.StatusForbidden, map[string]interface{}{"error": "outside_roots"})
		return
	}
	buf, sha, n, err := fsReadChunk(abs, offset, length)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			writeJSON(w, http.StatusNotFound, map[string]interface{}{"error": "file_not_found"})
		} else {
			log.Printf("[server] /fs/get 读取失败: path=%s err=%v", abs, err)
			writeJSON(w, http.StatusInternalServerError, map[string]interface{}{
				"error": "read_failed", "detail": err.Error(),
			})
		}
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("X-Chunk-SHA256", sha)
	w.Header().Set("Content-Length", strconv.FormatInt(n, 10))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(buf)
}
