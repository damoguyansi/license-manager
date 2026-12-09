#!/usr/bin/env python3
"""Device-ops smoke test for the Cedar-V fork.

Runs against the docker compose stack (frontend on :18080 by default):
  admin login -> customer -> authorization code -> activate license
  -> queue refresh/backup -> heartbeat claims device_op -> result POST
  -> state API reads the directory result.

No third-party Python packages required.
"""

import glob
import json
import os
import sys
import time
import urllib.error
import urllib.request

BASE_URL = os.environ.get("BASE_URL", "http://127.0.0.1:18080").rstrip("/")
DATA_DIR = os.environ.get("DATA_DIR", os.path.join(os.path.dirname(__file__), "..", "data"))
DATA_DIR = os.path.abspath(DATA_DIR)
FINGERPRINT = "ZW-WIN-SMOKE-0123456789ABCDEF"


def request(method, path, body=None, token=None):
    url = BASE_URL + path
    data = None
    headers = {"Content-Type": "application/json"}
    if body is not None:
        data = json.dumps(body).encode()
    if token:
        headers["Authorization"] = "Bearer " + token
    req = urllib.request.Request(url, data=data, headers=headers, method=method)
    try:
        with urllib.request.urlopen(req, timeout=15) as resp:
            return json.loads(resp.read().decode())
    except urllib.error.HTTPError as exc:
        detail = exc.read().decode(errors="replace")
        raise SystemExit(f"{method} {path} -> HTTP {exc.code}: {detail}") from exc


def wait_health():
    for _ in range(60):
        try:
            with urllib.request.urlopen(BASE_URL + "/api/v1/login", timeout=3):
                return
        except urllib.error.HTTPError as exc:
            # 404/405 表示后端已可达；502/503 等继续等
            if exc.code in (404, 405):
                return
            time.sleep(2)
        except Exception:
            time.sleep(2)
    raise SystemExit("stack did not become ready in time")


def assert_ok(resp, what):
    if resp.get("code") != "000000":
        raise SystemExit(f"{what} failed: {resp}")
    return resp.get("data")


def main():
    wait_health()

    login = assert_ok(
        request("POST", "/api/v1/login", {"username": "admin", "password": "admin@123"}),
        "login",
    )
    token = login["token"]

    suffix = str(int(time.time()))
    customer = assert_ok(
        request(
            "POST",
            "/api/customers",
            {
                "customer_name": "Device Ops Smoke " + suffix,
                "customer_type": "enterprise",
                "contact_person": "QA",
                "customer_level": "basic",
                "status": "active",
            },
            token,
        ),
        "create customer",
    )

    auth_code = assert_ok(
        request(
            "POST",
            "/api/v1/authorization-codes",
            {
                "customer_id": customer["id"],
                "description": "device ops smoke",
                "validity_days": 30,
                "max_activations": 1,
            },
            token,
        ),
        "create authorization code",
    )

    activated = assert_ok(
        request(
            "POST",
            "/api/v1/activate",
            {
                "authorization_code": auth_code["code"],
                "hardware_fingerprint": FINGERPRINT,
                "device_info": {"os": "linux", "arch": "smoke"},
                "software_version": "1.0.17",
            },
        ),
        "activate license",
    )
    license_key = activated["license_key"]

    licenses = assert_ok(
        request("GET", "/api/v1/licenses?authorization_code_id=" + auth_code["id"], token=token),
        "list licenses",
    )
    license_id = licenses["list"][0]["id"]
    hardware = {
        "cpu_model": "Smoke test CPU",
        "physical_cores": 8,
        "logical_threads": 16,
        "total_memory_bytes": 32 * 1024**3,
    }

    def run_op(action, payload):
        queued = assert_ok(
            request("POST", f"/api/v1/licenses/{license_id}/device-ops", {"action": action}, token),
            f"queue {action}",
        )
        op = queued["op"]
        if queued["state"]["pending"]["status"] != "pending":
            raise SystemExit(f"{action}: expected pending state, got {queued['state']}")

        # 重复点击必须返回同一个 op，不能生成第二份备份
        again = assert_ok(
            request("POST", f"/api/v1/licenses/{license_id}/device-ops", {"action": action}, token),
            f"duplicate {action}",
        )
        if again["op"]["op_id"] != op["op_id"]:
            raise SystemExit(f"{action}: duplicate click created a new op")

        hb = assert_ok(
            request(
                "POST",
                "/api/v1/heartbeat",
                {
                    "device_ops_ready": True,
                    "license_key": license_key,
                    "hardware_fingerprint": FINGERPRINT,
                    "software_version": "1.0.17",
                    "usage_data": {"sampled_at": "2026-12-08T22:29:58+08:00", "hardware": hardware},
                },
            ),
            f"heartbeat {action}",
        )
        device_op = hb.get("device_op")
        if not device_op or device_op.get("op_id") != op["op_id"] or device_op.get("action") != action:
            raise SystemExit(f"{action}: heartbeat did not carry expected device_op: {hb}")

        result = {
            "license_key": license_key,
            "hardware_fingerprint": FINGERPRINT,
            "op_id": op["op_id"],
            "status": "ok",
            "finished_at": "2026-12-08T22:30:00+08:00",
        }
        if action == "refresh":
            result["sampled_at"] = "2026-12-08T22:29:58+08:00"
            result["data"] = {
                "hardware": hardware,
                "load": {"cpu": 0.12, "mem": 0.34},
                "accounts": {"total": 10, "usable": 9},
                "proxies": {"total": 3, "alive": 3},
                "tasks": [{"id": "task-1", "room": "room-1", "state": "running", "accounts": 10}],
            }
        else:
            result["counts"] = {"accounts": 10, "proxies": 3, "groups": 2}
            result["bytes"] = 4096
            result["file"] = "data/backups/manual/zw-live-resource-test.db.gz"

        assert_ok(request("POST", "/api/v1/device-ops/result", result), f"post {action} result")

        state = assert_ok(
            request("GET", f"/api/v1/licenses/{license_id}/device-ops", token=token),
            f"state {action}",
        )
        if state.get("pending"):
            raise SystemExit(f"{action}: pending should be cleared, got {state['pending']}")
        snapshot = state.get(action)
        if not snapshot or snapshot.get("status") != "ok":
            raise SystemExit(f"{action}: missing ok snapshot: {state}")

        files = glob.glob(os.path.join(DATA_DIR, "device-ops", license_id, action, "*.json"))
        if not files:
            raise SystemExit(f"{action}: no result file under {DATA_DIR}/device-ops/{license_id}/{action}")
        return snapshot

    refresh = run_op("refresh", None)
    if refresh["data"]["accounts"]["total"] != 10:
        raise SystemExit(f"refresh data not persisted: {refresh}")
    if refresh["data"].get("hardware") != hardware:
        raise SystemExit("refresh hardware data not persisted")

    device = assert_ok(
        request("GET", f"/api/v1/licenses/{license_id}", token=token),
        "read license detail after heartbeat",
    )
    if device.get("usage_data", {}).get("hardware") != hardware:
        raise SystemExit("heartbeat hardware data not returned by license detail")

    # 新版客户端后续心跳省略 hardware，平台应沿用上一份。
    assert_ok(
        request(
            "POST",
            "/api/v1/heartbeat",
            {
                "license_key": license_key,
                "hardware_fingerprint": FINGERPRINT,
                "software_version": "1.0.22",
                "usage_data": {"sampled_at": "2026-12-08T22:35:00+08:00"},
            },
        ),
        "heartbeat without hardware",
    )
    device = assert_ok(
        request("GET", f"/api/v1/licenses/{license_id}", token=token),
        "read license detail after heartbeat without hardware",
    )
    usage = device.get("usage_data", {})
    if usage.get("sampled_at") != "2026-12-08T22:35:00+08:00" or usage.get("hardware") != hardware:
        raise SystemExit(f"heartbeat without hardware should keep previous hardware: {usage}")

    backup = run_op("backup", None)
    if backup["counts"]["accounts"] != 10 or backup["bytes"] != 4096:
        raise SystemExit(f"backup metadata not persisted: {backup}")

    print("PASS device ops smoke: refresh + backup + duplicate click + directory storage")
    print("license_id:", license_id)


if __name__ == "__main__":
    main()
