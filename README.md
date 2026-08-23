# 网段资源分配与生命周期服务

纯后端 API 服务，用于把大网段逐级拆分为可用子网，并跟踪每个网段的占用状态
（available / reserved / allocated / split）。核心实现 CIDR 计算、父子包含校验、
互不重叠约束、拆分完整性校验与变更流水回溯。

## 功能

- `POST /api/v1/networks` 登记网段（可指定父网段，支持 `dry_run` 预检）
- `POST /api/v1/networks/dry-run` 登记预检：完整校验但不落库
- `POST /api/v1/networks/{id}/split` 按新掩码拆分，生成精确覆盖父网段的全部子网
- `POST /api/v1/networks/{id}/allocate` 分配/保留（`reserve_only`、`expires_at`、`requested_capacity`）
- `POST /api/v1/networks/{id}/allocate-dry-run` 分配预检
- `POST /api/v1/networks/{id}/release` 释放并允许复用
- `GET /api/v1/networks` 列表与过滤（`cidr`/`status`/`parent_id`/`owner`，分页）
- `GET /api/v1/networks/{id}` 查询单个网段
- `GET /api/v1/networks/{id}/tree` 查询层级树
- `GET /api/v1/networks/summary` 汇总统计（总量、占用率、按层级与按掩码聚合）
- `GET /api/v1/networks/{id}/changes` 查询单个网段变更流水
- `GET /api/v1/changes` 查询全局变更流水（按 `network_id`/`action`/`request_id` 过滤）
- `GET /healthz` 健康检查（含 SQLite ping 依赖探测）

数据使用 SQLite 持久化，所有写操作在事务内完成并追加 `change_log` 变更流水。
保留（`reserve_only` + `expires_at`）到期后由后台 ticker 自动回收并写流水。
写操作支持 `X-Request-ID` 幂等重放与请求追踪。

## 目录结构

```
cmd/server          启动、配置装配、后台回收 worker
internal/config     配置加载与校验
internal/ipam       纯 CIDR 计算（解析/规范化/包含/重叠/拆分/容量）
internal/domain     实体、状态机、领域错误、查询与汇总类型
internal/store      SQLite 连接、迁移、networks/change_log/requests 仓储
internal/service    业务编排与事务边界（create/split/allocate/release/tree/list/
                    changes/dryrun/summary/reaper/idempotency）
internal/httpapi    路由、network/health/list/changes/summary/dryrun handler、
                    响应封装、幂等、日志/恢复/追踪中间件
```

## 构建与运行

```sh
go mod tidy
go build ./...
go test -count=1 ./...

# 本地启动（默认端口 8080，数据库 data/ipam.db）
go run ./cmd/server
```

环境变量：`IPAM_DB_PATH`、`IPAM_HTTP_ADDR`、`IPAM_MIN_PREFIX`、`IPAM_MAX_PREFIX`、
`IPAM_REAP_INTERVAL_S`。

## Docker

```sh
docker build --platform linux/amd64,linux/arm64 -t subnet-lifecycle .
docker run --rm -p 8080:8080 subnet-lifecycle
```

镜像支持 `linux/arm64` 与 `linux/amd64`，`EXPOSE 8080`。

## 冒烟测试

```sh
scripts/smoke_test.sh
```

脚本会构建服务、以临时数据目录启动、轮询健康检查、执行 create/split/allocate/
release/tree 全流程，并校验 list/summary/changes，通过 `trap` 清理进程与临时数据。
