# Web 开发规范

## 1. 项目目标

管理端与 Native Gateway 的 HTTP 和 WebSocket 契约保持一致。

## 2. 接口契约

从 [OpenAPI](../../native/internal/openapi/swagger.yaml) 了解路径和参数。以 [领域服务](../../native/application) 内的 router、request、controller 和响应模型为准。发现偏差时修正注释并在 native 运行 `make swagger`。客户端调用统一放在 [src/api](../src/api)。
角色 API 权限分为手工和菜单派生两个来源。编辑时只提交手工选择。

## 3. 技术栈与目录约束

React 工程固定采用以下技术栈：

- React
- TypeScript
- Vite
- Appica UI
- React Router
- Zustand
- Axios

如无明确必要，不引入额外全局状态框架或表单引擎。

建议目录结构：

- `src/app`
- `src/router`
- `src/store`
- `src/api`
- `src/features`
- `src/components`
- `src/pages`
- `src/styles`
- `src/types`
- `docs`

约束：

- 每个目录职责单一，避免页面、请求、状态、公共组件互相混放。
- 公共组件放 `src/components`，业务私有组件优先放到对应 `features` 或 `pages` 下。
- 页面目录命名和功能模块命名尽量与现有后台保持对应，便于对照学习和迁移。

## 4. 页面迁移范围

React 版第一阶段即按“全量等价迁移”执行，不做核心页裁剪。

必须覆盖的功能范围：

- 登录
- 验证码
- 动态菜单路由
- 按钮权限
- 主题切换
- 仪表盘
- 用户管理
- 角色管理
- 菜单管理
- 组织管理
- 字典管理
- 配置管理
- 存储环境管理
- 文件管理
- 登录日志
- 操作日志
- `403`
- `404`
- `500`

实现要求：

- 尽量保持页面结构、查询项、表格列、操作按钮、弹窗流程一致。
- 不要求逐像素复刻 Vue 组件内部细节。
- 但不能丢失核心能力，尤其是：
  - 动态路由
  - 权限控制
  - 树表展开收起
  - Monaco 编辑器
  - 文件上传、预览、下载

## 5. 接口开发规范

### 5.1 API 模块拆分规则

每个后端模块对应一个前端 API 文件，命名尽量与后端一致，例如：

- `src/api/auth.ts`
- `src/api/user.ts`
- `src/api/role.ts`
- `src/api/menu.ts`
- `src/api/org.ts`
- `src/api/dict.ts`
- `src/api/config.ts`
- `src/api/storageenv.ts`
- `src/api/attachment.ts`
- `src/api/loginlog.ts`
- `src/api/operlog.ts`

### 5.2 请求实现规则

- URL 必须直接参考 路由定义。
- Method 必须直接参考 路由定义。
- Path 参数、Query 参数、Body 字段名必须直接参考 路由定义 与 `internal/request`。
- 不允许为了复用旧页面代码而篡改接口字段名。

### 5.3 统一响应处理规则

前端请求层统一处理以下内容：

- `CommonResp<T>`
- 分页结果展开
- 401 失效处理
- Token 刷新
- 常规错误提示

基础类型应固定定义为：

```ts
export interface CommonResp<T = unknown> {
  code: number;
  msg: string;
  data?: T;
}

export interface PageData<T = unknown> {
  records: T[];
  total: number;
  size: number;
  current: number;
  pages: number;
}

export interface AuthLoginData {
  accessToken: string;
  refreshToken: string;
  expiresIn: number;
  refreshExpiresIn: number;
  userInfo: {
    userId: number;
    username: string;
    nickname: string;
    phonenumber?: string;
    email?: string;
    avatar?: string;
    userType: number | string;
  };
}
```

### 5.4 返回值建模规则

- 页面实体类型优先按真实返回值建模。
- 不强行继承旧 Vue 工程里的历史命名。
- 如果某个返回值无法仅通过 路由定义 和 `internal/request` 理解，就继续参考后端 `controller` 返回代码。
- 如果仍不能准确判断，再参考现有 `web` 的返回值定义和页面用法。

实现原则：

- 请求类型尽量贴近后端契约。
- 页面展示类型可以做少量、明确、可追踪的转换。
- 禁止扩散“全局字段兼容魔法”。

## 6. 路由、权限与状态规范

### 6.1 路由

- 路由路径与现有后台保持一致。
- 登录页、错误页与业务页拆分清楚。
- 动态菜单路由仍然由菜单树转换生成。
- 刷新页面后要能恢复已加载的动态路由。

### 6.2 权限

- 按钮权限继续基于权限码控制。
- 路由权限与按钮权限都需要保留。
- 权限判断逻辑集中放在统一模块中，不允许散落在各页面重复实现。

### 6.3 状态

建议集中维护以下状态：

- `auth`
- `permission`
- `app`
- `theme`

约束：

- 登录态不能由页面局部状态自行维护。
- 权限数据不能在多个页面重复拉取和各自缓存。
- 主题与布局状态应统一管理，避免页面自行决定全局样式行为。

## 7. React 实现风格

这是学习工程，代码风格以“直白、稳定、可理解”为优先。

### 7.1 优先采用的实现方式

- 组件职责明确
- 数据流单向清晰
- 副作用集中到 hooks 或请求层
- 公共能力适度抽离

### 7.2 建议保留的通用封装

- `BasicTable`
- `BasicForm`
- `BasicModal`
- `PermissionGate`
- `AppLayout`

这些封装的目标是减少重复，而不是隐藏逻辑。

### 7.3 明确避免的实现方式

- 过度泛型化的工厂函数
- 层层包裹、难以追踪的数据流
- 为“高级感”引入过深 hooks 链
- 把简单页面抽象成难学的元编程模式

判断标准很简单：

- 如果一段代码不利于学习和排错，就不要为了“优雅”保留它。

## 8. 中文注释规范

本工程必须有良好的中文注释。

注释目标：

- 说明“为什么这样写”
- 说明“这里依赖哪个后端约束”
- 说明“这里有哪些副作用或边界条件”

### 8.1 必须重点写注释的位置

- 请求拦截器
- 401 刷新 Token 流程
- 动态路由生成
- 权限判断
- 分页适配
- 树结构转换
- Monaco 编辑器数据处理
- 文件预览与下载分支

### 8.2 不要写的注释

- 逐行翻译式注释
- “给变量赋值”这种无信息量注释
- 简单 JSX 结构说明
- 普通 CRUD 按钮点击这类显而易见的动作说明

注释原则：

- 注释应该帮助未来的你快速看懂代码。
- 注释不是为了增加字数，而是为了减少误解。

## 9. 明确不做的事项

以下内容不纳入当前 React 重写工程的默认范围：

- 不写前端单元测试
- 不为了兼容旧前端残留而扩散新的兼容层
- 不修改后端接口定义来迎合前端实现
- 不为了学习目的引入与项目无关的新框架
- 不做过度抽象、过度封装、过度元编程

## 10. 验收清单

React 工程至少完成以下手工验收后，才视为达到可交付状态：

### 10.1 认证与全局能力

- 登录成功
- 退出登录成功
- Token 过期后自动刷新
- 刷新失败后正确回到登录页
- 页面刷新后能恢复动态路由
- 按钮权限隐藏正确

### 10.2 业务页面主流程

每个业务页至少验证一次以下主流程中的核心路径：

- 列表加载
- 查询
- 新增
- 编辑
- 删除

### 10.3 必测复杂功能

- 菜单树展开与收起
- 组织树展开与收起
- 文件上传
- 文件预览
- 文件下载
- Monaco 编辑器显示与编辑

## 11. 实施原则总结

可以把这份规范归纳成三条开发原则：

1. 先看后端契约，再写前端代码。
2. 先保证清晰可学，再考虑抽象复用。
3. 先保证功能等价，再考虑局部优化。

只要实现过程中出现分歧，默认按这三条原则回到最稳妥的方案。
