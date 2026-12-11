#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""判据 7 门禁（`verify-two-states.py --wall`）的**变异验证**（批 2'.5；规程 §2.2：新增用例必须能失败）。

做法：把门禁自己改坏 ⇒ 断言它的自检（`--self-test --wall <茧壁>`）**必须红** ⇒ 还原 ⇒ 断言 sha
逐字节一致 ⇒ 断言复跑绿。任何一步不符合预期即整体 rc=1。

    python3 scripts/gates/two-states-gate-mutate.py            # 三条变异都跑
    python3 scripts/gates/two-states-gate-mutate.py --only G1  # 只跑一条（调试用）
    python3 scripts/gates/two-states-gate-mutate.py --self-test  # 自检（成对负控 · 仓外夹具硬拷贝 · 不碰真目标）
    python3 scripts/gates/two-states-gate-mutate.py --pair-guard  # 通则档：对照必须成对（只跑一半 ⇒ 判不了 ≠ 绿）

通则档（`--pair-guard` · **只增** · 缺省**关**）：「阳性 / 阴性对照升成通则」—— 一次跑不满
`MUTATIONS` 全部条数（如配 `--only`）⇒ **判不了**（rc=2），禁把「只跑一半」读成绿。
缺省关 ⇒ 既有 `--only` 语义与退码**一字未改**；本档只加一条新判据。

退出码（三档）
--------------
  0 = 真跑全部按预期（红 ⇒ 还原 ⇒ 绿）· 也是 `--self-test` **全过**
  1 = 真跑有一步不符合预期 · 也是 `--self-test` **有格不过**
  2 = 硬失败（脚本自身 / 环境问题：茧壁二进制不在 · 锚点命中数 != 1 · 变异体编译不过 ·
      还原后 sha 不一致）· `--self-test` 用例条数对不上也退 2（判不了 ≠ 绿）

**还原走公共件 `scripts/docs/inplace-window.py`**（缺口 `GAP-20260927-112`）：每枚变异前 `arm` 落前像 ——
落**状态目录**（`$ZERG_STATE_DIR` 或 `~/.zerg/state`）下的 `inplace-window/`，**不落 `/tmp`、也不落仓内**；
并装 `INT/TERM/HUP/QUIT` handler ⇒ 这几种信号下也会复原本次窗口（`killpg` 兜同进程组 co-process）。
⚠ `SIGKILL` **明写兜不住**（`finally` 与 handler 都不跑）⇒ 靠台账 + `python3 scripts/docs/inplace-window.py status`
/ `sweep --heal` + 人工；「变异脚本把工作树改坏不还原」是这类脚本最贵的失败方式。

★ 为何给本件补自检面（缺口 `Q-176` 第六批已入账的那一格）：本件**真跑会真改仓**（改坏 → 还原）
  ⇒ 进不了 `all.sh` 的逐门自检档（那档要的是「合成夹具 · 不碰真目标」）⇒ 此前只能记 `NA`
  ⇒ **它永远不会让总 rc 变红** ✗。`--self-test` 因此**不跑真目标**：把本件**硬拷贝**进 `$TMPDIR`
  现搭的最小仓树（一枚**有牙齿的夹具门禁** ＋ 一枚哑茧壁件），在夹具上真跑本件的变异驱动器；
  真仓只做**只读结构断言**（三条锚点各命中一次 ＋ 变异体编译得过 ＋ 目标件 sha 未动）。
  **判据与真跑退码一字未改**（只加 `--self-test` 这一档 · `--only` 语义不动）。

三条各自要红在一个**不同的**判据上（否则就是同一个洞被数了三次）：

| # | 变异 | 该红的判据 |
|---|---|---|
| G1 | 茧壁路线**静默回落**成原生执行（看起来一切正常） | 留痕断言：茧壁自己的痕不在 ⇒ 硬失败 |
| G2 | 路线**起不来就当「全被拦」**（起不来的沙箱看起来最安全） | ③-a 坏配方自检：必须硬失败，不许当「已封闭」 |
| G3 | `claim_egress` 不再判「封闭态仍可达」 | 护栏自检：断言 B 能红（合成输入那一格） |

判据还要求**红在判据上、不是崩在异常上**：变异体必须能编译，且输出里不许出现 Python traceback
（`SyntaxError` / 未捕获异常都算「不是判据红」⇒ 本条变异作废，硬失败）。
"""

import argparse
import hashlib
import os
import shutil
import subprocess
import sys
import tempfile
import types

ROOT = os.path.dirname(os.path.dirname(os.path.dirname(os.path.abspath(__file__))))
TARGET = os.path.join("scripts", "sandbox-probes", "verify-two-states.py")
WALL_BIN = os.path.join(ROOT, "wall", "target", "debug", "zerg-wall")

EXIT_OK, EXIT_UNEXPECTED, EXIT_HARD = 0, 1, 2

# 每条：`anchor` 在目标文件里必须**恰好命中一次**（!= 1 就中止，不留半改的树）
MUTATIONS = [
    {
        "id": "G1",
        "why": "茧壁路线静默回落成原生黄金配方（探针照样输出、断言照样全过）",
        "anchor": '    return [route, "run", "--spec", write_wall_spec(platform, probe, env_extra)]\n',
        "repl": ('    # 变异 G1：忽略 route，静默改用原生黄金配方\n'
                 '    return list(prefix_for(platform, profile if profile is not None else\n'
                 '                           ("pF.sb" if platform == "darwin" else "L2"))) \\\n'
                 '        + [PY, os.path.join(PROBE_ROOT, probe)]\n'),
    },
    {
        "id": "G2",
        "why": "路线起不来时当成「全被拦」（起不来的沙箱看起来最安全）",
        "anchor": ('        raise ProbeError("rc=%d：%s\\n%s\\n命令：%s" % (p.returncode, probe,\n'
                   '                        (p.stderr or "").strip()[:400],\n'
                   '                        " ".join(display_path(a) for a in argv)))\n'),
        "repl": ('        return {"unix_bind": "FAIL:refused", "loopback": "FAIL:refused",\n'
                 '                "egress": "BLOCKED:refused", "target": "refused"}\n'),
    },
    {
        "id": "G3",
        "why": "断言 B 不再判「封闭态出网仍可达」（红的那一版被抹掉）",
        "anchor": "    if classify_reachable(i_v):\n",
        "repl": "    if False and classify_reachable(i_v):\n",
    },
]


_IW = None


def _load_iw():
    """加载公共件 `scripts/docs/inplace-window.py`（importlib · 免改 sys.path · 只有一份复原口径）。"""
    global _IW
    if _IW is None:
        import importlib.util as _ilu
        p = os.path.join(ROOT, "scripts", "docs", "inplace-window.py")
        spec = _ilu.spec_from_file_location("inplace_window", p)
        m = _ilu.module_from_spec(spec)
        spec.loader.exec_module(m)
        _IW = m
    return _IW


def sha(path):
    h = hashlib.sha256()
    with open(path, "rb") as f:
        for chunk in iter(lambda: f.read(1 << 20), b""):
            h.update(chunk)
    return h.hexdigest()


def apply_mutation(text, anchor, repl):
    """**纯函数**：锚点必须**恰好命中一次** ⇒ `("", 变异后正文)`；否则 `(说明, None)`（**不写盘**）。

    自检面靠它做**只读**结构断言（真仓正文进得来、字节出不去）；`mutate()` 只是它 + 一次写盘。
    """
    n = text.count(anchor)
    if n != 1:
        return "锚点命中 %d 次（应为 1）—— 未写盘" % n, None
    return "", text.replace(anchor, repl)


def mutate(path, anchor, repl):
    with open(path, "r", encoding="utf-8") as f:
        text = f.read()
    err, new = apply_mutation(text, anchor, repl)
    if new is None:
        return err
    with open(path, "w", encoding="utf-8") as f:
        f.write(new)
    return ""


def run_gate():
    """跑门禁自检（含茧壁路线）；返回 (rc, 输出)。"""
    if not os.path.isfile(WALL_BIN):
        return EXIT_HARD, "茧壁二进制不在 %s ⇒ 先 `cd wall && cargo build`" % WALL_BIN
    p = subprocess.run([sys.executable, os.path.join(ROOT, TARGET), "--self-test", "--wall", WALL_BIN],
                       cwd=ROOT, stdout=subprocess.PIPE, stderr=subprocess.STDOUT)
    return p.returncode, p.stdout.decode("utf-8", "replace")


def compiles(path):
    p = subprocess.run([sys.executable, "-c",
                        "import py_compile,sys; py_compile.compile(sys.argv[1], doraise=True)", path],
                       stdout=subprocess.PIPE, stderr=subprocess.STDOUT)
    return p.returncode == 0, p.stdout.decode("utf-8", "replace")


def main():
    ap = argparse.ArgumentParser(description="判据 7 门禁（--wall 路线）变异验证：改坏门禁，自检必须红")
    ap.add_argument("--only", default="", help="只跑某一条（G1 / G2 / G3）")
    # ★ `Q-176` 第六批：拼法统一 —— **准拼法 `--self-test`**，旧拼法 `--selftest` 作别名
    ap.add_argument("--self-test", "--selftest", dest="selftest", action="store_true",
                    help="只跑自检（成对负控 · 仓外夹具硬拷贝 · 不碰真目标）")
    # ★ 通则档（只增 · 缺省**关** ⇒ 既有 `--only` 语义一字未改）：
    #   阳性 / 阴性对照必须**成对** —— 一次跑不满 `MUTATIONS` 全部条数 ⇒ 判不了（rc=2），
    #   禁把「只跑一半」读成绿（「单次 differ 算证据」= 永不当绿）。
    ap.add_argument("--pair-guard", action="store_true",
                    help="通则：对照必须成对 —— 只跑一半（如 `--only`）⇒ 判不了（rc=2），不报绿")
    args = ap.parse_args()

    # ★ 缺口 `GAP-20260926-181`：`--only <拼错的 id>`（如 `--only ZZ`）此前**一格不跑**
    #   却打进「变异验证全绿」并 rc=0 ⇒ 拼错 id 与真跑成功**同形**（假绿）。
    #   判据：`--only` 非空时必须命中在册 id，否则**判不了**（退码 2）—— 拼错 id ≠ 全绿。
    if args.only and args.only not in {m["id"] for m in MUTATIONS}:
        print("!! [--only 校验] 未知的变异 id %r（在册：%s）⇒ 判不了（退码 2）—— 拼错 id ≠ 全绿"
              % (args.only, ",".join(m["id"] for m in MUTATIONS)), file=sys.stderr)
        return EXIT_HARD

    if args.selftest:
        import atexit
        atexit.register(cleanup)
        print("── two-states-gate-mutate.py 自证（成对正负控 + 防空绿档 · 仓外夹具硬拷贝 · 真退出码）")
        return self_test()

    path = os.path.join(ROOT, TARGET)
    if not os.path.exists(path):
        print("!! 找不到目标 %s —— 硬失败" % TARGET)
        return EXIT_HARD
    if not os.path.isfile(WALL_BIN):
        print("!! 茧壁二进制不在 %s ⇒ 先 `cd wall && cargo build`（本脚本不替人编）—— 硬失败"
              % os.path.relpath(WALL_BIN, ROOT))
        return EXIT_HARD

    if args.pair_guard:
        ran = [m["id"] for m in MUTATIONS if not args.only or m["id"] == args.only]
        if len(ran) != len(MUTATIONS):
            print("!! [通则·缺半即判不了] 本次只跑 %d/%d 条（%s）—— 阳性/阴性对照必须成对，"
                  "「只跑一半」= 判不了 ≠ 绿 ⇒ 硬失败（退码 2）"
                  % (len(ran), len(MUTATIONS), ",".join(ran)))
            return EXIT_HARD

    print("=== 判据 7 门禁变异验证（目标 %s · 门禁 = --self-test --wall）===" % TARGET)
    rc, out = run_gate()
    print("基线：门禁 rc=%d（期望 0）" % rc)
    if rc != 0:
        print("!! 基线就不是绿的 ⇒ 硬失败（不许在红基线上做变异）：\n%s" % out[-1500:])
        return EXIT_HARD

    bad, tbl = [], []
    for m in MUTATIONS:
        if args.only and m["id"] != args.only:
            continue
        pre = sha(path)
        iw = _load_iw()
        rid = iw.arm(path)          # 前像落状态目录（公共件 · GAP-20260927-112）
        iw.install_handlers(rid)    # INT/TERM/HUP/QUIT ⇒ 复原本窗口
        try:
            err = mutate(path, m["anchor"], m["repl"])
            if err:
                print("!! [%s] %s" % (m["id"], err))
                return EXIT_HARD
            if sha(path) == pre:
                print("!! [%s] 写盘后 sha 未变 —— 变异没生效" % m["id"])
                return EXIT_HARD
            ok, cerr = compiles(path)
            if not ok:
                print("!! [%s] 变异体编译不过 ⇒ 这条变异作废（红必须是判据红，不是语法错）：\n%s"
                      % (m["id"], cerr))
                return EXIT_HARD
            rc, out = run_gate()
            red_ok = rc != 0
            crashed = "Traceback (most recent call last)" in out
            print("%s [%s] %s ⇒ 门禁 rc=%d（期望非 0）%s"
                  % ("✓" if (red_ok and not crashed) else "✗", m["id"], m["why"], rc,
                     "· 崩溃（traceback）⇒ 不算判据红" if crashed else ""))
            if not red_ok:
                bad.append("%s 变异后门禁仍绿 ⇒ 这面镜子抓不住：%s" % (m["id"], m["why"]))
            elif crashed:
                bad.append("%s 变异后门禁崩了（traceback）⇒ 不是判据红，证据不足" % m["id"])
            else:
                hits = [l.strip() for l in out.splitlines()
                        if l.strip().startswith("✗") or "硬失败" in l or "[✗]" in l]
                for l in hits[:4]:
                    print("     红的原文：%s" % l[:200])
                if not hits:
                    print("     （门禁 rc=%d 但没打出 `✗`/硬失败字样 —— 复核输出尾部）\n%s"
                          % (rc, out[-800:]))
        finally:
            iw.restore(rid)                 # 按台账复原（复算 sha 对不上 ⇒ RuntimeError）
            os.utime(path, None)            # 顶 mtime
            iw._uninstall_handlers()

        post = sha(path)
        restored = post == pre
        print("%s [%s] 还原后 sha %s" % ("✓" if restored else "✗", m["id"],
                                        "逐字节一致" if restored else "不一致！%s ≠ %s" % (post, pre)))
        if not restored:
            bad.append("%s 还原后 sha 不一致：%s ≠ %s（停手人工看）" % (m["id"], post, pre))
            return EXIT_HARD
        rc, out = run_gate()
        print("%s [%s] 复跑：rc=%d（期望 0）" % ("✓" if rc == 0 else "✗", m["id"], rc))
        if rc != 0:
            bad.append("%s 还原后复跑 rc=%d（期望 0）：%s" % (m["id"], rc, out[-800:]))
        tbl.append((m["id"], m["why"], pre))

    print("")
    if bad:
        for b in bad:
            print("!! " + b)
        return EXIT_UNEXPECTED
    for mid, why, pre in tbl:
        print("  %s %s · 变异前 sha=%s…" % (mid, why, pre[:12]))
    print("变异验证全绿：每条都「红 ⇒ 还原 sha 一致 ⇒ 复跑绿」")
    return EXIT_OK


# ══════════════════════════════════════════════════════════════════
# 自检面（`--self-test`）：成对正负控 + 防空绿档 · 仓外夹具**硬拷贝** · 不碰真目标
# ══════════════════════════════════════════════════════════════════
# 设计真源（式样照同目录 `audit_go_logs.py` / `check-history-secrets.py` 的 `--self-test`）：
# docstring 写清真源 / 判据 / 退码三档 · `WANT_CASES` 写死（少跑一格即断言失败）· 夹具全落
# **仓外**临时目录 · 成对正负控（弄坏 ⇒ 判红；复原 ⇒ 回绿）· 防空绿（把判据真源弄哑 ⇒ 读数必须
# 跟着翻回：弄哑而不变 ⇒ 那条真源本来就是死的 ⇒ 自检当场红）。
#   ① 判据真源**只有五处**：`MUTATIONS`（三条变异的锚点 / 替换 —— 真跑的唯一驱动源）·
#      `mutate()`/`apply_mutation()`（锚点必须**恰好命中一次**，否则**不写盘**就中止）·
#      `compiles()`（红必须是判据红，不是语法错）· `sha()` 前 / 后对拍（**还原**：改坏过的件
#      必须逐字节回原）· `run_gate()`（变异后**必须红**且输出里**不许有 traceback**）。
#      五处之外没有第二份实现 ⇒ 自检只换这几处 / 只换夹具输入。
#   ② 判据：本件真跑**会真改仓** ⇒ 自检**不跑真目标**，改用「把本件**硬拷贝**进 `$TMPDIR` 现搭的
#      最小仓树」（禁符号链接农场）：夹具里那枚门禁**有牙齿**（检出变异串 ⇒ rc=1），三条锚点
#      **逐字从 `MUTATIONS` 取**（不写第二份）⇒ 锚点若漂移，自检当场红。
#   ③ 退码：见文件头「退出码（三档）」—— 自检的 1（有格不过）/ 2（条数对不上 · 判不了）与真跑同档。
SELF_PATH = os.path.abspath(__file__)
_TMPDIRS = []
_PREV_STATE_DIR = None
WANT_CASES = 19                    # 自证用例条数（**写死**：少跑一格即断言失败）
_MUT_DRIVER_REL = os.path.join("scripts", "gates", os.path.basename(SELF_PATH))
_FIX_WALL_REL = os.path.join("wall", "target", "debug", "zerg-wall")
_FIX_WALL_STUB = "#!/bin/sh\nexit 0\n"          # 哑茧壁件：本件只 `isfile` 它（自检**不跑**茧壁）
_DROP_LINE = "    pass  # 夹具：把 G1 那段摘掉（锚点命中 0 次 · 正文仍可编译）\n"

# 夹具门禁（= 夹具仓里的 `scripts/sandbox-probes/verify-two-states.py`）：一枚**有牙齿的镜子**最小模型。
# `@@TOKENS@@` / `@@A1@@` / `@@A2@@` / `@@A3@@` 由自检**现填**：三条锚点**逐字取自 `MUTATIONS`**；
# 探测串 = 各条 `repl` 的**首行去空白**（自维护：repl 改了探测串就跟过来，不手抄第二份）。
FIX_GATE_TPL = '''#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""夹具门禁（自检专用 · 仓外 · 「有牙齿的镜子」最小模型）。"""
import sys

TOKENS = [t[::-1] for t in @@TOKENS@@]     # **倒序存**：本行字面量不得被自己检出（自指陷阱）


def _detect():
    src = open(__file__, encoding="utf-8").read()
    for t in TOKENS:
        if t in src:
            return t
    return None


PY = sys.executable
PROBE_ROOT = "."


def write_wall_spec(platform, probe, env_extra):
    return "spec"


def prefix_for(platform, profile):
    return []


def classify_reachable(x):
    return True


def display_path(a):
    return str(a)


class ProbeError(Exception):
    pass


def route_cmd(route, platform, probe, env_extra, profile=None):
@@A1@@

def collect(p, probe, argv):
    if p is not None:
@@A2@@
    return {}


def guard(i_v):
@@A3@@
        return True


def main():
    if "--self-test" not in sys.argv:
        print("夹具门禁：只认 --self-test")
        return 0
    hit = _detect()
    if hit:
        print("✗ 夹具门禁判红：检出变异串「%s」⇒ 这条路线没有真的经过茧壁 ⇒ 硬失败" % hit)
        return 1
    print("夹具门禁：绿（未检出变异）")
    return 0


if __name__ == "__main__":
    sys.exit(main())
'''


def _fixture_tokens():
    """夹具门禁的探测串 = 每条 `repl` 的**首行去空白**（自维护 · 不手抄第二份）。"""
    return [m["repl"].splitlines()[0].strip() for m in MUTATIONS]


def _fixture_gate_src(tokens=None, drop="", dup=""):
    """现填夹具门禁源码：三条锚点**逐字**从 `MUTATIONS` 取 ⇒ 锚点漂移 = 自检当场红。"""
    toks = _fixture_tokens() if tokens is None else tokens
    # 探测串在夹具源码里**倒序存**：forward 形态只许出现在「变异后」的正文里 ——
    # 否则 `TOKENS` 自己那行字面量就把夹具门禁恒判红（自指陷阱），正控永远绿不了。
    src = FIX_GATE_TPL.replace("@@TOKENS@@", repr([t[::-1] for t in toks]))
    for i, m in enumerate(MUTATIONS, 1):
        a = m["anchor"]
        if m["id"] == drop:
            a = _DROP_LINE
        if m["id"] == dup:
            a = a + a                       # 同一锚点摆两份（命中 2 次 · 正文仍可编译）
        src = src.replace("@@A%d@@" % i, a)
    return src


def _fixture_target(fix):
    return os.path.join(fix, "scripts", "sandbox-probes", "verify-two-states.py")


def _write_fixture_gate(fix, tokens=None, drop="", dup=""):
    with open(_fixture_target(fix), "w", encoding="utf-8") as fh:
        fh.write(_fixture_gate_src(tokens, drop, dup))


def _mk_fixture(base, name, drop="", dup=""):
    """在**仓外**临时目录里现搭最小仓树：**硬拷贝本件**（禁符号链接农场）+ 夹具门禁 + 哑茧壁件。"""
    fix = tempfile.mkdtemp(prefix=name + "-", dir=base)
    _TMPDIRS.append(fix)
    os.makedirs(os.path.join(fix, "scripts", "sandbox-probes"))
    os.makedirs(os.path.dirname(os.path.join(fix, _MUT_DRIVER_REL)))
    shutil.copy2(SELF_PATH, os.path.join(fix, _MUT_DRIVER_REL))     # **硬拷贝**（不是软链）
    # ★ 公共件 `scripts/docs/inplace-window.py` 也硬拷贝进夹具（复原口径只有一份 · `_load_iw` 按 ROOT 找它）
    iw_rel = os.path.join("scripts", "docs", "inplace-window.py")
    os.makedirs(os.path.dirname(os.path.join(fix, iw_rel)), exist_ok=True)
    shutil.copy2(os.path.join(ROOT, iw_rel), os.path.join(fix, iw_rel))
    _write_fixture_gate(fix, None, drop, dup)
    wall = os.path.join(fix, _FIX_WALL_REL)
    os.makedirs(os.path.dirname(wall))
    with open(wall, "w", encoding="utf-8") as fh:
        fh.write(_FIX_WALL_STUB)
    os.chmod(wall, 0o755)
    return fix


def _run_fixture_driver(fix, argv=()):
    """跑夹具里的**硬拷贝驱动**（子进程 ⇒ 真退出码 · 真 `finally` 还原）⇒ (rc, 输出)。"""
    p = subprocess.run([sys.executable, os.path.join(fix, _MUT_DRIVER_REL)] + list(argv),
                       cwd=fix, stdout=subprocess.PIPE, stderr=subprocess.STDOUT)
    return p.returncode, p.stdout.decode("utf-8", "replace")


_SELF_MODS = {}


def _fixture_module(fix):
    """把夹具里的硬拷贝驱动当**模块**再装一份（进程内跑**同一份判据**）—— 防空绿档要换真源。"""
    if fix not in _SELF_MODS:
        import importlib.util
        spec = importlib.util.spec_from_file_location("zts_mut_selftest_defs",
                                                     os.path.join(fix, _MUT_DRIVER_REL))
        if spec is None or spec.loader is None:          # 装不上 ⇒ 判不了 ≠ 绿
            raise RuntimeError("装不上夹具模块：%s" % fix)
        mod = importlib.util.module_from_spec(spec)
        spec.loader.exec_module(mod)
        _SELF_MODS[fix] = mod
    return _SELF_MODS[fix]


def _run_fixture_inproc(fix, swap=None):
    """进程内跑夹具驱动的 `main()`（真返回值）；`swap` = 临时换真源，跑完**必复原**。"""
    import contextlib
    import io
    mod = _fixture_module(fix)
    saved = {k: getattr(mod, k) for k in (swap or {})}
    for k, v in (swap or {}).items():
        setattr(mod, k, v)
    argv = sys.argv
    sys.argv = [mod.__file__]
    out = io.StringIO()
    try:
        with contextlib.redirect_stdout(out):
            rc = mod.main()
    finally:
        sys.argv = argv
        for k, v in saved.items():
            setattr(mod, k, v)
    return rc, out.getvalue()


def cleanup():
    for d in _TMPDIRS:
        shutil.rmtree(d, ignore_errors=True)
    if _PREV_STATE_DIR is None:
        os.environ.pop("ZERG_STATE_DIR", None)
    else:
        os.environ["ZERG_STATE_DIR"] = _PREV_STATE_DIR


def self_test():
    """成对正负控自检：正控 / 成对负控 / 退码钳 / 五格防空绿 / 真目标只读结构（仓外夹具硬拷贝）。"""
    d = tempfile.mkdtemp(prefix="zts-mut-selftest-")
    _TMPDIRS.append(d)
    # ★ 迁移后 `iw.arm` 会往状态目录落前像/台账 ⇒ 自检把状态目录隔离到仓外夹具里
    #   （`cleanup` 复原；✗ 不往真 `~/.zerg/state` 写）。
    global _PREV_STATE_DIR
    _PREV_STATE_DIR = os.environ.get("ZERG_STATE_DIR")
    os.environ["ZERG_STATE_DIR"] = os.path.join(d, "state")
    real_target = os.path.join(ROOT, TARGET)
    real_sha0 = sha(real_target) if os.path.isfile(real_target) else ""
    bad, total = 0, 0

    def case(tag, desc, ok, detail):
        nonlocal bad, total
        total += 1
        bad += 0 if ok else 1
        print("  %s %s %s\n       %s" % ("✓" if ok else "✗", tag, desc, detail))

    print("── two-states-gate-mutate.py 自检（成对正负控 · 防空绿档 · 仓外夹具硬拷贝 · 不碰真目标）──")
    print("[正控] 健康夹具（硬拷贝的本件 + 有牙齿的夹具门禁）⇒ 三条变异都「红 ⇒ 还原 sha 一致 ⇒ 复跑绿」")
    fix = _mk_fixture(d, "healthy")
    rc, out = _run_fixture_driver(fix)
    case("①正控", "健康夹具 ⇒ rc=0 · 逐条印「（期望非 0）」「还原后 sha 逐字节一致」· 末行「变异验证全绿」",
         rc == 0 and out.count("（期望非 0）") == len(MUTATIONS)
         and out.count("还原后 sha 逐字节一致") == len(MUTATIONS)
         and out.count("红的原文") >= len(MUTATIONS) and "变异验证全绿" in out,
         "rc=%d（期望 0）· 变异档 %d/%d · 还原档 %d/%d · 末行 %s"
         % (rc, out.count("（期望非 0）"), len(MUTATIONS),
            out.count("还原后 sha 逐字节一致"), len(MUTATIONS),
            "有" if "变异验证全绿" in out else "无"))

    print("[负控] 把**夹具门禁**弄哑（探测串表清空 ⇒ 变异不再被检出）⇒ 驱动必须判红（镜子抓不住）")
    _write_fixture_gate(fix, tokens=[])
    rc, out = _run_fixture_driver(fix)
    case("②负控", "镜子对变异无感（恒绿）⇒ 驱动 rc=1 且逐条点名「镜子抓不住」· 不许报绿",
         rc == 1 and out.count("镜子抓不住") == len(MUTATIONS) and "变异验证全绿" not in out,
         "rc=%d（期望 1）· 点名 %d/%d" % (rc, out.count("镜子抓不住"), len(MUTATIONS)))

    print("[正控] 与 ② 成对：同一棵树、只把镜子的探测串放回 ⇒ 驱动回 rc=0（判红不是恒红）")
    _write_fixture_gate(fix)
    rc, out = _run_fixture_driver(fix)
    case("③正控", "复原（探测串放回）⇒ rc=0 且末行「变异验证全绿」（与 ② 成对：弄哑 ⇒ 判红 / 修回 ⇒ 回绿）",
         rc == 0 and "变异验证全绿" in out, "rc=%d（期望 0）" % rc)

    print("[负控/退码钳] 锚点判据必须**恰一次**：命中 0 次 / 命中 2 次 ⇒ rc=2 且**不写盘**（不留半改的树）")
    f0 = _mk_fixture(d, "anchor0", drop="G1")
    t0 = _fixture_target(f0)
    s0 = sha(t0)
    rc, out = _run_fixture_driver(f0)
    case("④负控", "锚点命中 0 次 ⇒ rc=2 且目标件 sha **逐字节不变**（逐字说明「未写盘」）",
         rc == 2 and "锚点命中 0 次" in out and sha(t0) == s0,
         "rc=%d（期望 2）· 写盘 %s" % (rc, "无" if sha(t0) == s0 else "**有！**"))

    print("[正控] 与 ④ 成对：把那段放回 ⇒ 驱动回 rc=0")
    _write_fixture_gate(f0)
    rc, out = _run_fixture_driver(f0)
    case("⑤正控", "复原（锚点回到恰一次）⇒ rc=0 且末行「变异验证全绿」（与 ④ 成对）",
         rc == 0 and "变异验证全绿" in out, "rc=%d（期望 0）" % rc)

    f2 = _mk_fixture(d, "anchor2", dup="G1")
    t2 = _fixture_target(f2)
    s2 = sha(t2)
    rc, out = _run_fixture_driver(f2)
    case("⑥负控", "锚点命中 2 次 ⇒ rc=2 且目标件 sha 逐字节不变（同一判据的另一向 · 不许「随便挑一处改」）",
         rc == 2 and "锚点命中 2 次" in out and sha(t2) == s2,
         "rc=%d（期望 2）· 写盘 %s" % (rc, "无" if sha(t2) == s2 else "**有！**"))

    print("[退码钳] 茧壁件 / 目标件不在 ⇒ rc=2（判不了 ≠ 绿 · 也不许当「变异没抓住」）")
    f7 = _mk_fixture(d, "nowall")
    os.remove(os.path.join(f7, _FIX_WALL_REL))
    rc, out = _run_fixture_driver(f7)
    case("⑦退码钳", "夹具里茧壁件不在 ⇒ rc=2 且逐字说明「茧壁二进制不在」",
         rc == 2 and "茧壁二进制不在" in out, "rc=%d（期望 2）" % rc)

    f8 = _mk_fixture(d, "notarget")
    os.remove(_fixture_target(f8))
    rc, out = _run_fixture_driver(f8)
    case("⑧退码钳", "夹具里目标件不在 ⇒ rc=2 且逐字说明「找不到目标」",
         rc == 2 and "找不到目标" in out, "rc=%d（期望 2）" % rc)

    print("[防空绿档] 逐处弄哑关键真源 ⇒ 读数必须翻回（弄哑而不变 = 那条真源本来就是死的）")
    f9 = _mk_fixture(d, "mute-gate")
    rc, out = _run_fixture_inproc(f9, {"run_gate": lambda: (0, "夹具：镜子恒绿")})
    case("⑨防空绿", "弄哑 `run_gate`（恒返 0 ⇒ 镜子永不变红）⇒ 驱动必 rc=1（不是恒绿：抓不住就得报）",
         rc == 1 and out.count("镜子抓不住") == len(MUTATIONS),
         "rc=%d（期望 1）· 点名 %d/%d" % (rc, out.count("镜子抓不住"), len(MUTATIONS)))

    state = {"n": 0}

    def _crash_gate():
        """基线绿、变异后**崩**（rc=1 + traceback）——「崩 ≠ 判据红」。"""
        state["n"] += 1
        if state["n"] == 1:
            return 0, "夹具：基线绿"
        return 1, "Traceback (most recent call last):\n夹具：镜子崩了"

    f10 = _mk_fixture(d, "mute-crash")
    rc, out = _run_fixture_inproc(f10, {"run_gate": _crash_gate})
    case("⑩防空绿", "`run_gate` 只给「崩了」（traceback）⇒ 驱动必 rc=1（崩 ≠ 判据红 · 证据不足）",
         rc == 1 and "不算判据红" in out,
         "rc=%d（期望 1）· 点名「不算判据红」%s" % (rc, "有" if "不算判据红" in out else "无"))

    f11 = _mk_fixture(d, "mute-compile")
    rc, out = _run_fixture_inproc(f11, {"compiles": lambda p: (False, "夹具：故意判编译不过")})
    case("⑪防空绿", "弄哑 `compiles`（恒判不过）⇒ 驱动必 rc=2（「红必须是判据红，不是语法错」是活的）",
         rc == 2 and "变异体编译不过" in out, "rc=%d（期望 2）" % rc)

    f12 = _mk_fixture(d, "mute-restore")
    t12 = _fixture_target(f12)
    src12 = open(t12, encoding="utf-8").read()
    s12 = sha(t12)
    # ★ 迁移后「还原」走公共件 `iw.restore`（不再走 `shutil.copy`）⇒ 注入口随之换到 `iw.restore`：
    #   把夹具驱动的 `_IW` 换成「除 `restore` 外都真跑」的替身 ⇒ 还原不落地 ⇒ 前/后 sha 对拍必须抓到。
    real_iw = _fixture_module(f12)._load_iw()
    stub_iw = types.SimpleNamespace(arm=real_iw.arm, install_handlers=real_iw.install_handlers,
                                    restore=lambda rid: None,        # 只让还原不落地（其余照旧真跑）
                                    _uninstall_handlers=real_iw._uninstall_handlers)
    rc, out = _run_fixture_inproc(f12, {"_IW": stub_iw})
    written = sha(t12) != s12
    with open(t12, "w", encoding="utf-8") as fh:
        fh.write(src12)                     # 把夹具件放回（只动仓外夹具）
    case("⑫防空绿", "弄哑「还原」（`iw.restore` 不落地）⇒ 驱动必 rc=2 且点名「还原后 sha 不一致」",
         rc == 2 and "还原后 sha 不一致" in out and written,
         "rc=%d（期望 2）· 变异确实留在盘上 %s" % (rc, "是" if written else "否"))

    print("[真目标] 现读真仓 `%s` 的**只读结构**（不跑茧壁 · 不写仓 ⇒ 只做结构断言）" % TARGET)
    rt = open(real_target, encoding="utf-8").read() if os.path.isfile(real_target) else ""
    counts = [rt.count(m["anchor"]) for m in MUTATIONS]
    mut_ok, detail = True, []
    for m in MUTATIONS:
        p = os.path.join(d, "mutant-%s.py" % m["id"])
        err, new = apply_mutation(rt, m["anchor"], m["repl"])
        if new is None:
            mut_ok = False
            detail.append("%s:锚点不对（%s）" % (m["id"], err))
            continue
        with open(p, "w", encoding="utf-8") as fh:
            fh.write(new)
        ok, _cerr = compiles(p)
        mut_ok = mut_ok and ok
        detail.append("%s:%s" % (m["id"], "编译过" if ok else "**编译不过**"))
    toks = _fixture_tokens()
    tok_ok = all(t and t not in rt for t in toks)
    case("⑬真目标", "真仓目标件：**三条**变异（id 互不相同 · 各锚点恰命中 1 次 · 三条互不相同）· 三个变异体都编译过 · 夹具探测串非空且不在原文",
         len(MUTATIONS) == 3 and len({m["id"] for m in MUTATIONS}) == 3
         and counts == [1] * len(MUTATIONS) and len({m["anchor"] for m in MUTATIONS}) == len(MUTATIONS)
         and mut_ok and tok_ok,
         "变异 %d 条 · 锚点命中 %s（应 %s）· 变异体 %s · 探测串 %s"
         % (len(MUTATIONS), counts, [1] * len(MUTATIONS), " · ".join(detail),
            "非空且不在原文" if tok_ok else "**有问题**"))

    broken = os.path.join(d, "broken.py")
    with open(broken, "w", encoding="utf-8") as fh:
        fh.write("def broken(:\n")               # 故意写坏 ⇒ `compiles()` 必须判不过（成对：不恒判过）
    ok_bad, _ = compiles(broken)
    case("⑭防空绿", "`compiles()` 的成对向：故意写坏的件必须判**编译不过**（否则「红 = 判据红」这条判据是死的）",
         ok_bad is False and mut_ok, "坏件判过？%s（应 False）· 三个变异体都判过：%s"
         % (ok_bad, "是" if mut_ok else "否"))

    case("⑮不碰真目标", "真仓目标件 sha 与自检开始时**逐字节一致**（本自检全程只读 · 夹具全在仓外）",
         real_sha0 != "" and sha(real_target) == real_sha0, "sha=%s…" % real_sha0[:12])
    print("[通则] 对照必须成对：「只跑一半」不许读成绿（缺半 ⇒ 判不了 ≠ 绿）")
    rc_half, out_half = _run_fixture_driver(fix, ["--only", "G1", "--pair-guard"])
    case("⑯负控", "`--only G1 --pair-guard`：只跑 1/%d 条 ⇒ rc=2 且逐字点名「缺半即判不了」（不报绿）"
         % len(MUTATIONS),
         rc_half == 2 and "缺半即判不了" in out_half and "变异验证全绿" not in out_half,
         "rc=%d（期望 2）· 逐字 %s" % (rc_half, "有" if "缺半即判不了" in out_half else "无"))

    rc_full, out_full = _run_fixture_driver(fix, ["--pair-guard"])
    case("⑰正控", "与 ⑯ 成对：`--pair-guard` 跑满 %d/%d 条 ⇒ rc=0 且末行「变异验证全绿」（判不了不是恒判不了）"
         % (len(MUTATIONS), len(MUTATIONS)),
         rc_full == 0 and "变异验证全绿" in out_full, "rc=%d（期望 0）" % rc_full)

    rc_old, out_old = _run_fixture_driver(fix, ["--only", "G1"])
    case("⑱只增自证", "不带 `--pair-guard` 时 `--only G1` 仍 rc=0 —— 既有 `--only` 语义一字未改（本档只增）",
         rc_old == 0 and "变异验证全绿" in out_old, "rc=%d（期望 0 · 既有语义不动）" % rc_old)

    rc_typo, out_typo = _run_fixture_driver(fix, ["--only", "ZZ"])
    case("⑲负控", "`--only ZZ`（拼错的 id）⇒ rc=2 且逐字点名「未知的变异 id」· 不报绿（拼错 ≠ 全绿 · 缺口 GAP-20260926-181）",
         rc_typo == 2 and "未知的变异 id" in out_typo and "变异验证全绿" not in out_typo,
         "rc=%d（期望 2）· 逐字 %s" % (rc_typo, "有" if "未知的变异 id" in out_typo else "无"))

    print("  ⚠ 照实记（只报 · 不当绿）：本件**真跑**会真改仓（改坏 → `finally` 还原）且要求")
    print("     `wall/target/debug/zerg-wall` 在位 ⇒ 只挂在 `real-gates.sh` 的 `build` 档；")
    print("     本批只补自检面（判据与真跑退码一字未改）。")

    print("  自证用例：%d 条 · 断言条数 %d（少跑一格即失效）" % (total, WANT_CASES))
    if total != WANT_CASES:
        print("✗ 判不了：自检用例数对不上（应 %d，实跑 %d）⇒ rc=2（不许当绿）"
              % (WANT_CASES, total), file=sys.stderr)
        return EXIT_HARD
    print("⇒ 自检 %s" % ("全过（rc=0）" if bad == 0 else "有 %d 条断言不过（rc=1）" % bad))
    return EXIT_OK if bad == 0 else EXIT_UNEXPECTED


if __name__ == "__main__":
    sys.exit(main())
