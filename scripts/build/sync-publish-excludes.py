#!/usr/bin/env python3
# sync-publish-excludes.py —— 公开面排除表的**同步守卫**（治本件）。
#
# 病：同一份排除清单存了两处 —— 数据真源 `publish/excludes.txt`，与
#     `scripts/build/publish-public.sh` 里硬编码的 `EXCLUDES=( … )` 数组（供门直接解析）。
#     两处靠人手抄 ⇒ 迟早漂（2026-12-12 实测：163 ⟷ 149，差 14 条 ⇒ 门红）。
#
# 判据（本脚本就是判据本身）：
#   · 两侧条目集合必须**逐条相等**（集合相等，不比顺序；数组里的历史注释原样保留）
#   · 缺项 ⇒ 打印差集并退 1（默认只报）；`--fix` ⇒ 把缺项**追加**到数组末尾（幂等，可反复跑）
#
# 用法：
#   python3 scripts/build/sync-publish-excludes.py            # 只检查（门内/CI 用）
#   python3 scripts/build/sync-publish-excludes.py --fix      # 补齐（人手补清单后跑一次）
#
# ★ 为什么不「以数组为准反写 txt」：txt 是给人看、给 build 读的真源；数组只是给门解析的副本。
#   方向永远 真源 → 副本，反写会把「历史上手工加的例外」洗成真相。

import re
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
SH = ROOT / "scripts/build/publish-public.sh"
TXT = ROOT / "publish/excludes.txt"
BLOCK = re.compile(r"(?ms)^EXCLUDES=\((.*?)\n\)")
ENTRY = re.compile(r'^\s*"([^"]+)"\s*$', re.M)


def read_truth() -> list[str]:
    out = []
    for line in TXT.read_text(encoding="utf-8").splitlines():
        s = line.strip()
        if s and not s.startswith("#"):
            out.append(s)
    return out


def main() -> int:
    fix = "--fix" in sys.argv
    sh = SH.read_text(encoding="utf-8")
    m = BLOCK.search(sh)
    if not m:
        print("✗ 在 publish-public.sh 里找不到 EXCLUDES=( … ) 数组（判不了 ⇒ 退 1）", file=sys.stderr)
        return 1
    arr = ENTRY.findall(m.group(1))
    truth = read_truth()
    # ★ 门是**逐条按序**对拍（第 N 条不等就红）⇒ 本脚本必须同口径：集合相等不够，顺序也要相等。
    if arr == truth:
        print(f"✓ 排除表两侧一致（含顺序）：{len(truth)} 条")
        return 0
    miss = [x for x in truth if x not in arr]
    extra = [x for x in arr if x not in truth]
    if not miss and not extra:
        i = next(k for k in range(min(len(arr), len(truth))) if arr[k] != truth[k])
        print(f"✗ 条数相同但**顺序不同**（第 {i+1} 条：数组 {arr[i]!r} ≠ 真源 {truth[i]!r}）", file=sys.stderr)
        print("  修法：数组是按 excludes.txt 顺序生成的副本，别手改顺序；跑 `--fix` 重生成。", file=sys.stderr)
        if fix:
            new_block = "\n" + "\n".join('  "%s"' % x for x in truth) + "\n"
            SH.write_text(sh[: m.start(1)] + new_block + sh[m.end(1):], encoding="utf-8")
            print(f"✓ 已按真源顺序重生成 {len(truth)} 条")
            return 0
        return 1
    print(f"✗ 排除表两侧不一致：真源 {len(truth)} 条 · 数组 {len(arr)} 条", file=sys.stderr)
    for x in miss:
        print(f"   真源有、数组缺：{x}", file=sys.stderr)
    for x in extra:
        print(f"   数组有、真源缺：{x}（→ 补进 excludes.txt，别从数组里删：删了它就变成公开面）", file=sys.stderr)
    if not fix:
        print("下一步：补完 lists 后跑 `python3 scripts/build/sync-publish-excludes.py --fix`", file=sys.stderr)
        return 1
    if miss:
        new_block = m.group(1) + "".join('\n  "%s"' % x for x in miss)
        SH.write_text(sh[: m.start(1)] + new_block + sh[m.end(1):], encoding="utf-8")
        print(f"✓ 已把 {len(miss)} 条缺项追加到数组（注释原样保留）")
    if extra:
        print(f"⚠ 还有 {len(extra)} 条只有数组有：请把它们补进 publish/excludes.txt（本脚本不替你决定）", file=sys.stderr)
        return 1
    return 0


if __name__ == "__main__":
    sys.exit(main())
