// broker_ai_unix.go —— 茧内 AI 面的**第二传输**：Unix domain socket（P2 · bridge-offline）。
//
// 为什么要有这一面（病灶，v3 §六 的结论 + 本仓现状）：
//
//	茧的缺省网络档是 `net = "none"`（`[茧].net` 缺省 none ⇒ clone_newnet）。而 AI 面
//	今天**只有回环 TCP**（`broker_http.go`，缺省 `127.0.0.1:8092`）—— 断了 netns 的茧
//	里 `127.0.0.1` 是**它自己的**回环，拨不到宿主 ⇒ 茧内 `zerg ai chat` 必然 ECONNREFUSED。
//	于是"默认断网"与"默认可用模型"这两条**在结构上互斥**，只能靠开 `net=host` 换 ——
//	那正是本单要消灭的取舍（`net=host` 必须显式写并打警告，是把它当例外，不是当常规）。
//
// 解法的依据是 netns 的语义本身：**Unix socket 是文件系统对象，不经网络栈**。
// 宿主把 socket 文件（0600）放茧目录/状态目录，只把这一个文件挂进该茧 ⇒
//
//	① 茧内一条 `connect(2)` 走的是 VFS，netns 断不断都通；
//	② 可见性 = 挂载，与 v3 §四.4「挂不上就看不见」同一条边界（不需要"禁止"这条策略）；
//	③ 令牌面不变：茧内仍只有占位符（`aiPlaceholderPresent`），真值只在 broker 进程内。
//
// 四条判据（测试逐条打）：
//
//	① socket 面与 TCP 面**同一个 handler**（同一套占位符校验 / token 换值 / 擦除 / 审计）；
//	② 权限 0600、目录 0700，建完**现读**一遍（chmod 成功 ≠ 盘上现在就是 0600）；
//	③ 对端复核：unix 对端（`RemoteAddr` 为空 / `@`）放行，其余非回环一律拒 ——
//	   这一条是"UDS 面不会被当成免检通道"的唯一拦点；
//	④ 关停与 TCP 面同一生命周期（`Close` 收，✗ 留孤儿 socket）。
package cocoon

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

const (
	// EnvAISocket — 茧内看到的**首选** AI 面：unix socket 路径（空 = 本档没有 socket 面）。
	//
	// ★ 与 `EnvAIBase` 的关系是"二选一，socket 优先"：
	//   · 有 socket ⇒ 茧内客户端走它（断网也可用）；
	//   · 没有 ⇒ 回落到 `ZERG_AI_BASE`（回环 TCP，只在 `net=host` 档真能用）。
	//   两个都给时**必须**优先 socket —— 否则"断网可用"就只是配置里的一句好话。
	EnvAISocket = "ZERG_AI_SOCKET"

	// AISocketHostFileName — socket 在宿主侧的文件名（`<broker 目录>/ai.sock` 或 `<茧目录>/ai.sock`）。
	AISocketHostFileName = "ai.sock"
	// AISocketInJailPath — 换了根时 socket 在**茧内**的落点。
	//
	// ★ 与令牌件同一个理由选 `/tmp`：它是 nsjail 挂载面里唯一保证存在且可写的目录；
	//   socket 件本身是 **ro 绑定**（对端仍是 broker，茧内写不了它）。
	AISocketInJailPath = "/tmp/zerg-ai.sock"
)

var (
	// ErrAISocketBadPath — socket 路径非法（空 / 过长 / 不在绝对路径上）。
	ErrAISocketBadPath = errors.New("cocoon: AI socket 路径非法")
	// ErrAISocketFaceNotOpen — 没先 `ListenHTTP` 就开 socket 面（两面共用同一份解析后的配置）。
	ErrAISocketFaceNotOpen = errors.New("cocoon: AI socket 面要在 ListenHTTP 之后开（两面共用同一份解析配置）")
)

// AISocketInCocoonPath — socket 在茧内看到的路径（换根与否是唯一变量，与令牌件同一口径）。
func AISocketInCocoonPath(chrooted bool, hostPath string) string {
	if chrooted {
		return AISocketInJailPath
	}
	return hostPath
}

// AISocketMount — 需要时给出「把 socket 以只读方式挂进茧」的那条挂载项。
//
// ok=false ⇒ 不需要挂（没换根，宿主路径在茧内本来就可见）。这不是失败，与 `AITokenMount` 同口径。
func AISocketMount(chrooted bool, hostPath string) (OrchestrateMount, bool) {
	if !chrooted {
		return OrchestrateMount{}, false
	}
	return OrchestrateMount{Host: hostPath, Inner: AISocketInJailPath, RO: true}, true
}

// ListenAIUnix — 在 `socketPath` 上开 AI 面（与 HTTP 面同一个 handler）。
//
// 前置：必须先 `ListenHTTP`（两面共用同一份 `brokerHTTPState`；各算一份就会让
// `/health` 报的 model 与 UDS 面实际用的 model 分家 —— 那正是 T4 那条"两处各写一份"）。
//
// 失败语义全部 fail-closed：路径非法 / 目录建不出 / 残留文件不是 socket / 有人在听 ⇒ 报错，
// ✗ 不静默换路径（换了路径茧内的 `ZERG_AI_SOCKET` 就指向虚空）。
func (b *Broker) ListenAIUnix(socketPath string) (string, error) {
	if b == nil {
		return "", ErrHTTPNilBroker
	}
	p := strings.TrimSpace(socketPath)
	if p == "" || !filepath.IsAbs(p) {
		return "", fmt.Errorf("%w: %q（要绝对路径）", ErrAISocketBadPath, p)
	}
	if len(p) > maxSocketPathBytes {
		return "", fmt.Errorf("%w: %d 字节 > %d（内核对 sun_path 的容量）", ErrAISocketBadPath, len(p), maxSocketPathBytes)
	}
	b.mu.Lock()
	face := b.http
	closed := b.closed
	b.mu.Unlock()
	if closed {
		return "", ErrNotListening
	}
	if face == nil {
		return "", ErrAISocketFaceNotOpen
	}
	dir := filepath.Dir(p)
	if err := os.MkdirAll(dir, socketDirPerm); err != nil {
		return "", fmt.Errorf("cocoon: 建 AI socket 目录 %s 失败: %w", dir, err)
	}
	// 残留件三态与 unix 命令面同一套判据（死 socket 清、活 socket 拒、非 socket 件拒）。
	if err := clearStaleSocket(p); err != nil {
		return "", err
	}
	ln, err := net.Listen("unix", p)
	if err != nil {
		return "", fmt.Errorf("cocoon: 绑定 AI socket %q 失败: %w", p, err)
	}
	if err := os.Chmod(p, socketPerm); err != nil {
		_ = ln.Close()
		_ = os.Remove(p)
		return "", fmt.Errorf("cocoon: 把 AI socket %q 置为 %06o 失败: %w", p, socketPerm, err)
	}
	// ★ 建完现读一遍：`chmod` 成功不代表盘上现在就是 0600（件可能在这两步之间被换掉）。
	fi, serr := os.Lstat(p)
	if serr != nil {
		_ = ln.Close()
		return "", fmt.Errorf("cocoon: AI socket 建好后读不回 %q: %w", p, serr)
	}
	if fi.Mode()&os.ModeSocket == 0 {
		_ = ln.Close()
		return "", fmt.Errorf("%w: %q（%s）", ErrNonSocketInPath, p, fi.Mode().Type())
	}
	if fi.Mode().Perm() != socketPerm {
		_ = ln.Close()
		_ = os.Remove(p)
		return "", fmt.Errorf("cocoon: AI socket %q 权限实为 %04o（要 %04o）", p, fi.Mode().Perm(), socketPerm)
	}

	aiu := &aiUnixFace{
		path: p,
		ln:   ln,
		// 同一个 handler：占位符校验 / 换真令牌 / 擦除 / 审计 一条都不分叉。
		srv: &http.Server{Handler: b.aiHandler(face.state)},
	}
	b.mu.Lock()
	b.aiUnix = aiu
	b.mu.Unlock()
	return p, nil
}

// AISocketPath — 这一台 broker 的 socket 面路径（**一处分发**：茧内 env 与监听必须同源）。
//
// 空 `stateDir` ⇒ 报错（✗ 拼一个相对路径当缺省：相对路径在茧内指向 cwd，等于把
// "去哪找 broker"交给第三方决定）。
func AISocketPath(stateDir string) (string, error) {
	d := strings.TrimSpace(stateDir)
	if d == "" || !filepath.IsAbs(d) {
		return "", fmt.Errorf("%w: stateDir=%q（要绝对路径）", ErrAISocketBadPath, d)
	}
	return filepath.Join(d, "broker", AISocketHostFileName), nil
}

// aiPeerAllowed — AI 面的对端复核（TCP 回环 **或** unix 对端）。
//
// ★ 为什么 unix 对端可以免"回环"判定：unix socket 根本没有网络来源 —— 能连上它，
// 唯一原因是有权 open 那个文件（0600 + 只挂进这一个茧）。边界因此是**文件权限与挂载**，
// 不是 IP。这也是本面比 TCP 面更强的地方。
func aiPeerAllowed(r *http.Request) bool {
	if r == nil {
		return false
	}
	if aiUnixPeer(r) {
		return true
	}
	return aiLoopbackPeer(r)
}

// aiUnixPeer — 这一条请求是不是从 unix 监听进来的（Go 给 unix 对端的 RemoteAddr 是 `@` 或空）。
func aiUnixPeer(r *http.Request) bool {
	ra := strings.TrimSpace(r.RemoteAddr)
	return ra == "" || ra == "@" || strings.HasPrefix(ra, "@")
}

// ServeAIFaces — 同时跑（已开的）AI 面：TCP 回环面 ＋ unix socket 面。
//
// 语义与 `ServeHTTPFace` 一致：ctx 取消 ⇒ `Close()` ⇒ 返回 nil；任一面自己出错 ⇒ 原样上抛
// （✗ 不吞成"正常收工"：只有 TCP 面活着而 socket 面死了，茧里看到的是"断网不可用"，
// 那句错误必须有人看见）。
func (b *Broker) ServeAIFaces(ctx context.Context) error {
	if b == nil {
		return ErrHTTPNilBroker
	}
	b.mu.Lock()
	face, aiu, closed := b.http, b.aiUnix, b.closed
	b.mu.Unlock()
	if closed {
		return ErrNotListening
	}
	if face == nil {
		return ErrHTTPFaceNotOpen
	}
	if ctx == nil {
		ctx = context.Background()
	}
	errCh := make(chan error, 2)
	run := func(name string, srv *http.Server, ln net.Listener) {
		if srv == nil || ln == nil {
			return
		}
		if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- fmt.Errorf("cocoon: AI 面（%s）停止: %w", name, err)
		}
	}
	go run("tcp", face.srv, face.ln)
	if aiu != nil {
		go run("unix", aiu.srv, aiu.ln)
	}
	select {
	case <-ctx.Done():
		b.Close()
		return nil
	case err := <-errCh:
		b.Close()
		return err
	}
}

// closeAIUnix — `Close` 收尾：停 socket 面并删件（幂等；未开 ⇒ 什么都不做）。
func (b *Broker) closeAIUnix() {
	b.mu.Lock()
	aiu := b.aiUnix
	b.aiUnix = nil
	b.mu.Unlock()
	if aiu == nil {
		return
	}
	_ = aiu.srv.Close()
	_ = aiu.ln.Close()
	_ = os.Remove(aiu.path)
}
