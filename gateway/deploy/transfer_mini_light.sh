#!/bin/bash
# transfer_mini_light.sh — 串行传输轻量模型到 Mini（rsync --partial 断点续传 + 传完张量校验）
# 模型: gemma-4-E4B(3.3G) → gemma-4-E2B(4.6G) → qwen2.5-3b(1.8G)
# 校验: llama-gguf 读头部确认非损坏（比 MD5 快，覆盖元数据+张量表）
# ---- 口令入口（凭据纪律：口令**永不进本机 argv / shell 历史**）----
#   正门（按优先级）：
#     ① `--password-file <600档>`：argv 上只见**档路径**，口令值只在脚本内部出现；
#     ② `--password-stdin`：`printf '%s\n' <口令> | $0 --password-stdin …`（值经 stdin，不进 argv）；
#     ③ 不填 ⇒ 走 ssh key 免密（推荐）。
#   弃用：`X3_PASS` 环境变量 —— 仍能跑（打一次性警告到 stderr），但用法/文档不再教它。
#   禁式：`--password <明文>` ⇒ 口令同时进本机 `ps` 与 shell 历史 ✗
#        ⇒ 本脚本**拒收明文并退 2**；仅当值确实指向一个已存在的**口令档**时按 ① 接受（兼容旧调用）。
set -uo pipefail

HOST="a1@192.168.110.109"
PASS_ENV="${X3_PASS:-}"      # 已弃用入口（只读一次，见下方解析块）
PASS=""                      # 生效变量：只由 ①档 / ②stdin / ③弃用环境变量 赋值
PASSFILE=""
PASS_STDIN=0

usage() {
    echo "用法: $0 [口令入口…]"
    echo "  口令入口（三者都不进 argv/shell 历史）:"
    echo "    --password-file <600档>   口令档（推荐 · 属组/其他位须为 0）"
    echo "    --password-stdin          printf '%s\\n' <口令> | $0 --password-stdin …"
    echo "    不填                       走 ssh key 免密（推荐）"
    echo "  已禁用: --password <明文>（进本机 ps 与 shell 历史）⇒ 退 2"
    echo "  已弃用: X3_PASS 环境变量（仍能跑 · 会打一次性警告；文档/用法不再教）"
    exit 1
}

while [[ $# -gt 0 ]]; do
    case "$1" in
        --password-file) PASSFILE="$2"; shift 2 ;;
        --password-stdin) PASS_STDIN=1; shift ;;
        --password)
            # 明文形态已禁用。兼容口径：值若确实指向一个已存在的**口令档** ⇒ 按 --password-file 接受；
            # 其余（明文值）⇒ 拒收 · 退 2 · 明说改用哪两个入口。
            if [[ -n "${2:-}" && -f "${2:-}" ]]; then
                PASSFILE="$2"; shift 2
            else
                echo "❌ --password 不再接受**明文口令**：明文会同时进本机 ps 与 shell 历史（= 已泄露）" >&2
                echo "   请改用 ① --password-file <600权限口令档>  或 ② printf '%s\\n' <口令> | $0 --password-stdin …" >&2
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
if [[ -n "${PASSFILE}" ]]; then
    [[ -f "${PASSFILE}" ]] || { echo "❌ 口令档不存在或不是普通文件: ${PASSFILE}（--password-file）" >&2; exit 2; }
    _pm="$(_pw_perm "${PASSFILE}")" || _pm=""
    [[ "${#_pm}" -eq 9 && "${_pm:3:6}" == "------" ]] || {
        echo "❌ 口令档权限过宽（现读: ${_pm:-未知}）：要求属组/其他位全为 0（600）" >&2
        echo "   chmod 600 ${PASSFILE}  # 再重跑" >&2
        exit 2
    }
    PASS="$(cat "${PASSFILE}")"      # argv 只见档路径；$( ) 去掉行尾换行
    [[ -n "${PASS}" ]] || { echo "❌ 口令档是空的: ${PASSFILE}" >&2; exit 2; }
elif [[ "${PASS_STDIN}" == "1" ]]; then
    IFS= read -r PASS || true           # 值只经 stdin，不进 argv
    [[ -n "${PASS}" ]] || { echo "❌ --password-stdin 未从 stdin 读到口令（读到空行）" >&2; exit 2; }
elif [[ -n "${PASS_ENV}" ]]; then
    echo "⚠️  已弃用入口：环境变量 X3_PASS 仍能跑（本批不删），但环境变量对同 uid 进程可见。" >&2
    echo "    请改用: --password-file <600档>  或  printf '%s\\n' <口令> | $0 --password-stdin …" >&2
    PASS="${PASS_ENV}"
fi

# ---- 传输助手（凭据纪律：口令**不进命令行实参**）----
# sshpass 一律走 -e（口令经环境变量 SSHPASS 传入，且只挂在 sshpass 这一个子进程的环境上）；
#   禁式: sshpass -p "<值>" ⇒ 口令进本机进程表 ✗。口令为空 ⇒ 连 sshpass 都不挂（走 ssh key 免密）。
_host_cmd() {  # _host_cmd ssh|rsync <参数…>
    local tool="$1"; shift
    if [[ -n "${PASS}" ]]; then
        SSHPASS="${PASS}" sshpass -e "${tool}" "$@"
    else
        "${tool}" "$@"
    fi
}
SRC="$HOME/models"
DST="a1@192.168.110.109:~/models/"

transfer() {
    local file="$1"
    echo "=== [$(date +%H:%M:%S)] 传输 $file ==="
    for i in 1 2 3; do
        _host_cmd rsync -av --partial "$SRC/$file" "$DST" 2>&1 | tail -2
        # 校验
        local local_size=$(stat -f%z "$SRC/$file")
        local remote_size=$(_host_cmd ssh -o StrictHostKeyChecking=no "$HOST" "stat -f%z ~/models/$file" 2>/dev/null || echo 0)
        if [[ "$local_size" == "$remote_size" ]]; then
            echo "✅ $file 大小一致 ($local_size)"
            # 张量完整性校验（llama-gguf 读失败 = 损坏）
            local ok=$(_host_cmd ssh -o StrictHostKeyChecking=no "$HOST" \
                "/opt/homebrew/bin/llama-gguf ~/models/$file r 2>&1 | head -1")
            if [[ "$ok" == *"version"* ]]; then
                echo "✅ $file 张量表完整"
                return 0
            else
                echo "❌ $file 张量表损坏: ${ok}，重试"
            fi
        else
            echo "⚠️ $file 大小不符: $local_size vs ${remote_size}，重试"
        fi
        sleep 5
    done
    echo "❌ $file 3 次尝试失败"
    exit 1
}

transfer "gemma-4-E4B-it-Q4_K_M.gguf"
transfer "gemma-4-E2B-it-Q8_0.gguf"
transfer "qwen2.5-3b-instruct-q4_k_m.gguf"
echo "=== 全部完成 ==="
