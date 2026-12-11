#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""流式首包实测：打本机 agent 的 OpenAI 兼容流式端点。

- 先探活：GET /health
- 再连跑 3 次流式请求，记录首包时间(t_request 到首个 delta 非空)与总时长
- 输出一行 JSON：{"runs":[...],"median_first_ms":..,"pass":true|false}
- 判据：中位首包 < 2000ms
- 超时 60s/次；失败如实打出 HTTP 码与异常
仅用 Python3 标准库。
"""
import sys
import json
import time
import urllib.request
import urllib.error

BASE = "http://127.0.0.1:9400"
HEALTH = BASE + "/health"
CHAT = BASE + "/v1/chat/completions"
MODEL = "ornith-1.5-35b"
BODY = json.dumps({
    "model": MODEL,
    "stream": True,
    "messages": [{"role": "user", "content": "只回四个字：收到收到"}],
}).encode("utf-8")
TIMEOUT = 60
RUNS = 3
PASS_THRESHOLD_MS = 2000


def probe_health():
    """探活：返回 True/False 或抛异常。"""
    req = urllib.request.Request(HEALTH, method="GET")
    t0 = time.monotonic()
    with urllib.request.urlopen(req, timeout=TIMEOUT) as resp:
        body = resp.read()
        dt = (time.monotonic() - t0) * 1000.0
        return True, dt, resp.status, body[:200]
    return None


def stream_once(idx):
    """跑一次流式请求。返回 dict。"""
    req = urllib.request.Request(CHAT, data=BODY, method="POST")
    req.add_header("Content-Type", "application/json")
    t_req = time.monotonic()
    first_ms = None
    total_ms = None
    status = None
    err = None
    try:
        resp = urllib.request.urlopen(req, timeout=TIMEOUT)
        status = resp.getcode()
        buf = b""
        for raw_line in resp:
            buf += raw_line
            line = buf.decode("utf-8", errors="replace")
            while "\n" in line:
                chunk, line = line.split("\n", 1)
                chunk = chunk.strip()
                if not chunk or not chunk.startswith("data:"):
                    continue
                payload = chunk[len("data:"):].strip()
                if payload == "[DONE]":
                    total_ms = (time.monotonic() - t_req) * 1000.0
                    resp.close()
                    return _result(idx, first_ms, total_ms, status, err)
                try:
                    obj = json.loads(payload)
                except json.JSONDecodeError:
                    continue
                delta = (obj.get("choices") or [{}])[0].get("delta") or {}
                # 首包 = 首个「真出字节」的帧：content 或 reasoning_content 任一非空。
                # （实测：llama-server 首帧只给 {"delta":{"role":"assistant","content":null}}，
                #   只认 content 会把首包判成 null —— 这条是本探针自己踩过的坑。）
                _has_payload = bool(
                    (delta.get("content") or delta.get("reasoning_content")) if isinstance(delta, dict) else False
                )
                if first_ms is None and _has_payload:
                    first_ms = (time.monotonic() - t_req) * 1000.0
        # 未遇到 [DONE] 但流已读完
        total_ms = (time.monotonic() - t_req) * 1000.0
        resp.close()
        return _result(idx, first_ms, total_ms, status, err)
    except urllib.error.HTTPError as e:
        detail = e.read()[:200]
        return _result(idx, first_ms, total_ms, e.code,
                       "HTTPError:%d %s" % (e.code, detail))
    except urllib.error.URLError as e:
        return _result(idx, first_ms, total_ms, status,
                       "URLError:%s" % e.reason)
    except Exception as e:  # noqa
        return _result(idx, first_ms, total_ms, status,
                       "Exception:%s:%s" % (type(e).__name__, e))


def _jsonable(v):
    """把 bytes / 异常等转成可 JSON 化的值（探测脚本自己踩过这条：TypeError: bytes）。"""
    if isinstance(v, (bytes, bytearray)):
        try:
            return v.decode("utf-8", "replace")
        except Exception:  # noqa
            return repr(v)
    if isinstance(v, (str, int, float, bool)) or v is None:
        return v
    if isinstance(v, (list, tuple)):
        return [_jsonable(x) for x in v]
    if isinstance(v, dict):
        return {str(k): _jsonable(x) for k, x in v.items()}
    return repr(v)


def _result(idx, first_ms, total_ms, status, err):
    r = {"run": idx}
    if first_ms is not None:
        r["first_ms"] = round(first_ms, 1)
    else:
        r["first_ms"] = None
    if total_ms is not None:
        r["total_ms"] = round(total_ms, 1)
    else:
        r["total_ms"] = None
    r["status"] = _jsonable(status)
    if err:
        r["error"] = _jsonable(err)
    return r


def main():
    out = {}

    # 探活
    try:
        ok, dt, code, snippet = probe_health()
        out["health"] = {"ok": bool(ok), "ms": round(dt, 1),
                         "status": _jsonable(code), "snippet": _jsonable(snippet)}
    except Exception as e:  # noqa
        out["health"] = {"ok": False,
                         "error": "Exception:%s:%s" % (type(e).__name__, e)}

    if not out.get("health", {}).get("ok"):
        out["runs"] = []
        out["median_first_ms"] = None
        out["pass"] = False
        out["note"] = "本机模型未探活，无法实测"
        print(json.dumps(out, ensure_ascii=False))
        return 0

    # 连跑 3 次
    runs = []
    for i in range(1, RUNS + 1):
        runs.append(stream_once(i))

    valid = [x["first_ms"] for x in runs if x.get("first_ms") is not None]
    if valid:
        s = sorted(valid)
        median = s[len(s) // 2] if len(s) % 2 else (
            (s[len(s) // 2 - 1] + s[len(s) // 2]) / 2.0)
    else:
        median = None

    out["runs"] = runs
    out["median_first_ms"] = round(median, 1) if median is not None else None
    out["pass"] = bool(median is not None and median < PASS_THRESHOLD_MS)
    out["note"] = "判据: 中位首包 < %dms" % PASS_THRESHOLD_MS
    print(json.dumps(out, ensure_ascii=False))
    return 0


if __name__ == "__main__":
    sys.exit(main())

