# AGENTS.md

## 项目与开发原则

`native/` 是面向复杂业务系统的 Go 微服务工程，`web/` 是 React 管理端。后端定义业务规则和 HTTP、WebSocket 接口，变更时同步检查前端调用方。除非明确要求，默认不维护旧接口、旧数据或旧配置的兼容逻辑。

## 服务边界

先按数据所有权和事务边界确定改动归属。下表中的服务对应 `native/application/` 下的独立进程。

| 服务 | 职责 |
| --- | --- |
| Gateway | 唯一对外 HTTP 和 WebSocket 入口，负责服务发现、鉴权和转发，不持有业务数据 |
| IAM | 登录与会话、用户、组织、角色、菜单和 API 权限 |
| System | 数据字典、系统配置、登录日志和操作日志 |
| Resource | 附件上传、业务绑定、对象存储和过期回收 |
| Realtime | WebSocket 连接、在线用户实时推送和跨实例转发 |

仅在数据可独立管理且需要独立部署时拆分服务。禁止新增聚合业务的 `application/api`、单体入口或统一调度进程。管理员工具归 `native/cmd/usermgr/`。

## 后端开发

- 业务和模型放在所属服务的 `internal/`。采用轻量 DDD，明确事务内要保证的业务规则。简单 CRUD 无需额外引入聚合、仓储接口或命令对象。
- `native/internal/` 只放共享技术设施、跨服务接口和薄适配。共享 HTTP 服务不注册业务路由。仅供模块外使用的稳定 API 才考虑放入 `pkg/`。
- 各服务的 `main.go` 显式加载配置、初始化日志，与 `internal/bootstrap/` 一起装配依赖并管理生命周期。领域代码不读取环境变量或自行创建外部连接。避免引入 `app.Base`，无测试复用需求时不额外封装 `run`。
- 后台任务归数据所有者。System 和 Resource 在各自的 `internal/workers/` 中通过 Redis 协调多实例执行。
- 并发写入时，在同一事务中保护校验和更新，覆盖重复提交与冲突写入。不要为假设中的跨服务需求预建分布式事务。

## 权限与数据一致性

- 受权限控制的路由显式声明 `resource` 和 `action`。后端依据 API 权限鉴权，不能从路径、权限名称或 `s_menu.perms` 推断权限。
- 沿用 SQL 权限查询，不引入 Casbin。出现不绑定用户的实际机器客户端后再设计 `client_credentials` 授权。
- 菜单控制路由和按钮显隐，通过 `m_menu_api_permission` 关联 API 权限。角色和用户的手工授权（`source=0`）与菜单派生授权（`source=1`）分别维护。菜单映射变更时按角色全部菜单重算派生授权。
- IAM 在后端校验用户数据范围，覆盖查询、修改、删除、密码重置和授权。新建或调动用户还要校验目标组织。批量删除中任一用户超出范围，整批回滚。
- 停用账号或修改密码时，在同一次更新中递增会话版本，重新启用账号不得恢复旧凭证。刷新令牌须匹配原客户端，轮换后旧令牌失效。

## 前端开发

- 请求集中在 `web/src/api/`，按后端路由和请求、响应模型定义 TypeScript 类型。统一处理分页、令牌刷新、401 和错误提示。
- 复用统一的路由和按钮权限判断。编辑角色 API 权限时只提交手工选择的权限，避免将菜单派生权限固化为手工授权。

## 配置、迁移与生成文件

以下命令和路径均相对 `native/`。

- 完整配置归各服务的 `internal/config/`，只声明实际依赖。根 `internal/config/` 仅提供加载器和原子配置类型。
- 各服务提交 `conf.example.yaml` 和 `zaplogger.example.yaml`。用 `make init-config` 创建本地配置，按 `MS_K_APP_ENV=dev|prod` 加载。不要提交运行配置或密钥。
- IAM、System、Resource 各自维护 `application/<service>/internal/migrations/sql/` 和 `goose_<service>_version`，启动时仅执行本服务迁移。
- 修改 `api/<service>/v1/*.proto` 后运行 `make proto`，同步检查手写的 `contracts.go` 和调用方。禁止手改 `*.pb.go`。
- HTTP 接口变更时同步更新 Swagger 注释并运行 `make swagger`。`internal/openapi/` 中的 `docs.go`、`swagger.json`、`swagger.yaml` 由命令生成，`openapi_test.go` 是手写测试。

## 验证与交付

- 后端改动在 `native/` 运行 `make verify`，覆盖测试、静态检查、竞态检测和生成文件一致性。涉及镜像构建时使用 `make ci`。
- 涉及迁移或数据库事务时，设置 `MS_K_TEST_POSTGRES_DSN` 指向独立空测试库。测试会写入表结构和初始数据，严禁使用业务库。
- 验证注册中心时，按需设置 `MS_K_TEST_CONSUL_ADDRESS`、`MS_K_TEST_ETCD_ADDRESS` 或 `MS_K_TEST_NACOS_ADDRESS`。交付时说明跳过的集成测试及原因。
- 前端改动在 `web/` 运行 `pnpm install --frozen-lockfile` 和 `pnpm build`。需要页面联调时运行 `pnpm dev`。
- 提交前运行 `git diff --check`，核对生成文件差异。纯文档改动检查链接、路径和命令即可。

## 参考文档

[架构与调用链](native/docs/architecture.md) · [服务配置](native/docs/configuration.md) · [Proto 与 gRPC](native/docs/protobuf.md) · [链路追踪](native/docs/opentelemetry.md) · [后端手册](native/README.md) · [前端手册](web/README.md) · [前端开发规范](web/docs/react-dev-spec.md)
