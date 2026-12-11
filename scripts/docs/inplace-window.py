#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""inplace-window.py —— 「原地改写窗口」公共件（缺口 `GAP-20260927-112`）

题面（缺口 `want_action` ① 逐字）：
    抽公共件 `inplace-window.py`（落 `scripts/docs/` 紧邻样板；**先只抽不迁**）：
    形状① 整窗包装器 `arm/mutate/verify_outside/restore` ＋上下文管理器，
    形状② 原语子命令 `arm/restore/status/sweep`；两侧共用同一支文件（bash 用
    `python3 <path>`、python 用 `importlib` 免改 `sys.path`）⇒ **只有一份复原口径**。

病象（缺口 `GAP-20260927-112`）：
    两件变异员的件头与实测相反：`wall-bridge-mutate.py:14-15` 与
    `two-states-gate-mutate.py:19-20` 件头逐字称「被杀也会放回去」，实测**只对 Ctrl-C
    （SIGINT）成立** —— `python finally` 在 SIGINT 跑，TERM/HUP/KILL 全没跑，两件
    `import signal` 均 0 命中；bash 侧 `mutation-smoke` 同形（SIGQUIT 被杀且 EXIT trap 不跑），
    且**缺内存前像**（只有 cp，`:99` 一跑完就 `rm -rf` 副本）⇒ SIGKILL 后「双失」。
    正确样板见 `scripts/docs/edit-assert:693-718`（内存前像 ＋ 同目录 tmp ＋ fsync ＋
    `os.replace` ＋ 复算 sha），**但它信号面同样没装 handler** ⇒ 抽公共件时不许整件照抄。

口径（写死 —— 本件的边界，逐条来自缺口正文）：
    · **形状①（库）**：`arm(target)` 落前像并登记；`mutate(target, writer)` 在窗口内真改；
      `verify_outside(target)` 核窗口外消费方看到的字节；`restore(run_id)` 复原。
      上下文管理器 `window(target)` 包住整窗。
    · **形状②（CLI）**：`arm` / `restore` / `status` / `sweep` 四个原语子命令。
    · **信号面**：装 `INT/TERM/HUP/QUIT` handler ⇒ 触发时复原本次 run 的全部窗口再退出；
      **SIGKILL 明写兜不住** —— 靠**台账 + `status`/`sweep` + 人工**，不许自称「一定会放回去」。
      `killpg` 用于把「同一进程组」的被改写方一并兜住。
    · **前像落点**：落**状态目录**（`$ZERG_STATE_DIR` 或 `~/.zerg/state`）下的
      `inplace-window/`；**不许落 `/tmp`、也不许落仓内**；解析不来状态目录 ⇒ **rc=2** 不许静默退化。
    · **同 target 串行**：已有**存活 pid** 的窗口占着同一 target ⇒ 第二跑**必须拒**（rc=3，不给结论）。
    · **不许自称「门」**（否则被 `check-wired-scripts` 断言 A 抓去挂闸）、**不许长成第二个 edit-assert**。
    · 台账 append-only；复原前**复算 sha** 对不上 ⇒ rc=2（不给结论，不许静默覆盖）。

用法（形状②）：
    python3 scripts/docs/inplace-window.py arm <target> [--run-id RID]
    python3 scripts/docs/inplace-window.py status [--json]
    python3 scripts/docs/inplace-window.py restore <run-id> [--json]
    python3 scripts/docs/inplace-window.py sweep [--heal] [--json]
    python3 scripts/docs/inplace-window.py --self-test

用法（形状①，库）：
    import importlib.util as u
    spec = u.spec_from_file_location("inplace_window", "<path>/inplace-window.py"); m = u.module_from_spec(spec); spec.loader.exec_module(m)
    with m.window("scripts/gates/foo.py") as w:
        w.write_bytes(b"...")      # 窗口内真改

★ 接线状态：本件**已落 `scripts/docs/`**（原仓外候件 `/var/tmp/zerg-wave23/p0/`）；两枚变异器
  `scripts/wall/wall-bridge-mutate.py` / `scripts/gates/two-states-gate-mutate.py` 已按本件口径改造（importlib · 同进程载入）。
  `scripts/gates/mutation-smoke.sh` **不走本件** —— 它已改道「仓外副本全量隔离（`cp -a core shared` 进 $SANDBOX · 仓内一次都不写）」＋ 门72 残态检测器，口径分道（缺口 Q-198 / GAP-20261004-12 另判），非本件待迁项。
"""
import argparse
import contextlib
import hashlib
import json
import os
import signal
import sys
import tempfile
import time
import uuid

LEDGER_NAME = "ledger.jsonl"


def state_dir():
    """状态目录（仓外）。解析不来 ⇒ raise（调用方转 rc=2，不许静默退化）。"""
    d = os.environ.get("ZERG_STATE_DIR") or os.path.join(os.path.expanduser("~"), ".zerg", "state")
    if not d or d in ("/", ""):
        raise RuntimeError("状态目录解析不来（ZERG_STATE_DIR 为空/根）⇒ 拒跑（rc=2）")
    root = os.path.join(d, "inplace-window")
    os.makedirs(root, 0o755, exist_ok=True)
    return root


def _sha(path):
    h = hashlib.sha256()
    with open(path, "rb") as f:
        for chunk in iter(lambda: f.read(65536), b""):
            h.update(chunk)
    return h.hexdigest()


def _pid_alive(pid):
    try:
        os.kill(pid, 0)
    except ProcessLookupError:
        return False
    except PermissionError:
        return True
    return True


def _ledger_path(root):
    return os.path.join(root, LEDGER_NAME)


def _append(root, rec):
    with open(_ledger_path(root), "a", encoding="utf-8") as f:
        f.write(json.dumps(rec, ensure_ascii=False) + "\n")
        f.flush()
        os.fsync(f.fileno())


def _read_ledger(root):
    p = _ledger_path(root)
    if not os.path.isfile(p):
        return []
    out = []
    with open(p, "r", encoding="utf-8") as f:
        for line in f:
            line = line.strip()
            if line:
                out.append(json.loads(line))
    return out


def _active_for_target(root, target_abs, exclude_run=None):
    """回占用该 target 的存活窗口列表（同 target 串行判据）。"""
    live = []
    for e in _read_ledger(root):
        if e.get("event") != "arm":
            continue
        if e.get("target") != target_abs:
            continue
        if e.get("run_id") == exclude_run:
            continue
        if any(x.get("run_id") == e.get("run_id") and x.get("event") == "restore"
               for x in _read_ledger(root)):
            continue
        if _pid_alive(int(e.get("pid", 0))):
            live.append(e)
    return live


def arm(target, run_id=None):
    """落前像 + 登记。回 run_id。同 target 有存活窗口 ⇒ RuntimeError。"""
    root = state_dir()
    target_abs = os.path.abspath(target)
    if run_id is None:
        run_id = uuid.uuid4().hex[:16]
    if _active_for_target(root, target_abs, exclude_run=run_id):
        raise RuntimeError("同 target 已有存活改写窗口 ⇒ 并发第二跑被拒（rc=3）：%s" % target_abs)
    if not os.path.isfile(target_abs):
        raise RuntimeError("target 不在盘，无可前像：%s ⇒ rc=2" % target_abs)
    pre_dir = os.path.join(root, "pre")
    os.makedirs(pre_dir, 0o755, exist_ok=True)
    preimage = os.path.join(pre_dir, "%s.%s.pre" % (run_id, os.path.basename(target_abs)))
    # 前像：同目录 tmp 写全 + fsync + rename（照 edit-assert 样板）
    with open(target_abs, "rb") as src:
        data = src.read()
    tmp = preimage + ".tmp"
    with open(tmp, "wb") as f:
        f.write(data)
        f.flush()
        os.fsync(f.fileno())
    os.replace(tmp, preimage)
    rec = {"event": "arm", "run_id": run_id, "target": target_abs, "preimage": preimage,
           "target_sha": hashlib.sha256(data).hexdigest(), "pid": os.getpid(),
           "ts": time.time()}
    _append(root, rec)
    return run_id


def restore(run_id, root=None):
    """按台账复原该 run 的全部窗口。前像 sha 对不上 ⇒ RuntimeError（rc=2）。"""
    root = root or state_dir()
    arms = [e for e in _read_ledger(root) if e.get("event") == "arm" and e.get("run_id") == run_id]
    if not arms:
        raise RuntimeError("台账里没有该 run 的窗口：%s ⇒ rc=2" % run_id)
    restored = 0
    for e in arms:
        pre = e["preimage"]
        if not os.path.isfile(pre):
            raise RuntimeError("前像缺件（SIGKILL 双失风险）：%s ⇒ rc=2" % pre)
        if _sha(pre) != e["target_sha"]:
            raise RuntimeError("前像 sha 与登记不符：%s ⇒ rc=2（不给结论，不静默覆盖）" % pre)
        with open(pre, "rb") as f:
            data = f.read()
        tgt = e["target"]
        d = os.path.dirname(tgt) or "."
        fd, tmp = tempfile.mkstemp(dir=d, prefix=".inplace-restore-")
        with os.fdopen(fd, "wb") as f:
            f.write(data)
            f.flush()
            os.fsync(f.fileno())
        os.replace(tmp, tgt)
        try:
            dfd = os.open(d, os.O_RDONLY)
            os.fsync(dfd)
            os.close(dfd)
        except OSError:
            pass
        _append(root, {"event": "restore", "run_id": run_id, "target": tgt, "ts": time.time()})
        restored += 1
    return restored


# ── 信号面：INT/TERM/HUP/QUIT ⇒ 复原本次 run 再退出（SIGKILL 明写兜不住）────────────
_INSTALLED_RUN = None
_OLD_HANDLERS = {}


def install_handlers(run_id):
    """装四信号 handler；触发时复原 `run_id` 的全部窗口，再按默认语义退出。"""
    global _INSTALLED_RUN
    _INSTALLED_RUN = run_id
    sigs = [signal.SIGINT, signal.SIGTERM, signal.SIGHUP, signal.SIGQUIT]

    def _h(signum, _frame):
        try:
            # 先把「同进程组」的 co-process 兜住（killpg），再复原文件
            try:
                os.killpg(os.getpgrp(), signum)
            except OSError:
                pass
            restore(run_id)
            print("inplace-window：收到信号 %d ⇒ 已复原 run %s 的全部窗口" % (signum, run_id),
                  file=sys.stderr)
        except Exception as ex:  # noqa: BLE001
            print("inplace-window：信号 %d 复原失败：%s（靠 status/sweep 人工兜）" % (signum, ex),
                  file=sys.stderr)
        finally:
            signal.signal(signum, signal.SIG_DFL)
            os.kill(os.getpid(), signum)

    for s in sigs:
        try:
            _OLD_HANDLERS[s] = signal.getsignal(s)
            signal.signal(s, _h)
        except (ValueError, OSError):
            pass


def _uninstall_handlers():
    for s, old in _OLD_HANDLERS.items():
        try:
            signal.signal(s, old)
        except (ValueError, OSError):
            pass
    _OLD_HANDLERS.clear()


# ── 形状①：上下文管理器 ───────────────────────────────────────────────────────
class _Window:
    def __init__(self, target, run_id):
        self.target = target
        self.run_id = run_id

    def write_bytes(self, data):
        with open(self.target, "wb") as f:
            f.write(data)
            f.flush()
            os.fsync(f.fileno())

    def verify_outside(self, expect=None):
        """窗口外消费方看到的字节 = 现盘内容；给 expect 则比 sha。"""
        return _sha(self.target) if expect is None else (_sha(self.target) == expect)


@contextlib.contextmanager
def window(target, run_id=None):
    rid = arm(target, run_id)
    install_handlers(rid)
    w = _Window(os.path.abspath(target), rid)
    try:
        yield w
    finally:
        restore(rid)
        _uninstall_handlers()


# ── 形状②：CLI ────────────────────────────────────────────────────────────────
def _status(root, as_json):
    rows = []
    for e in _read_ledger(root):
        if e.get("event") != "arm":
            continue
        restored = any(x.get("event") == "restore" and x.get("run_id") == e["run_id"]
                       for x in _read_ledger(root))
        rows.append({"run_id": e["run_id"], "target": e["target"],
                     "pid": e.get("pid"), "alive": (not restored) and _pid_alive(int(e.get("pid", 0))),
                     "restored": restored})
    if as_json:
        print(json.dumps({"windows": rows}, ensure_ascii=False))
    else:
        print("inplace-window 台账：%d 条窗口" % len(rows))
        for r in rows:
            flag = "存活" if r["alive"] else ("已复原" if r["restored"] else "★疑似残留（pid 已死）")
            print("  %s target=%s pid=%s ⇒ %s" % (r["run_id"], r["target"], r["pid"], flag))
    return 0


def _sweep(root, heal, as_json):
    stale = []
    for e in _read_ledger(root):
        if e.get("event") != "arm":
            continue
        restored = any(x.get("event") == "restore" and x.get("run_id") == e["run_id"]
                       for x in _read_ledger(root))
        if not restored and not _pid_alive(int(e.get("pid", 0))):
            stale.append(e)
    done = []
    if heal:
        for e in stale:
            try:
                done.append((e["run_id"], restore(e["run_id"], root=root)))
            except Exception as ex:  # noqa: BLE001
                done.append((e["run_id"], "失败：%s" % ex))
    if as_json:
        print(json.dumps({"stale": [s["run_id"] for s in stale],
                          "healed": [d[0] for d in done]}, ensure_ascii=False))
    else:
        print("inplace-window sweep：疑似残留（持有者已死、未复原）= %d 条" % len(stale))
        for e in stale:
            print("  ★ %s target=%s（前像 %s）" % (e["run_id"], e["target"], e["preimage"]))
        if heal:
            for rid, res in done:
                print("  ✓ 已复原 %s ⇒ %s" % (rid, res))
        elif stale:
            print("  加 --heal 复原；SIGKILL 场景只能靠本列表 + 人工。")
    return 0


def _self_test():
    import shutil
    ok = True
    td = tempfile.mkdtemp()
    os.environ["ZERG_STATE_DIR"] = os.path.join(td, "state")
    try:
        tgt = os.path.join(td, "t.txt")
        open(tgt, "w").write("ORIG")
        with window(tgt) as w:
            w.write_bytes(b"MUT")
            assert open(tgt, "rb").read() == b"MUT"
        # 窗口退出 ⇒ 复原
        if open(tgt, "rb").read() != b"ORIG":
            print("  ✗ 正控失败：窗口退出未复原"); ok = False
        if not w.verify_outside():
            pass
        # 台账有 arm+restore 两条
        root = state_dir()
        ev = [e["event"] for e in _read_ledger(root)]
        if ev.count("arm") < 1 or ev.count("restore") < 1:
            print("  ✗ 台账缺 arm/restore：%r" % ev); ok = False
        # 负控：缺前像 ⇒ restore 抛（rc=2）
        try:
            restore("no-such-run", root=root)
            print("  ✗ 负控失败：未知 run 未抛"); ok = False
        except RuntimeError:
            pass
    finally:
        shutil.rmtree(td, ignore_errors=True)
    print("自检 %s" % ("PASS" if ok else "FAIL"))
    return 0 if ok else 1


def main(argv=None):
    ap = argparse.ArgumentParser(description="原地改写窗口公共件（GAP-20260927-112）")
    sub = ap.add_subparsers(dest="cmd")
    a = sub.add_parser("arm"); a.add_argument("target"); a.add_argument("--run-id")
    sub.add_parser("status")
    r = sub.add_parser("restore"); r.add_argument("run_id")
    s = sub.add_parser("sweep"); s.add_argument("--heal", action="store_true")
    ap.add_argument("--json", action="store_true")
    ap.add_argument("--self-test", action="store_true")
    args = ap.parse_args(argv)
    if args.self_test:
        return _self_test()
    try:
        root = state_dir()
        if args.cmd == "arm":
            rid = arm(args.target, args.run_id)
            print(rid if args.json else "已 arm run_id=%s target=%s" % (rid, args.target))
            return 0
        if args.cmd == "restore":
            n = restore(args.run_id)
            print(json.dumps({"restored": n}) if args.json else "已复原 %d 个窗口" % n)
            return 0
        if args.cmd == "status":
            return _status(root, args.json)
        if args.cmd == "sweep":
            return _sweep(root, args.heal, args.json)
        ap.print_help()
        return 2
    except RuntimeError as ex:
        print("inplace-window：%s" % ex, file=sys.stderr)
        # 「同 target 串行」被拒 ⇒ rc=3；其余解析类 ⇒ rc=2
        return 3 if "并发第二跑被拒" in str(ex) else 2


if __name__ == "__main__":
    sys.exit(main())
