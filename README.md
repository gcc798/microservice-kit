<p align="center">
  <img src="docs/images/microservice-kit.svg" width="408" alt="microservice-kit">
</p>

<p align="center">
  <strong>面向复杂业务系统的Go 微服务工程</strong>
</p>

<p align="center">
  <a href="native/go.mod"><img src="https://img.shields.io/badge/Go-1.27.4-087EA4?logo=go&amp;logoColor=white" alt="Go 1.27.4"></a>
  <a href="web/package.json"><img src="https://img.shields.io/badge/React-19-087EA4?logo=react&amp;logoColor=white" alt="React 19"></a>
  <a href="native/docker-compose.yml"><img src="https://img.shields.io/badge/Docker-Compose-2765ED?logo=docker&amp;logoColor=white" alt="Docker Compose"></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/License-Apache_2.0-0E897D" alt="Apache 2.0"></a>
</p>

<p align="center">
  <a href="#快速开始"><strong>快速开始</strong></a> ·
  <a href="native/internal/openapi/swagger.yaml">接口文档</a> ·
  <a href="native/docs/architecture.md">架构设计</a> ·
  <a href="#服务与源码">服务源码</a> ·
  <a href="web/README.md">前端开发</a>
</p>

## 核心能力

- **身份与权限**　管理用户、组织、角色和登录会话，分别控制菜单可见性、API 访问权限和用户数据范围。
- **系统管理**　维护数据字典和系统配置，查询登录记录与操作日志。
- **附件管理**　支持 S3 兼容存储，可将文件绑定到业务记录，自动清理过期的临时附件。
- **实时推送**　通过 WebSocket 向指定在线用户推送消息，支持跨实例转发。
- **服务治理**　网关统一接入 HTTP 和 WebSocket，支持服务发现、动态路由和 OpenTelemetry 链路追踪。

## 快速开始

准备好 Git、Make、OpenSSL 和 Docker Compose，即可启动五个 Go 服务及其依赖。

```bash
git clone https://github.com/gcc798/microservice-kit.git
cd microservice-kit/native
make init-config
export MS_K_JWT_SECRET="$(openssl rand -hex 32)"
docker compose up -d --build --wait
curl -fsS http://localhost:9009/health/live
```

看到 `{"status":"healthy"}` 表示网关已启动。打开 [Swagger UI](http://localhost:9009/swagger/index.html) 浏览接口，或在 [Consul](http://localhost:8501/ui/dc1/services) 查看各服务的注册状态。体验结束后，在同一终端运行 `docker compose down` 停止服务并保留数据卷。

<details>
<summary><strong>本地开发与首次登录</strong> · 启动 Go 进程、创建管理员、运行 React 管理端</summary>

以下步骤使用本机数据库。Compose 的 PostgreSQL 只在容器网络内开放，两种启动方式共用网关端口，请先停掉上面的 Compose 服务。

1. 准备 Go 1.27.4、Node.js、pnpm，以及 PostgreSQL 16、Redis 7、RustFS 和 Consul。在 PostgreSQL 中创建 `microservice_kit` 数据库。
2. 在 `native/` 下执行 `make init-config`，按[配置说明](native/docs/configuration.md)修改各服务的 `conf.dev.yaml`，替换 IAM 的 JWT 密钥。已有配置不会被覆盖。
3. 在 `native/` 下分别打开终端，每个终端运行一行。IAM、System 和 Resource 启动时自动执行数据库迁移。

```bash
MS_K_APP_ENV=dev go run ./application/iam
MS_K_APP_ENV=dev go run ./application/system
MS_K_APP_ENV=dev go run ./application/resource
MS_K_APP_ENV=dev go run ./application/realtime
MS_K_APP_ENV=dev go run ./application/gateway
```

首次启动没有默认管理员。等 IAM 完成迁移后，在 `native/` 下执行以下命令，输入至少 8 位密码后按回车，输入时不会回显。若数据库连接与模板不同，给 `usermgr` 传入 [`--database-dsn`](native/README.md#数据库迁移与初始管理员)。

```bash
read -rs MS_K_USERMGR_PASSWORD
export MS_K_USERMGR_PASSWORD
go run ./cmd/usermgr --operation=create --username=admin --nickname=管理员 --role=super_admin
unset MS_K_USERMGR_PASSWORD
```

从仓库根目录启动管理端，打开 [localhost:3001](http://localhost:3001)，使用 `admin` 和刚设置的密码登录。

```bash
cd web
pnpm install --frozen-lockfile
pnpm dev
```

</details>

## 服务与源码

[React 管理端](web/src) 通过同一个网关访问 HTTP 接口和 WebSocket。后端用 Go 标准库、Echo 和 gRPC 组合实现，每个服务都能独立部署。

| 服务 | 负责什么 | 从哪里读起 |
| --- | --- | --- |
| [Gateway](native/application/gateway) | 发现服务、校验凭证，按路由和实例标签转发请求 | [请求转发](native/application/gateway/internal/proxy/proxy.go) |
| [IAM](native/application/iam) | 登录与会话、组织、用户、角色、菜单和 API 授权 | [用户数据范围](native/application/iam/internal/domain/user_scope.go) |
| [System](native/application/system) | 管理数据字典和系统配置，记录登录和操作日志 | [系统配置](native/application/system/internal/domain/config.go) |
| [Resource](native/application/resource) | 管理附件元数据和 S3 兼容存储中的文件 | [附件生命周期](native/application/resource/internal/domain/attachment.go) |
| [Realtime](native/application/realtime) | 通过 WebSocket 向在线用户实时推送消息，支持多实例转发 | [实时推送](native/application/realtime/internal/relay/relay.go) |

**什么时候拆服务？** 先看哪些数据需要在同一笔事务里修改。比如改菜单时要同步更新角色的 API 权限，所以菜单和角色都归 IAM。只有业务有独立的数据边界和部署需求时，才新增服务。详见[架构设计](native/docs/architecture.md)。

## 开发指南

- **启动和部署**　[后端手册](native/README.md) · [配置项](native/docs/configuration.md) · [Kubernetes](native/k8s)
- **接口联调**　[前端手册](web/README.md) · [Swagger](native/internal/openapi/swagger.yaml) · [gRPC 与 Protobuf](native/docs/protobuf.md)
- **测试和排障**　[质量检查](native/README.md#质量检查) · [OpenTelemetry](native/docs/opentelemetry.md)

在仓库根目录分别验证后端和前端。

```bash
(cd native && make verify)
(cd web && pnpm install --frozen-lockfile && pnpm build)
```

本项目采用 [Apache License 2.0](LICENSE)。
