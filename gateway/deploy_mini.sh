#!/bin/bash
#
# deploy_mini.sh — 部署子端 Agent 到 Mini（protocol.md §10）
#
# 职责: 仅 scp 文件（agent.py + agent_models.yaml + launchd plist）；令牌经 ssh stdin 落远端 600 环境档
#      默认不执行 launchctl（避免干扰）；--install-launchd 时仅 bootstrap
# 注意: Mini SSH 认证当前可能被拒（TASKS 环境说明），部署前需先解决登录
#
set -euo pipefail
cd "$(dirname "$0")"

MINI_HOST="${MINI_HOST:-a1@192.168.110.109}"
# ---- 口令入口（凭据纪律：口令**永不进本机 argv / shell 历史**）----
#   正门（按优先级）：
#     ① `--password-file <600档>`：argv 上只见**档路径**，口令值只在脚本内部出现；
#     ② `--password-stdin`：`printf '%s\n' <口令> | $0 --password-stdin …`（值经 stdin，不进 argv）；
#     ③ 不填 ⇒ 走 ssh key 免密（推荐）。
#   弃用：`MINI_PASS` 环境变量 —— 仍能跑（打一次性警告到 stderr），但用法/文档不再教它。
#   禁式：`--password <明文>` ⇒ 口令同时进本机 `ps` 与 shell 历史 ✗
#        ⇒ 本脚本**拒收明文并退 2**；仅当值确实指向一个已存在的**口令档**时按 ① 接受（兼容旧调用）。
MINI_PASS_ENV="${MINI_PASS:-}"  # 已弃用入口（只读一次，见下方解析块）
MINI_PASS=""                    # 生效变量：只由 ①档 / ②stdin / ③弃用环境变量 赋值
MINI_PASSFILE=""
MINI_PASS_STDIN=0
MINI_AGENT_DIR="~/agent"               # 远端 ~/agent（Mini 用户 a1）
CONTROLLER="${CONTROLLER:-}"
INSTALL_LAUNCHD=0
# ---- 令牌入口（凭据纪律：令牌**永不进本机 argv / shell 历史**）----
#   正门（按优先级）：
#     ① `--token-file <600档>`：argv 上只见**档路径**，令牌值只在脚本内部出现；
#     ② `--token-stdin`：printf '%s\n' <令牌> | $0 --token-stdin …（值经 stdin，不进 argv）；
#     ③ 不填 ⇒ 读 `~/.zerg/token`（600 权限档 · 推荐）。
#   弃用：`ZERG_AUTH_TOKEN` 环境变量 —— 仍能跑（打一次性警告到 stderr），但用法/文档不再教它。
#   禁式：`--token <明文>` ⇒ 令牌同时进本机 `ps` 与 shell 历史 ✗
#        ⇒ 本脚本**拒收明文并退 2**；仅当值确实指向一个已存在的**令牌档**时按 ① 接受（兼容旧调用）。
TOKEN_ENV="${ZERG_AUTH_TOKEN:-}"      # 已弃用入口（只读一次，见下方解析块）
TOKEN=""                              # 生效变量：只由 ①档 / ②stdin / ③默认档 / 弃用环境变量 赋值
MINI_TOK_FILE=""
MINI_TOK_STDIN=0
TOK_DEFAULT_FILE="${ZERG_TOKEN_FILE:-$HOME/.zerg/token}"
MINI_AGENT_ENV="${MINI_AGENT_ENV:-${MINI_AGENT_DIR}/x3-agent.env}"   # 远端 600 环境档（plist 只引用它）

usage() {
    echo "用法: $0 [--host ms01@192.168.1.136] [--controller http://<主控IP>:8580] [--install-launchd] [口令入口…]"
    echo "  口令入口（三者都不进 argv/shell 历史）:"
    echo "    --password-file <600档>   口令档（推荐 · 属组/其他位须为 0）"
    echo "    --password-stdin          printf '%s\\n' <口令> | $0 --password-stdin …"
    echo "    不填                       走 ssh key 免密（推荐）"
    echo "  已禁用: --password <明文>（进本机 ps 与 shell 历史）⇒ 退 2"
    echo "  已弃用: MINI_PASS 环境变量（仍能跑 · 会打一次性警告；文档/用法不再教）"
    echo "  令牌入口（同样不进 argv/shell 历史）:"
    echo "    --token-file <600档>      令牌档（推荐 · 属组/其他位须为 0）"
    echo "    --token-stdin             printf '%s\\n' <令牌> | $0 --token-stdin …"
    echo "    不填                       读 ~/.zerg/token（600 权限档）"
    echo "  已禁用: --token <明文>（进本机 ps 与 shell 历史）⇒ 退 2"
    echo "  已弃用: ZERG_AUTH_TOKEN 环境变量（仍能跑 · 会打一次性警告；文档/用法不再教）"
    exit 1
}

while [[ $# -gt 0 ]]; do
    case "$1" in
        --host) MINI_HOST="$2"; shift 2 ;;
        --password-file) MINI_PASSFILE="$2"; shift 2 ;;
        --password-stdin) MINI_PASS_STDIN=1; shift ;;
        --password)
            # 明文形态已禁用。兼容口径：值若确实指向一个已存在的**口令档** ⇒ 按 --password-file 接受；
            # 其余（明文值）⇒ 拒收 · 退 2 · 明说改用哪两个入口。
            if [[ -n "${2:-}" && -f "${2:-}" ]]; then
                MINI_PASSFILE="$2"; shift 2
            else
                echo "❌ --password 不再接受**明文口令**：明文会同时进本机 ps 与 shell 历史（= 已泄露）" >&2
                echo "   请改用 ① --password-file <600权限口令档>  或 ② printf '%s\\n' <口令> | $0 --password-stdin …" >&2
                exit 2
            fi ;;
        --controller) CONTROLLER="$2"; shift 2 ;;
        --install-launchd) INSTALL_LAUNCHD=1; shift ;;
        --token-file) MINI_TOK_FILE="$2"; shift 2 ;;
        --token-stdin) MINI_TOK_STDIN=1; shift ;;
        --token)
            # 明文形态已禁用（与 --password 同口径）。兼容：值若确实指向一个已存在的**令牌档** ⇒ 按 --token-file 接受；
            # 其余（明文值）⇒ 拒收 · 退 2 · 明说改用哪两条入口。
            if [[ -n "${2:-}" && -f "${2:-}" ]]; then
                MINI_TOK_FILE="$2"; shift 2
            else
                echo "❌ --token 不再接受**明文令牌**：明文会同时进本机 ps 与 shell 历史（= 已泄露）" >&2
                echo "   请改用 ① --token-file <600权限令牌档>  或 ② printf '%s\\n' <令牌> | $0 --token-stdin …" >&2
                exit 2
            fi ;;
        -h|--help) usage ;;
        *) echo "未知参数: $1"; usage ;;
    esac
done

# ---- 口令解析（唯一入口：600 档 / stdin / 已弃用环境变量；值一律不进 argv）----
_pw_perm() {  # 打印 9 位权限串（如 rw-------）；读不到 ⇒ rc=1
    # 只取 `ls -l` 第 1 字段的前 9 位（macOS 会在末尾追加 `@`/`+` 标记 ACL/xattr ⇒ 必须裁掉）
    local m
    m="$(ls -ld -- "$1" 2>/dev/null)" || return 1
    m="${m%% *}"
    m="${m#?}"
    printf '%s' "${m:0:9}"
}
if [[ -n "${MINI_PASSFILE}" ]]; then
    [[ -f "${MINI_PASSFILE}" ]] || { echo "❌ 口令档不存在或不是普通文件: ${MINI_PASSFILE}（--password-file）" >&2; exit 2; }
    _pm="$(_pw_perm "${MINI_PASSFILE}")" || _pm=""
    [[ "${#_pm}" -eq 9 && "${_pm:3:6}" == "------" ]] || {
        echo "❌ 口令档权限过宽（现读: ${_pm:-未知}）：要求属组/其他位全为 0（600）" >&2
        echo "   chmod 600 ${MINI_PASSFILE}  # 再重跑" >&2
        exit 2
    }
    MINI_PASS="$(cat "${MINI_PASSFILE}")"   # argv 只见档路径；$( ) 去掉行尾换行
    [[ -n "${MINI_PASS}" ]] || { echo "❌ 口令档是空的: ${MINI_PASSFILE}" >&2; exit 2; }
elif [[ "${MINI_PASS_STDIN}" == "1" ]]; then
    IFS= read -r MINI_PASS || true          # 值只经 stdin，不进 argv
    [[ -n "${MINI_PASS}" ]] || { echo "❌ --password-stdin 未从 stdin 读到口令（读到空行）" >&2; exit 2; }
elif [[ -n "${MINI_PASS_ENV}" ]]; then
    echo "⚠️  已弃用入口：环境变量 MINI_PASS 仍能跑（本批不删），但环境变量对同 uid 进程可见。" >&2
    echo "    请改用: --password-file <600档>  或  printf '%s\\n' <口令> | $0 --password-stdin …" >&2
    MINI_PASS="${MINI_PASS_ENV}"
fi

# ---- 令牌解析（唯一入口：600 档 / stdin / 默认档 / 已弃用环境变量；值一律不进 argv）----
if [[ -n "${MINI_TOK_FILE}" ]]; then
    [[ -f "${MINI_TOK_FILE}" ]] || { echo "❌ 令牌档不存在或不是普通文件: ${MINI_TOK_FILE}（--token-file）" >&2; exit 2; }
    _tm="$(_pw_perm "${MINI_TOK_FILE}")" || _tm=""
    [[ "${#_tm}" -eq 9 && "${_tm:3:6}" == "------" ]] || {
        echo "❌ 令牌档权限过宽（现读: ${_tm:-未知}）：要求属组/其他位全为 0（600）" >&2
        echo "   chmod 600 ${MINI_TOK_FILE}  # 再重跑" >&2
        exit 2
    }
    TOKEN="$(cat "${MINI_TOK_FILE}")"      # argv 只见档路径；$( ) 去掉行尾换行
    [[ -n "${TOKEN}" ]] || { echo "❌ 令牌档是空的: ${MINI_TOK_FILE}" >&2; exit 2; }
elif [[ "${MINI_TOK_STDIN}" == "1" ]]; then
    IFS= read -r TOKEN || true             # 值只经 stdin，不进 argv
    [[ -n "${TOKEN}" ]] || { echo "❌ --token-stdin 未从 stdin 读到令牌（读到空行）" >&2; exit 2; }
elif [[ -n "${TOKEN_ENV}" ]]; then
    echo "⚠️  已弃用入口：环境变量 ZERG_AUTH_TOKEN 仍能跑（本批不删），但环境变量对同 uid 进程可见。" >&2
    echo "    请改用: --token-file <600档>  或  printf '%s\\n' <令牌> | $0 --token-stdin …" >&2
    TOKEN="${TOKEN_ENV}"
elif [[ -f "${TOK_DEFAULT_FILE}" ]]; then
    TOKEN="$(cat "${TOK_DEFAULT_FILE}" 2>/dev/null || true)"   # 默认档（600 · 推荐）；argv 与用法串里都不出现值
fi
if [ -z "${TOKEN}" ]; then
    echo "❌ 未配置共享令牌：用 ① --token-file <600档> / ② --token-stdin，或写入 ${TOK_DEFAULT_FILE}（见 .env.example）" >&2
    exit 1
fi

# ---- 传输助手（凭据纪律：口令**不进命令行实参**）----
# sshpass 一律走 -e（口令经环境变量 SSHPASS 传入，且只挂在 sshpass 这一个子进程的环境上）；
#   禁式: sshpass -p "<值>" ⇒ 口令进本机进程表 ✗。口令为空 ⇒ 连 sshpass 都不挂（走 ssh key 免密）。
_host_cmd() {  # _host_cmd ssh|scp <参数…>
    local tool="$1"; shift
    if [[ -n "${MINI_PASS}" ]]; then
        SSHPASS="${MINI_PASS}" sshpass -e "${tool}" "$@"
    else
        "${tool}" "$@"
    fi
}

if [[ -z "$CONTROLLER" ]]; then
    LOCAL_IP=""
    for iface in en0 en1; do
        LOCAL_IP=$(ipconfig getifaddr "$iface" 2>/dev/null || true)
        [[ -n "$LOCAL_IP" ]] && break
    done
    [[ -n "$LOCAL_IP" ]] || { echo "!! 无法探测本机 IP，请用 --controller 指定"; exit 1; }
    CONTROLLER="http://${LOCAL_IP}:8580"
fi
echo "==> 主控地址: ${CONTROLLER}"

echo "==> scp agent_models.yaml → ${MINI_HOST}:${MINI_AGENT_DIR}/"   # agent.py 已 Go 化 ⇒ 不再 scp（GAP-20260926-65）
_host_cmd ssh -o StrictHostKeyChecking=no "${MINI_HOST}" \
    "mkdir -p ${MINI_AGENT_DIR}"
_host_cmd scp -o StrictHostKeyChecking=no \
    agent/agent_models.yaml \
    "${MINI_HOST}:${MINI_AGENT_DIR}/"

# launchd plist（只写文件）
PLIST_NAME="com.x3gw.agent.plist"
PLIST_TMP="/tmp/${PLIST_NAME}.$$"
cat > "${PLIST_TMP}" << PLIST_EOF
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
    <key>Label</key>
    <string>com.x3gw.agent</string>
    <key>ProgramArguments</key>
    <array>
        <!-- 安全红线（Q-207 · Mr2109 2026-09-26 拍板）：令牌既不进 argv（ps 可见）✗、也不进本 plist 正文 ✗
             ⇒ 命令行上只出现**环境档路径**（600）；值由下方 2b 步经 ssh **stdin** 落到该档，sh 启动时读入并导出；
             禁式: <string>--token</string> 邻 <string>值</string> · 以及在 EnvironmentVariables 里写令牌值 ✗ -->
        <string>/bin/sh</string>
        <string>-c</string>
        <string>set -a; . ${MINI_AGENT_ENV} || exit 1; exec /usr/bin/python3 ${MINI_AGENT_DIR}/agent.py --controller ${CONTROLLER} --registry ${MINI_AGENT_DIR}/agent_models.yaml --log-dir ${MINI_AGENT_DIR}</string>
    </array>
    <key>RunAtLoad</key>
    <true/>
    <key>KeepAlive</key>
    <true/>
    <key>StandardOutPath</key>
    <string>${MINI_AGENT_DIR}/launchd.out.log</string>
    <key>StandardErrorPath</key>
    <string>${MINI_AGENT_DIR}/launchd.err.log</string>
</dict>
</plist>
PLIST_EOF
_host_cmd scp -o StrictHostKeyChecking=no \
    "${PLIST_TMP}" "${MINI_HOST}:${MINI_AGENT_DIR}/${PLIST_NAME}"
rm -f "${PLIST_TMP}"
echo "==> plist 已写入 ${MINI_HOST}:${MINI_AGENT_DIR}/${PLIST_NAME}"
# plist 只含**环境档路径**（正文不含令牌值）⇒ 落盘仍置 600（只本用户可读，不进 argv）✗<644>
_host_cmd ssh -o StrictHostKeyChecking=no "${MINI_HOST}" \
    "chmod 600 ${MINI_AGENT_DIR}/${PLIST_NAME} && stat -f '%Lp %N' ${MINI_AGENT_DIR}/${PLIST_NAME}"

# ---- 2b. 写令牌环境档（plist 只引用它 · 值走 stdin ⇒ 不进 argv 也不进 plist 正文） ----
#   值来源 = 令牌入口：① --token-file <600档> / ② --token-stdin / ③ ~/.zerg/token / 弃用的 ZERG_AUTH_TOKEN
#   远端路径**不加引号**（远端 sh 才会展开 `~`）；落盘 600，写完当场验权限。
umask 077
printf 'X3GW_TOKEN=%s\n' "${TOKEN}" | _host_cmd ssh -o StrictHostKeyChecking=no "${MINI_HOST}" \
    "umask 077; cat > ${MINI_AGENT_ENV}.tmp && mv -f ${MINI_AGENT_ENV}.tmp ${MINI_AGENT_ENV} && chmod 600 ${MINI_AGENT_ENV} && stat -f '%Lp %N' ${MINI_AGENT_ENV}"
echo "==> 令牌环境档已写入 ${MINI_HOST}:${MINI_AGENT_ENV}（600 · 值不打印）"

if [[ "$INSTALL_LAUNCHD" == "1" ]]; then
    echo "==> 安装 launchd（bootstrap；仅当前用户域）"
    _host_cmd ssh -o StrictHostKeyChecking=no "${MINI_HOST}" \
        "cp ${MINI_AGENT_DIR}/${PLIST_NAME} ~/Library/LaunchAgents/ && \
         launchctl bootout gui/\$(id -u) ~/Library/LaunchAgents/${PLIST_NAME} 2>/dev/null || true; \
         launchctl bootstrap gui/\$(id -u) ~/Library/LaunchAgents/${PLIST_NAME} || true"
else
    echo ""
    echo "==> 部署完成（仅文件）。手动安装（Mini 上执行）:"
    echo "      cp ${MINI_AGENT_DIR}/${PLIST_NAME} ~/Library/LaunchAgents/"
    echo "      launchctl bootstrap gui/\$(id -u) ~/Library/LaunchAgents/${PLIST_NAME}"
    echo "    验证: printf 'X-Auth-Token: %s\\n' \"\$(cat ~/.zerg/token)\" | curl -s -H @- http://127.0.0.1:8100/status"
fi
