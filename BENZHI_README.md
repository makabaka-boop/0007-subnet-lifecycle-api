# 网段资源分配与生命周期服务（subnet-lifecycle）

纯后端 API 服务，用于把大网段逐级拆分为可用子网，并跟踪每个网段的占用状态
（available / reserved / allocated / split）。核心实现 CIDR 计算、父子包含校验、
互不重叠约束、拆分完整性校验与变更流水回溯。

数据使用 SQLite 持久化（依赖 `github.com/mattn/go-sqlite3`，需要 CGO，`golang:1.22`
官方镜像已自带 gcc 工具链），所有写操作在事务内完成并追加 `change_log` 变更流水。
保留（`reserve_only` + `expires_at`）到期后由后台 ticker 自动回收并写流水，写操作
支持 `X-Request-ID` 幂等重放与请求追踪。

## 标准命令

```sh
go build ./...          # 编译（含依赖预下载，离线可用）
go run ./cmd/server     # 启动 HTTP 服务（默认 :8080，数据库 data/ipam.db）
go test ./...           # 运行全部测试
```

如需验证完整 API 生命周期，可执行：

```sh
scripts/smoke_test.sh   # 冒烟测试：create/split/allocate/release/tree/list/summary/changes
```

## 环境变量

`IPAM_DB_PATH`（默认 `data/ipam.db`）、`IPAM_HTTP_ADDR`（默认 `:8080`）、
`IPAM_MIN_PREFIX`（默认 8）、`IPAM_MAX_PREFIX`（默认 30）、`IPAM_REAP_INTERVAL_S`（默认 60）。

## 镜像构建与运行

```sh
chmod +x build_benzhi_docker.sh
./build_benzhi_docker.sh subnet-lifecycle            # 默认 linux/amd64
./build_benzhi_docker.sh subnet-lifecycle linux/arm64 # Apple M 系列芯片
docker run -it subnet-lifecycle:latest               # 进入容器（bash），可继续 go build / go test
```

两种架构均需验证通过：

```sh
./build_benzhi_docker.sh subnet-lifecycle linux/arm64
docker run --rm subnet-lifecycle:latest bash -c "go build ./... && go test ./..."

./build_benzhi_docker.sh subnet-lifecycle linux/amd64
docker run --rm subnet-lifecycle:latest bash -c "go build ./... && go test ./..."
```
