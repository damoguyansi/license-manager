# 设备运维（Cedar-V fork 新增）

新版 ZW-Live 随运行中心跳用 `usage_data` 上报设备负载、账号与代理计数、任务摘要和采样时间。后台设备详情显示最近一次采样，结果弹窗打开期间每 30 秒自动更新。旧客户端可手动刷新。创建本机备份仍需管理员点击，设备在下次心跳领取指令后执行并回报结果。

设计取舍：

- 待办只放内存，Cedar-V 重启即丢；设备不补跑旧指令。
- 结果放平台侧目录，零新增表；重启后仍能看上次快照。
- 客户端零日志、零通知；结果 POST 一次，失败就丢（允许不成功）。
- 单实例部署；不支持多副本共享待办。

## 1. 流程

```text
管理员点按钮
  -> POST /api/v1/licenses/{id}/device-ops  {action}
  -> 202/200 立即返回 {op, state}，页面显示「已下发」+ 上次快照
  -> 设备下次心跳 POST /api/v1/heartbeat
       data.device_op = {op_id, action, issued_at}
  -> 设备后台执行（刷新读运行负载/计数/任务摘要；备份一致性导出、校验、压缩、落盘）
  -> 设备 POST /api/v1/device-ops/result
  -> 平台校验 license_key + hardware_fingerprint + op_id
  -> 写 data/device-ops/<license_id>/{refresh|backup}/<UTC时间>-<op8>.json
  -> 页面 GET /api/v1/licenses/{id}/device-ops 读取待办 + 最近结果
```

心跳频率与超时保持原值；授权成功（`status=active`）后才领取待办，指令本身不影响授权结果。

## 2. 接口

### 管理员（Bearer token）

```http
POST /api/v1/licenses/{license_id}/device-ops
Content-Type: application/json

{"action":"refresh"}   // 或 "backup"
```

```json
{
  "code": "000000",
  "data": {
    "op": {"op_id":"...","action":"refresh","issued_at":"2026-12-08T14:00:00Z"},
    "state": {
      "pending": {"op_id":"...","action":"refresh","status":"pending","issued_at":"..."},
      "refresh": null,
      "backup": null
    }
  }
}
```

- 同一设备已有未超时待办时，重复点击返回同一个 `op`，不会生成第二份备份。
- 两个动作共用一个槽位；待办存在时页面应显示当前动作并禁用另一个。
- 待办超过 `device_ops.ttl_minutes`（默认 30 分钟）显示 `expired`，新的点击才会覆盖。

```http
GET /api/v1/licenses/{license_id}/device-ops
```

```json
{
  "code": "000000",
  "data": {
    "pending": {"op_id":"...","action":"backup","status":"claimed","issued_at":"...","claimed_at":"..."},
    "refresh": {"schema":1,"op_id":"...","action":"refresh","status":"ok","sampled_at":"...","received_at":"...","data":{...}},
    "backup": {"schema":1,"op_id":"...","action":"backup","status":"ok","finished_at":"...","received_at":"...","counts":{"accounts":1234,"proxies":56,"groups":12},"bytes":41234567,"file":"data/backups/manual/..."}
  }
}
```

```http
GET /api/v1/licenses/{license_id}/device-ops/history?type=refresh&limit=20
```

### 设备（无需后台登录，body 内认证）

```http
POST /api/v1/device-ops/result
Content-Type: application/json

{
  "license_key": "...",
  "hardware_fingerprint": "...",
  "op_id": "...",
  "status": "ok",                       // ok | busy | failed
  "finished_at": "2026-12-08T22:05:00+08:00",
  "sampled_at": "2026-12-08T22:04:58+08:00",   // 仅 refresh
  "data": {                              // 仅 refresh
    "load": {"cpu":0.32,"mem":0.41},
    "accounts": {"total":1234,"usable":1200},
    "proxies": {"total":56,"alive":50},
    "tasks": [{"id":"...","room":"...","state":"running","accounts":100}]
  },
  "counts": {"accounts":1234,"proxies":56,"groups":12},  // 仅 backup
  "bytes": 41234567,                                     // 仅 backup
  "file": "data/backups/manual/....db.gz",               // 设备本机相对路径
  "error": ""                                            // failed 时的短错误码
}
```

- 未知 `op_id`（服务重启/重复回报）也返回 `000000`，设备直接丢弃、不重试。
- `hardware_fingerprint` 必须与许可证绑定值一致；已撤销的许可证不写结果。
- 成功只回时间/条数/大小；失败回一个短错误码，后台显示「失败」。

### 心跳上报硬件摘要

Windows 客户端在现有 `usage_data.hardware` 中上报 `cpu_model`（字符串）、`physical_cores`、`logical_threads` 和 `total_memory_bytes`。手动刷新结果共用相同字段。缺少或无法采集的值在「设备实况」显示为 `—`。该摘要仅用于展示，与授权绑定指纹独立。硬件配置不变，新版客户端只在每次启动后首次成功心跳时携带 `hardware`，之后的心跳省略该字段，平台沿用库中上一份；老客户端每次都携带，以本次上报为准。

### 心跳响应新增字段

```json
{
  "code": "000000",
  "data": {
    "status": "active",
    "config_updated": false,
    "license_file": null,
    "heartbeat_interval": 300,
    "device_op": {"op_id":"...","action":"refresh","issued_at":"2026-12-08T14:00:00Z"}
  }
}
```

旧客户端 serde 默认忽略未知字段，`device_op` 不会影响授权解析。客户端必须先完成原有授权处理，再把指令交给后台任务；解析失败/执行失败/回报失败都不得改变授权结果。

## 3. 目录与命名

根目录由 `device_ops.dir` 控制，Docker 默认 `/app/data/device-ops`，本地默认 `./data/device-ops`。

```text
data/device-ops/
  <license_id>/
    device.json
    refresh/
      20261208-140000Z-a1b2c3d4.json
    backup/
      20261208-140500Z-e9f0a1b2.json
```

- 目录名固定用 **license ID**（UUID，稳定、唯一、路径安全），**不要用设备名称**：名称可改、可重名、可能包含 `/`、`..`、Windows 保留名。
- 名称、客户、授权码只写进 `device.json`，供人查看。
- 每类保留最近 `device_ops.retention` 条（默认 20），按文件名倒序清理。
- 文件先写同目录临时文件再 `rename`，读取时不会看到半截文件。
- 结果文件只含计数、负载、任务摘要；不含 Cookie、账号列表、代理密码。备份文件本身留在设备本机，平台只存元数据。
- 权限：目录 `0700`、文件 `0600`；不要放在 Web 静态目录下。

## 4. Docker 部署

```bash
# 1. 配置（可选，默认值即可跑）
cp .env.fork.example .env

# 2. 构建 + 启动
docker compose -f docker-compose.fork.yml up -d --build

# 3. 访问
# 前端 http://localhost:18080
# 默认账号 admin / admin@123
```

持久化：

- `mysql_data` 命名卷保存 MySQL 数据；`docker compose down` 不删，`docker compose down -v` 才删。
- `./data` 绑定到后端 `/app/data`，保存 `device-ops` 结果；删容器不丢。
- 备份数据库：
  ```bash
  docker compose -f docker-compose.fork.yml exec mysql \
    sh -c 'exec mysqldump -uroot -p"$MYSQL_ROOT_PASSWORD" license_manager' > license_manager.sql
  ```
- 修改数据库密码时，同时改 `docker-compose.fork.yml` 的 `MYSQL_PASSWORD` 和 `backend/configs/config.docker.yaml` 的 `database.password`。

镜像：

- 后端 `Dockerfile.backend`（Go 多阶段，`CGO_ENABLED=0`）。
- 前端 `Dockerfile.frontend`（Node 构建 + Nginx，`/api` 反代到 `backend:18888`）。
- 数据库使用官方 `mysql:8.0` 镜像。
- 预构建镜像（本 fork 的 workflow 已推送）：
  - `ghcr.io/damoguyansi/license-manager-backend:latest`
  - `ghcr.io/damoguyansi/license-manager-frontend:latest`
  - 私有包需先 `docker login ghcr.io -u damoguyansi`（PAT 需 `read:packages`）；可在 GitHub 包设置里改成 public。
  - 使用预构建镜像：
    ```bash
    BACKEND_IMAGE=ghcr.io/damoguyansi/license-manager-backend:latest \
    FRONTEND_IMAGE=ghcr.io/damoguyansi/license-manager-frontend:latest \
    docker compose -f docker-compose.fork.yml up -d --no-build
    ```
- 推送镜像到 GHCR 见 `.github/workflows/device-ops.yml`（手动触发 `workflow_dispatch` 或推 `main`）；仓库需把 Actions 的 Workflow permissions 设为 Read and write（`Settings → Actions → General`），否则 `GITHUB_TOKEN` 推 GHCR 会 `denied`。
- `./data` 由容器内 root 写入（目录 0700）；宿主机查看用 `sudo` 或 `docker compose exec backend`。如果希望宿主机直接可读，可把 `deviceops/store.go` 里的目录/文件权限改成 `0750/0640`，或让容器以对应 UID 运行。

## 5. 冒烟

```bash
docker compose -f docker-compose.fork.yml up -d --build
python3 scripts/smoke_device_ops.py
```

脚本会走：登录 → 建客户 → 建授权码 → 激活许可证 → 下发刷新/备份 → 心跳领取 → 回报 → 读取目录，并检查重复点击只生成一个 op。

## 6. 一期边界

- 不新增表；待办/最近结果的内存态在 Cedar-V 重启后丢失，页面仍能读目录里的历史结果。
- 不做结果补送/重试/对账；`结果未知` 由 TTL 后重新点击覆盖。
- 不做多实例共享；Cedar-V 必须单实例。
- 不做导入/恢复 UI：备份包在设备本机，恢复由设备侧按一期方案执行。
- 客户端（`zw-guard`）的解析、执行、回报尚未在本仓库实现；本仓库提供平台侧接口与目录约定，配套改动见 `zw-live` 仓库。
