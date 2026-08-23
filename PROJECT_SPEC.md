# 网段资源分配与生命周期服务 项目文档

## 一、业务目标与真实使用者
本服务面向网络运维与基础设施团队，用于机房扩容、地址规划与子网下发场景。真实使用者包括：负责大网段逐级切分的运维工程师、通过 API 自动申请/归还地址的自动化平台或 CMDB/IPAM 系统，以及需要事后审计的合规与网络规划人员。核心目标是：把登记的大网段按掩码逐级拆分为可用子网，支持分配、保留与释放，全程校验父子包含、容量与互不重叠约束，保证地址不冲突、不重复分配，并以变更流水保证可回溯。服务保持纯后端 API 形态，不提供前端页面。

## 二、核心业务闭环
登记网段(create，可指定父网段) → 校验 CIDR 合法性、掩码范围、父网段包含与互不重叠 → 按新掩码拆分(split，生成精确覆盖父网段的全部子网，父网段变为容器) → 对可用子网分配或保留(allocate，可声明用途与归属) → 释放(release，回到可用并允许复用) → 通过 tree 查询层级结构、通过 change_log 回溯每次变更。所有写操作在 SQLite 事务内完成：先校验，再更新 networks，最后追加变更流水，任一环节失败则整体回滚。

## 三、实体字段与关系
- networks：id(自增主键)、cidr(唯一，规范化文本)、prefix_len、network_addr、broadcast_addr、capacity(可用主机数)、parent_id(可空，自关联外键)、status、name(可空)、description(可空)、purpose(可空)、owner(可空)、depth、created_at、updated_at。
- change_log：id(自增主键)、network_id(外键→networks.id)、action(create/split/allocate/release)、before_status、after_status、owner_before、owner_after、detail(JSON 快照)、request_id、created_at。
关系：networks 通过 parent_id 自关联形成 1:N 层级树；change_log 对 networks 为 N:1；status 受状态机约束，parent_id 与 cidr 共同约束拓扑不重叠。

## 四、状态流转与约束
状态集：available(可用)、reserved(保留)、allocated(已分配)、split(容器)。
流转：create → available；available --split(new_prefix)--> 生成全部子网(available)，父节点→split；available --allocate--> allocated，若请求体带 reserve_only=true 则→reserved；reserved --allocate--> allocated；allocated 或 reserved --release--> available(清空 owner/purpose，可再次分配复用)；split 节点不可再 split/allocate/release。
约束：CIDR 必须为合法 IPv4 且可规范化；prefix_len 必须在可配置 [min_prefix,max_prefix] 区间(默认 /8–/30)；同一父网段下兄弟节点互不重叠；拆分目标 prefix_len 必须严格大于父 prefix_len 且所有子网完全落在父网段内并精确覆盖父网段；声明用途的容量不得超过网段 capacity；违反约束时返回对应错误并中止事务。

## 五、API 输入输出与错误语义
统一 JSON；成功返回 2xx 与业务对象，失败统一返回 error 对象 {code,message}。
- POST /api/v1/networks：body 含 cidr(必填)、parent_id、name、description(均可选)；成功 201 返回 network。
- POST /api/v1/networks/{id}/split：body 含 new_prefix(必填)；成功 200 返回 parent 与 children[]。
- POST /api/v1/networks/{id}/allocate：body 含 owner(必填)、purpose、reserve_only(可选)；成功 200 返回更新后的 network。
- POST /api/v1/networks/{id}/release：body 可为空；成功 200 返回回到 available 的 network。
- GET /api/v1/networks/{id}/tree：成功 200 返回以该节点为根的层级树。
- GET /healthz：成功 200 返回 {status:ok}，用于存活探针。
错误语义：invalid_json、invalid_cidr、invalid_prefix、prefix_out_of_range、invalid_parent → 400；network_not_found → 404；network_overlap、not_contained、invalid_state、leaf_required、capacity_exceeded → 409；internal → 500。错误码稳定可被调用方程序化识别。

## 六、持久化与变更留存
SQLite 单文件持久化，路径可配置(默认 data/ipam.db)，启动时自动建表迁移；连接启用外键约束、WAL 与合理 busy_timeout。所有 create/split/allocate/release 均在事务内执行并追加 change_log；change_log 只增不改不删，记录动作、前后状态、归属变化与关键字段快照，并携带 request_id 用于跨请求追溯与审计。

## 七、模块边界
采用分层架构，依赖单向自上而下：cmd/server(启动、配置装配、依赖注入)；internal/config(配置加载与校验)；internal/ipam(纯 CIDR 计算：解析、规范化、包含、重叠、拆分、容量，无外部依赖)；internal/domain(实体、状态机、领域错误)；internal/store(SQLite 连接、迁移、networks 与 change_log 仓储)；internal/service(业务编排与事务边界，是唯一业务规则入口)；internal/httpapi(路由、network 与 health handler、响应封装、日志/恢复中间件)。ipam 与 domain 纯函数化便于单测；store 只做持久化不做业务判断；httpapi 只做协议转换与参数绑定。

## 八、关键测试
边界掩码(最小 /8 与最大 /30、越界拒绝)；CIDR 合法性与规范化(非法输入、主机位非零)；重叠冲突(兄弟重叠、跨父级重叠)；拆分完整性(子网精确覆盖父网段、完全落在父内、非叶子/容器拒绝、prefix 不大于父拒绝)；分配占用与重复分配冲突；释放后复用(释放后同一网段可再次 allocate)；tree 层级与深度正确；事务回滚(注入写入失败不产生半成品)；change_log 完整记录 before/after。

## 九、启动冒烟与验收场景
提供多阶段 Dockerfile，EXPOSE 8080，支持 linux/arm64 与 linux/amd64(使用纯 Go SQLite 驱动或正确安装对应 CGO 依赖，保证跨架构可构建)。scripts/smoke_test.sh：使用临时数据目录启动真实服务 → 轮询 GET /healthz 确认返回 200 → POST 创建 /24 → split /28 → allocate 一个子网 → release → GET tree 校验层级 → 以 trap 清理进程与临时数据，任一步失败返回非零。验收场景：上述 API 全部真实可调用；每次写操作留痕可查；释放后子网可复用；规模满足非测试 Go 有效代码严格大于 2000 且小于 5000 行、非测试 .go 文件严格大于 20 且小于 50 个(测试代码、前端页面及其 HTML/JS/CSS 等资源、空行与纯注释均不计入)。

## 十、两阶段实施计划

### 初始核心版本(目标约 1600–2200 行非测试 Go 有效代码、18–24 个生产 .go 文件)
交付一个完整可运行、代码量适中的纯后端 API：main/config、ipam 计算包、domain 实体与状态机、store 迁移与两个仓储、service 五个用例(create/split/allocate/release/tree)、httpapi 路由与两个 handler、响应封装与中间件。所有生产代码均被启动路径或 API 真实调用，禁止空实现、无调用模块与无意义包装；本阶段不为凑最终规模而堆代码，即使行数已超过最终最低门槛，仍需通过下述真实业务扩写完成第一次扩写。

### 第一次业务扩写(目标约 2600–3800 行非测试 Go 有效代码、28–40 个生产 .go 文件)
通过新增真实业务能力完成扩写并全部接线：(1) 网段列表与过滤查询 GET /api/v1/networks，支持 cidr/status/parent_id/owner 过滤与分页；(2) 变更流水查询 GET /api/v1/networks/{id}/changes 与 GET /api/v1/changes；(3) 冲突预检 dry-run，对 create/allocate 执行完整校验但不落库；(4) 汇总统计 GET /api/v1/networks/summary，输出总量、占用率、空闲数与按层级聚合；(5) 保留到期自动回收：allocate 的 reserve_only 支持 expires_at，后台 ticker 定期回收过期保留并写流水；(6) 幂等键 request_id 与请求追踪中间件；(7) 健康详情扩展为含 SQLite ping 的依赖检查。新增对应 service 用例、列表/changes/summary/dryrun handler、后台 worker、store 查询仓储、幂等与追踪模块；所有新增能力均被 API、后台任务或启动路径真实调用，禁止复制粘贴、空实现、无调用模块、无意义包装与其他死代码，不允许用一句话需求加行数指标直接凑代码。

代码质量与规模约束：不得用重复代码、死代码、空实现、无调用模块或无意义包装凑行数；每个生产文件、类型和函数都必须服务于文档中的真实业务路径，并由 API、业务服务、后台任务或启动流程实际使用。

本阶段最终提醒：只实现初始核心版本并按上面的初始规模分多轮、小批量写文件；不要尝试在单次响应中输出整个项目，最终交付规模留到第一次业务扩写。

## 十一、实现状态（已完成的第一次业务扩写）

初始核心版本与第一次业务扩写已全部落地并接线，可运行、可测试、可冒烟：

- 核心：create/split/allocate/release/tree 五个用例、config、ipam、domain、store 两仓储、httpapi 路由与中间件，均被启动路径或 API 真实调用。
- 扩写 1（列表过滤与分页）：`GET /api/v1/networks`，支持 `cidr/status/parent_id/owner` 过滤与 page/page_size 分页。
- 扩写 2（变更流水）：`GET /api/v1/networks/{id}/changes` 与 `GET /api/v1/changes`，支持 `network_id/action/request_id` 过滤。
- 扩写 3（冲突预检 dry-run）：`POST /api/v1/networks/dry-run` 与 `POST /api/v1/networks/{id}/allocate-dry-run`，复用同一校验路径但不落库。
- 扩写 4（汇总统计）：`GET /api/v1/networks/summary`，输出总量/占用率/空闲数与按层级（depth）与按掩码（prefix_len）聚合。
- 扩写 5（保留到期自动回收）：allocate 支持 `reserve_only` + `expires_at`，`internal/service/reaper.go` 后台 ticker 定期回收过期保留并写 `expire` 流水。
- 扩写 6（幂等键与追踪）：`requests` 表 + `idempotentWrite` 中间件实现 `X-Request-ID` 幂等重放，`traceMiddleware` 生成并回传请求追踪 id。
- 扩写 7（健康详情）：`GET /healthz` 扩展为含 SQLite ping 的依赖检查，异常时返回 503。
- 约束补强：分配支持 `requested_capacity` 触发 `capacity_exceeded`；create 增加跨父级全局不重叠校验（`checkTopologyOverlap` + `Ancestors`）；change_log detail 统一为 `Network.Snapshot()` 关键字段快照。
- 附加：`GET /api/v1/networks/{id}` 单网段查询端点，被 API 真实调用。

规模核对：非测试 .go 文件 34 个（在 28–40 区间），非测试 Go 有效代码约 2400~3000 行（大于 2000 且小于 5000），全部生产文件、类型与函数均被 API、后台任务或启动流程真实调用，无空实现、无调用模块或计数型死代码。

质量门禁：`gofmt`、`go mod tidy`、`go build ./...`、`go test -count=1 ./...`、`go vet ./...` 与 `scripts/smoke_test.sh` 均已通过。
