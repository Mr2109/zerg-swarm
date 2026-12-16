package main

// family_fs_pull.go —— `zerg fs pull`（T3b · 跨机只拉一件）
//
// 口径（设计稿 v0.4 §3）：
//   - 本机目标必须落在允许根内（与 fs read/write 同一套 `fsToolResolveAllowedPath`）；
//     远端源由子端 `/fs/get` 自己判（这里不代替、也不信客户端结论）。
//   - 分块 32 MiB，逐块 `GET /fs/get?path=&offset=&len=`，回执头 `X-Chunk-SHA256` 与本地块 sha 不符 ⇒ 退码 4。
//   - 先落 `<dst>.part`，拉到 EOF 后 `os.Rename` 原子替换，避免写到一半留半截件。
//   - `--dry-run` 零网络零落盘：只打印计划（src/dst/bytes=?）。
//   - 真跑要 `--yes`（D2）。

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

const fsPullChunkSize = 32 << 20

// fsPullSplitHostPath —— 拆 `<机器>:<远端路径>`；无冒号 ⇒ ok=false。
func fsPullSplitHostPath(s string) (host, path string, ok bool) {
	i := strings.Index(s, ":")
	if i <= 0 || i+1 >= len(s) {
		return "", "", false
	}
	return s[:i], s[i+1:], true
}

// fsPullToken —— 子端令牌：先看 `ZERG_TOKEN`，再看 `--token-file`。
func fsPullToken(inv *invocation) string {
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

func cmdFSPull(inv *invocation, stdout, stderr io.Writer) int {
	if len(inv.args) != 2 {
		inv.setErr("usage", "bad_arity", "`fs pull` 收两枚：`<机器>:<远端路径>` + 本机落点")
		fmt.Fprintf(stderr, "%s: `fs pull` 收**两枚**参数（收到 %d）⇒ 退码 2\n用法：%s fs pull <机器>:<远端路径> <本机落点> [--port N] [--dry-run | --yes]\n",
			progName, len(inv.args), progName)
		return exitUsage
	}
	srcSpec, dstSpec := inv.args[0], inv.args[1]
	host, srcPath, ok := fsPullSplitHostPath(srcSpec)
	if !ok {
		fmt.Fprintf(stderr, "%s: 源要写成 `<机器>:<远端路径>`（例 `worker:/data/a.bin`），收到 %q ⇒ 退码 2\n", progName, srcSpec)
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
	dst, _, _, _, rc := fsToolResolveAllowedPath(inv, stderr, root, sibName, sibRoot, dstSpec,
		fsResolveOpts{face: "fs pull"})
	if rc != exitOK {
		// 解析面把「越界」按用法错（2）报；fs pull 口径要 3（白名单越界）—— 参数个数已在上面单独判过。
		return exitWhitelist
	}

	port := "8100"
	if ps := inv.flagVal("--port"); ps != "" {
		port = ps
	}

	if inv.dryRun {
		fmt.Fprintf(stdout, "计划件（--dry-run · 零网络零落盘）\n")
		fmt.Fprintf(stdout, "  src   = %s:%s\n", host, srcPath)
		fmt.Fprintf(stdout, "  dst   = %s\n", dst)
		fmt.Fprintf(stdout, "  bytes = ?\n")
		return exitOK
	}
	if !inv.yes {
		fmt.Fprintf(stderr, "%s: 真跑要 `--yes`（D2 · 会往 %s 写件）⇒ 退码 2\n", progName, dst)
		return exitUsage
	}

	token := fsPullToken(inv)
	if token == "" {
		fmt.Fprintf(stderr, "%s: 取不到子端令牌（`ZERG_TOKEN` 或 `--token-file`）⇒ 退码 6\n", progName)
		return exitAuthFailed
	}

	partPath := dst + ".part"
	outF, err := os.OpenFile(partPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		fmt.Fprintf(stderr, "%s: 建临时件失败（%v）⇒ 退码 1\n", progName, err)
		return 1
	}
	defer func() {
		outF.Close()
		// 失败路径清掉半截临时件，不留下 <dst>.part。
		if _, statErr := outF.Stat(); statErr == nil {
			os.Remove(partPath)
		}
	}()

	base := "http://" + host + ":" + port
	cli := &http.Client{Timeout: 5 * time.Minute}
	buf := make([]byte, fsPullChunkSize)
	var off int64

	for {
		q := fmt.Sprintf("%s/fs/get?path=%s&offset=%d&len=%d",
			base, urlQueryEscape(srcPath), off, fsPullChunkSize)
		req, _ := http.NewRequest(http.MethodGet, q, nil)
		req.Header.Set("X-Auth-Token", token)
		resp, gerr := cli.Do(req)
		if gerr != nil {
			fmt.Fprintf(stderr, "%s: 子端 /fs/get 失败（%v · host=%s）⇒ 退码 1\n", progName, gerr, host)
			return 1
		}
		if resp.StatusCode == http.StatusForbidden {
			resp.Body.Close()
			fmt.Fprintf(stderr, "%s: 子端判越界（HTTP 403 · 远端白名单）⇒ 退码 3\n", progName)
			return exitWhitelist
		}
		if resp.StatusCode == http.StatusUnauthorized {
			resp.Body.Close()
			fmt.Fprintf(stderr, "%s: 子端鉴权失败（HTTP 401）⇒ 退码 6\n", progName)
			return exitAuthFailed
		}
		if resp.StatusCode != http.StatusOK {
			body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
			resp.Body.Close()
			fmt.Fprintf(stderr, "%s: 子端返回 HTTP %d（%s）⇒ 退码 1\n", progName, resp.StatusCode, strings.TrimSpace(string(body)))
			return 1
		}
		n, rerr := io.ReadFull(resp.Body, buf)
		resp.Body.Close()
		if n == 0 {
			if rerr == io.EOF {
				break // 返回 0 字节 ⇒ EOF
			}
			// 空响应但带其他错误（无 X-Chunk-SHA256 头）：按块失败处理。
			fmt.Fprintf(stderr, "%s: 子端返回空块（%v）⇒ 退码 1\n", progName, rerr)
			return 1
		}
		chunk := buf[:n]
		localSum := sha256.Sum256(chunk)
		localHex := hex.EncodeToString(localSum[:])
		if resp.Header.Get("X-Chunk-SHA256") != localHex {
			fmt.Fprintf(stderr, "%s: 块 offset=%d 校验不符（本地 %s · 子端 %s）⇒ 退码 4\n",
				progName, off, localHex[:12], resp.Header.Get("X-Chunk-SHA256")[:12])
			return 4
		}
		if _, werr := outF.WriteAt(chunk, off); werr != nil {
			fmt.Fprintf(stderr, "%s: 写临时件失败（%v）⇒ 退码 1\n", progName, werr)
			return 1
		}
		off += int64(n)
		if true {
			fmt.Fprintf(stderr, "进度 %d 字节\n", off)
		}
	}

	if err := outF.Sync(); err != nil {
		fmt.Fprintf(stderr, "%s: 落盘同步失败（%v）⇒ 退码 1\n", progName, err)
		return 1
	}
	if err := outF.Close(); err != nil {
		fmt.Fprintf(stderr, "%s: 关闭临时件失败（%v）⇒ 退码 1\n", progName, err)
		return 1
	}
	if err := os.Rename(partPath, dst); err != nil {
		fmt.Fprintf(stderr, "%s: 原子替换失败（%v）⇒ 退码 1\n", progName, err)
		return 1
	}

	wholeHex := func() string {
		f, err := os.Open(dst)
		if err != nil {
			return ""
		}
		defer f.Close()
		h := sha256.New()
		if _, err := io.Copy(h, f); err != nil {
			return ""
		}
		return hex.EncodeToString(h.Sum(nil))
	}()
	fmt.Fprintf(stdout, "src=%s:%s\n", host, srcPath)
	fmt.Fprintf(stdout, "dst=%s\n", dst)
	fmt.Fprintf(stdout, "bytes=%d\n", off)
	fmt.Fprintf(stdout, "sha_src=-\n")
	fmt.Fprintf(stdout, "sha_dst=%s\n", wholeHex)
	return exitOK
}
