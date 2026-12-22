# Web 管理端

前端使用 React、TypeScript 和 Vite，通过 [Native Gateway](../native/README.md) 访问业务服务。

## 本地开发

按 [项目说明](../README.md) 启动后端并初始化管理员。使用支持 Vite 7 的 Node.js 和 pnpm，在仓库根目录执行以下命令。

```bash
cd web
pnpm install --frozen-lockfile
pnpm dev
```

默认访问 http://localhost:3001 。[Vite 开发代理](vite.config.ts) 将 `/api-proxy` 转发至 `http://127.0.0.1:9009`，并移除该前缀。更改 Gateway 端口时同步调整代理目标。修改环境变量后重启开发服务。

## 构建与部署

执行 `pnpm build` 完成类型检查和构建，静态文件位于 `dist/`。通过 `pnpm preview` 预览。生产环境按 `VITE_API_BASE_URL` 配置反向代理，浏览器中可见的配置不得存放服务端密钥。

接口开发见 [开发规范](docs/react-dev-spec.md) 和 [Swagger](../native/internal/openapi/swagger.yaml)。
