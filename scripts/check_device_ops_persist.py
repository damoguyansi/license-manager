#!/usr/bin/env python3
"""Verify device-ops results survive a docker compose down/up (volumes kept).

Usage:
  python3 scripts/check_device_ops_persist.py <license_id>
"""

import glob
import json
import os
import sys
import time
import urllib.error
import urllib.request

BASE_URL = os.environ.get("BASE_URL", "http://127.0.0.1:18080").rstrip("/")
SCRIPT_DIR = os.path.dirname(os.path.abspath(__file__))
DATA_DIR = os.environ.get("DATA_DIR", os.path.join(SCRIPT_DIR, "..", "data"))
DATA_DIR = os.path.abspath(DATA_DIR)


def request(method, path, body=None, token=None):
    data = json.dumps(body).encode() if body is not None else None
    headers = {"Content-Type": "application/json"}
    if token:
        headers["Authorization"] = "Bearer " + token
    req = urllib.request.Request(BASE_URL + path, data=data, headers=headers, method=method)
    with urllib.request.urlopen(req, timeout=15) as resp:
        return json.loads(resp.read().decode())


def wait_login():
    for _ in range(60):
        try:
            resp = request("POST", "/api/v1/login", {"username": "admin", "password": "admin@123"})
            if resp.get("code") == "000000":
                return resp["data"]["token"]
        except urllib.error.HTTPError as exc:
            if exc.code not in (502, 503, 504):
                raise
        except Exception:
            pass
        time.sleep(2)
    raise SystemExit("stack did not become ready in time")


def main():
    if len(sys.argv) < 2:
        raise SystemExit("usage: check_device_ops_persist.py <license_id>")
    license_id = sys.argv[1].strip()

    token = wait_login()
    state = request("GET", f"/api/v1/licenses/{license_id}/device-ops", token=token)
    if state.get("code") != "000000":
        raise SystemExit(f"state API failed: {state}")
    data = state.get("data") or {}
    for kind in ("refresh", "backup"):
        snap = data.get(kind)
        if not snap or snap.get("status") != "ok":
            raise SystemExit(f"{kind} result did not survive restart: {snap}")
        files = glob.glob(os.path.join(DATA_DIR, "device-ops", license_id, kind, "*.json"))
        if not files:
            raise SystemExit(f"{kind} file missing after restart under {DATA_DIR}")

    print(f"PASS persistence: license {license_id} refresh+backup still present after restart")


if __name__ == "__main__":
    main()