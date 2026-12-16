package main

// family_fs_push.go —— `zerg fs push`（T3a · 跨机推送单件）
//
// 口径（设计稿 v0.4 §3）：
//   - **双向白名单**：本机源必须落在允许根内（与 fs read/write 同一套 `fsToolResolveAllowedPath`）；
//     远端目标由子端 `/fs/put` 自己判（这里不代替、也不信客户端结论）。
//   - 分块 32 MiB，逐块 `POST /fs/put?path=&offset=&len=`，回执 sha 与本地块 sha 不符 ⇒ 退码 4。
//   - `--dry-run` 零网络零落盘：只打印计划件。
//   - 真跑要 `--yes`（D2）。

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
)

const fsPushChunkSize = 32 << 20

// fsPushSplitHostPath —— 拆 `<机器>:<远端路径>`；无冒号 ⇒ ok=false。
func fsPushSplitHostPath(s string) (host, path string, ok bool) {
	i := strings.Index(s, ":")
	if i <= 0 || i+1 >= len(s) {
		return "", "", false
	}
	return s[:i], s[i+1:], true
}

// fsPushToken —— 子端令牌：先看 `ZERG_TOKEN`，再看 `--token-file`。
func fsPushToken(inv *invocation) string {
	if t := strings.TrimSpace(os.Getenv("ZERG_TOKEN")); t != "" {
		return t
	}
	if fs := inv.flagVal("--token-file"); fs != "" {
		b, err := os.ReadFile(fs)
		if err == nil {
			return strings.TrimSpace(string(b))
		}
	}
	return ""
}

func cmdFSPush(inv *invocation, stdout, stderr io.Writer) int {
	if len(inv.args) != 2 {
		inv.setErr("usage", "bad_arity", "`fs push` 收两枚：<本机件> <机器>:<远端路径>")
		fmt.Fprintf(stderr, "%s: `fs push` 收**两枚**参数（收到 %d）⇒ 退码 2\n用法：%s fs push <本机件> <机器>:<远端路径> [--port N] [--dry-run | --yes]\n",
			progName, len(inv.args), progName)
		return exitUsage
	}
	src, dstSpec := inv.args[0], inv.args[1]
	host, dstPath, ok := fsPushSplitHostPath(dstSpec)
	if !ok {
		fmt.Fprintf(stderr, "%s: 目标要写成 `<机器>:<远端路径>`（例 `worker:/data/a.bin`），收到 %q ⇒ 退码 2\n", progName, dstSpec)
		return exitUsage
	}

	root, rc := fsToolRoot(inv, stderr)
	if rc != exitOK {
		return rc
	}
	sibName, sibRoot, rc := fsToolSibling(inv, stderr, root)
	if rc != exitOK {
		return rc
	}
	abs, _, _, _, rc := fsToolResolveAllowedPath(inv, stderr, root, sibName, sibRoot, src,
		fsResolveOpts{face: "fs push"})
	if rc != exitOK {
		// 解析面把「越界」按用法错（2）报；fs push 口径要 3（白名单越界）—— 参数个数已在上面单独判过。
		return exitWhitelist
	}

	st, err := os.Stat(abs)
	if err != nil || st.IsDir() {
		fmt.Fprintf(stderr, "%s: 源件不可读（%v）⇒ 退码 1\n", progName, err)
		return 1
	}

	port := "8100"
	if ps := inv.flagVal("--port"); ps != "" {
		port = ps
	}

	if inv.dryRun {
		fmt.Fprintf(stdout, "计划件（--dry-run · 零网络零落盘）\n")
		fmt.Fprintf(stdout, "  src   = %s\n", abs)
		fmt.Fprintf(stdout, "  dst   = %s:%s\n", host, dstPath)
		fmt.Fprintf(stdout, "  bytes = %d\n", st.Size())
		fmt.Fprintf(stdout, "  块大小 = %d 字节 ⇒ %d 块\n", fsPushChunkSize,
			(st.Size()+fsPushChunkSize-1)/fsPushChunkSize)
		return exitOK
	}
	if !inv.yes {
		fmt.Fprintf(stderr, "%s: 真跑要 `--yes`（D2 · 会往 %s 写件）⇒ 退码 2\n", progName, host)
		return exitUsage
	}

	token := fsPushToken(inv)
	if token == "" {
		fmt.Fprintf(stderr, "%s: 取不到子端令牌（`ZERG_TOKEN` 或 `--token-file`）⇒ 退码 6\n", progName)
		return exitAuthFailed
	}

	f, err := os.Open(abs)
	if err != nil {
		fmt.Fprintf(stderr, "%s: 打开源件失败（%v）⇒ 退码 1\n", progName, err)
		return 1
	}
	defer f.Close()

	base := "http://" + host + ":" + port
	cli := &http.Client{Timeout: 5 * time.Minute}
	buf := make([]byte, fsPushChunkSize)
	var off int64
	total := st.Size()
	whole := sha256.New()

	for off < total {
		n, rerr := io.ReadFull(f, buf)
		if n == 0 {
			if rerr == io.EOF || rerr == io.ErrUnexpectedEOF {
				break
			}
			fmt.Fprintf(stderr, "%s: 读源件失败（%v）⇒ 退码 1\n", progName, rerr)
			return 1
		}
		chunk := buf[:n]
		localSum := sha256.Sum256(chunk)
		localHex := hex.EncodeToString(localSum[:])
		whole.Write(chunk)

		q := fmt.Sprintf("%s/fs/put?path=%s&offset=%d&len=%d",
			base, urlQueryEscape(dstPath), off, n)
		req, _ := http.NewRequest(http.MethodPost, q, bytes.NewReader(chunk))
		req.Header.Set("X-Auth-Token", token)
		req.Header.Set("Content-Type", "application/octet-stream")
		resp, perr := cli.Do(req)
		if perr != nil {
			fmt.Fprintf(stderr, "%s: 子端 /fs/put 失败（%v · host=%s）⇒ 退码 1\n", progName, perr, host)
			return 1
		}
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		resp.Body.Close()
		if resp.StatusCode == http.StatusForbidden {
			fmt.Fprintf(stderr, "%s: 子端判越界（HTTP 403 · 远端白名单）⇒ 退码 3\n", progName)
			return exitWhitelist
		}
		if resp.StatusCode == http.StatusUnauthorized {
			fmt.Fprintf(stderr, "%s: 子端鉴权失败（HTTP 401）⇒ 退码 6\n", progName)
			return exitAuthFailed
		}
		if resp.StatusCode != http.StatusOK {
			fmt.Fprintf(stderr, "%s: 子端返回 HTTP %d（%s）⇒ 退码 1\n", progName, resp.StatusCode, strings.TrimSpace(string(body)))
			return 1
		}
		var rr struct {
			SHA string `json:"sha"`
		}
		_ = json.Unmarshal(body, &rr)
		if rr.SHA != "" && rr.SHA != localHex {
			fmt.Fprintf(stderr, "%s: 块 offset=%d 校验不符（本地 %s · 子端 %s）⇒ 退码 4\n",
				progName, off, localHex[:12], rr.SHA[:min(len(rr.SHA), 12)])
			return 4
		}
		if true {
			fmt.Fprintf(stderr, "进度 %d/%d 字节（%d%%）\n", off+int64(n), total, (off+int64(n))*100/maxInt64(total, 1))
		}
		off += int64(n)
	}

	sumSrc := hex.EncodeToString(whole.Sum(nil))
	fmt.Fprintf(stdout, "src=%s\n", abs)
	fmt.Fprintf(stdout, "dst=%s:%s\n", host, dstPath)
	fmt.Fprintf(stdout, "bytes=%d\n", off)
	fmt.Fprintf(stdout, "sha_src=%s\n", sumSrc)
	fmt.Fprintf(stdout, "sha_dst=-\n")
	_ = strconv.Itoa(0)
	return exitOK
}

func maxInt64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}

func urlQueryEscape(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') ||
			c == '-' || c == '_' || c == '.' || c == '~' || c == '/' {
			b.WriteByte(c)
			continue
		}
		fmt.Fprintf(&b, "%%%02X", c)
	}
	return b.String()
}
