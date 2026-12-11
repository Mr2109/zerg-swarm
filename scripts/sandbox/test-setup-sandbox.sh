#!/usr/bin/env bash
# test-setup-sandbox.sh —— B6 验收套件（**全在 /tmp 沙箱 + 假命令环境里跑，绝不接真机**）
#
# 被测对象：scripts/svc/setup-zerg.sh（新机器一条命令 bootstrap 源码式虫族）
#   取码 → 工具链核验 → 按角色构建（走仓库自己的构建器真身 cmd/zerg-build-all）→ 原子安装（.prev）
#   → 注册/重启服务（launchd/systemd）→ 读运行进程自报身份对账；支持 --dry-run 与 node 角色
#
# 覆盖（每条都能失败）：
#   1. 静态契约：setup 里没有手写 go build；它调用 scripts/build/cmd/zerg-build-all；真仓构建器真身
#      确有身份注入（-ldflags）+ ad-hoc 重签（codesign）；新脚本引号/变量写法过门禁
#   2. --dry-run 零副作用（不 clone、不动 bin/、不写 plist/unit、不调 launchctl、不写印记）
#   3. 组件集：controller=core,agent(+ui on darwin)；node=core,agentd（**不含 ui**）
#   4. controller 全链：clone 公开仓 → 构建 → 原子安装（.prev）→ 写 launchd plist（键齐）→
#      bootstrap/kickstart → 运行进程自报 code_sha == 安装件 == 树 HEAD → 退出码 0 → 印记=git
#   5. 幂等二跑：已存在 ⇒ 重写 plist 并 kickstart -k（reload）；换装留 .prev；不报错
#   6. 负例 · 身份对账：活进程自报 ≠ 安装件 ⇒ 退出码 5（换了盘没换活进程能被抓）
#   7. 负例 · 脏树：已有检出有未提交改动 ⇒ 退出码 6 且不静默改动
#   8. 负例 · 工具链不合：钉住 go1.99.0 ⇒ 退出码 7 + 安装指引，未构建未安装
#   9. 负例 · 平台：非 darwin 请求 ui ⇒ 退出码 4；controller 在 linux ⇒ 退出码 4；
#      node 无 systemd 且未显式注入 ⇒ 退出码 4
#  10. node 全链（**真仓真构建**）：真检出 clone → 真构建器（go run ./cmd/zerg-build-all）→ 装 core+agentd（无 ui/agent）
#      → 写 systemd unit → 假 systemctl daemon-reload + enable/start → zerg-agentd --version 对账
#  11. 负例 · node 服务没起来（假 systemctl no-op）⇒ 退出码 5
#  12. 隔离证明：真仓 bin/ 与 ~/.zerg/state/ 整轮不变
#
# 用法：bash scripts/sandbox/test-setup-sandbox.sh
set -uo pipefail

REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
SANDBOX="${ZERG_SETUP_SANDBOX_DIR:-/tmp/zerg-setup-sandbox}"
PORT="${ZERG_SETUP_LOCAL_PORT:-18590}"
STALE_PORT="${ZERG_SETUP_STALE_PORT:-18591}"
SETUP="$REPO_ROOT/scripts/svc/setup-zerg.sh"
TOOLS="$(mktemp -d /tmp/zerg-setup-tools-XXXXXX)"
# ── 收尾（GAP-20261009-05）：EXIT 时清本夹具**自己**的两份临时根 —— mktemp 的 $TOOLS 与自有沙箱根
#   $SANDBOX —— 各自**非空校验**／逐条精确路径（先例 negctl-build-wall.sh:27 的 `trap … EXIT`）；
#   ✗ 通配 · ✗ 大范围 · ✗ 动与夹具无关的目录。$SANDBOX 是稳定路径（env 可覆盖 · 供跨轮逐 PID
#   点名认领残留进程），故不清通用 mktemp 根、只清它的自有那一根。
cleanup_sandbox() {
  [ -n "${TOOLS:-}" ]   && rm -rf -- "${TOOLS}"
  [ -n "${SANDBOX:-}" ] && rm -rf -- "${SANDBOX}"
}
trap cleanup_sandbox EXIT

PASS=0; FAIL=0
ok()   { printf '  ✅ %s\n' "$1"; PASS=$((PASS+1)); }
bad()  { printf '  ❌ %s\n' "$1"; FAIL=$((FAIL+1)); }
note() { printf '     %s\n' "$1"; }
hdr()  { printf '\n=== %s ===\n' "$1"; }
ck()   { if [ "$2" = "$3" ]; then ok "$1（$2）"; else bad "$1：期望 [$3] 实得 [$2]"; fi; }
has()  { if grep -qF -- "$2" "$1" 2>/dev/null; then ok "$3"; else bad "$3（未在 $1 找到 $2）"; fi; }
matchp() { # 短/长 sha 混用即算同一提交（互为前缀）
  [ -n "$1" ] || return 1
  case "$1" in "$2"*) return 0 ;; esac
  case "$2" in "$1"*) return 0 ;; esac
  return 1
}

gitq() { env GIT_AUTHOR_NAME=t GIT_AUTHOR_EMAIL=t@t GIT_COMMITTER_NAME=t GIT_COMMITTER_EMAIL=t@t \
         GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_SYSTEM=/dev/null git "$@"; }
sha12() { printf '%s' "$1" | cut -c1-12; }

# ── 真机现状快照（整轮跑完必须不变）──────────────────────────────────────────
REAL_BIN_SNAP="$(cd "$REPO_ROOT" && ls -la bin 2>/dev/null | shasum -a 256 | awk '{print $1}'; shasum -a 256 bin/* 2>/dev/null | awk '{print $1}' | shasum -a 256 | awk '{print $1}')"
REAL_STATE_SNAP="$(find "$HOME/.zerg/state" -type f ! -name 'update_check.json' 2>/dev/null | sort | xargs -I{} shasum -a 256 {} 2>/dev/null | shasum -a 256 | awk '{print $1}')"

# ── 沙箱骨架 ─────────────────────────────────────────────────────────────────
# 逐 PID 点名收尾（GAP-20261009）：✗ 原宽口径 `pkill` 的 `-f` 子串匹配 `$SANDBOX` 是全沙箱**最宽**口径，
# 会把「argv 里
# 含沙箱路径的无关进程」一并收。先把模式**收窄到具体 bin 件** —— 只认沙箱内真跑起来的 zerg 二进制
# （控制器经 `zerg-core-daemon.sh` exec 成 `$SANDBOX/ctl/tree/bin/zerg-core`），即 `$SANDBOX/<…>/bin/zerg-`；
# 再逐 PID：pgrep -f 收候选 PID → `ps -o command= -p` 核 argv 自证身份 → `kill <pid>`
# （✗ 通配 · ✗ -9 · 原逻辑即默认 SIGTERM）。有现役 pidfile 时可复用（同族先例：本件假 launchd/systemd
# 与节点脚本里的 `kill "$(cat "$PF")"`）。
kill_named_pids() { # $1=全路径片段（pgrep -f / grep -E 同口径正则）  [$2=现役 pidfile]
  local pat="$1" pf="${2:-}" pid cmd pids
  [ -n "$pat" ] || return 0
  if [ -n "$pf" ] && [ -f "$pf" ]; then
    pids="$(cat "$pf" 2>/dev/null || true)"
  else
    pids="$(pgrep -f "$pat" 2>/dev/null || true)"
  fi
  for pid in $pids; do
    case "$pid" in ''|*[!0-9]*) continue ;; esac
    cmd="$(ps -o command= -p "$pid" 2>/dev/null || true)"
    if printf '%s' "$cmd" | grep -Eq -- "$pat"; then kill "$pid" 2>/dev/null || true; fi
  done
}
kill_named_pids "$SANDBOX/.*/bin/zerg-"
sleep 0.5
rm -rf "$SANDBOX"; mkdir -p "$SANDBOX/fakebin" "$SANDBOX/units" "$SANDBOX/LaunchAgents" "$SANDBOX/logs"
PUB="$SANDBOX/public.git"                 # 「公开镜像仓」（裸）
WORK="$SANDBOX/pubwork"                   # 往公开仓推提交的工作区
LAUNCH_LOG="$SANDBOX/launchctl.log"; : > "$LAUNCH_LOG"
SYSCTL_LOG="$SANDBOX/systemctl.log"; : > "$SYSCTL_LOG"
export ZERG_FAKE_LAUNCHCTL_LOG="$LAUNCH_LOG"

# ══════════════════════════════════════════════════════════════════════════════
hdr "0. 备料：玩具公开仓（含 badpin 分支）+ 假 launchctl/systemctl"
# 玩具树：core 模块（HTTP 自报身份的主控 + 子端 CLI）+ scripts/build/cmd/zerg-build-all（玩具版）+ 守护包装
toy_write() { # $1=树 $2=端口 $3=core/go.mod 的 go 指令（默认 1.21）
  local d="$1" port="$2" pin="${3:-1.21}"
  mkdir -p "$d/core/internal/version" "$d/core/cmd/zerg-core" "$d/core/cmd/zerg-agent" \
           "$d/agent/internal/version" "$d/agent/cmd/zerg-agentd" "$d/scripts" \
           "$d/scripts/build/cmd/zerg-build-all" "$d/scripts/svc"
  cat > "$d/.gitignore" <<'EOF'
/bin/
/.install_method
EOF
  cat > "$d/core/go.mod" <<EOF
module github.com/Mr2109/zerg-swarm/core

go $pin
EOF
  cat > "$d/agent/go.mod" <<EOF
module github.com/Mr2109/zerg-swarm/agent

go $pin
EOF
  cat > "$d/core/internal/version/version.go" <<'EOF'
package version

const Version = "0.0.1"

const Tag = "v" + Version

var (
	Commit    = "unknown"
	BuildTime = "unknown"
)

func Line(component string) string {
	return component + " " + Version + " " + Commit + " " + BuildTime
}
EOF
  cat > "$d/agent/internal/version/version.go" <<'EOF'
package version

var (
	Version   = "unknown"
	Commit    = "unknown"
	BuildTime = "unknown"
)

func Line(component string) string {
	return component + " " + Version + " " + Commit + " " + BuildTime
}
EOF
  cat > "$d/core/cmd/zerg-core/main.go" <<'EOF'
package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"

	"github.com/Mr2109/zerg-swarm/core/internal/version"
)

func main() {
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "--version", "-v", "version":
			fmt.Println(version.Line("zerg-core"))
			return
		}
	}
	port := os.Getenv("ZERG_SANDBOX_PORT")
	if port == "" {
		port = "18590"
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/api/capabilities", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]string{
			"name": "zerg-sandbox-core", "version": version.Tag, "code_sha": version.Commit,
		})
	})
	mux.HandleFunc("/api/tasks", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]interface{}{"tasks": []interface{}{}})
	})
	fmt.Printf("[sandbox-core] pid=%d %s listening :%s\n", os.Getpid(), version.Line("zerg-core"), port)
	_ = http.ListenAndServe("127.0.0.1:"+port, mux)
}
EOF
  cat > "$d/core/cmd/zerg-agent/main.go" <<'EOF'
package main

import (
	"fmt"

	"github.com/Mr2109/zerg-swarm/core/internal/version"
)

func main() { fmt.Println(version.Line("zerg-agent")) }
EOF
  cat > "$d/agent/cmd/zerg-agentd/main.go" <<'EOF'
package main

import (
	"fmt"
	"os"

	"github.com/Mr2109/zerg-swarm/agent/internal/version"
)

func main() {
	if len(os.Args) > 1 && (os.Args[1] == "--version" || os.Args[1] == "-v" || os.Args[1] == "version") {
		fmt.Println(version.Line("zerg-agentd"))
		return
	}
	fmt.Printf("[sandbox-agentd] pid=%d %s\n", os.Getpid(), version.Line("zerg-agentd"))
}
EOF
  # 玩具构建器（Go 真身形态：scripts/build/cmd/zerg-build-all —— setup 走 go run 调它）：
  # 走与真仓同形的构建纪律（身份注入 -ldflags + 重签 + build-info.json）。
  # ZERG_TOY_FORCE_SHA 是**沙箱夹具的负例接缝**：强制注入另一个 commit（模拟「构建身份 ≠ 树 HEAD」）
  cat > "$d/scripts/build/go.mod" <<'EOF'
module zerg-build-toy

go 1.21
EOF
  cat > "$d/scripts/build/cmd/zerg-build-all/main.go" <<'EOF'
// 玩具构建器（沙箱夹具）：真仓 scripts/build/cmd/zerg-build-all 的同形玩具版 —— 身份注入 + 重签 + build-info.json。
package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

func main() {
	wd, _ := os.Getwd()
	root := filepath.Dir(filepath.Dir(wd)) // <树>/scripts/build ⇒ <树>
	ver := "0.0.1"
	if b, err := os.ReadFile(filepath.Join(root, "core", "internal", "version", "version.go")); err == nil {
		for _, ln := range strings.Split(string(b), "\n") {
			if strings.HasPrefix(ln, "const Version = ") {
				ver = strings.Trim(ln[len("const Version = "):], "\"")
			}
		}
	}
	sha := os.Getenv("ZERG_TOY_FORCE_SHA")
	if sha == "" {
		out, _ := exec.Command("git", "-C", root, "rev-parse", "--short", "HEAD").Output()
		sha = strings.TrimSpace(string(out))
		if sha == "" {
			sha = "unknown"
		}
	}
	bt := "2026-09-13T00:00:00Z"
	binDir := filepath.Join(root, "bin")
	os.MkdirAll(binDir, 0o755)
	ldf := "-s -w -X github.com/Mr2109/zerg-swarm/core/internal/version.Commit=" + sha +
		" -X github.com/Mr2109/zerg-swarm/core/internal/version.BuildTime=" + bt
	build(filepath.Join(root, "core"), ldf, filepath.Join(binDir, "zerg-core"), "./cmd/zerg-core")
	build(filepath.Join(root, "core"), ldf, filepath.Join(binDir, "zerg-agent"), "./cmd/zerg-agent")
	aldf := "-s -w -X github.com/Mr2109/zerg-swarm/agent/internal/version.Version=" + ver +
		" -X github.com/Mr2109/zerg-swarm/agent/internal/version.Commit=" + sha +
		" -X github.com/Mr2109/zerg-swarm/agent/internal/version.BuildTime=" + bt
	build(filepath.Join(root, "agent"), aldf, filepath.Join(binDir, "zerg-agentd"), "./cmd/zerg-agentd")
	for _, b := range []string{"zerg-core", "zerg-agent", "zerg-agentd"} {
		exec.Command("codesign", "-s", "-", "--force", filepath.Join(binDir, b)).Run()
	}
	os.WriteFile(filepath.Join(binDir, "build-info.json"),
		[]byte(fmt.Sprintf("{\"version\": \"%s\", \"commit\": \"%s\", \"build_time\": \"%s\"}\n", ver, sha, bt)), 0o644)
}

func build(dir, ldf, out, pkg string) {
	cmd := exec.Command("go", "build", "-trimpath", "-buildvcs=false", "-ldflags", ldf, "-o", out, pkg)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOFLAGS=-mod=mod", "GOSUMDB=off", "GOTOOLCHAIN=local")
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		fmt.Fprintln(os.Stderr, "toy zerg-build-all: go build 失败：", err)
		os.Exit(1)
	}
}
EOF
  # 守护包装（plist 调它；负责源 .env 与补 PATH——与真仓 scripts/svc/zerg-core-daemon.sh 同职责）
  cat > "$d/scripts/svc/zerg-core-daemon.sh" <<EOF
#!/usr/bin/env bash
set -euo pipefail
REPO_ROOT="\$(cd "\$(dirname "\${BASH_SOURCE[0]}")/../.." && pwd)"
cd "\$REPO_ROOT"
if [ -f .env ]; then set -a; . ./.env; set +a; fi
export PATH="/opt/homebrew/bin:/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin"
export ZERG_SANDBOX_PORT="$port"
exec "\$REPO_ROOT/bin/zerg-core"
EOF
  chmod +x "$d/scripts/svc/zerg-core-daemon.sh"
  echo 'k' > "$d/README.md"
}

mkdir -p "$WORK"; toy_write "$WORK" "$PORT"
gitq -C "$WORK" init -q -b main
gitq -C "$WORK" add -A && gitq -C "$WORK" commit -q -m 'c1: toy public tree'
C1="$(gitq -C "$WORK" rev-parse HEAD)"
# badpin 分支：工具链钉到 go1.99.0（负例 ⑧ 用）
gitq -C "$WORK" checkout -q -b badpin
toy_write "$WORK" "$PORT" 1.99.0
gitq -C "$WORK" add -A && gitq -C "$WORK" commit -q -m 'badpin: pin go1.99.0'
gitq -C "$WORK" checkout -q main
gitq -C "$SANDBOX" init -q --bare "$PUB"
gitq -C "$WORK" remote add origin "$PUB"
gitq -C "$WORK" push -q origin main
gitq -C "$WORK" push -q origin badpin
note "玩具公开仓 main=$(sha12 "$C1") · badpin=$(gitq -C "$WORK" rev-parse badpin | cut -c1-12)"

# 假 launchctl：bootstrap/kickstart/print/bootout 用 pidfile + 真起进程（沙箱专用）
cat > "$SANDBOX/fakebin/launchd_launch.py" <<'PY'
import os, plistlib, subprocess, sys
plist, pfdir = sys.argv[1], sys.argv[2]
d = plistlib.load(open(plist, "rb"))
label = str(d.get("Label") or "unknown")
open(os.path.join(pfdir, label + ".plist"), "w").write(plist)
args = list(d.get("ProgramArguments") or [])
stale = os.environ.get("ZERG_FAKE_LAUNCH_STALE_CORE")
if stale:
    args = [stale]                      # 负例接缝：模拟「换了盘、没换活进程」
cwd = d.get("WorkingDirectory") or None
env = dict(os.environ)
env.update({str(k): str(v) for k, v in (d.get("EnvironmentVariables") or {}).items()})
log = os.environ.get("ZERG_FAKE_LAUNCH_LOG", "/dev/null")
with open(log, "a") as lf:
    p = subprocess.Popen(args, cwd=cwd, env=env, stdout=lf, stderr=lf,
                         stdin=subprocess.DEVNULL, start_new_session=True)
open(os.path.join(pfdir, label + ".pid"), "w").write(str(p.pid))
PY
cat > "$SANDBOX/fakebin/launchctl" <<EOF
#!/usr/bin/env bash
# 假 launchctl（沙箱专用，绝不碰真机 launchd）
echo "launchctl \$*" >> "$LAUNCH_LOG"
PF_DIR="$SANDBOX/launchd-pids"; mkdir -p "\$PF_DIR"
cmd="\${1:-}"
case "\$cmd" in
  print)
    lab="\${2##*/}"; PF="\$PF_DIR/\$lab.pid"
    if [ -f "\$PF" ] && kill -0 "\$(cat "\$PF")" 2>/dev/null; then echo "\$lab = { pid = \$(cat "\$PF") }"; exit 0; fi
    exit 1 ;;
  bootout)
    lab="\${2##*/}"; PF="\$PF_DIR/\$lab.pid"
    [ -f "\$PF" ] && kill "\$(cat "\$PF")" 2>/dev/null || true
    rm -f "\$PF"; exit 0 ;;
  bootstrap)
    exec python3 "$SANDBOX/fakebin/launchd_launch.py" "\$3" "\$PF_DIR" ;;
  kickstart)
    lab="\${2##*/}"; [ "\${2:-}" = "-k" ] && lab="\${3##*/}"
    PF="\$PF_DIR/\$lab.pid"
    [ -f "\$PF" ] && kill "\$(cat "\$PF")" 2>/dev/null || true
    rm -f "\$PF"
    plist="\$(cat "\$PF_DIR/\$lab.plist" 2>/dev/null || true)"
    [ -n "\$plist" ] || exit 0
    exec python3 "$SANDBOX/fakebin/launchd_launch.py" "\$plist" "\$PF_DIR" ;;
  load)
    plist="\${2:-}"; [ "\${2:-}" = "-w" ] && plist="\${3:-}"
    exec python3 "$SANDBOX/fakebin/launchd_launch.py" "\$plist" "\$PF_DIR" ;;
esac
exit 0
EOF
# 假 systemctl（沙箱专用）：daemon-reload / is-active / enable --now / restart 用 pidfile 实现
cat > "$SANDBOX/fakebin/systemctl" <<EOF
#!/usr/bin/env bash
echo "systemctl \$*" >> "$SYSCTL_LOG"
PF_DIR="$SANDBOX/systemd-pids"; mkdir -p "\$PF_DIR"
cmd="\${1:-}"; shift || true
unit=""
for a in "\$@"; do case "\$a" in --*) ;; *) unit="\$a" ;; esac; done
case "\$cmd" in
  daemon-reload) exit 0 ;;
  is-active)
    PF="\$PF_DIR/\$unit.pid"
    if [ -f "\$PF" ] && kill -0 "\$(cat "\$PF")" 2>/dev/null; then echo active; exit 0; fi
    echo inactive; exit 3 ;;
  stop)
    PF="\$PF_DIR/\$unit.pid"; [ -f "\$PF" ] && kill "\$(cat "\$PF")" 2>/dev/null || true; rm -f "\$PF"; exit 0 ;;
  enable|start|restart)
    PF="\$PF_DIR/\$unit.pid"; [ -f "\$PF" ] && kill "\$(cat "\$PF")" 2>/dev/null || true; rm -f "\$PF"
    [ "\${ZERG_FAKE_SYSTEMCTL_NOOP:-0}" = 1 ] && exit 0
    BIN="\${ZERG_FAKE_UNIT_BIN:-}"
    if [ -n "\$BIN" ]; then nohup "\$BIN" >> "$SANDBOX/logs/\$unit.log" 2>&1 & echo \$! > "\$PF"; fi
    exit 0 ;;
esac
exit 0
EOF
cat > "$SANDBOX/sleep-service.sh" <<'EOF'
#!/bin/sh
exec sleep 300
EOF
chmod +x "$SANDBOX/fakebin/launchctl" "$SANDBOX/fakebin/systemctl" "$SANDBOX/sleep-service.sh"
note "假命令就绪：launchctl / systemctl（都只写沙箱 pidfile 与日志）"

# ══════════════════════════════════════════════════════════════════════════════
hdr "① 静态契约：构建必须走仓库自己的入口，绝不手写 go build"
# setup 里不得出现被执行的 go build（注释/文案不算）
GOBUILD_HITS="$(python3 - "$SETUP" <<'PY'
import re, sys
bad = []
for i, line in enumerate(open(sys.argv[1], encoding="utf-8"), 1):
    if line.lstrip().startswith("#"):
        continue
    # 真·命令形态的 go build，且该行不含中文（中文只在注释/文案里）
    if re.search(r"(^|[;&|(]|\s)go\s+build(\s|$)", line) and not re.search(r"[\u4e00-\u9fff]", line):
        bad.append("%d: %s" % (i, line.rstrip()))
print("\n".join(bad))
PY
)"
[ -z "$GOBUILD_HITS" ] && ok "setup-zerg.sh 无手写 go build（构建走仓库自己的入口）" || { bad "setup 里出现了手写 go build"; printf '%s\n' "$GOBUILD_HITS" | sed 's/^/     /'; }
has "$SETUP" 'scripts/build/cmd/zerg-build-all/main.go' "setup 调用构建器真身（Go 半件）"
has "$SETUP" 'go run ./cmd/zerg-build-all' "setup 用 go run 调仓库构建器"
# 真仓构建器是身份注入 + ad-hoc 重签的单一入口（setup 依赖它，须确有这两样）
has "$REPO_ROOT/scripts/build/cmd/zerg-build-all/main.go" '-ldflags' "真仓构建器有身份注入（-ldflags）"
has "$REPO_ROOT/scripts/build/internal/sign/sign.go" '"codesign", "-s"' "真仓构建器有 ad-hoc 重签（internal/sign）"
has "$REPO_ROOT/scripts/build/cmd/zerg-build-all/main.go" 'internal/version.Commit=' "真仓构建器注入 Commit 身份"
# ★ 2026-10-15 清账批 F46：本行原调 scripts/gates/check-shell-unicode-vars.py —— 该 py 已随 2026-10-07
#   退役批退场（登记 core/internal/contract/adopt-retire.json）⇒ 旧行恒读不到该 py rc=2、本断言恒红。
#   照 F27 先例（scripts/svc/setup-zerg.sh 同因同形）改调 **Go 继任件**：本沙箱**不保证** bin/zerg 在盘
#   （bin/ 是构建产物 · .gitignore ⇒ 全新检出/CI 无它；命令面也不注入 self 路径）⇒ 用 core 源码**现编现跑**
#   （⑨/⑩ 段本就真仓真构建 · Go 工具链是其既有前提 ⇒ 无新增依赖面）。
#   ★ 不写成 go run：go run **把子件退码一律抹成 1**（实测子件 rc=2 ⇒ go run rc=1、只在末行印 exit status N）
#   ⇒「门禁红 / 判不了」两态会被**合并**（本单硬线禁止）；故现编到 $TOOLS 临时件再直接 exec ⇒ 真退码 0/1/2 原样拿到。
UV_RC=0
( cd "$REPO_ROOT/core" && go build -o "$TOOLS/zerg-uv-gate" ./cmd/zerg ) >"$TOOLS/zerg-setup-uv.txt" 2>&1 || UV_RC=3
[ "$UV_RC" -eq 0 ] && { ( cd "$REPO_ROOT/core" && "$TOOLS/zerg-uv-gate" gate check check-shell-unicode-vars --check "$SETUP" ) >"$TOOLS/zerg-setup-uv.txt" 2>&1; UV_RC=$?; }
if [ "$UV_RC" -eq 0 ]; then
  ok "setup-zerg.sh 过 \$VAR/非 ASCII 门禁（Go 半 · zerg gate check check-shell-unicode-vars）"
elif [ "$UV_RC" -eq 1 ]; then
  bad "setup-zerg.sh 未过 \$VAR/非 ASCII 门禁（Go 半 rc=1 · 门禁红）"; sed 's/^/     /' "$TOOLS/zerg-setup-uv.txt"
elif [ "$UV_RC" -eq 2 ]; then
  bad "setup-zerg.sh 变量写法门禁判不了（Go 半 rc=2 · 不给结论 ⇒ ✗ 不放行）"; sed 's/^/     /' "$TOOLS/zerg-setup-uv.txt"
else
  bad "setup-zerg.sh 变量写法门禁判不了（Go 半现编不出来 rc=$UV_RC ⇒ ✗ 不放行）"; sed 's/^/     /' "$TOOLS/zerg-setup-uv.txt"
fi
grep -q 'declare -A' "$SETUP" && bad 'setup 用了 declare -A（本机 bash 3.2 不支持）' || ok 'setup 未用 declare -A（bash 3.2 兼容）'

# ══════════════════════════════════════════════════════════════════════════════
hdr "② 组件集：controller=core,agent(+ui darwin)；node=core,agentd（不含 ui）"
DRY_CTL="$(bash "$SETUP" --dir "$SANDBOX/dry/tree" --dry-run 2>&1)"
case "$DRY_CTL" in *'（组件 core,agent,ui）'*) ok 'controller + darwin ⇒ 含 ui' ;; *) bad "controller 组件集不对：$DRY_CTL" ;; esac
DRY_NOUI="$(bash "$SETUP" --dir "$SANDBOX/dry/tree" --dry-run --no-ui 2>&1)"
case "$DRY_NOUI" in *'（组件 core,agent）'*) ok 'controller --no-ui ⇒ core,agent' ;; *) bad "--no-ui 组件集不对" ;; esac
case "$DRY_NOUI" in *',ui'*) bad "(--no-ui 仍含 ui)" ;; *) ok 'controller --no-ui 不含 ui' ;; esac
DRY_NODE="$(bash "$SETUP" --dir "$SANDBOX/dry/tree" --role node --no-service --dry-run 2>&1)"
case "$DRY_NODE" in *'（组件 core,agentd）'*) ok 'node ⇒ core,agentd（精确集合）' ;; *) bad "node 组件集不对：$DRY_NODE" ;; esac
case "$DRY_NODE" in *',ui'*) bad 'node 组件集含 ui（违反 UI 仅 Mac）' ;; *) ok 'node 组件集不含 ui' ;; esac
case "$DRY_CTL" in *'git clone --depth 1 --branch main'*) ok 'dry-run 计划里有 clone 命令' ;; *) bad 'dry-run 未展示 clone' ;; esac
# --dry-run 零副作用：不建树、不动 bin/、不写 plist、不调 launchctl、不写印记
[ ! -e "$SANDBOX/dry" ] && ok '--dry-run 未创建任何目录' || bad '--dry-run 竟然建了目录'
[ ! -e "$SANDBOX/LaunchAgents/com.zerg.core.plist" ] && ok '--dry-run 未写 plist' || bad '--dry-run 写了 plist'
[ ! -s "$LAUNCH_LOG" ] && ok '--dry-run 零 launchctl 调用' || { bad '--dry-run 调了 launchctl'; sed 's/^/     /' "$LAUNCH_LOG"; }

# ══════════════════════════════════════════════════════════════════════════════
hdr "③ controller 全链：clone → 构建 → 原子安装 → launchd plist → 身份对账"
export ZERG_SETUP_LAUNCHCTL="$SANDBOX/fakebin/launchctl"
export ZERG_SETUP_LAUNCHD_DIR="$SANDBOX/LaunchAgents"
export ZERG_API_BASE="http://127.0.0.1:$PORT"
export ZERG_SETUP_WAIT_S=15
export ZERG_SANDBOX_PORT="$PORT"
export ZERG_TOKEN_FILE="$SANDBOX/no-token"   # 沙箱不用真机令牌
CTL_TREE="$SANDBOX/ctl/tree"; CTL_PREFIX="$SANDBOX/ctl/prefix"
: > "$LAUNCH_LOG"
OUT1="$(bash "$SETUP" --dir "$CTL_TREE" --repo "$PUB" --ref main --role controller --no-ui --prefix "$CTL_PREFIX" 2>&1)"; RC1=$?
echo "$OUT1" | sed 's/^/     /'
ck 'controller bootstrap 退出码 0' "$RC1" '0'
TREE_SHA="$(gitq -C "$CTL_TREE" rev-parse HEAD)"
ck 'clone 到位且树 HEAD == 公开仓 main' "$(sha12 "$TREE_SHA")" "$(sha12 "$C1")"
[ -x "$CTL_PREFIX/zerg-core" ] && ok '安装件 zerg-core 在位且可执行' || bad 'zerg-core 未装'
[ -x "$CTL_PREFIX/zerg-agent" ] && ok '安装件 zerg-agent 在位' || bad 'zerg-agent 未装'
[ ! -e "$CTL_PREFIX/zerg-ui" ] && ok 'controller --no-ui：未装 ui' || bad '竟装了 ui'
DISK_SHA="$("$CTL_PREFIX/zerg-core" --version 2>/dev/null | awk '{print $3}')"
if matchp "$DISK_SHA" "$TREE_SHA"; then ok "安装件自报 == 树 HEAD（$(sha12 "$DISK_SHA")）"; else bad "安装件自报 [$DISK_SHA] ≠ 树 HEAD [$(sha12 "$TREE_SHA")]"; fi
[ -f "$CTL_TREE/.install_method" ] && ck '写了 .install_method = git' "$(cat "$CTL_TREE/.install_method")" 'git' || bad '未写 .install_method'
PLIST="$SANDBOX/LaunchAgents/com.zerg.core.plist"
if [ -f "$PLIST" ]; then
  ok 'launchd plist 已生成'
  has "$PLIST" '<key>KeepAlive</key><true/>' 'plist KeepAlive=true'
  has "$PLIST" '<key>RunAtLoad</key><true/>' 'plist RunAtLoad=true'
  has "$PLIST" '<key>ThrottleInterval</key><integer>10</integer>' 'plist ThrottleInterval=10'
  has "$PLIST" 'zerg-core-daemon.sh' 'plist 经仓库守护包装（源 .env + 补 PATH）'
  has "$PLIST" '<key>PATH</key>' 'plist 有 PATH 处理'
  has "$PLIST" "<string>${CTL_TREE}</string>" 'plist WorkingDirectory = 树路径'
  plutil -lint "$PLIST" >/dev/null 2>&1 && ok 'plist 语法有效（plutil -lint）' || bad 'plist 语法无效'
else
  bad '未生成 launchd plist'
fi
grep -q 'launchctl bootstrap' "$LAUNCH_LOG" && ok 'launchctl bootstrap 被调用（未托管 ⇒ 安装）' || bad '未调用 bootstrap'
LIVE_SHA="$(curl -s -m 3 "http://127.0.0.1:$PORT/api/capabilities" 2>/dev/null | python3 -c 'import json,sys;print(json.load(sys.stdin).get("code_sha",""))' 2>/dev/null || echo '')"
if matchp "$LIVE_SHA" "$TREE_SHA"; then ok "运行进程自报 code_sha == 树 HEAD（$(sha12 "$LIVE_SHA")）"; else bad "运行进程自报 [$LIVE_SHA] ≠ 树 HEAD [$(sha12 "$TREE_SHA")]"; fi
case "$OUT1" in *'运行进程自报 code_sha='*) ok 'verify 走的是「运行进程自报」' ;; *) bad 'verify 未见运行进程自报' ;; esac

hdr "④ 幂等二跑：重写 plist + kickstart -k（reload）；换装留 .prev"
: > "$LAUNCH_LOG"
OUT2="$(bash "$SETUP" --dir "$CTL_TREE" --repo "$PUB" --ref main --role controller --no-ui --prefix "$CTL_PREFIX" 2>&1)"; RC2=$?
echo "$OUT2" | sed 's/^/     /'
ck '二跑退出码 0（幂等）' "$RC2" '0'
[ -f "$CTL_PREFIX/zerg-core.prev" ] && ok '二跑留了 .prev（原子换装纪律）' || bad '二跑没留 .prev'
grep -q 'kickstart -k' "$LAUNCH_LOG" && ok '二跑走 kickstart -k（已托管 ⇒ 重载）' || bad '二跑未走 kickstart'
case "$OUT2" in *'已在 main@'*) ok '取码幂等：已在目标提交，未改动工作树' ;; *) bad '取码非幂等提示缺失' ;; esac
LIVE2="$(curl -s -m 3 "http://127.0.0.1:$PORT/api/capabilities" 2>/dev/null | python3 -c 'import json,sys;print(json.load(sys.stdin).get("code_sha",""))' 2>/dev/null || echo '')"
if matchp "$LIVE2" "$TREE_SHA"; then ok "二跑后运行进程自报仍 == 树 HEAD（$(sha12 "$LIVE2")）"; else bad "二跑后运行进程自报 [$LIVE2] ≠ 树 HEAD [$(sha12 "$TREE_SHA")]"; fi

hdr "④b 取码幂等：已存在且落后 ⇒ fetch + reset --hard 对齐（明确报，不静默）"
printf 'k3\n' >> "$WORK/README.md"
gitq -C "$WORK" add -A && gitq -C "$WORK" commit -q -m 'c2: advance public tip'
gitq -C "$WORK" push -q origin main
C2B="$(gitq -C "$WORK" rev-parse main)"
OUT2B="$(bash "$SETUP" --dir "$CTL_TREE" --repo "$PUB" --ref main --role controller --no-ui --no-service --prefix "$CTL_PREFIX" 2>&1)"; RC2B=$?
echo "$OUT2B" | sed 's/^/     /'
ck '落后树取码 ⇒ 退出码 0' "$RC2B" '0'
case "$OUT2B" in *'对齐到'*) ok '明确报「对齐到 <ref>@<sha>」（不静默）' ;; *) bad '未报对齐动作' ;; esac
ck '树 HEAD 已对齐公开仓新 tip' "$(gitq -C "$CTL_TREE" rev-parse HEAD)" "$C2B"

hdr "⑤ 负例 · 身份对账：活进程自报 ≠ 安装件 ⇒ 退出码 5"
# 造一件「注入别的 commit」的真玩具件当活进程（模拟换了盘没换活进程）
"$SANDBOX/fakebin/launchctl" bootout "gui/$(id -u)/com.zerg.core" >/dev/null 2>&1 || true
sleep 0.5
# 用玩具树源码，注入一个不同的 commit → 活进程自报 ≠ 安装件（安装件是 C1）
STALE="${TOOLS}/stale-core"
( cd "$CTL_TREE/core" && GOFLAGS=-mod=mod GOSUMDB=off GOTOOLCHAIN=local go build -trimpath -buildvcs=false \
    -ldflags "-s -w -X github.com/Mr2109/zerg-swarm/core/internal/version.Commit=deadbeefdeadbeefdeadbeefdeadbeefdeadbeef -X github.com/Mr2109/zerg-swarm/core/internal/version.BuildTime=2026-09-13T00:00:00Z" \
    -o "$STALE" ./cmd/zerg-core ) && ok '造了「旧身份」活进程件（注入 deadbeef…）' || bad '造旧件失败'
chmod +x "$STALE"
export ZERG_FAKE_LAUNCH_STALE_CORE="$STALE"; export ZERG_SANDBOX_PORT="$PORT"
OUT5="$(bash "$SETUP" --dir "$CTL_TREE" --repo "$PUB" --ref main --role controller --no-ui --prefix "$CTL_PREFIX" 2>&1)"; RC5=$?
echo "$OUT5" | tail -6 | sed 's/^/     /'
ck '活进程自报 ≠ 安装件 ⇒ 退出码 5' "$RC5" '5'
case "$OUT5" in *'身份对账失败'*) ok '报错点明「身份对账失败」' ;; *) bad '未点明身份对账失败' ;; esac
unset ZERG_FAKE_LAUNCH_STALE_CORE

hdr "⑥ 负例 · 脏树：有未提交改动 ⇒ 退出码 6，不静默改动"
echo 'dirty' > "$CTL_TREE/DIRTY.txt"
OUT6="$(bash "$SETUP" --dir "$CTL_TREE" --repo "$PUB" --ref main --role controller --no-ui --prefix "$CTL_PREFIX" 2>&1)"; RC6=$?
echo "$OUT6" | sed 's/^/     /'
ck '脏树 ⇒ 退出码 6' "$RC6" '6'
[ -f "$CTL_TREE/DIRTY.txt" ] && ok '脏树原样保留（未静默清理/覆盖）' || bad '脏改动被弄没了'
rm -f "$CTL_TREE/DIRTY.txt"
# 目标存在但不是 git 检出 ⇒ 拒绝覆盖
PLAINDIR="$SANDBOX/plain"; mkdir -p "$PLAINDIR"; echo 'x' > "$PLAINDIR/existing-file"
OUT6b="$(bash "$SETUP" --dir "$PLAINDIR" --role controller --no-service 2>&1)"; RC6b=$?
ck '目标存在且非 git 检出 ⇒ 退出码 6（拒绝覆盖）' "$RC6b" '6'
[ -f "$PLAINDIR/existing-file" ] && ok '非检出目录原样保留' || bad '非检出目录被覆盖'

hdr "⑦ 负例 · 工具链不合：钉住 go1.99.0 ⇒ 退出码 7 + 安装指引，未构建未安装"
NEG_TREE="$SANDBOX/neg/tree"; NEG_PREFIX="$SANDBOX/neg/prefix"
OUT7="$(bash "$SETUP" --dir "$NEG_TREE" --repo "$PUB" --ref badpin --role controller --no-ui --prefix "$NEG_PREFIX" 2>&1)"; RC7=$?
echo "$OUT7" | sed 's/^/     /'
ck '工具链不合 ⇒ 退出码 7' "$RC7" '7'
case "$OUT7" in *'go1.99.0'*) ok '点明了钉住值' ;; *) bad '未点明钉住值' ;; esac
case "$OUT7" in *'brew install go'*|*'go.dev/dl'*) ok '给了安装指引（且绝不自行升级）' ;; *) bad '缺少安装指引' ;; esac
[ ! -e "$NEG_PREFIX/zerg-core" ] && ok '拒绝时未安装任何文件' || bad '拒绝时却装了文件'
[ ! -e "$NEG_TREE/bin/zerg-core" ] && ok '拒绝时未构建任何产物' || bad '拒绝时却构建了'

hdr "⑧ 负例 · 平台：ui 非 darwin ⇒ 4；controller 在 linux ⇒ 4；node 无 systemd ⇒ 4"
OUT8a="$(ZERG_SETUP_OS=linux bash "$SETUP" --dir "$SANDBOX/p8/a" --role node --no-service --components ui --dry-run 2>&1)"; RC8a=$?
echo "$OUT8a" | sed 's/^/     /'
ck 'linux 请求 ui ⇒ 退出码 4' "$RC8a" '4'
case "$OUT8a" in *'UI 只出 Mac'*) ok '点明「UI 只出 Mac」' ;; *) bad '未点明 UI 平台限制' ;; esac
OUT8b="$(ZERG_SETUP_OS=linux bash "$SETUP" --dir "$SANDBOX/p8/b" --role controller --dry-run 2>&1)"; RC8b=$?
ck 'controller 在 linux ⇒ 退出码 4（launchd 仅 macOS）' "$RC8b" '4'
[ ! -e "$SANDBOX/p8/a" ] && ok '拒绝分支零副作用（未建目录）' || bad '拒绝分支建了目录'
# node 无 systemd 且未显式注入：默认 darwin 主机 ⇒ 拒绝
env -u ZERG_SETUP_SYSTEMCTL bash "$SETUP" --dir "$SANDBOX/p8/c" --role node >"$TOOLS/zerg-setup-p8c.txt" 2>&1; RC8c=$?
echo "     $(cat "$TOOLS/zerg-setup-p8c.txt" | head -2)" >/dev/null
ck 'node 无 systemd（且未显式注入）⇒ 退出码 4' "$RC8c" '4'
[ ! -e "$SANDBOX/p8/c" ] && ok 'node 前置拒绝零副作用（未 clone）' || bad 'node 前置拒绝仍建了目录'

# ══════════════════════════════════════════════════════════════════════════════
hdr "⑨ node 全链（**真仓真构建**）：clone 真仓 → 真构建器 go run ./cmd/zerg-build-all → core+agentd → systemd unit"
export ZERG_SETUP_SYSTEMCTL="$SANDBOX/fakebin/systemctl"
export ZERG_FAKE_UNIT_BIN="$SANDBOX/sleep-service.sh"
export ZERG_SETUP_UNIT_DIR="$SANDBOX/units"
NODE_TREE="$SANDBOX/node/tree"; NODE_PREFIX="$SANDBOX/node/bin"
: > "$SYSCTL_LOG"
OUT9="$(bash "$SETUP" --dir "$NODE_TREE" --repo "$REPO_ROOT" --ref main --role node \
        --prefix "$NODE_PREFIX" --controller "http://127.0.0.1:$PORT" --unit-dir "$SANDBOX/units" 2>&1)"; RC9=$?
echo "$OUT9" | sed 's/^/     /'
ck 'node bootstrap（真仓）退出码 0' "$RC9" '0'
REAL_HEAD="$(gitq -C "$NODE_TREE" rev-parse HEAD)"
[ -f "$NODE_TREE/bin/build-info.json" ] && ok '真仓构建器确有产出 build-info.json（真构建）' || bad '真构建产物缺失'
BI_COMMIT="$(python3 -c 'import json,sys;print(json.load(open(sys.argv[1]))["commit"])' "$NODE_TREE/bin/build-info.json" 2>/dev/null || echo '')"
ck 'build-info.json 的 commit == 真仓 HEAD（构建来自这棵树）' "$BI_COMMIT" "$(printf '%s' "$REAL_HEAD" | cut -c1-8)"
[ -x "$NODE_PREFIX/zerg-core" ] && ok 'node 装了 core（该机将来可自更新）' || bad 'node 未装 core'
[ -x "$NODE_PREFIX/zerg-agentd" ] && ok 'node 装了 agentd（真在跑的那个）' || bad 'node 未装 agentd'
[ ! -e "$NODE_PREFIX/zerg-ui" ] && ok 'node 未装 ui' || bad 'node 装了 ui'
[ ! -e "$NODE_PREFIX/zerg-agent" ] && ok 'node 未装 agent（组件集 = core,agentd）' || bad 'node 竟装了 agent'
NODE_SHA="$("$NODE_PREFIX/zerg-agentd" --version 2>/dev/null | awk '{print $3}')"
ck 'zerg-agentd 自报 == 真仓 HEAD' "$NODE_SHA" "$(printf '%s' "$REAL_HEAD" | cut -c1-8)"
# 与 setup-zerg.sh 同一真源：单元名 = 该机自己的 `<机名>-agent`（本沙箱未给 --node-name ⇒ 机名取 hostname -s）
AGENTD_UNIT="$(hostname -s)-agent"
UNIT="$SANDBOX/units/${AGENTD_UNIT}.service"
if [ -f "$UNIT" ]; then
  ok 'systemd unit 已生成'
  has "$UNIT" "ExecStart=${NODE_PREFIX}/zerg-agentd" 'unit ExecStart = 安装前缀的 zerg-agentd'
  has "$UNIT" 'Restart=always' 'unit Restart=always'
  has "$UNIT" "EnvironmentFile=-${NODE_TREE}/.env" 'unit 源仓库 .env'
  has "$UNIT" 'WantedBy=multi-user.target' 'unit 开机自启'
else
  bad '未生成 systemd unit'
fi
grep -q 'systemctl daemon-reload' "$SYSCTL_LOG" && ok 'systemctl daemon-reload 被调用' || bad '未调用 daemon-reload'
grep -qE 'systemctl (enable|start|restart)' "$SYSCTL_LOG" && ok 'systemctl enable/start 被调用（服务已注册）' || bad '未启动服务'
case "$OUT9" in *"服务 ${AGENTD_UNIT} = active"*) ok '服务 is-active 被核对（node 口径）' ;; *) bad '未见服务活性核对' ;; esac
case "$OUT9" in *'check-gotoolchain.py'*|*'两模块工具链钉住一致'*) ok '真仓上跑了 check-gotoolchain.py（单一真源一致性）' ;; *) bad '未跑工具链一致性门禁' ;; esac

hdr "⑩ 负例 · node 服务没起来（假 systemctl no-op）⇒ 退出码 5"
rm -f "$SANDBOX/systemd-pids/${AGENTD_UNIT}.pid"
OUT10="$(ZERG_FAKE_SYSTEMCTL_NOOP=1 bash "$SETUP" --dir "$NODE_TREE" --repo "$REPO_ROOT" --ref main --role node \
        --prefix "$NODE_PREFIX" --controller "http://127.0.0.1:$PORT" --unit-dir "$SANDBOX/units" 2>&1)"; RC10=$?
echo "$OUT10" | tail -5 | sed 's/^/     /'
ck '服务未 active ⇒ 退出码 5（不假装完成）' "$RC10" '5'
case "$OUT10" in *'未 active'*) ok '报错点明服务未 active' ;; *) bad '未点明服务未起' ;; esac

hdr "⑪ node 负例 · 安装件身份对账：zerg-agentd 自报 ≠ 树 HEAD ⇒ 退出码 5"
TOYNODE_TREE="$SANDBOX/toynode/tree"; TOYNODE_PREFIX="$SANDBOX/toynode/bin"
OUT11="$(ZERG_TOY_FORCE_SHA='deadbeefdeadbeefdeadbeefdeadbeefdeadbeef' bash "$SETUP" --dir "$TOYNODE_TREE" \
         --repo "$PUB" --ref main --role node --no-service --prefix "$TOYNODE_PREFIX" 2>&1)"; RC11=$?
echo "$OUT11" | tail -6 | sed 's/^/     /'
ck 'node 安装件自报 ≠ 树 HEAD ⇒ 退出码 5' "$RC11" '5'
case "$OUT11" in *'身份对账失败'*) ok '报错点明「身份对账失败」（node 口径）' ;; *) bad '未点明身份对账失败' ;; esac
# 反证：同一玩具 node 树、不强制身份 ⇒ 退出码 0（证明上面的红确由身份不一致引起）
OUT11b="$(bash "$SETUP" --dir "$TOYNODE_TREE" --repo "$PUB" --ref main --role node --no-service --prefix "$TOYNODE_PREFIX" 2>&1)"; RC11b=$?
ck '同一树不强制身份 ⇒ 退出码 0（反证红由身份不一致引起）' "$RC11b" '0'
[ -f "$TOYNODE_PREFIX/zerg-agentd.prev" ] && ok 'node 换装也留 .prev（原子换装纪律）' || bad 'node 换装未留 .prev'

# ══════════════════════════════════════════════════════════════════════════════
hdr "⑫ 隔离证明：真仓 bin/ 与 ~/.zerg/state/ 整轮不变；假命令只写沙箱"
"$SANDBOX/fakebin/launchctl" bootout "gui/$(id -u)/com.zerg.core" >/dev/null 2>&1 || true
REAL_BIN_AFTER="$(cd "$REPO_ROOT" && ls -la bin 2>/dev/null | shasum -a 256 | awk '{print $1}'; shasum -a 256 bin/* 2>/dev/null | awk '{print $1}' | shasum -a 256 | awk '{print $1}')"
REAL_STATE_AFTER="$(find "$HOME/.zerg/state" -type f ! -name 'update_check.json' 2>/dev/null | sort | xargs -I{} shasum -a 256 {} 2>/dev/null | shasum -a 256 | awk '{print $1}')"
[ "$REAL_BIN_SNAP" = "$REAL_BIN_AFTER" ] && ok '真仓 bin/ 未变' || bad '真仓 bin/ 被改动（越界！）'
[ "$REAL_STATE_SNAP" = "$REAL_STATE_AFTER" ] && ok '真仓 ~/.zerg/state/ 未变' || bad '真仓 state/ 被改动（越界！）'
UNKNOWN_UNITS="$(grep -vE "daemon-reload|${AGENTD_UNIT}" "$SYSCTL_LOG" || true)"
[ -z "$UNKNOWN_UNITS" ] && ok "假 systemctl 只碰沙箱 unit（daemon-reload / ${AGENTD_UNIT}）" || { bad "假 systemctl 触及了别的 unit"; printf '%s\n' "$UNKNOWN_UNITS" | sed 's/^/     /'; }
[ ! -e "$HOME/Library/LaunchAgents/com.zerg.core.plist.new" ] && ok '未在真机 LaunchAgents 留下半成品' || bad '真机 LaunchAgents 被写'

printf '\n──────── 结果：%d 过 / %d 败 ────────\n' "$PASS" "$FAIL"
[ "$FAIL" = "0" ]
