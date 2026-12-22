# AGENTS.md

项目由 `native/` Go 微服务和 `web/` React 管理端组成。后端负责业务语义和统一 HTTP/WS 契约，前端按契约调用。生成文件必须使用项目命令更新。
默认不维护旧接口、旧数据或旧配置兼容逻辑，除非开发者明确要求。

1. `native/` 只保留微服务部署形态。`application/` 下一级目录必须对应真实进程；每个领域服务在自己的 `internal/` 中拥有业务代码和数据模型，根 `internal/` 只放跨进程通用技术设施。不得重新引入共享 API 应用或单体装配入口。
2. 渐进拆分沿事务、数据所有权和独立部署边界进行，不按 controller 数量拆分，也不为假设中的未来需求预建服务、共享业务层或分布式事务。
3. Native 使用轻量 DDD：限界上下文、事务不变量、领域服务和跨进程契约必须明确；简单 CRUD 不强制套用聚合、仓储接口或命令对象。
4. 每个进程的 `main.go` 和 `application/<service>/internal/bootstrap/` 是组合根，负责完整依赖装配和生命周期；领域代码不得读取环境变量或自行创建数据库、Redis、HTTP 客户端和注册中心连接。

## 后端

`native/` 是当前主要演进的后端实现。它用 Go 标准能力和小型基础库组合出可独立部署的微服务能力，同时避免绑定完整微服务框架。

常见入口与边界：

- `native/application/gateway/`：唯一对外 HTTP/WS 入口，负责服务发现和反向代理，不拥有业务数据。
- `native/application/{iam,system,resource,realtime}/internal/`：各领域服务私有的 controller、router、DTO、domain、model 和服务适配。IAM 同时拥有组织与菜单，因为它们参与用户、角色和授权事务。
- `native/application/<service>/internal/bootstrap/`：服务私有组合根，装配配置、基础设施、领域服务、HTTP/gRPC 和 Worker。
- `native/application/<service>/internal/config/`：服务私有完整配置；共享 `internal/config` 只提供加载器和原子配置类型。
- `native/application/{system,resource}/internal/workers/`：服务私有后台任务，由所属服务管理生命周期并通过 Redis 防止多实例重复执行。
- `native/cmd/usermgr/`：管理员维护工具，不是 `application/` 部署单元。
- `native/api/<service>/v1/`：Proto 源文件。
- `native/internal/api/<service>/v1/`：生成的 gRPC 契约和薄适配。
- `native/internal/httpserver/`：共享 Echo 生命周期，不注册任何业务路由。
- `native/internal/transport/`：gRPC server、注册生命周期和动态 client pool。
- `native/internal/registry/`：Consul、etcd、in-process 注册发现与实例选择。
- `native/internal/openapi/`：Gateway 提供的统一 Swagger 生成文件。
- `native/internal/database/`：共享数据库连接与 GORM 插件，不负责执行迁移。
- `native/internal/`：多个进程共享、但通过 Go `internal` 规则禁止仓库外导入的技术能力；不得放领域业务实现。

架构决策、DDD 使用范围、组合根职责、调用链和横向扩展规则见 [`native/docs/architecture.md`](native/docs/architecture.md)。配置、OpenTelemetry 和 Proto 约定分别见 `native/docs/configuration.md`、`native/docs/opentelemetry.md` 和 `native/docs/protobuf.md`。

每个进程在自己的目录版本化 `conf.example.yaml` 和 `zaplogger.example.yaml`；开发者通过 `make init-config` 基于模板创建被 Git 忽略的 `*.dev.yaml` 和 `*.prod.yaml`。程序只按 `MS_K_APP_ENV=dev|prod` 读取对应运行配置，不直接读取 example 文件；部署环境变量可覆盖其中的地址和敏感值。
每个服务的 YAML 模板只声明自身实际依赖，不得为了复用配置结构加入未使用字段。

IAM、System、Resource 分别拥有 `application/<service>/internal/migrations/sql/`，启动时只执行自己的迁移，并使用独立的 `goose_<service>_version` 表。

`native` 不使用顶层 `pkg/` 存放普通共享代码。仅当某个包明确作为稳定 API 供当前 Go Module 之外的工程导入时，才考虑新增 `pkg/`；仓库内多应用共享代码应保留在 `internal/`。

权限模型长期约束：

- API 权限是后端安全边界，菜单只负责前端路由和按钮显隐，两者不得合并为一棵权限树。
- `s_menu.perms` 不参与后端鉴权；菜单通过 `m_menu_api_permission` 关联一个或多个 API 权限。
- 角色和用户 API 权限的 `source=0` 表示手工授权，`source=1` 表示菜单派生授权；保存或撤销任一来源不得覆盖另一来源。
- 路由必须显式声明 `resource` 和 `action`，不得根据权限名称或路径猜测 action。
- 当前 SQL 权限查询已满足需求，不引入 Casbin；出现不绑定用户的真实机器客户端后再设计 `client_credentials` 权限。

常用命令：

```bash
cd native
make verify
```

## 前端

`web/` 是 React 管理端。开发服务和配置见 [web/README.md](web/README.md)。

```bash
cd web
pnpm install --frozen-lockfile
pnpm dev
pnpm build
```

## 开发建议

- 做业务改动前，先确定 IAM、System 或 Resource 的所有权，再在对应的 `application/<service>/internal/` 中修改 controller/domain/model/request/response。组织与菜单归 IAM，字典、配置和日志归 System。
- 若改动会影响前端接口，优先确认是否破坏了 `native` 契约；不要让 `web` 为不同后端实现做特殊兼容。
- 新需求默认归入 IAM、System、Resource 或 Realtime；只有确认独立数据所有权和部署需求后，才新增 `application/<service>`。
- 后台任务归属于数据所有者服务；System 和 Resource 使用私有 Worker 与 Redis 抢占执行窗口，不新增 Scheduler 聚合进程。
- 不要手工修改 `native/internal/openapi/`，应通过 `make swagger` 重新生成。
- 不要在根 `native/internal/` 创建 IAM、System 或 Resource 的业务包，也不要创建聚合业务 HTTP 代码的 `application/api`。
- 每个 `native/application/<service>/main.go` 显式加载配置、初始化日志并构建自身依赖；不要增加 `app.Base` 一类只转发启动步骤的包装层。无测试复用需求时，启动流程直接写在 `main` 中，不额外封装 `run`。
