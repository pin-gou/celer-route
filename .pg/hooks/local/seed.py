#!/usr/bin/env python3
"""
从 fixature 目录读取 fixture JSON，通过 celer-route-api 的 HTTP API 写入数据。
用法: seed.py <fixature_dir> <port> [host]
"""
import json
import os
import sys
import time
import urllib.request
import urllib.error

FIXTURE_DIR = sys.argv[1]
PORT = int(sys.argv[2])
HOST = sys.argv[3] if len(sys.argv) > 3 else "localhost"
BASE = f"http://{HOST}:{PORT}"
TIMEOUT = 15  # per-request timeout


def api(method, path, body=None, timeout=TIMEOUT):
    url = f"{BASE}{path}"
    data = json.dumps(body).encode("utf-8") if body is not None else None
    req = urllib.request.Request(url, data=data, method=method)
    req.add_header("Content-Type", "application/json")
    try:
        with urllib.request.urlopen(req, timeout=timeout) as resp:
            return resp.status, json.loads(resp.read().decode("utf-8"))
    except urllib.error.HTTPError as e:
        err_body = e.read().decode("utf-8", errors="replace")
        return e.code, {"error": err_body[:500]}
    except Exception as e:
        return 0, {"error": str(e)[:300]}


def load_fixture(name):
    path = os.path.join(FIXTURE_DIR, name)
    if not os.path.exists(path):
        return None
    with open(path) as f:
        return json.load(f)


def strip_provider_name(payload):
    payload = dict(payload)
    payload.pop("provider", None)
    return payload


def seed_providers():
    data = load_fixture("fixature_providers.json")
    if not data:
        return
    providers = data.get("providers", [])
    for p in providers:
        pname = p.get("name")
        if not pname:
            continue
        payload = {
            "provider": pname,
            "network_config": p.get("network_config"),
            "concurrency_and_buffer_size": p.get("concurrency_and_buffer_size"),
            "proxy_config": p.get("proxy_config"),
            "send_back_raw_request": p.get("send_back_raw_request"),
            "send_back_raw_response": p.get("send_back_raw_response"),
            "store_raw_request_response": p.get("store_raw_request_response"),
            "custom_provider_config": p.get("custom_provider_config"),
            "openai_config": p.get("openai_config"),
        }
        # 移除 None 值
        payload = {k: v for k, v in payload.items() if v is not None}

        status, resp = api("POST", "/api/providers", payload)
        if status in (200, 201):
            print(f"  ✓ provider {pname}")
            continue
        if status == 409:
            print(f"  ~ provider {pname} 已存在")
            continue

        # PUT /api/providers/{provider} 是 upsert，但不是所有 provider 都能用
        # 同一份 payload：内置 provider（minimax / moonshot / sensenet …）本身
        # 就是标准 provider，带 custom_provider_config 会被判定为
        # "cannot be created on standard providers"。回退为去掉
        # custom_provider_config 再 PUT，仍能写进 network_config.base_url。
        fallback = strip_provider_name(payload)
        fallback.pop("custom_provider_config", None)
        retry_status, retry_resp = api("PUT", f"/api/providers/{pname}", fallback)
        if retry_status in (200, 201):
            print(f"  ✓ provider {pname}（POST 失败 {status}，已用 PUT/内置 provider 写入）")
        elif retry_status == 409:
            print(f"  ~ provider {pname} 已存在")
        else:
            print(f"  ✗ provider {pname}: POST {status} {resp.get('error', resp)}; "
                  f"PUT {retry_status} {retry_resp.get('error', retry_resp)}")


def seed_keys():
    data = load_fixture("fixature_keys.json")
    if not data:
        return
    for k in data:
        provider = k.get("provider")
        if not provider:
            continue
        # 构造 Key payload
        payload = {
            "name": k.get("name"),
            "key_id": k.get("key_id"),
            "value": k.get("value"),
            "weight": k.get("weight", 1),
            "models": k.get("models", ["*"]),
            "blacklisted_models": k.get("blacklisted_models", []),
            "aliases": k.get("aliases"),
            "enabled": k.get("enabled", True),
            "metadata": k.get("metadata"),
        }
        payload = {k: v for k, v in payload.items() if v is not None}
        # 确保 key_id 传递
        if "key_id" in payload:
            payload["id"] = payload.pop("key_id")

        status, resp = api("POST", f"/api/providers/{provider}/keys", payload)
        if status in (200, 201):
            print(f"  ✓ key {k.get('name')} ({provider})")
        elif status == 409:
            print(f"  ~ key {k.get('name')} ({provider}) 已存在")
        elif status == 0:
            print(f"  ? key {k.get('name')} ({provider}): 请求失败 (超时/网络错误)，数据可能已持久化")
        else:
            print(f"  ✗ key {k.get('name')} ({provider}): {status} {resp.get('error', resp)}")


def seed_routing_rules():
    data = load_fixture("fixature_routing_rules.json")
    if not data:
        return
    rules = data.get("rules", [])
    for r in rules:
        payload = {
            "name": r.get("name"),
            "description": r.get("description", ""),
            "enabled": r.get("enabled", True),
            "chain_rule": r.get("chain_rule", False),
            "cel_expression": r.get("cel_expression"),
            "targets": r.get("targets"),
            "fallbacks": r.get("fallbacks"),
            "scope": r.get("scope", "global"),
            "scope_id": r.get("scope_id"),
            "query": r.get("query"),
            "priority": r.get("priority", 0),
        }
        payload = {k: v for k, v in payload.items() if v is not None}

        status, resp = api("POST", "/api/governance/routing-rules", payload)
        if status in (200, 201):
            print(f"  ✓ routing rule {r.get('name')}")
        elif status == 409:
            print(f"  ~ routing rule {r.get('name')} 已存在")
        else:
            print(f"  ✗ routing rule {r.get('name')}: {status} {resp.get('error', resp)}")


def seed_model_configs():
    data = load_fixture("fixature_model_configs.json")
    if not data:
        return
    configs = data.get("model_configs", [])
    for mc in configs:
        rate_limit = mc.get("rate_limit")
        rl_payload = None
        if rate_limit:
            rl_payload = {
                "token_max_limit": rate_limit.get("token_max_limit"),
                "token_reset_duration": rate_limit.get("token_reset_duration"),
                "request_max_limit": rate_limit.get("request_max_limit"),
                "request_reset_duration": rate_limit.get("request_reset_duration"),
            }
            rl_payload = {k: v for k, v in rl_payload.items() if v is not None}
            if not rl_payload:
                rl_payload = None

        payload = {
            "model_name": mc.get("model_name"),
            "provider": mc.get("provider"),
            "scope": mc.get("scope", "global"),
            "scope_id": mc.get("scope_id"),
            "rate_limit": rl_payload,
            "budgets": mc.get("budgets"),
        }
        payload = {k: v for k, v in payload.items() if v is not None}

        status, resp = api("POST", "/api/governance/model-configs", payload)
        if status in (200, 201):
            print(f"  ✓ model config {mc.get('model_name')}")
        elif status == 409:
            print(f"  ~ model config {mc.get('model_name')} 已存在")
        else:
            print(f"  ✗ model config {mc.get('model_name')}: {status} {resp.get('error', resp)}")


def seed_rate_limits():
    rate_limits = load_fixture("fixature_rate_limits.json")
    # rate_limits 是嵌套对象，这里不单独 seed — 由 model_configs 创建时连带创建


def seed_plugins():
    data = load_fixture("fixature_plugins.json")
    if not data:
        return
    plugins = data.get("plugins", [])
    for p in plugins:
        pname = p.get("name")
        if not pname:
            continue
        payload = {
            "name": pname,
            "enabled": p.get("enabled", True),
            "config": p.get("config") or {},
            "placement": p.get("placement"),
            "order": p.get("order"),
        }
        payload = {k: v for k, v in payload.items() if v is not None}

        status, resp = api("POST", "/api/plugins", payload)
        if status in (200, 201):
            print(f"  ✓ plugin {pname}")
        elif status == 409:
            print(f"  ~ plugin {pname} 已存在")
        else:
            print(f"  ✗ plugin {pname}: {status} {resp.get('error', resp)}")


def seed_proxy_config():
    data = load_fixture("fixature_proxy_config.json")
    if data:
        # 纯 GET 可读，写回需要 PUT /api/proxy-config，有实际内容时才写
        # 当前 fixture 中 proxy_config 为默认值，暂不写
        pass


def verify_seed():
    """回读 API 校验种子数据是否真的落库。

    prepare.sh 只把 seed.py 的非零退出码降级成 WARN，如果没有这一层校验，
    种子化「静默空转」（例如 API 路由不存在 / 请求全部失败）时 prepare_env 依然
    报 pass，直到启动服务才发现 provider / key 全是空的。这里把 fixture 预期条数
    与 API 回读条数对比，不一致即返回非零。
    """
    expected = {
        "provider": len((load_fixture("fixature_providers.json") or {}).get("providers", [])),
        "key": len(load_fixture("fixature_keys.json") or []),
        "routing rule": len((load_fixture("fixature_routing_rules.json") or {}).get("rules", [])),
        "model config": len((load_fixture("fixature_model_configs.json") or {}).get("model_configs", [])),
        "plugin": len((load_fixture("fixature_plugins.json") or {}).get("plugins", [])),
    }

    def count(path):
        status, resp = api("GET", path)
        if status != 200:
            return None
        if isinstance(resp, list):
            return len(resp)
        if isinstance(resp, dict):
            for key in ("providers", "keys", "rules", "plugins", "model_configs"):
                if isinstance(resp.get(key), list):
                    return len(resp[key])
            if isinstance(resp.get("data"), list):
                return len(resp["data"])
        return None

    checks = {
        "provider": count("/api/providers"),
        "key": count("/api/keys"),
        "routing rule": count("/api/governance/routing-rules"),
        "model config": count("/api/governance/model-configs"),
        "plugin": count("/api/plugins"),
    }

    print("=== 校验种子数据 ===")
    failures = 0
    for name, exp in expected.items():
        if exp == 0:
            continue
        got = checks[name]
        if got is None:
            print(f"  ✗ {name}: 无法回读（接口不可用）")
            failures += 1
        elif got == 0:
            print(f"  ✗ {name}: 期望 {exp} 条，实际 0 条")
            failures += 1
        elif got < exp:
            print(f"  ~ {name}: 期望 {exp} 条，实际 {got} 条（部分失败）")
            failures += 1
        else:
            print(f"  ✓ {name}: {got} 条")

    # provider 被 API 接受 ≠ provider 能用：内置 provider（minimax / moonshot …）
    # 走 POST /api/providers 会被拒绝，必须用 PUT 才能写入自定义 base_url；
    # 而错误的自定义配置会让 provider_status 停在 error。两种情况下
    # 列表条数都对得上，只有状态检查能发现。
    status, resp = api("GET", "/api/providers")
    if status == 200 and isinstance(resp, dict):
        for p in resp.get("providers") or []:
            pname = p.get("name")
            pstatus = p.get("provider_status")
            if pstatus and pstatus not in ("active", "deleted"):
                print(f"  ✗ provider {pname}: 状态 {pstatus}（配置未生效，检查 custom_provider_config / base_url）")
                failures += 1
    return failures


def main():
    print("=== 开始种子化环境 ===")
    start = time.time()

    # 1. 健康检查
    for i in range(3):
        status, _ = api("GET", "/health", timeout=5)
        if status == 200:
            break
        time.sleep(1)
    else:
        print("ERROR: celer-route-api 无法连接")
        sys.exit(1)

    print("celer-route-api 已连接")

    # 2. Provider
    print("2. 创建 provider...")
    seed_providers()

    # 3. Keys
    print("3. 创建 API key...")
    seed_keys()

    # 4. Routing rules
    print("4. 创建路由规则...")
    seed_routing_rules()

    # 5. Model configs
    print("5. 创建模型配置...")
    seed_model_configs()

    # 6. Plugins
    print("6. 创建 plugin...")
    seed_plugins()

    elapsed = time.time() - start
    print(f"=== 种子化完成 ({elapsed:.1f}s) ===")

    # 7. 回读校验：种子化空转必须表现为失败，否则 prepare_env 会假 pass
    if verify_seed():
        print("ERROR: 种子数据未生效（见上方 ✗ / ~ 行），环境不可用")
        sys.exit(1)


if __name__ == "__main__":
    main()