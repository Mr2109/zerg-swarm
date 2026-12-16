#!/bin/bash
#
# deploy_x3.sh — 部署子端 Agent 到 X3（protocol.md §10）
#
# 职责（安全红线）:
#   - 仅 scp 文件（agent_models.yaml + systemd 单元文件；重件走 zerg-swap-agent.sh）
#     ★ agent.py 已 Go 化（真件 zerg-agentd/main.go）⇒ 不再 scp（缺口 GAP-20260926-65 死引用）
#   - 写入 systemd 单元 x3-agent.service（默认只写文件，不执行 systemctl）
#   - 绝不执行 systemctl restart/start；不触碰 /data/models
# 可选 --install-systemd 时仅执行: sudo cp 单元 + daemon-reload + enable（仍不 restart）
#
set -euo pipefail
cd "$(dirname "$0")"

# ---- 参数 ----
X3_HOST="${X3_HOST:-g01@192.168.110.83}"
# ---- 口令入口（凭据纪律：口令**永不进本机 argv / shell 历史**）----
#   正门（按优先级）：
#     ① `--password-file <600档>`：argv 上只见**档路径**，口令值只在脚本内部出现；
#     ② `--password-stdin`：`printf '%s\n' <口令> | $0 --password-stdin …`（值经 stdin，不进 argv）；
#     ③ 不填 ⇒ 走 ssh key 免密（推荐）。
#   弃用：`X3_PASS` 环境变量 —— 仍能跑（打一次性警告到 stderr），但用法/文档不再教它。
#   禁式：`--password <明文>` ⇒ 口令同时进本机 `ps` 与 shell 历史 ✗
#        ⇒ 本脚本**拒收明文并退 2**；仅当值确实指向一个已存在的**口令档**时按 ① 接受（兼容旧调用）。
X3_PASS_ENV="${X3_PASS:-}"      # 已弃用入口（只读一次，见下方解析块）
X3_PASS=""                      # 生效变量：只由 ①档 / ②stdin / ③弃用环境变量 赋值
X3_PASSFILE=""
X3_PASS_STDIN=0
X3_AGENT_DIR="/home/g01/agent"
CONTROLLER="${CONTROLLER:-}"
INSTALL_SYSTEMD=0
# ---- 令牌入口（凭据纪律：令牌**永不进本机 argv / shell 历史**）----
#   正门（按优先级）：
#     ① `--token-file <600档>`：argv 上只见**档路径**，令牌值只在脚本内部出现；
#     ② `--token-stdin`：printf '%s\n' <令牌> | $0 --token-stdin …（值经 stdin，不进 argv）；
#     ③ 不填 ⇒ 读 `~/.zerg/token`（600 权限档 · 推荐）。
#   弃用：`ZERG_AUTH_TOKEN` 环境变量 —— 仍能跑（打一次性警告到 stderr），但用法/文档不再教它。
#   禁式：`--token <明文>` ⇒ 令牌同时进本机 `ps` 与 shell 历史 ✗
#        ⇒ 本脚本**拒收明文并退 2**；仅当值确实指向一个已存在的**令牌档**时按 ① 接受（兼容旧调用）。
TOKEN_ENV="${ZERG_AUTH_TOKEN:-}"    # 已弃用入口（只读一次，见下方解析块）
TOKEN=""                            # 生效变量：只由 ①档 / ②stdin / ③默认档 / 弃用环境变量 赋值
TOK_FILE=""
TOK_STDIN=0
TOK_DEFAULT_FILE="${ZERG_TOKEN_FILE:-$HOME/.zerg/token}"

usage() {
    echo "用法: $0 [--controller http://<主控IP>:8580] [--host g01@192.168.110.83] [--install-systemd] [口令入口…]"
    echo "  口令入口（三者都不进 argv/shell 历史）:"
    echo "    --password-file <600档>   口令档（推荐 · 属组/其他位须为 0）"
    echo "    --password-stdin          printf '%s\\n' <口令> | $0 --password-stdin …"
    echo "    不填                       走 ssh key 免密（推荐）"
    echo "  已禁用: --password <明文>（进本机 ps 与 shell 历史）⇒ 退 2"
    echo "  已弃用: X3_PASS 环境变量（仍能跑 · 会打一次性警告；文档/用法不再教）"
    echo "  令牌入口（同样不进 argv/shell 历史）:"
    echo "    --token-file <600档>      令牌档（推荐 · 属组/其他位须为 0）"
    echo "    --token-stdin             printf '%s\\n' <令牌> | $0 --token-stdin …"
    echo "    不填                       读 ~/.zerg/token（600 权限档）"
    echo "  已禁用: --token <明文>（进本机 ps 与 shell 历史）⇒ 退 2"
    echo "  已弃用: ZERG_AUTH_TOKEN 环境变量（仍能跑 · 会打一次性警告；文档/用法不再教）"
    echo "  --install-systemd : 额外执行 sudo 安装 systemd 单元（daemon-reload + enable，绝不 restart）"
    exit 1
}

while [[ $# -gt 0 ]]; do
    case "$1" in
        --controller) CONTROLLER="$2"; shift 2 ;;
        --host) X3_HOST="$2"; shift 2 ;;
        --password-file) X3_PASSFILE="$2"; shift 2 ;;
        --password-stdin) X3_PASS_STDIN=1; shift ;;
        --password)
            # 明文形态已禁用。兼容口径：值若确实指向一个已存在的**口令档** ⇒ 按 --password-file 接受；
            # 其余（明文值）⇒ 拒收 · 退 2 · 明说改用哪两个入口。
            if [[ -n "${2:-}" && -f "${2:-}" ]]; then
                X3_PASSFILE="$2"; shift 2
            else
                echo "❌ --password 不再接受**明文口令**：明文会同时进本机 ps 与 shell 历史（= 已泄露）" >&2
                echo "   请改用 ① --password-file <600权限口令档>  或 ② printf '%s\\n' <口令> | $0 --password-stdin …" >&2
                exit 2
            fi ;;
        --install-systemd) INSTALL_SYSTEMD=1; shift ;;
        --token-file) TOK_FILE="$2"; shift 2 ;;
        --token-stdin) TOK_STDIN=1; shift ;;
        --token)
            # 明文形态已禁用（与 --password 同口径）。兼容：值若确实指向一个已存在的**令牌档** ⇒ 按 --token-file 接受；
            # 其余（明文值）⇒ 拒收 · 退 2 · 明说改用哪两条入口。
            if [[ -n "${2:-}" && -f "${2:-}" ]]; then
                TOK_FILE="$2"; shift 2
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
if [[ -n "${X3_PASSFILE}" ]]; then
    [[ -f "${X3_PASSFILE}" ]] || { echo "❌ 口令档不存在或不是普通文件: ${X3_PASSFILE}（--password-file）" >&2; exit 2; }
    _pm="$(_pw_perm "${X3_PASSFILE}")" || _pm=""
    [[ "${#_pm}" -eq 9 && "${_pm:3:6}" == "------" ]] || {
        echo "❌ 口令档权限过宽（现读: ${_pm:-未知}）：要求属组/其他位全为 0（600）" >&2
        echo "   chmod 600 ${X3_PASSFILE}  # 再重跑" >&2
        exit 2
    }
    X3_PASS="$(cat "${X3_PASSFILE}")"      # argv 只见档路径；$( ) 去掉行尾换行
    [[ -n "${X3_PASS}" ]] || { echo "❌ 口令档是空的: ${X3_PASSFILE}" >&2; exit 2; }
elif [[ "${X3_PASS_STDIN}" == "1" ]]; then
    IFS= read -r X3_PASS || true           # 值只经 stdin，不进 argv
    [[ -n "${X3_PASS}" ]] || { echo "❌ --password-stdin 未从 stdin 读到口令（读到空行）" >&2; exit 2; }
elif [[ -n "${X3_PASS_ENV}" ]]; then
    echo "⚠️  已弃用入口：环境变量 X3_PASS 仍能跑（本批不删），但环境变量对同 uid 进程可见。" >&2
    echo "    请改用: --password-file <600档>  或  printf '%s\\n' <口令> | $0 --password-stdin …" >&2
    X3_PASS="${X3_PASS_ENV}"
fi

# ---- 令牌解析（唯一入口：600 档 / stdin / 默认档 / 已弃用环境变量；值一律不进 argv）----
if [[ -n "${TOK_FILE}" ]]; then
    [[ -f "${TOK_FILE}" ]] || { echo "❌ 令牌档不存在或不是普通文件: ${TOK_FILE}（--token-file）" >&2; exit 2; }
    _tm="$(_pw_perm "${TOK_FILE}")" || _tm=""
    [[ "${#_tm}" -eq 9 && "${_tm:3:6}" == "------" ]] || {
        echo "❌ 令牌档权限过宽（现读: ${_tm:-未知}）：要求属组/其他位全为 0（600）" >&2
        echo "   chmod 600 ${TOK_FILE}  # 再重跑" >&2
        exit 2
    }
    TOKEN="$(cat "${TOK_FILE}")"           # argv 只见档路径；$( ) 去掉行尾换行
    [[ -n "${TOKEN}" ]] || { echo "❌ 令牌档是空的: ${TOK_FILE}" >&2; exit 2; }
elif [[ "${TOK_STDIN}" == "1" ]]; then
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
    if [[ -n "${X3_PASS}" ]]; then
        SSHPASS="${X3_PASS}" sshpass -e "${tool}" "$@"
    else
        "${tool}" "$@"
    fi
}

# 自动探测主控本机 IP（WiFi en0 / en1，Mac）
if [[ -z "$CONTROLLER" ]]; then
    LOCAL_IP=""
    for iface in en0 en1; do
        LOCAL_IP=$(ipconfig getifaddr "$iface" 2>/dev/null || true)
        [[ -n "$LOCAL_IP" ]] && break
    done
    if [[ -z "$LOCAL_IP" ]]; then
        echo "!! 无法自动探测本机 IP，请用 --controller http://<IP>:8580 指定"
        exit 1
    fi
    CONTROLLER="http://${LOCAL_IP}:8580"
fi
echo "==> 主控地址: ${CONTROLLER}"

# ---- 1. scp 文件 ----
echo "==> scp agent_models.yaml → ${X3_HOST}:${X3_AGENT_DIR}/"
_host_cmd ssh -o StrictHostKeyChecking=no "${X3_HOST}" \
    "mkdir -p ${X3_AGENT_DIR}"
_host_cmd scp -o StrictHostKeyChecking=no \
    agent/agent_models.yaml \
    "${X3_HOST}:${X3_AGENT_DIR}/"

# ---- 2. 生成并写入 systemd 单元文件（只写文件） ----
# 安全红线（Q-207 · Mr2109 2026-09-26 拍板）：令牌**不进 argv、也不进 unit 明文**
#   禁式: ExecStart=… --token <值> ⇒ x3 侧 `ps` 与单元正文都能读到令牌 ✗
#   正解: 单元只带 EnvironmentFile= 指向 600 权限环境文件；值由进程自己从环境读
#   本脚本 CLI 正门: --token-file <600档> / --token-stdin（弃用: ZERG_AUTH_TOKEN 环境变量）
UNIT_NAME="x3-agent.service"
UNIT_TMP="/tmp/${UNIT_NAME}.$$"
AGENT_ENV="${AGENT_ENV:-${X3_AGENT_DIR}/x3-agent.env}"
cat > "${UNIT_TMP}" << UNIT_EOF
[Unit]
Description=X3 Model Gateway 子端 Agent (:8100)
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
User=g01
WorkingDirectory=${X3_AGENT_DIR}
EnvironmentFile=-${AGENT_ENV}
ExecStart=/usr/bin/python3 ${X3_AGENT_DIR}/agent.py \\
    --controller ${CONTROLLER} \\
    --registry ${X3_AGENT_DIR}/agent_models.yaml \\
    --host 0.0.0.0 \\
    --log-dir ${X3_AGENT_DIR}
Restart=always
RestartSec=5
# 安全红线: 不写任何 /data/models 路径；模型由 agent 注册表按需加载
# 安全红线(Q-207): 本单元只引用下面这行的 600 权限文件，正文与 argv 都不含凭据值；
#   凭据变量名见 deploy_x3.sh 第 2b 步（换 ExecStart/换 agent 实现时要同批对齐变量名）

[Install]
WantedBy=multi-user.target
UNIT_EOF
_host_cmd scp -o StrictHostKeyChecking=no \
    "${UNIT_TMP}" "${X3_HOST}:${X3_AGENT_DIR}/${UNIT_NAME}"
rm -f "${UNIT_TMP}"
echo "==> 单元文件已写入 ${X3_HOST}:${X3_AGENT_DIR}/${UNIT_NAME}"

# ---- 2b. 写令牌环境文件（单元只引用它 · 值走 stdin ⇒ 不进 argv 也不进 unit 正文） ----
#   值来源 = 令牌入口：① --token-file <600档> / ② --token-stdin / ③ ~/.zerg/token / 弃用的 ZERG_AUTH_TOKEN
umask 077
printf 'X3GW_TOKEN=%s\n' "${TOKEN}" | _host_cmd ssh -o StrictHostKeyChecking=no "${X3_HOST}" \
    "umask 077; cat > '${AGENT_ENV}.tmp' && mv -f '${AGENT_ENV}.tmp' '${AGENT_ENV}' && chmod 600 '${AGENT_ENV}' && stat -c '%a %n' '${AGENT_ENV}'"
echo "==> 令牌环境文件已写入 ${X3_HOST}:${AGENT_ENV}（600 · 值不打印）"

# ---- 3. 安装（可选） ----
# 凭据纪律（Mr2109 铁律）：口令/令牌**一律不进命令行实参**（进程表可见 = 已泄露）。
#   旧形态: "echo '<口令>' | sudo -S …" —— 口令经**远端** sshd 派生的 shell 实参展开 ✗
#           ⇒ 远端 `ps` 可见；本批清除。
#   现读档位判定（按优先级逐档过，选定理由见下）：
#     ① 免口令非交互面？—— **不适用**：系统级 unit（/etc/systemd/system + systemctl enable）确需 root。
#        改用户级 unit（`systemctl --user` + `loginctl enable-linger`）确能免 sudo，
#        但会换掉服务拓扑（本单元 User=g01 / WantedBy=multi-user.target）⇒ 另案审批，不在本批。
#     ② 人终端输：未给口令（默认 · ssh key 面）⇒ `ssh -t`，sudo 在**远端 TTY** 上向人索取口令；
#        值既不进 argv、也不落盘。非交互调用时无 TTY ⇒ **直接报错**（要求显式给口令档），不静默降档。
#     ③ ASKPASS：已给口令（`--password-file` / `--password-stdin` / 弃用的 `X3_PASS`）⇒ 值经 **stdin** 落
#        一份远端 600 口令档（口径同本脚本 2b 写令牌环境文件那步），再用 700 的 SUDO_ASKPASS 助手档让
#        `sudo -A` 现场读取 ⇒ 远端命令行上**只出现档路径**，既不出现口令字面值、也不出现变量展开；用完即删（rc 照传）。
#        残留风险（明写）：口令在校验窗口内以 600 明文落远端 /tmp，同机 root 与该登录用户本人可读；
#        窗口内被同 uid 进程读到的前提是**该账号已被攻陷**。档② 则完全不落盘，可按需切换。
if [[ "$INSTALL_SYSTEMD" == "1" ]]; then
    echo "==> 安装 systemd 单元（sudo cp + daemon-reload + enable；绝不 restart）"
    if [[ -z "${X3_PASS}" ]]; then
        # 档②：ssh key + 远端 sudo 在人终端上提示（值不落盘、不进任何 argv）
        [[ -t 0 ]] || { echo "❌ 非交互调用且未给口令（--password-file / --password-stdin / 弃用 X3_PASS）：远端 sudo 需要 TTY 提示 ⇒ 请在终端里跑，或给口令档（届时走 ASKPASS 档）" >&2; exit 1; }
        _host_cmd ssh -t -o StrictHostKeyChecking=no "${X3_HOST}" \
            "sudo cp '${X3_AGENT_DIR}/${UNIT_NAME}' /etc/systemd/system/ && \
             sudo systemctl daemon-reload && \
             sudo systemctl enable '${UNIT_NAME}'"
    else
        # 档③：ASKPASS 600 助手 —— 口令值只经 stdin 落档；命令行只见**路径**
        PW_REMOTE="/tmp/.zerg-sudopw.$$"
        AP_REMOTE="/tmp/.zerg-askpass.$$"
        AP_TMP="${TMPDIR:-/tmp}/zerg-askpass.$$"
        cat > "${AP_TMP}" <<AP_EOF
#!/bin/sh
# sudo -A 助手：只回显口令档内容（本档不含口令值，也不进任何 argv）
exec cat '${PW_REMOTE}'
AP_EOF
        chmod 700 "${AP_TMP}"
        # 口令值：本机 printf（bash 内建，不起新进程 ⇒ 不进本机进程表）→ ssh stdin → 远端 600 档
        umask 077
        printf '%s\n' "${X3_PASS}" | _host_cmd ssh -o StrictHostKeyChecking=no "${X3_HOST}" \
            "umask 077; cat > '${PW_REMOTE}' && chmod 600 '${PW_REMOTE}'"
        # 助手档（不含口令）：scp 落远端并置 700
        _host_cmd scp -o StrictHostKeyChecking=no "${AP_TMP}" "${X3_HOST}:${AP_REMOTE}"
        rm -f "${AP_TMP}"
        # 三连：远端命令行只出现助手档**路径**；口令由 sudo -A 现场向助手取；无论成败都清档
        _host_cmd ssh -o StrictHostKeyChecking=no "${X3_HOST}" \
            "chmod 700 '${AP_REMOTE}' && \
             SUDO_ASKPASS='${AP_REMOTE}' sudo -A cp '${X3_AGENT_DIR}/${UNIT_NAME}' /etc/systemd/system/ && \
             SUDO_ASKPASS='${AP_REMOTE}' sudo -A systemctl daemon-reload && \
             SUDO_ASKPASS='${AP_REMOTE}' sudo -A systemctl enable '${UNIT_NAME}'; \
             rc=\$?; rm -f '${PW_REMOTE}' '${AP_REMOTE}'; exit \$rc"
    fi
    echo "==> 已 enable（下次开机自启）。手动启动: sudo systemctl start ${UNIT_NAME}"
else
    echo ""
    echo "==> 部署完成（仅文件，未触碰 systemd 运行状态）。"
    echo "    手动安装步骤（X3 上执行）:"
    echo "      sudo cp ${X3_AGENT_DIR}/${UNIT_NAME} /etc/systemd/system/"
    echo "      sudo chmod 600 ${AGENT_ENV}   # 令牌环境文件（单元 EnvironmentFile 指向它）"
    echo "      sudo systemctl daemon-reload"
    echo "      sudo systemctl enable --now ${UNIT_NAME}"
    echo "    验证: printf 'X-Auth-Token: %s\\n' \"\$(cat ~/.zerg/token)\" | curl -s -H @- http://127.0.0.1:8100/status"
fi
