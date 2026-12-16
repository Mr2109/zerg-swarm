#!/usr/bin/env python3
"""BFCL 评测引擎 — 调用 llama-server 生成代码，记录原始结果"""

import argparse, json, os, sys, time, urllib.request, urllib.error

# ── 可复现（T-03 · 2026-11-05）：评测面固定 seed ──────────────────────
# 改前：本后端不给引擎 seed ⇒ 每次请求取随机种子 ⇒ 同一题两次跑出的不是同一个实验。
# 现在：缺省 42；`ZERG_SEED` / `--seed` 可覆盖（与 Go 侧 agent.SeedEnv 同名同义）。
DEFAULT_SEED = 42


def seed_from_env():
    """评测面缺省 seed=42；ZERG_SEED 显式设了合法非负整数 ⇒ 照它（非法 ⇒ 落回 42 并点名）。"""
    raw = os.environ.get("ZERG_SEED", "").strip()
    if not raw:
        return DEFAULT_SEED
    try:
        n = int(raw)
    except ValueError:
        print(f"[warn] ZERG_SEED={raw!r} 非法（要求非负整数）⇒ 本次评测用 {DEFAULT_SEED}", file=sys.stderr)
        return DEFAULT_SEED
    if n < 0:
        print(f"[warn] ZERG_SEED={n} 为负（要求非负整数）⇒ 本次评测用 {DEFAULT_SEED}", file=sys.stderr)
        return DEFAULT_SEED
    return n


def call_llama_server(endpoint, prompt, max_tokens=1024, temperature=0.0, seed=DEFAULT_SEED):
    url = f"{endpoint}/v1/chat/completions"
    payload = json.dumps({
        "messages": [{"role": "user", "content": prompt}],
        "max_tokens": max_tokens,
        "temperature": temperature,
        "seed": seed,
        "stream": False,
    }).encode("utf-8")
    req = urllib.request.Request(url, data=payload, headers={
        "Content-Type": "application/json",
        "Authorization": "Bearer sk-test",
    })
    try:
        with urllib.request.urlopen(req, timeout=120) as resp:
            data = json.loads(resp.read())
            return data["choices"][0]["message"]["content"]
    except urllib.error.URLError as e:
        return f"[ERROR] 无法连接 {endpoint}: {e}"
    except Exception as e:
        return f"[ERROR] 请求失败: {e}"

def build_prompt(case):
    sig = case.get("function_signature", "")
    test_input = case.get("test_input", "")
    expected = case.get("expected_output_str", "")
    return (
        "Write a Python function that satisfies the following requirements.\n\n"
        f"Function signature: {sig}\n"
        f"Test input: {test_input}\n"
        f"Expected output: {expected}\n\n"
        "Return only the complete Python code, including the function definition and any helper functions."
    )

def main():
    parser = argparse.ArgumentParser(description="BFCL 评测引擎")
    parser.add_argument("--endpoint", required=True)
    parser.add_argument("--cases", required=True)
    parser.add_argument("--concurrency", type=int, default=1)
    parser.add_argument("--task-id", required=True)
    parser.add_argument("--model", required=True)
    parser.add_argument("--result-dir", default="data/results")
    parser.add_argument("--seed", type=int, default=seed_from_env(),
                        help="采样种子（缺省 42 · ZERG_SEED 可覆盖）；写进每道题的结果与 summary")
    args = parser.parse_args()

    cases = []
    with open(args.cases) as f:
        for line in f:
            line = line.strip()
            if line:
                cases.append(json.loads(line))

    os.makedirs(args.result_dir, exist_ok=True)
    task_dir = os.path.join(args.result_dir, args.task_id)
    os.makedirs(task_dir, exist_ok=True)

    results = []
    print(f"开始评测 {len(cases)} 题，模型: {args.model}")

    for i, case in enumerate(cases):
        test_id = case.get("test_id", case.get("id", f"case_{i}"))
        prompt = build_prompt(case)
        print(f"\n[{i+1}/{len(cases)}] 评测 {test_id}...")

        start = time.time()
        response = call_llama_server(args.endpoint, prompt, seed=args.seed)
        elapsed = time.time() - start

        generated_code = ""
        if "```python" in response:
            parts = response.split("```python")
            for part in parts:
                if "```" in part:
                    generated_code = part.split("```")[0].strip()
                    break
        elif "```" in response:
            parts = response.split("```")
            for part in parts:
                if "```" in part:
                    generated_code = part.split("```")[1].strip()
                    break
        else:
            generated_code = response.strip()

        result = {
            "test_id": test_id,
            "model": args.model,
            "task_id": args.task_id,
            "endpoint": args.endpoint,
            "seed": args.seed,
            "prompt": prompt[:500] + "...",
            "response": response[:2000],
            "generated_code": generated_code[:2000],
            "elapsed_seconds": round(elapsed, 2),
            "raw": response,
        }
        results.append(result)

        result_file = os.path.join(task_dir, f"{test_id}.json")
        with open(result_file, "w") as f:
            json.dump(result, f, ensure_ascii=False, indent=2)
        print(f"  -> 生成完成 ({elapsed:.1f}s), 代码长度: {len(generated_code)} 字符")

    summary = {
        "task_id": args.task_id,
        "model": args.model,
        "seed": args.seed,
        "total": len(cases),
        "results": [
            {"test_id": r["test_id"], "elapsed": r["elapsed_seconds"], "code_len": len(r["generated_code"])}
            for r in results
        ],
    }
    with open(os.path.join(task_dir, "summary.json"), "w") as f:
        json.dump(summary, f, ensure_ascii=False, indent=2)

    print(f"\n评测完成: {len(results)}/{len(cases)} 题")
    print(f"结果目录: {task_dir}")

if __name__ == "__main__":
    main()
