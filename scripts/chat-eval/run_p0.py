#!/usr/bin/env python3
# 虫族对话 · P0 静态契约套件（不起模型 · 纯 CLI 面 · 秒级）
#
# 口径（与 references/agent-chat-checklist 同源）：
#   ① 每条二值可判（rc + stdout 字节数）；
#   ② 每条自建临时 HOME / ZERG_STATE_DIR / TMPDIR（✗ 污染真账）；
#   ③ **自带元测试**：跑完主用例后，把一条期望故意改错，必须能红 —— 否则说明套件无牙。
#   ④ 副作用面（p0-12）：用法错必须零副作用；只比 chat 专属件。
#
# 用法：
#   python3 scripts/chat-eval/run_p0.py              # 正经跑（含元测试）
#   python3 scripts/chat-eval/run_p0.py --self-test  # 只跑元测试
import os, subprocess, sys, tempfile, shutil

HERE = os.path.dirname(os.path.abspath(__file__))
ROOT = os.path.abspath(os.path.join(HERE, "..", ".."))
ZERG = os.path.join(ROOT, "bin", "zerg")

# (id, 说明, argv, want_rc, want_stdout_bytes)
CASES = [
    ("p0-01", "chat ask --json 缺值",          ["chat", "ask", "--json"], 2, 0),
    ("p0-02", "chat send 三态缺失",            ["chat", "send", "hi"], 2, 0),
    ("p0-03", "别名空串",                      ["chat", "ask", "--as", "", "hi"], 2, 0),
    ("p0-04", "--timeout 非法时长",            ["chat", "ask", "--as", "x", "--timeout", "nope", "hi"], 2, 0),
    ("p0-05", "prompt-file 不存在",            ["chat", "ask", "--as", "x", "--prompt-file", "/no/such/f"], 2, 0),
    ("p0-06", "chat alias ls --json 给错字段", ["chat", "alias", "ls", "--json", "nope"], 2, 0),
    ("p0-07", "未知子命令",                    ["chat", "frobnicate"], 2, 0),
    ("p0-08", "已知旗标给到别的命令",          ["chat", "send", "--as", "x", "hi"], 2, 0),
    ("p0-09", "chat --help 应成功",            ["chat", "--help"], 0, None),
    ("p0-10", "chat ask --help 应成功",        ["chat", "ask", "--help"], 0, None),
    ("p0-11", "--new 与 --last 冲突",          ["chat", "send", "--new", "--last", "hi"], 2, 0),
]

# 副作用面：用法错必须**零副作用**（GAP-20261020-01 已修，2026-10-20 起转为必过用例）。
# 只比 chat 专属件（`chat-*`）；`tool_events/` 是观测层每次调用都建的框架级目录，不计。
CLEAN_CASES = {
    "p0-12": ("用法错零副作用（不许建会话/登记别名）", ["chat", "ask", "--as", "p0probe", "--json", "nope", "hi"], 2),
}

def env_for(tmp):
    env = dict(os.environ)
    env.update({
        "HOME": os.path.join(tmp, "home"),
        "ZERG_STATE_DIR": os.path.join(tmp, "state"),
        "TMPDIR": os.path.join(tmp, "tmp"),
    })
    for k in ("ZERG_REPO", "ZERG_GATE_LOCK_DIR", "GIT_INDEX_FILE"):
        env.pop(k, None)
    for d in ("home", "state", "tmp"):
        os.makedirs(os.path.join(tmp, d), exist_ok=True)
    return env

def run_one(argv, env):
    p = subprocess.run([ZERG] + argv, capture_output=True, env=env, timeout=30)
    return p.returncode, len(p.stdout)

def run_cases(mutate_first=False):
    fails = 0
    for cid, desc, argv, want_rc, want_bytes in CASES:
        tmp = tempfile.mkdtemp(prefix="chateval-")
        try:
            rc, nbytes = run_one(argv, env_for(tmp))
        finally:
            shutil.rmtree(tmp, ignore_errors=True)
        ok = (rc == want_rc) and (want_bytes is None or nbytes == want_bytes)
        if mutate_first and cid == "p0-01":
            ok = (rc == 0)  # 负控：期望故意改错 ⇒ 必须红
        if not ok:
            fails += 1
        if not mutate_first:
            print("%s %-4s %-28s rc=%-2s(want %-2s) stdout=%-5s(want %-5s)" %
                  ("PASS" if ok else "FAIL", cid, desc, rc, want_rc, nbytes,
                   "-" if want_bytes is None else want_bytes))
    return fails

def run_clean_cases():
    bad = 0
    for cid, (desc, argv, want_rc) in CLEAN_CASES.items():
        tmp = tempfile.mkdtemp(prefix="chateval-x-")
        try:
            env = env_for(tmp)
            statedir = os.path.join(tmp, "state")
            before = set(os.listdir(statedir)) if os.path.isdir(statedir) else set()
            rc, _ = run_one(argv, env)
            after = set(os.listdir(statedir)) if os.path.isdir(statedir) else set()
        finally:
            shutil.rmtree(tmp, ignore_errors=True)
        # ★ 只比 **chat 专属件**：`tool_events/` 是观测层在每次调用时建的框架级目录（与 chat 无关，
        #   连 `zerg --help` 都会建），不计入本条缺陷的判据。
        def chat_files(x):
            return {n for n in x if n.startswith("chat-")}
        clean = (rc == want_rc) and (chat_files(after) == chat_files(before))
        print("%s %-4s %s（rc=%s · 新增落盘=%s）" %
              ("PASS" if clean else "FAIL", cid, desc, rc, sorted(chat_files(after) - chat_files(before))))
        if not clean:
            bad += 1
    return bad

def main():
    only_self = "--self-test" in sys.argv
    if not only_self:
        fails = run_cases()
        cfails = run_clean_cases()
        print("\nP0 合计 %d 条 · 失败 %d 条（副作用面另 %d 条 · 失败 %d 条）"
              % (len(CASES), fails, len(CLEAN_CASES), cfails))
    else:
        fails = run_cases(mutate_first=True)
        if fails < 1:
            print("✗ 元测试没红 ⇒ 套件是恒绿的（无牙）")
            return 1
        print("元测试：负控已红（%d 条）⇒ 套件有牙 ✓" % fails)
        return 0
    # ★ 元测试内嵌：主用例跑完后自证一次
    mfails = run_cases(mutate_first=True)
    if mfails < 1:
        print("✗ 内嵌元测试没红 ⇒ 套件无牙 ⇒ 判失败")
        return 1
    return 0 if (fails == 0 and cfails == 0) else 1

if __name__ == "__main__":
    sys.exit(main())
