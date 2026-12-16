#!/bin/bash
# calib-x3-model.sh —— X3（Linux/Radeon，有真 GTT）模型标定：3 轮取上界，产出实测档案（§8.4）。
#
# 与 calib-local-model.sh（macOS 版）的差别：
#   · GTT 是**真口径**，必须实测（读 amdgpu sysfs / rocm-smi），不许记 0；
#   · 端口默认 9699：**刻意避开**子端端口池 9400-9499 与沙箱池 9500-9509，免得和孵化抢端口。
#
# 定位：本件＝**标定 bootstrap 工具**：仅操作者手跑；**不进任何门/步/CI、不进公开面、不属产品链**。
# 自起引擎：按设计**必须**自起裸引擎 —— 因 §8.4『无实测档案不许孵』，子端 `/load` 结构上
#   无法为「尚无档案的新模型」测档。**本版已知例外，已在附录 C 销账登记（待 §13 Q18）。**
# 引擎方言（2026-10-13 补 · 按引擎分叉；★ llama.cpp 分支 = 原行为逐字不变）：
#   原写法把 llama.cpp 方言写死（`-ngl 999` / `--no-warmup` + `/health` 探针 + 收尾按 `llama-server`
#   报进程名）⇒ 换成 ds4-server（DwarfStar / ROCm）时**每一轮都死在引擎启动那一行**
#   （实测 `/tmp/calib-…-1.log` 逐字 `ds4-server: unknown option: -ngl`）⇒ runs 恒 0 ⇒ 脚本自判不写档案
#   ⇒ 该卵**永远** 507 `no measured profile`（实测 DeepSeek-V4-Flash-Vision-Exp@x3 三轮全 0）。
#   判据 = 引擎可执行名的**基名**：`ds4-server` ⇒ ds4 方言；其余 ⇒ llama.cpp 方言（= 原行为）。三处差别：
#     ① argv：ds4 用 `--model/--ctx`（与子端 agent/internal/modeladapter/ds4.go 同形），
#        **不发** `-ngl` / `--no-warmup`（ds4 不认，未知选项即退 2）；其余 ds4 参数由位置参数原样接在后面
#        （`--rocm --ssd-streaming --ssd-streaming-cache-experts 32GB --threads N --vision <编码器>`）；
#     ② 就绪探针：ds4 **没有** `/health`（`ds4-server --help` 逐字 Endpoints 只列
#        /v1/chat/completions · /v1/responses · /v1/completions · /v1/messages；同页 Examples 逐字给出
#        `curl http://127.0.0.1:8000/v1/models`）⇒ ds4 方言探 `/v1/models`；
#     ③ 清场/收尾：按方言选进程名（llama 仍逐字 `llama-server.*--port …`；ds4 用 `ds4-server.*…`），
#        否则 ds4 轮间不收引擎、端口被上一轮占着 ⇒ 假就绪。
#     ④ 取数时机（2026-10-14 补）：ds4 的 peak 必须取**暖机稳态** —— SSD streaming 的 routed expert
#        cache 在**第一次真请求**之后才落位（x3 实测 ctx=524288/cache=32GB：装载完成 GTT +16.31 GiB，
#        首请求后 +52.57 GiB 并全程持平）。故 ds4 分支每轮先发 K 次暖机请求（`CALIB_WARM_REQUESTS`，默认 3）
#        再取 GTT/RSS 峰值；llama 分支不加这一步。冷机数当档案值会让闸门 need=peak×1.1 严重偏小（fail-open）。
#
# 用法（在 X3 上跑）：
#   bash calib-x3-model.sh <卵名> <gguf 绝对路径> [引擎] [ctx] [端口] [额外参数…]
#   # 例：bash calib-x3-model.sh ornith-1.0-35b /data/models/misc/ornith-1.0-35b-Q4_K_M.gguf \
#   #        /home/g01/llama-k2/build-k2/bin/llama-server 262144 9699
#   # 多模态例（带 mmproj）：
#   #   bash calib-x3-model.sh ornith-1.5-35b /data/models/ornith/Ornith-1.5-35B-Q4_K_M.gguf \
#   #        /home/g01/llama-k2/build-k2/bin/llama-server 262144 9699 --mmproj /data/models/ornith/mmproj-Ornith-1.5-35B-BF16.gguf
#
#   # 例（ds4-server / ROCm —— 引擎旗标原样接在后面）：
#   #   bash calib-x3-model.sh DeepSeek-V4-Flash-Vision-Exp \
#   #        /data/models/DeepSeek-V4-Flash-Vision-Exp-IQ2XXS-w2Q2K-AProjQ8-SExpQ8-OutQ8.gguf \
#   #        /home/g01/ds4-server 1048576 9699 \
#   #        --rocm --ssd-streaming --ssd-streaming-cache-experts 32GB --threads 16 \
#   #        --vision /data/models/DeepSeek-V4-Flash-Vision-Encoder.gguf
#
# 规矩：只读权重 · 跑完即停 · **有效轮数 < 3 ⇒ 不写档案**（宁可无档案，不许凑数）。
# 说明：额外参数在传给引擎的同时，会**原样写进档案的注释**里（配方可复现）。
set -u

NAME=${1:?用法: calib-x3-model.sh <卵名> <gguf 路径> [引擎] [ctx] [端口]}
FILE=${2:?缺少 gguf 路径}
ENG=${3:-/home/g01/llama-k2/build-k2/bin/llama-server}
CTX=${4:-262144}
PORT=${5:-9699}
# 额外参数（档案注释行「额外参数」）不在此取 $6 —— shift 之后由 `$*` 统一取全（见下方 EXTRA_DISPLAY 赋值）。
shift $(( $# < 5 ? $# : 5 ))   # 余下参数原样传给引擎（如 --mmproj <路径>）
OUT="$HOME/.zerg/egg-profiles"
mkdir -p "$OUT"

[ -f "$FILE" ] || { echo "!! 权重不存在：$FILE"; exit 2; }
[ -x "$ENG" ] || { echo "!! 引擎不可执行：$ENG"; exit 2; }

# ── 引擎方言判定（按引擎可执行名的基名；见件头「引擎方言」一节）──────────────────
ENG_BASE=$(basename "$ENG")
case "$ENG_BASE" in
  ds4*) DIALECT=ds4 ;;
  *)    DIALECT=llama ;;
esac

gtt_used() {  # 返回显存已用字节；NVIDIA 走 nvidia-smi，AMD 走 sysfs/rocm-smi
  # ★ 2026-11-26 补 NVIDIA 分支（PC01 类节点）：先探测 nvidia-smi，有则直接用它，
  #   否则回落原 AMD GTT 逻辑（两分支互不影响，AMD 路径逐字不变）。
  if command -v nvidia-smi >/dev/null 2>&1; then
    local nv
    nv=$(nvidia-smi --query-gpu=memory.used --format=csv,noheader,nounits -i 0 2>/dev/null | head -1 | tr -d ' ')
    if [ -n "${nv:-}" ]; then
      echo $(( nv * 1048576 ))
      return 0
    fi
  fi
  local f
  for f in /sys/class/drm/card*/device/mem_info_gtt_used; do
    [ -r "$f" ] && { cat "$f"; return 0; }
  done
  rocm-smi --showmeminfo gtt 2>/dev/null | awk '/GTT Total Used/ {print $NF; exit}'
}

# 权重体积 W_B = **该模型全部 gguf 分片之和**（缺口：原写法 `stat -c%s "$FILE"` 只量**传进来的那一片**
# ⇒ 分片模型写出的 weight_size_gb 只等于首片、比真值小几个数量级 —— x3 实测 Qwen3.8-Flash-Next 四片合计
# 103.688 GiB，而首片只有 10946624 B = 0.01 GiB —— 该字段喂 §9.6 装载下限
# （agent/internal/registry/load_floor.go 只判「缺失或正数」⇒ 偏小的体积得过闸 ⇒ 偏小的下限，与仓内已修的
# 「3.2 倍 fail-open」同类）。★ 不含分片号者（单片 gguf）行为与改前逐字一致。
# 分片命名模式（llama.cpp `gguf-split` 产物；x3 实测样本 `Qwen3.8-Flash-Next-UD-Q4_K_XL-00001-of-00004.gguf`）：
#   <前缀>-<五位序号>-of-<五位总片数>.gguf   （序号与总片数恒 5 位十进制、序号自 00001 起）
# 为何对：同一组分片除序号段外名字逐字相同 ⇒ 取「组键前缀 + of-<总片数>」当**组键**，
#   把 <组键前缀>-?????-of-<总片数>.gguf 全部逐片 stat 相加＝该模型权重总量（与 llama.cpp 分片表的
#   构成一致）；通配无命中（如只拷了首片）时退化为「只量命中者」，不报错、不比改前更差。
W_B=0
case "$FILE" in
  *-[0-9][0-9][0-9][0-9][0-9]-of-[0-9][0-9][0-9][0-9][0-9].gguf)
    _wb_of=${FILE##*-of-}; _wb_of=${_wb_of%.gguf}        # 总片数（如 00004）
    _wb_pre=${FILE%-[0-9][0-9][0-9][0-9][0-9]-of-*}      # 组键前缀（如 …-UD-Q4_K_XL）
    _wb_n=0
    for _wb_f in "$_wb_pre"-[0-9][0-9][0-9][0-9][0-9]-of-"$_wb_of".gguf; do
      [ -f "$_wb_f" ] || continue                        # 通配无命中 ⇒ 保持字面量、跳过
      W_B=$(( W_B + $(stat -c%s "$_wb_f") ))
      _wb_n=$(( _wb_n + 1 ))
    done
    echo "权重分片：${_wb_pre}-<五位序号>-of-$_wb_of.gguf 共 $_wb_n 片，合计 $W_B 字节"
    ;;
  *) W_B=$(stat -c%s "$FILE") ;;
esac
WG=$(python3 -c "print('%.2f' % ($W_B/1073741824))")
G0=$(gtt_used); [ -n "${G0:-}" ] || { echo "!! 读不到 GTT 读数，不敢编数字 ⇒ 退出"; exit 3; }
echo "卵=$NAME 引擎=$ENG 权重=$W_B 字节（$WG GiB） ctx=$CTX port=$PORT"
echo "GTT 基线 = $G0 字节（$(python3 -c "print('%.1f'%($G0/1048576))") MiB）"

# 方言相关的三件事：起引擎 argv · 就绪探针端点 · 清场进程名（★ llama 分支 = 原行为逐字）。
case "$DIALECT" in
  ds4)
    # ds4-server（DwarfStar）：--model/--ctx（与子端适配器 agent/internal/modeladapter/ds4.go 同形），
    # **不发** -ngl 999 / --no-warmup（ds4 不认）；其余 ds4 参数由位置参数原样接在后面。
    LAUNCH=( "$ENG" --model "$FILE" --ctx "$CTX" --host 127.0.0.1 --port "$PORT" )
    # 就绪探针：ds4 没有 /health ⇒ 探 /v1/models（ds4 自己的 Examples 逐字 curl 它）。
    READY_PATH="/v1/models"
    # 清场/收尾的进程名（否则 ds4 轮间不收引擎 ⇒ 端口被上一轮占着 ⇒ 假就绪）。
    KILL_PAT="ds4-server.*--port $PORT"
    # 生成请求体：ds4 的 OpenAI 兼容面要一个 model 名（缺省用卵名；可用 CALIB_GEN_MODEL 覆盖）。
    GEN_BODY="{\"model\":\"${CALIB_GEN_MODEL:-$NAME}\",\"messages\":[{\"role\":\"user\",\"content\":\"用一句话说明什么是本地推理。\"}],\"max_tokens\":64,\"temperature\":0}"
    # 暖机用请求体（短输出，只为把 routed expert cache 推到稳态）
    WARM_BODY="{\"model\":\"${CALIB_GEN_MODEL:-$NAME}\",\"messages\":[{\"role\":\"user\",\"content\":\"说一句话。\"}],\"max_tokens\":32,\"temperature\":0}"
    ;;
  *)
    LAUNCH=( "$ENG" -m "$FILE" -c "$CTX" -ngl 999 --host 127.0.0.1 --port "$PORT" --no-warmup )
    READY_PATH="/health"
    KILL_PAT="llama-server.*--port $PORT"
    GEN_BODY='{"messages":[{"role":"user","content":"用一句话说明什么是本地推理。"}],"max_tokens":64,"temperature":0}'
    ;;
esac

# 配方行要落**全部**额外参数 —— 两方言同口径（缺口：原写法只取 `$6` ⇒ llama 方言档案里只剩 `-ctk`、
# ds4 只剩 `--rocm`，附带的 `-ctv q8_0 -fa on … --reasoning-budget 256` 全丢 ⇒ 后人照档案起不来、
# 配方不可复现）。shift 之后 `$*` 就是**逐字传给引擎的那一串**（与下方 `"${LAUNCH[@]}" "$@"` 同源
# ⇒ 配方行与真 argv 恒一致）。
EXTRA_DISPLAY="$*"

# ds4 方言的缓存配额（缺口 GAP-20260926-19）：从额外参数里的 --ssd-streaming-cache-experts 取值
# （`32GB` 或 `32` ⇒ 32）；没给 ⇒ 空（不写该键，与「0 = 未申报」同一口径，不据此判拒）。
CACHE_GB=""
_prev=""
for _a in "$@"; do
  if [ "$_prev" = "--ssd-streaming-cache-experts" ]; then CACHE_GB="${_a%GB}"; fi
  _prev="$_a"
done

best_load=0; best_mem=0; best_tps=0; best_gtt=0; best_host_rss=0; runs=0
MEM_LABEL="峰值RSS"   # llama 分支逐字不变；ds4 分支在轮内改成「峰值内存(含GTT)」
for i in 1 2 3; do
  echo "== 第 $i 轮 =="
  pkill -f "$KILL_PAT" 2>/dev/null
  sleep 3
  T0=$(date +%s.%N)
  "${LAUNCH[@]}" "$@" \
    > "/tmp/calib-$NAME-$i.log" 2>&1 &
  pid=$!
  ok=no
  for j in $(seq 1 150); do
    sleep 2
    c=$(curl -s -o /dev/null -w '%{http_code}' -m 2 "http://127.0.0.1:$PORT$READY_PATH" 2>/dev/null)
    [ "$c" = "200" ] && { ok=yes; break; }
    kill -0 "$pid" 2>/dev/null || break
  done
  # ds4 方言：就绪还须「端口属主 == 本轮自己的 pid」（标定铁律：不把别人的/上一轮的引擎当自己的）。
  if [ "$ok" = yes ] && [ "$DIALECT" = ds4 ]; then
    if ! ss -ltnp 2>/dev/null | grep -F "127.0.0.1:$PORT" | grep -q "pid=$pid,"; then
      echo "  端口 $PORT 的属主不是本轮 pid=$pid ⇒ 该轮无效、不计入"
      pkill -f "$KILL_PAT" 2>/dev/null
      continue
    fi
  fi
  T1=$(date +%s.%N)
  if [ "$ok" != yes ]; then
    echo "  起不来：$(tail -2 "/tmp/calib-$NAME-$i.log" | tr '\n' ' ' | head -c 220)"
    pkill -f "$KILL_PAT" 2>/dev/null
    continue
  fi
  load=$(echo "$T1 - $T0" | bc)
  rss_kb=$(ps -o rss= -p "$pid" 2>/dev/null | tr -d ' ')
  mem_gb=$(echo "scale=3; ${rss_kb:-0}/1048576" | bc)
  # ds4 方言：**冷机数不是档案值**。SSD streaming 的 routed expert cache 要**第一次真请求**
  # 之后才落到稳态（x3 实测：装载完成 +16.31 GiB，首个请求后 +52.57 GiB 并全程持平；
  # 旧写法把 16.31 当峰值写进档案 ⇒ 闸门 need=peak×1.1=17.95 GiB，而真实 need=57.83 GiB，3.2 倍 fail-open）。
  # 故 ds4 分支先发 K 次暖机请求再取 GTT；llama 分支不加这一步（原行为逐字不变）。
  warm_max_b=0
  if [ "$DIALECT" = ds4 ]; then
    for _w in $(seq 1 "${CALIB_WARM_REQUESTS:-3}"); do
      curl -s -m 300 "http://127.0.0.1:$PORT/v1/chat/completions" -H 'Content-Type: application/json' \
        -d "$WARM_BODY" > /dev/null 2>&1
      _g=$(gtt_used)
      if [ -n "${_g:-}" ] && [ "$(( _g - G0 ))" -gt "$warm_max_b" ]; then warm_max_b=$(( _g - G0 )); fi
      # 暖机请求也要探活：引擎若在暖机中死了，这轮不算有效
      kill -0 "$pid" 2>/dev/null || break
    done
  fi
  gtt_now=$(gtt_used)
  gtt_delta_b=$(( ${gtt_now:-0} - G0 ))
  [ "$warm_max_b" -gt "$gtt_delta_b" ] && gtt_delta_b=$warm_max_b
  gtt_delta_gb=$(python3 -c "print('%.3f' % ($gtt_delta_b/1073741824))")
  t2=$(date +%s.%N)
  n=$(curl -s -m 300 "http://127.0.0.1:$PORT/v1/chat/completions" -H 'Content-Type: application/json' \
      -d "$GEN_BODY" \
      | python3 -c "import json,sys
try: print(json.load(sys.stdin).get('usage',{}).get('completion_tokens',0))
except Exception: print(0)")
  # ds4 方言：真出字才算该轮有效（与 calib-local 2026-09-16 的「假绿」修同一口径）——
  # 否则会写出 throughput_tok_s=0 的残档案（Validate 不过 ⇒ 闸门照样 507，白写一份）。
  if [ "$DIALECT" = ds4 ] && [ "${n:-0}" -le 0 ]; then
    echo "  生成未通过（tokens=${n:-0}）⇒ **该轮无效、不计入**"
    pkill -f "$KILL_PAT" 2>/dev/null
    sleep 3
    continue
  fi
  t3=$(date +%s.%N)
  dt=$(echo "$t3 - $t2" | bc)
  tps=$(python3 -c "print('%.2f' % ($n/max($dt,0.001)))")
  # ds4 方言：请求跑完后再取一次 GTT/RSS（暖机稳态可能在计时请求中才到），峰值取全程最大。
  # 放在计时之后 ⇒ 不影响 throughput_tok_s 的口径。
  if [ "$DIALECT" = ds4 ]; then
    _g2=$(gtt_used); _d2=$(( ${_g2:-0} - G0 ))
    if [ "$_d2" -gt "$gtt_delta_b" ]; then
      gtt_delta_b=$_d2
      gtt_delta_gb=$(python3 -c "print('%.3f' % ($gtt_delta_b/1073741824))")
    fi
    host_rss_gb="$mem_gb"
    rss_kb=$(ps -o rss= -p "$pid" 2>/dev/null | tr -d ' ')
    host_rss_gb=$(echo "scale=3; ${rss_kb:-0}/1048576" | bc)
    # ★ 统一内存机的**内存账**：x3 的 GTT 页是 **pinned 系统内存**，不计进进程 RSS ⇒
    #   只写 RSS 会让闸门 MemNeed=peak_mem×1.1 与展示面（`zerg model show --json peak_mem_gb`）
    #   读到一个 0.7 GiB 的假数（RECAL-01 验收①：值与当前 cache 口径一致、且为本轮实测）。
    #   故 ds4 分支的 peak_mem_gb 取 max(宿主 RSS, GTT 暖机峰值)；宿主 RSS 另存 host_rss_gb 留档。
    mem_gb=$(python3 -c "print('%.3f' % max($mem_gb, $gtt_delta_gb))")
    MEM_LABEL="峰值内存(含GTT)"
  fi
  echo "  装载 ${load}s · ${MEM_LABEL} ${mem_gb} GiB · GTT +${gtt_delta_gb} GiB · 生成 $n tok ⇒ $tps tok/s"
  runs=$((runs+1))
  best_load=$(python3 -c "print(max($best_load,$load))")
  best_mem=$(python3 -c "print(max($best_mem,$mem_gb))")
  [ "$DIALECT" = ds4 ] && best_host_rss=$(python3 -c "print(max($best_host_rss,${host_rss_gb:-0}))")
  best_tps=$(python3 -c "print(max($best_tps,$tps))")
  best_gtt=$(python3 -c "print(max($best_gtt,$gtt_delta_gb))")
  pkill -f "$KILL_PAT" 2>/dev/null
  sleep 5
done
pkill -f "$KILL_PAT" 2>/dev/null

echo "== 汇总 runs=$runs 装载=${best_load}s RSS=${best_mem}GiB GTT=${best_gtt}GiB 吞吐=${best_tps}tok/s =="
if [ "$runs" -ge 3 ]; then
  cat > "$OUT/$NAME.yaml" <<YML
# $NAME 实测档案（X3 标定；§8.4 六字段 + 溯源）
# 引擎：${ENG}；GTT 为实测差（基线 $G0 B）。
# 账种（丙4，Mr2109 2026-09-16 拍）：Linux/Radeon 侧这笔账是 **GTT**（macOS 侧对应的是 GPU wired）。
gpu_mem_kind: gtt
# 额外参数（原样传给引擎）：${EXTRA_DISPLAY:-（无）}
weight_size_gb: $WG
peak_gtt_gb: $best_gtt
peak_mem_gb: $best_mem
load_seconds: $best_load
throughput_tok_s: $best_tps
suggested_idle_unload_s: 300
schema_version: 1
measured_at: $(date -u +%Y-%m-%dT%H:%M:%SZ)
machine: ${CALIB_MACHINE:-$(hostname -s | tr 'A-Z' 'a-z' | cut -d- -f1)}
calib_runs: $runs
YML
  echo "档案已写：$OUT/$NAME.yaml"
  cat "$OUT/$NAME.yaml"
  # ds4 方言：档案写入字段与引擎对齐 —— **追加**到上面那份 llama 方言的 heredoc 之后
  # （heredoc 本身一字未动 ⇒ llama 分支的档案字节不变）。
  if [ "$DIALECT" = ds4 ]; then
    {
      echo "ctx: $CTX"          # monitor 侧字段（缺口 GAP-20260925-41：闸门要知道在何 ctx 下标定）
      echo "ctx_window: $CTX"   # 主控侧字段名（core/internal/gateway/eggprofile.go 逐字读 ctx_window:）
      if [ -n "$CACHE_GB" ]; then echo "cache_gb: $CACHE_GB"; fi   # 缺口 GAP-20260926-19
      echo "host_rss_gb: $best_host_rss"   # 留档：宿主 RSS 峰值（与 peak_mem_gb 分开呈现，统一内存机上它不含 GTT）
    } >> "$OUT/$NAME.yaml"
    echo "（ds4 方言）已追加 ctx / ctx_window${CACHE_GB:+ / cache_gb=$CACHE_GB}"
  fi
else
  echo "!! 有效轮数 $runs < 3 ⇒ 按标定铁律不写档案（宁可无档案，不许凑数）"
fi
