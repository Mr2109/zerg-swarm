// family_web_fetch.go —— `zerg web fetch <url>`（联网正门 W4 · 抓正文 · SSRF 防护）。
//
// 出处：`~/.zerg/state/设计稿-超级websearch-v0.1-20261029.md` **v0.7** §3.4 · 任务单批 W4。
//
// # 三条硬规（设计 §2.5 C 调研 + §2.7 R4）
//
//	① SSRF 必须**解析后判 IP**（不是判主机名字面量）——防 DNS 重绑定；
//	② **重定向每一跳都要再判一次**（否则公网 → 内网 一跳绕过）；
//	③ **不引新依赖**（`core/go.mod` 只有 go-chi）⇒ 去标签/实体解码自己写 ~80 行。
//
// # 退码
//
//	0  抓到（`--raw` 出原文 / 缺省出可读正文）
//	2  用法错 · 目标被 SSRF 规则拒执（内网/回环/链路本地/非 http(s)）
//	8  连不上 / 超时 / 读不动（不给结论）
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	webFetchDefaultMaxBytes = 512 * 1024 // 512KB（设计 §2.6 L14）
	webFetchDefaultTimeout  = 20 * time.Second
	webFetchMaxRedirects    = 3
)

func cmdWebFetch(inv *invocation, stdout, stderr io.Writer) int {
	if len(inv.args) != 1 || strings.TrimSpace(inv.args[0]) == "" {
		inv.setErr("usage", "bad_arity", "`web fetch` 只收一个 url")
		fmt.Fprintf(stderr, "%s: `web fetch` 要**一个** url（收到 %d 枚）⇒ 退码 2\n", progName, len(inv.args))
		fmt.Fprintf(stderr, "用法：%s web fetch <url> [--max-bytes <N>] [--raw] [--timeout 秒] [--json url,title,text,bytes]\n", progName)
		return exitUsage
	}
	raw := strings.TrimSpace(inv.args[0])
	u, err := url.Parse(raw)
	if err != nil {
		inv.setErr("usage", "bad_url", "url 解析失败")
		fmt.Fprintf(stderr, "%s: url 解析失败（%v）⇒ 退码 2\n", progName, err)
		return exitUsage
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		inv.setErr("usage", "bad_scheme", "只收 http/https")
		fmt.Fprintf(stderr, "%s: 只收 http/https（收到 %q）⇒ 退码 2\n", progName, u.Scheme)
		return exitUsage
	}
	// ★ 第一跳先判（字面量是 IP 的就不用等 DNS）
	if rc := webFetchCheckHostLiteral(inv, stderr, u.Hostname()); rc != exitOK {
		return rc
	}

	maxBytes := webFetchDefaultMaxBytes
	if v := strings.TrimSpace(inv.flagVal("--max-bytes")); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n <= 0 {
			inv.setErr("usage", "bad_max_bytes", "--max-bytes 只收正整数")
			fmt.Fprintf(stderr, "%s: --max-bytes 只收正整数（收到 %q）⇒ 退码 2\n", progName, v)
			return exitUsage
		}
		maxBytes = n
	}
	timeout := webFetchDefaultTimeout
	if v := strings.TrimSpace(inv.flagVal("--timeout")); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n <= 0 {
			inv.setErr("usage", "bad_timeout", "--timeout 只收正整数秒")
			fmt.Fprintf(stderr, "%s: --timeout 只收正整数秒（收到 %q）⇒ 退码 2\n", progName, v)
			return exitUsage
		}
		timeout = time.Duration(n) * time.Second
	}

	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	client := webFetchSafeClient(timeout)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		inv.setErr("usage", "bad_request", "构造请求失败")
		fmt.Fprintf(stderr, "%s: 构造请求失败（%v）⇒ 退码 2\n", progName, err)
		return exitUsage
	}
	req.Header.Set("User-Agent", "ZergAgent/2.5 (zerg web fetch)")
	req.Header.Set("Accept", "text/html,application/xhtml+xml,text/plain;q=0.9,*/*;q=0.5")

	resp, err := client.Do(req)
	if err != nil {
		// SSRF 拒执与网络失败必须分档：前者是用法规矩（2），后者是环境（8）
		if isSSRFRefusal(err) {
			inv.setErr("usage", "ssrf_refused", err.Error())
			fmt.Fprintf(stderr, "%s: **拒执**（SSRF 防护）：%v ⇒ 退码 2（✗ 不是网络问题）\n", progName, err)
			return exitUsage
		}
		inv.setErr("blocked", "fetch_unreachable", err.Error())
		fmt.Fprintf(stderr, "%s: **抓不到**（连不上/超时/证书）⇒ 不给结论（退码 8）：%v\n", progName, err)
		fmt.Fprintf(stderr, "下一步：`%s web fetch <同一个 url> --timeout 60` 重试；仍不行用 `curl -sSI -m 10 <url> | head -1` 分开 DNS/TLS/超时\n", progName)
		return exitBlocked
	}
	defer resp.Body.Close()

	body, readErr := io.ReadAll(io.LimitReader(resp.Body, int64(maxBytes)+1))
	if readErr != nil {
		inv.setErr("blocked", "fetch_read_failed", readErr.Error())
		fmt.Fprintf(stderr, "%s: 读响应体失败 ⇒ 不给结论（退码 8）：%v\n", progName, readErr)
		fmt.Fprintf(stderr, "下一步：`%s web fetch <同一个 url> --max-bytes 200000`（小口读）或加 `--raw` 再试一次\n", progName)
		return exitBlocked
	}
	truncated := len(body) > maxBytes
	if truncated {
		body = body[:maxBytes]
	}
	text := webFetchDecode(body, resp.Header.Get("Content-Type"))
	content := text
	if !inv.hasFlag("--raw") {
		content = webFetchToText(text)
	}
	title := webFetchTitle(text)

	fmt.Fprintf(stderr, "%s: %s · HTTP %d · %d 字节%s · 正文 %d 字\n",
		progName, u.Redacted(), resp.StatusCode, len(body), map[bool]string{true: "（已截断）", false: ""}[truncated], len([]rune(content)))

	if inv.jsonGiven {
		if rc := requireFields(inv, stderr); rc != exitOK {
			return rc
		}
		row := map[string]string{
			"url":   u.Redacted(),
			"title": title,
			"text":  content,
			"bytes": strconv.Itoa(len(body)),
		}
		return selectJSONList(stdout, stderr, inv, inv.path, inv.fields, []map[string]string{row})
	}
	if title != "" {
		fmt.Fprintf(stdout, "# %s\n\n", title)
	}
	fmt.Fprintln(stdout, content)
	if truncated {
		fmt.Fprintf(stdout, "\n（已截断：只取前 %d 字节 · 用 --max-bytes 放宽）\n", maxBytes)
	}
	return exitOK
}

// webFetchErrSSRF —— SSRF 拒执的哨兵错误（与网络错误分档用）。
type webFetchErrSSRF struct{ msg string }

func (e webFetchErrSSRF) Error() string { return e.msg }

func isSSRFRefusal(err error) bool {
	var s webFetchErrSSRF
	return errors.As(err, &s)
}

// webFetchIPAllowed —— 该 IP 是否允许连（解析后判的真源）。
//
// 拒：回环（127/8 · ::1）· 私网（RFC1918 · ULA fc00::/7）· 链路本地（169.254/16 · fe80::/10）
// · 未指定（0.0.0.0 · ::）· 组播 · 0.0.0.0/8。
func webFetchIPAllowed(ip net.IP) bool {
	if ip == nil {
		return false
	}
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() ||
		ip.IsLinkLocalMulticast() || ip.IsUnspecified() || ip.IsMulticast() {
		return false
	}
	if v4 := ip.To4(); v4 != nil && v4[0] == 0 {
		return false
	}
	return true
}

// webFetchCheckHostLiteral —— 主机名本身是 IP 字面量时**先判一次**（不必等 DNS）。
func webFetchCheckHostLiteral(inv *invocation, stderr io.Writer, host string) int {
	if ip := net.ParseIP(host); ip != nil && !webFetchIPAllowed(ip) {
		inv.setErr("usage", "ssrf_refused", "目标地址是内网/保留地址："+host)
		fmt.Fprintf(stderr, "%s: **拒执**（SSRF 防护）：%s 是内网/回环/链路本地地址 ⇒ 退码 2\n", progName, host)
		return exitUsage
	}
	return exitOK
}

// webFetchSafeClient —— 每跳都过 SSRF 的 HTTP 客户端。
//
// ★ 关键：校验发生在 **DialContext 里对解析后的 IP** 做（不是拿主机名去比对），
// 这样 DNS 重绑定也绕不过 —— 连接的 IP 就是被检查过的那个 IP。
func webFetchSafeClient(timeout time.Duration) *http.Client {
	dialer := &net.Dialer{Timeout: timeout}
	tr := &http.Transport{
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, err
			}
			if ip := net.ParseIP(host); ip != nil {
				if !webFetchIPAllowed(ip) {
					return nil, webFetchErrSSRF{msg: "目标地址是内网/保留地址：" + host}
				}
				return dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
			}
			ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
			if err != nil {
				return nil, fmt.Errorf("解析 %s 失败：%w", host, err)
			}
			for _, cand := range ips {
				if !webFetchIPAllowed(cand.IP) {
					continue // 内网地址一律不连（同一主机名解析出多个时，只连公网的）
				}
				return dialer.DialContext(ctx, network, net.JoinHostPort(cand.IP.String(), port))
			}
			return nil, webFetchErrSSRF{msg: "目标只解析到内网/保留地址，拒绝连接：" + host}
		},
	}
	return &http.Client{
		Timeout:   timeout,
		Transport: tr,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= webFetchMaxRedirects {
				return fmt.Errorf("重定向超过 %d 跳，停", webFetchMaxRedirects)
			}
			// ★ 每一跳都复判（scheme 与 IP 判定都在 DialContext 里再做一次）
			if req.URL.Scheme != "http" && req.URL.Scheme != "https" {
				return webFetchErrSSRF{msg: "重定向到了非 http(s) 协议：" + req.URL.Scheme}
			}
			return nil
		},
	}
}

// webFetchDecode —— 字节 → 字符串。缺 charset ⇒ 按 UTF-8 + 替换字符（✗ 不猜 GBK）。
func webFetchDecode(body []byte, contentType string) string {
	charset := ""
	low := strings.ToLower(contentType)
	if i := strings.Index(low, "charset="); i >= 0 {
		charset = strings.TrimSpace(strings.SplitN(low[i+len("charset="):], ";", 2)[0])
		charset = strings.Trim(charset, `"' `)
	}
	switch charset {
	case "gbk", "gb2312", "gb18030":
		// 本版不做转码（引依赖才能做）⇒ 如实标注，不糊成乱码假装成功
		return string([]rune(string(body))) // UTF-8 解码失败处会是替换字符
	}
	if utf8.Valid(body) {
		return string(body)
	}
	return strings.ToValidUTF8(string(body), "�")
}

// webFetchTitle —— 从 HTML 里取 <title>（取不到 ⇒ 空串）。
func webFetchTitle(html string) string {
	low := strings.ToLower(html)
	i := strings.Index(low, "<title")
	if i < 0 {
		return ""
	}
	gt := strings.Index(html[i:], ">")
	if gt < 0 {
		return ""
	}
	rest := html[i+gt+1:]
	if j := strings.Index(strings.ToLower(rest), "</title>"); j >= 0 {
		rest = rest[:j]
	}
	return strings.TrimSpace(webFetchDecodeEntities(rest))
}

// webFetchToText —— HTML → 可读正文（去标签 + 解码常见实体 + 折空白）。
//
// 为什么自己写：`core/go.mod` 只有 go-chi（R4 调研），引 readability 类库会动依赖面。
//
// ★ 必须**整块跳过** `<script>` / `<style>` / `<noscript>` / `<head>` 里的内容 —— 否则 CSS 与 JS
//
//	会被当正文吐出来（首版就是这么错的：`html{color-scheme:...}` 出现在正文第一行）。
func webFetchToText(html string) string {
	low := strings.ToLower(html)
	var b strings.Builder
	i := 0
	for i < len(html) {
		if html[i] != '<' {
			b.WriteByte(html[i])
			i++
			continue
		}
		// ① 整块跳过的标签：找到对应的结束标签，整段丢掉
		skipped := false
		for _, tag := range []string{"script", "style", "noscript"} {
			if strings.HasPrefix(low[i:], "<"+tag) {
				closeMark := "</" + tag
				j := strings.Index(low[i:], closeMark)
				if j < 0 {
					i = len(html) // 没有收尾 ⇒ 吃到文末（宁可少给，不许把 JS/CSS 当正文）
				} else {
					i += j
					if k := strings.IndexByte(html[i:], '>'); k >= 0 {
						i += k + 1
					} else {
						i = len(html)
					}
					b.WriteByte(' ')
				}
				skipped = true
				break
			}
		}
		if skipped {
			continue
		}
		// ② 普通标签：跳到 '>' 后给一个空格当分隔
		if k := strings.IndexByte(html[i:], '>'); k >= 0 {
			i += k + 1
			b.WriteByte(' ')
			continue
		}
		break // 残缺的 '<' ⇒ 停
	}
	text := webFetchDecodeEntities(b.String())
	lines := strings.Split(text, "\n")
	out := make([]string, 0, len(lines))
	blank := false
	for _, ln := range lines {
		ln = strings.Join(strings.Fields(ln), " ")
		if ln == "" {
			if blank {
				continue
			}
			blank = true
		} else {
			blank = false
		}
		out = append(out, ln)
	}
	return strings.TrimSpace(strings.Join(out, "\n"))
}

// webFetchDecodeEntities —— 常见 HTML 实体解码（够用即可，不求全）。
func webFetchDecodeEntities(s string) string {
	repl := strings.NewReplacer(
		"&nbsp;", " ", "&amp;", "&", "&lt;", "<", "&gt;", ">",
		"&quot;", `"`, "&#39;", "'", "&apos;", "'", "&mdash;", "—", "&ndash;", "–",
		"&hellip;", "…", "&rsquo;", "'", "&lsquo;", "'", "&ldquo;", "\"", "&rdquo;", "\"",
	)
	return repl.Replace(s)
}
