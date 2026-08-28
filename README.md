# 冷链遥测事件分流器

一个面向冷链接入工程师的单实例 Go 服务。它接收温度、湿度和离线事件，使用 SQLite 中的版本化规则完成确定性路由，并保证同一 `event_id` 永远返回首次保存的结果。

## 功能

- threshold/default 两类规则，支持站点和设备类型精确选择或 `*` 通配。
- `gt`、`gte`、`lt`、`lte`、`eq`、`between`（闭区间）比较。
- 按优先级降序、逻辑创建时间升序、rule_id 升序稳定选择。
- 规则完整版本、乐观锁更新、停用/重新启用和审计历史。
- 事件校验、原子保存、重复投递及载荷不一致记录、不可变决策快照。
- 结果、规则版本、规则历史和重复尝试的查询 API。
- 嵌入二进制的原生 HTML/CSS/JavaScript 管理页面。
- 健康写入探针、WAL checkpoint、90 天重复尝试清理和优雅关闭。

完整需求原文见 [PROJECT_SPEC.md](PROJECT_SPEC.md)，唯一 Bug 数据记录见 [BUGS.md](BUGS.md)。

## 快速启动

服务固定监听 `0.0.0.0:8080`。生产默认数据库为 `/data/router.db`；本地开发可覆盖数据库路径。

```bash
ROUTER_DB_PATH="$(pwd)/router.db" go run ./cmd/router
```

打开 `http://localhost:8080/` 即可在页面创建规则、模拟事件、查询结果和停用规则。

常用环境变量：

| 变量 | 默认值 | 说明 |
|---|---:|---|
| `ROUTER_DB_PATH` | `/data/router.db` | SQLite 文件；仅测试/本地建议覆盖 |
| `ROUTER_BUSY_TIMEOUT` | `5s` | SQLite busy 等待时间 |
| `ROUTER_READ_TIMEOUT` | `10s` | HTTP 读取超时 |
| `ROUTER_WRITE_TIMEOUT` | `15s` | HTTP 写入超时 |
| `ROUTER_IDLE_TIMEOUT` | `60s` | HTTP 空闲超时 |
| `ROUTER_SHUTDOWN_TIMEOUT` | `10s` | 优雅关闭等待时间 |
| `ROUTER_MAINTENANCE_INTERVAL` | `1h` | 维护任务周期 |
| `ROUTER_MAX_BODY_BYTES` | `65536` | JSON 请求体上限 |

## API 示例

创建温度规则：

```bash
curl -sS http://localhost:8080/v1/rules \
  -H 'Content-Type: application/json' \
  -d '{
    "kind":"threshold",
    "site_selector":"shanghai-01",
    "device_type_selector":"reefer",
    "metric":"temperature",
    "operator":"gte",
    "value":8,
    "priority":200,
    "channel":"urgent-temperature",
    "operator_name":"admin",
    "change_note":"initial threshold"
  }'
```

提交事件：

```bash
curl -sS http://localhost:8080/v1/events \
  -H 'Content-Type: application/json' \
  -d "{
    \"event_id\":\"evt-demo-001\",
    \"occurred_at\":\"$(date -u +%Y-%m-%dT%H:%M:%SZ)\",
    \"site_id\":\"shanghai-01\",
    \"device_id\":\"sensor-001\",
    \"device_type\":\"reefer\",
    \"event_type\":\"telemetry\",
    \"metric\":\"temperature\",
    \"value\":10,
    \"unit\":\"C\"
  }"
```

成功响应都有顶层 `data` 和 `request_id`。错误响应包含 `error.code`、`error.message`、可选 `field/details` 和 `error.request_id`。合法但无路由的事件会被持久化，并以 HTTP 422 / `NO_ROUTE` 明确返回。

## 验证

```bash
gofmt -w cmd internal
go mod tidy
go build ./...
go test -count=1 ./...
go test -race -count=1 ./...
go vet ./...
make RunSmoke
```

规模检查：

```bash
make count
```

冒烟脚本会构建并真实启动服务，创建两条规则，验证阈值路由、重复幂等、默认回退、详情/版本/历史字段，然后使用同一数据库重启并复查持久化结果。脚本通过 `trap` 清理进程和临时目录。

## Docker

Dockerfile 使用纯 Go SQLite 驱动并按 BuildKit 的 `TARGETOS/TARGETARCH` 构建，可用于 `linux/amd64` 和 `linux/arm64`。

```bash
docker build -t coldchain-event-router .
docker run --rm -p 8080:8080 -v router-data:/data coldchain-event-router
```

多架构构建示例：

```bash
docker buildx build --platform linux/amd64,linux/arm64 -t example/coldchain-event-router:latest .
```

容器只监听并暴露 8080；宿主机可以把它映射到任意端口。进程启动时会创建 `/data/router.db`、执行迁移并完成写入探针，失败时非零退出。

## 目录

```text
cmd/router          进程入口
internal/app        组装与生命周期
internal/api        HTTP 路由、中间件与响应映射
internal/domain     事件、规则、结果及校验
internal/service    版本业务、路由、幂等与查询
internal/store      SQLite 迁移、事务与仓储
internal/jobs       WAL checkpoint 与重复记录清理
internal/web        嵌入式管理页面
scripts             真实启动冒烟脚本
```

系统不提供删除 API。规则版本、变更、事件和路由结果永久留存；维护任务只允许清理超过 90 天的 `duplicate_attempts`。
