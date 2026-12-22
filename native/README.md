# microservice-kit native

`native` 是 microservice-kit 不依赖完整微服务框架的原生 Go 渐进式微服务实现。它只保留真实微服务部署形态，不提供单体入口。

## 本地启动

依赖 Go 1.26.5 和 PostgreSQL 16，IAM、System、Resource 和 Realtime 还需要 Redis 7。先从 Git 托管的模板创建本地配置，再选择运行环境：

```bash
cd native
make init-config
export MS_K_APP_ENV=dev
```

每个进程的配置位于自己的 `application/<service>/` 目录。修改对应服务的 `conf.dev.yaml` 后，分别启动微服务：

```bash
go run ./application/iam
```

网关负责统一 HTTP/WS 接入，IAM/System/Resource/Realtime 各自提供 HTTP 与 gRPC；领域定时任务和常驻后台协程由所属服务管理。

生产环境使用 `gateway + iam + system + resource + realtime` 五类进程拓扑，所有领域服务均可水平扩容。

本地启动微服务时先启动 PostgreSQL、Redis、RustFS 与 Consul，然后分别运行以下进程。默认 HTTP 端口为 gateway `9009`、iam `9010`、system `9011`、resource `9012`、realtime `9013`，gRPC 端口依次为 `9110`、`9111`、`9112`、`9113`。

```bash
go run ./application/iam
go run ./application/system
go run ./application/resource
go run ./application/realtime
go run ./application/gateway
```

服务间契约在 `api/<domain>/v1/*.proto`；修改后运行 `make proto`，`make verify` 会检查生成文件是否最新。默认注册中心为 Consul `http://127.0.0.1:8500`。注册中心支持 `consul`、`etcd` 和 `nacos`：etcd 使用 `MS_K_REGISTRY_PREFIX` 作为注册 key 前缀；Nacos 地址形如 `http://127.0.0.1:8848/nacos`。配置细节见 [`docs/configuration.md`](docs/configuration.md)，Proto 约定见 [`docs/protobuf.md`](docs/protobuf.md)。

IAM、System、Resource、Realtime 会把实际注册的业务 HTTP method/path 随实例写入注册中心。Gateway 启动时加载路由并每 5 秒刷新；RESTful 参数路由按 Echo 的 `:param`/`*` 语义匹配，新增或删除接口无需再修改 Gateway。`/health/*` 与 `/metrics` 不作为前端路由发布；Prometheus 应通过 Consul、Kubernetes 等服务发现直接抓取每个实例的 `/metrics`。

`MS_K_APP_ENV` 必须显式设置为 `dev` 或 `prod`，用于在具体服务目录中选择 `conf.dev.yaml` 或 `conf.prod.yaml`。程序不会读取 `*.example.yaml`。除服务实例标识和通告地址外，配置没有代码默认值；每个服务使用的键必须在 YAML 或对应的 `MS_K_*` 环境变量中显式出现，环境变量优先于 YAML。

各服务支持的环境变量、对应 YAML 键和约束见 [`docs/configuration.md`](docs/configuration.md)。日志配置只从 `zaplogger.<env>.yaml` 读取，不支持字段级环境变量覆盖。

Git 只管理每个服务的 `conf.example.yaml` 和 `zaplogger.example.yaml`。`make init-config` 会在文件不存在时把模板分别复制为 `*.dev.yaml` 和 `*.prod.yaml`，不会覆盖已有配置；这些实际运行配置已被 Git 忽略。模板只声明该进程实际使用的配置段，例如 Gateway 只配置接入与注册中心，Resource 配置数据库、Redis 和对象存储。创建后应按环境修改地址和凭据；生产敏感值也可以通过对应的 `MS_K_*` 环境变量注入。

Gateway、IAM、System、Resource、Realtime 的 `service.id` 是注册中心中的实例唯一标识；留空时程序按“服务名 + 主机名”自动生成，只有需要固定实例 ID 时才填写。`service.advertiseHost` 是写入注册中心、供其他进程访问该实例的地址；留空或省略时程序自动选择启用的非回环 IPv4 地址，也可通过 `MS_K_SERVICE_ADVERTISE_HOST` 显式覆盖。它不是监听地址，HTTP/gRPC 仍由 `server.port` 和 `grpc.port` 监听。

生产环境默认关闭 CORS，前后端通过 Nginx 同源代理；开发环境可在 `conf.dev.yaml` 中开启。

验证码、微信、短信和邮件属于运行期模块配置，不在 YAML 或环境变量中定义。它们持久化在 `s_config`；IAM 的运行期模块通过 Redis 共享读取，缓存缺失时在分布式锁内从数据库加载并回填。每个配置编码只保留一条最新记录，不使用配置版本号和 Redis Pub/Sub。

## 数据库迁移与初始管理员

IAM、System、Resource 启动时分别执行自己嵌入二进制的 Goose 迁移，SQL 位于 `application/<service>/internal/migrations/sql/`，版本表分别为 `goose_iam_version`、`goose_system_version`、`goose_resource_version`。数据库结构不使用 GORM AutoMigrate。

IAM 迁移会创建逻辑客户端 `web-admin`、内置角色、后台基础菜单及其 API 权限映射。普通用户角色默认有业务页面只读权限，用户数据限制为本人；超级管理员通过角色标识读取全部菜单和 API 权限。

迁移不会写入默认管理员或默认密码。创建首个管理员并绑定 `super_admin` 角色：

```bash
export MS_K_USERMGR_PASSWORD='replace-with-a-strong-password'
go run ./cmd/usermgr --operation=create --username=admin --nickname=管理员 --role=super_admin
```

重置密码：

```bash
export MS_K_USERMGR_PASSWORD='replace-with-a-new-strong-password'
go run ./cmd/usermgr --operation=reset --username=admin
```

密码不支持命令行参数，工具也不会回显密码。
工具不读取 IAM 或其他服务配置；数据库默认连接本机 `microservice_kit`，需要覆盖时传入 `--database-dsn`。

## 认证

登录接口为 `POST /login`，客户端 ID 为 `web-admin`，支持 `password`、`email`、`sms`、`wechat`。微信登录只接收小程序 `wxCode`，服务端通过微信接口换取 OpenID/UnionID，不接收客户端提交的 OpenID。

Access Token 与 Refresh Token 都关联服务端 Redis 会话；刷新令牌单次使用并在刷新后轮换，登出会立即撤销当前会话。禁用账号、重置密码或主动改密会让所有设备上的旧凭证失效。登录与数据范围规则见 [架构说明](docs/architecture.md#身份与用户数据范围)。

Resource 的运行配置需要声明 `workers.expiredAttachmentCleanup.temporaryTTLHours`，示例值为 24。已有运行配置请核对 [Resource 模板](application/resource/conf.example.yaml)。清理任务负责回收未绑定文件和重试删除失败的对象。

HTTP、gRPC、PostgreSQL 和 Redis 已接入 OpenTelemetry Trace。未配置 OTLP 地址时只生成用于 JSON 日志关联的 `trace_id`、`span_id`，不要求部署 Collector；接入方式和业务 Span 示例见 [`docs/opentelemetry.md`](docs/opentelemetry.md)。

## 质量检查

```bash
make verify # 单元测试、go vet、竞态检查、Proto 和 Swagger 一致性
make ci     # verify + Docker build
```

`make build` 构建 gateway、iam、system、resource 和 realtime 五个进程。

配置 `MS_K_TEST_POSTGRES_DSN` 指向独立的空测试库后，`make verify` 还会执行真实迁移、角色授权、用户数据范围、会话撤销和附件回收测试。迁移会持久化表结构和初始化数据，禁止指向业务库。

涉及通用工具、配置、认证基础设施和中间件的改动必须补充单元测试。controller 与 `application/<service>/internal/domain` 中的具体业务逻辑不强制单测，可按风险补充集成或契约测试。

## Docker

```bash
make init-config
export MS_K_JWT_SECRET='replace-with-at-least-32-random-characters'
docker compose up -d --build
```

所有进程使用根目录唯一的 `Dockerfile`，通过 `TARGET=gateway|iam|system|resource|realtime` 选择构建入口。

Compose 默认启动 Consul、gateway、iam、system、resource、realtime、PostgreSQL、Redis 和 RustFS，即完整微服务形态。Consul UI/API 映射到宿主机 `8501`，所有前端 HTTP/WS 请求统一进入 gateway 的 `9009`。

启动固定的本地扩容拓扑（Gateway 1、IAM 3、System 5、Resource 1、Realtime 2）：

```bash
export MS_K_JWT_SECRET='replace-with-at-least-32-random-characters'
./scripts/microservices.sh start
./scripts/microservices.sh stop     # 停止但保留容器和数据
./scripts/microservices.sh destroy  # 删除容器、网络和数据卷
```

Consul 服务列表访问 `http://localhost:8501/ui/dc1/services`。容器入口会在未显式设置 `MS_K_SERVICE_ADVERTISE_HOST` 时注入当前容器 IP，使每个扩容副本注册自己的真实 HTTP/gRPC 地址；非容器运行也会由程序自动探测。PostgreSQL、Redis 和 RustFS 只在 Compose 网络内提供给服务使用，不占用宿主机端口。

PostgreSQL、Redis 和 RustFS 带有本地默认值；需要覆盖时使用 `MS_K_POSTGRES_PASSWORD`、`MS_K_REDIS_PASSWORD` 和 `MS_K_RUSTFS_*`。RustFS 提供 S3 兼容对象存储；resource 启动时会检查并按需创建 `microservice-kit` Bucket。

Kubernetes 清单位于 `k8s/`，包含上述五类服务进程、持久化单节点 Consul、ClusterIP、Ingress 和 gateway HPA。部署前需替换镜像名并基于 `k8s/secret.yaml.example` 创建 Secret；PostgreSQL、Redis 和 RustFS 服务地址按现有 ConfigMap 接入。

当前 WebSocket Hub 已迁移到 Realtime 进程。Realtime 实例通过 Redis Pub/Sub 广播消息，IAM 不再持有长连接，可以独立水平扩容。

## 代码边界

架构原则、轻量 DDD 使用程度、组合根职责和服务调用路径见 [`docs/architecture.md`](docs/architecture.md)。

```text
application/gateway    HTTP/WS 反向代理、鉴权和服务发现入口
application/{iam,system,resource,realtime}  独立领域服务入口及各自 internal 业务代码
application/<service>/internal/bootstrap  服务私有组合根和生命周期装配
application/<service>/internal/config     服务私有完整配置
cmd/usermgr            一次性管理工具
api                    Proto 源文件
internal/api           gRPC 契约生成代码与薄适配
internal/httpserver    共享 HTTP 生命周期，不包含业务路由
internal/registry      in-process、Consul、etcd、Nacos 注册发现
internal/transport     gRPC server 与动态 client 连接池
internal               多个进程共享、但禁止仓库外导入的技术能力；不放领域业务代码
```

项目不使用顶层 `pkg`。当前共享代码并不是提供给其他 Go Module 使用的公共 SDK，因此使用 Go 编译器强制约束的 `internal` 更准确；只有未来出现明确、稳定且需要被仓库外工程导入的 API 时，才新增 `pkg`。
