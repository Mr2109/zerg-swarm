// version_endpoint.go —— 子端只读版本面 `GET /version`。
//
// 动机（2026-12-12 实测）：`zerg doctor node --machine <机>` 只能去子端读 `VERSION` 与
// `bin/build-info.json`，而实测 pc01/pc02/edge-node/mini-node-1 **四台全「版本未接」**、mini-node-2 ssh 断
// ⇒ 「换件后各机是否同版」这件事当时**没有任何证据**。
// 有本端点就能一次核对机群：版本 · commit · 构建时刻 · 二进制大小/mtime · 构建机。
//
// 口径：只读、只回自报事实，**不猜**。读不到就落 `unknown`（✗ 不编版本）。
// 鉴权与其它端点同规（`checkAuth`）；`/version` 不含任何密钥/令牌信息。
package server

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// 鉴权：**本端点免令牌**（2026-12-12 拍板）。
//
//	理由①：它只回构建元数据（版本/commit/构建时刻/二进制大小），不含任何密钥、路径、业务数据；
//	理由②：唯一消费者是 `zerg doctor node` 的**只读 ssh 探针**，探针脚本经 `sh -s` 在目标机本地
//	       `curl 127.0.0.1:8100/version`，**无从携带各机令牌**（拼进 argv 会泄进 ps/日志）。
//	其余端点一律照旧 `checkAuth`（本端点是唯一例外，且只读）。
func (s *Server) handleVersion(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]interface{}{
			"error": "method not allowed（只读端点，仅支持 GET）",
		})
		return
	}
	out := map[string]interface{}{"schema": "zerg/v1"}
	if host, err := os.Hostname(); err == nil {
		out["host"] = host
	}
	// 编译期事实：同一份二进制在任何机器上都自报同一组 go 版本/平台，便于区分「件不同」还是「机器不同」。
	out["go_version"] = runtime.Version()
	out["goos"] = runtime.GOOS
	out["goarch"] = runtime.GOARCH

	if exe, err := os.Executable(); err == nil && exe != "" {
		dir := filepath.Dir(exe)
		out["binary"] = filepath.Base(exe)
		if st, serr := os.Stat(exe); serr == nil {
			out["binary_size"] = st.Size()
			out["binary_mtime"] = st.ModTime().UTC().Format(time.RFC3339)
		}
		// ① 部署面 VERSION（与 `bin/` 同级的上层 = 仓根/部署根）
		if v := readFirstLine(filepath.Join(dir, "..", "VERSION")); v != "" {
			out["version"] = v
		}
		// ② 构建面 build-info.json（真源字段：version/commit/build_time/origin/builder_host/src_fp）
		if b := readJSONMap(filepath.Join(dir, "build-info.json")); b != nil {
			for _, k := range []string{"version", "commit", "build_time", "origin", "builder_host", "src_fp", "src_fp_files"} {
				if v, ok := b[k]; ok {
					out[k] = v
				}
			}
			out["build_info"] = "bin/build-info.json"
		}
	}
	// ★ 2026-12-12（GAP-20261212-05）：**出处自校验** ——
	//   `commit` 来自 build-info.json（一个可单独拷贝的文件），而二进制可能是更早一次构建的
	//   ⇒ 会出现「旧件 + 新 build-info」的自报组合（实测 pc02 曾如此）。判据只比两个**本机现读**的
	//   事实：二进制的 mtime ⟷ build-info 的 build_time。
	//     · binary_mtime ≥ build_time ⇒ `ok`（先构建后写入 build-info 或同批）
	//     · binary_mtime < build_time ⇒ `mismatch`（件比它自报的构建时刻还旧 ⇒ 自报 commit 不可信）
	//     · 任一读不到 ⇒ `unknown`（✗ 不猜成 ok）
	out["provenance"] = provenanceVerdict(out["binary_mtime"], out["build_time"])
	// 兜底：读不到就是 unknown —— 明确表达「这台上没有版本证据」，绝不静默成某个版本号。
	if _, ok := out["version"]; !ok {
		out["version"] = "unknown"
	}
	if _, ok := out["commit"]; !ok {
		out["commit"] = "unknown"
	}
	writeJSON(w, http.StatusOK, out)
}

// provenanceVerdict —— 子端自报的出处是否可信（GAP-20261212-05）。
//
// 只比两个本机现读事实：二进制 mtime（os.Stat 现读）⟷ build-info 的 build_time（件里写的）。
// 口径：ok / mismatch / unknown 三态 —— 读不到就 unknown，✗ 不折成 ok。
func provenanceVerdict(binaryMtime, buildTime interface{}) string {
	bm, ok1 := binaryMtime.(string)
	bt, ok2 := buildTime.(string)
	if !ok1 || !ok2 || bm == "" || bt == "" {
		return "unknown"
	}
	tm, err1 := time.Parse(time.RFC3339, bm)
	tb, err2 := time.Parse(time.RFC3339, bt)
	if err1 != nil || err2 != nil {
		return "unknown"
	}
	if tm.Before(tb) {
		return "mismatch"
	}
	return "ok"
}

// readFirstLine —— 取件首行（缺件/读不出 ⇒ 空串）。
func readFirstLine(p string) string {
	b, err := os.ReadFile(p)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(strings.SplitN(string(b), "\n", 2)[0])
}

// readJSONMap —— 读一个 JSON 对象（缺件/坏件 ⇒ nil）。
func readJSONMap(p string) map[string]interface{} {
	b, err := os.ReadFile(p)
	if err != nil {
		return nil
	}
	var m map[string]interface{}
	if json.Unmarshal(b, &m) != nil {
		return nil
	}
	return m
}
