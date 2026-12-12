# 社区论坛

基于 Go 与 Vue 3 的社区论坛系统。覆盖内容发布、社交关系、实时消息、在线对战与资料共享五类能力，附带完整的测试、可观测性与容器化部署方案。

A community forum system built with Go and Vue 3, covering content publishing, social features, real-time messaging, online games and file sharing.

## 功能

| 模块 | 能力 |
|---|---|
| 账号 | 注册（可选普通用户 / 管理员，管理员需注册口令）、登录、访问令牌与刷新令牌、资料编辑、头像上传、公开主页 |
| 内容 | 文章发布与编辑、分页列表、关键词搜索、标签筛选、作者筛选、引用资料板块、作者删除 |
| 资料 | 板块创建、PDF 与 Office 文档上传、板块内搜索与跨板块搜索、图片与 PDF 在线预览、下载计数、按人配额 |
| 互动 | 点赞、评论、两层回复、关注与粉丝、浏览数去重统计 |
| 发现 | 热榜（点赞与浏览加权）、标签云、全文搜索 |
| 消息 | 一对一会话、游标分页、幂等发送、站内通知分类与已读、WebSocket 实时推送 |
| 治理 | 站内公告（管理员撰写与发布，进站自动弹出、顶栏可再打开）、内容举报、管理员处置（驳回、下架、封禁）、标签改名与合并、抢楼活动 |
| 对战 | 2D 台球实时对局（邀请、机器人、观战、回放、再约）、斗地主（2 至 4 人、房主调整人数、观战） |
| 运维 | 健康检查、Prometheus 指标、结构化日志、接口限流、容器编排 |

## 技术栈

| 层次 | 选型 |
|---|---|
| 语言与框架 | Go 1.26、Gin 1.12、GORM |
| 存储 | MySQL 8.0、Redis 7（缓存、计数、限流、消息流、会话态） |
| 配置与鉴权 | Viper、bcrypt、JWT |
| 可观测性 | log/slog、prometheus/client_golang |
| 接口文档 | swaggo、gin-swagger |
| 前端 | Vue 3.5、TypeScript 5.6、Vite 5、Pinia 2、Vue Router 4、Element Plus 2.8 |
| 前端测试 | Vitest 2、@vue/test-utils、jsdom |
| 交付 | Docker Compose、Nginx、GitHub Actions |

具体版本以 `go.mod` 与 `web/package.json` 为准。

## 系统架构

后端按 handler、service、repository 三层组织，跨模块的公共能力沉淀在 `internal/` 下的独立包中。

| 机制 | 实现方式 |
|---|---|
| 请求链路 | Gin 路由 → 中间件（JWT、限流、访问日志、CORS、Recovery）→ handler → service → MySQL 或 Redis |
| 缓存 | Cache Aside 读写策略，TTL 加随机抖动，空值缓存，singleflight 合并回源，Redis 故障时降级直查数据库 |
| 领域事件 | 业务事务内写 outbox 表，relay 搬运至 Redis Stream，消费者落库或推送，消费失败可重投 |
| 实时推送 | WebSocket Hub 统一管理连接，支持心跳、慢客户端剔除与在线数统计 |
| 资料存储 | 文件按内容哈希命名、临时文件加 rename 原子落盘；下载先经鉴权接口，生产用 `X-Accel-Redirect` 交给 Nginx 发字节 |
| 对战 | 台球在客户端计算球体物理并随出杆上行，服务端校验规则后广播同一份帧；斗地主的发牌、叫分、牌型判定与结算全部在服务端完成 |

## 目录结构

```text
cmd/
  server/          服务入口
  migrate/         独立迁移命令
  reconcile/       缓存与榜单对账
  loadtest/        压测客户端
internal/
  article/         文章、标签、缓存
  comment/         评论与回复
  like/ hot/       点赞与热榜
  follow/ message/ 关注关系、私信
  notification/    站内通知与事件消费
  event/ realtime/ ws/  outbox、Redis Stream、WebSocket
  pool/            台球对局
  ddz/             斗地主（engine 子包含发牌、叫分、牌型与 AI）
  gamekit/         两个游戏的公共连接与房间能力
  upload/ report/ ban/ 头像、举报、封禁
  resource/        资料板块与文件（白名单、配额、去重、鉴权下载）
  middleware/      鉴权、限流、日志
  metrics/ router/ 指标与路由装配
  testutil/        测试夹具
config/            YAML 配置模板
deploy/            部署样例：Nginx、Prometheus 规则、容器镜像
docs/              设计文档与学习笔记
pool-sim/          台球物理模拟服务
web/               前端工程
```

## 快速开始

### 环境要求

| 依赖 | 版本 |
|---|---|
| Go | 1.26 或更高 |
| MySQL | 8.0 |
| Redis | 7 |
| Node.js | 18 或更高（仅前端） |

### 后端

```bash
cp config/config.example.yaml config/config.yaml
# 修改 config.yaml 中的 MySQL、Redis 连接信息与 jwt.secret
go mod download
go run ./cmd/server
```

服务默认监听 `8080`。启动时会校验配置、连接 MySQL 并执行自动迁移，依赖不可用时进程直接退出。

### 前端

```bash
cd web
npm install
npm run dev
```

开发服务默认监听 `5173`，通过 Vite 代理访问 `8080`。构建静态产物使用 `npm run build`，输出到 `web/dist`。

### 测试

后端测试分为两类，通过环境变量 `TEST_MYSQL_DSN` 控制。

| 类型 | 依赖 | 命令 |
|---|---|---|
| 单元测试 | 无 | `go test ./...` |
| 集成测试 | MySQL | 设置 `TEST_MYSQL_DSN` 后执行同一条命令 |

```bash
export TEST_MYSQL_DSN="root:密码@tcp(127.0.0.1:3306)/forum_test?parseTime=true&loc=Local&charset=utf8mb4"
go test -p 1 -count=1 ./...
```

`-p 1` 用于串行执行各包。所有用例共用同一个测试库并在开始时清空全部表，并行执行会互相干扰。

前端测试运行在 jsdom 中，不依赖后端。

```bash
cd web
npm test
```

### 代码检查

```bash
make lint          # gofmt 与 golangci-lint
cd web && npm run lint && npm run type-check
```

## 配置

`config/config.yaml` 不入库，仓库只跟踪 `config/config.example.yaml`、`config/config.production.yaml` 与 `config/config.docker.yaml` 三个模板，均不含真实凭据。

| 配置段 | 关键项 |
|---|---|
| `server` | 监听端口、信任代理 |
| `mysql` | 连接信息、自动迁移开关、慢查询阈值 |
| `redis` | 地址、密码、库号 |
| `jwt` | 密钥、访问令牌与刷新令牌有效期 |
| `rate_limit` | 令牌桶容量与补充速率 |
| `ws` | 允许的 Origin |
| `log` | 级别、格式、落盘与轮转 |
| `metrics` | 开关与访问令牌 |
| `admin` | 管理员用户 id 白名单、管理员注册口令（留空即关闭管理员注册） |
| `llm` | 标签建议功能的模型地址与密钥 |
| `upload` | 目录、体积上限、缩放尺寸、质量 |
| `resource` | 资料目录、单文件上限、每人配额、Nginx 加速前缀 |

密码与密钥支持环境变量注入，包括 `MYSQL_PASSWORD`、`REDIS_PASSWORD`、`JWT_SECRET`、`LLM_API_KEY`、`METRICS_TOKEN`。

安全默认值：`admin.user_ids` 为空、库内也没有 `role = 'admin'` 的账号时，没有任何账号拥有管理权限，管理接口全部不可用；`admin.register_token` 留空即关闭「用口令注册管理员」这条通道，配了就必须不少于 16 个字符（启动期校验，短口令直接拒绝启动）。口令本身不落库、不进日志，比对用常量时间比较。

## 接口概览

| 分组 | 路径 | 鉴权 |
|---|---|---|
| 账号 | `/api/register`（可选 `role` 与 `admin_token`）、`/api/login`、`/api/auth/refresh`、`/api/auth/logout` | 公开 |
| 文章 | `/api/articles`、`/api/articles/:id`、`/api/articles/hot`、`/api/tags` | 公开读 |
| 社交 | `/api/users/:id`、`/api/users/:id/followers`、`/api/users/:id/following` | 公开读 |
| 互动 | `POST /api/articles`、`PUT /api/articles/:id`、`POST /api/articles/:id/comments`、`PUT /api/articles/:id/like`、`PUT /api/users/:id/follow` | 登录 |
| 消息 | `/api/conversations`、`/api/notifications` | 登录 |
| 上传 | `POST /api/uploads/avatar` | 登录 |
| 资料 | `/api/boards`、`/api/boards/:id`、`/api/boards/:id/resources`、`/api/resources`（跨板块搜标题）、`/api/resources/:id`、`/api/resources/:id/file` | 公开读 |
| 资料写 | `POST /api/boards`、`POST /api/boards/:id/resources`、`DELETE /api/resources/:id`（仅上传者本人与管理员） | 登录 |
| 公告 | `/api/announcement` | 公开 |
| 公告写 | `/api/admin/announcement`、`GET /api/admin/announcement`（含未发布草稿） | 管理员 |
| 管理 | `/api/admin/reports`、`/api/admin/tags` | 管理员 |
| 台球 | `/api/pool/rooms`、`/api/pool/invites`、`/api/pool/matches/:id/replay` | 登录 |
| 斗地主 | `/api/ddz/tables`、`/api/ddz/my-table`、`/api/ddz/invites` | 登录 |
| WebSocket | `/api/ws/notifications`、`/api/ws/game`、`/api/ws/ddz` | Token 参数 |

完整的接口定义与请求示例见启动后的 Swagger 页面 `/swagger/index.html`，或 `docs/04b` 章。

## 部署

### 容器

```bash
cp .env.example .env          # 填写数据库密码、Redis 密码、JWT_SECRET
docker compose build
docker compose run --rm migrate
docker compose up -d
```

启动后访问 `http://127.0.0.1:8088`。Compose 编排五个部分：MySQL、Redis、迁移任务、后端 API、Nginx 前端。迁移作为一次性任务独立执行，避免多副本同时建表。

### 裸机

```bash
cd web && npm run build
make build-release
GIN_MODE=release ./bin/forum-server-linux
```

Nginx 负责托管 `web/dist` 并将 `/api` 反向代理到后端，配置样例见 `deploy/nginx.conf.example`。生产环境建议关闭自动迁移，改用 `forum-migrate` 显式建表。

头像与资料落在两处不同的目录：`uploads/` 由 Nginx 整目录公开，`storage/` 只经 `/api/resources/:id/file` 鉴权后发出。两者都是运行时数据，容器部署时都要挂到宿主机（见 `deploy/prod/docker-compose.prod.yml`），否则重建镜像会把用户文件一起清掉。

### 发版

镜像标签由构建时间与提交短哈希组成。工作区存在未提交改动时打包脚本会拒绝执行，保证线上镜像可以追溯回源码。完整流程与回退步骤见 `docs/10`。

## 可观测性

| 能力 | 入口 | 说明 |
|---|---|---|
| 存活检查 | `/healthz` | 进程可响应即返回 200，不检查依赖 |
| 就绪检查 | `/readyz` | 探测 MySQL 与 Redis，任一不可用返回 503 |
| 指标 | `/metrics` | 请求量、耗时直方图、缓存事件、SQL 慢查询、在线连接数 |
| 日志 | 标准输出或文件 | JSON 结构，自动携带 `request_id`，按状态码分级 |
| 告警 | `deploy/alerts.yml` | 可用性、错误率、延迟、缓存命中率、容量共 13 条规则 |

指标端点默认只允许本机或内网抓取，跨网段采集需要配置 `metrics.token`。

## 文档

| 文档 | 内容 |
|---|---|
| `docs/00` | 项目总图、验收标准与讲解模板 |
| `docs/01` | 项目边界与技术栈 |
| `docs/02` 至 `docs/05` | 分阶段实现教程，覆盖鉴权、文章评论、缓存、点赞热榜、测试 |
| `docs/03a` | Redis 缓存工程化：雪崩、穿透、击穿与降级 |
| `docs/04a` 至 `docs/04e` | 异步通知、Swagger、WebSocket、敏感词、全文搜索 |
| `docs/10` | 部署上线流程 |
| `docs/11` | 日常运维速查 |
| `docs/12` | 台球实时对战设计 |
| `docs/13` | 斗地主设计 |
| `docs/14` | 各模块实现细节与设计决策 |
| `docs/15` | 压测手册：工具、限流约束、三条路线与结果判读 |

## 开发约定

- 提交信息遵循 `type(scope): 摘要` 格式，正文说明动机与影响。
- 功能改动需要配套测试，新增表要同步更新 `internal/testutil` 中的清表清单。
- Go 代码提交前执行 `gofmt -w` 与 `go vet ./...`，静态检查规则见 `.golangci.yml`。
- 持续集成包含四项检查：格式与静态检查、Swagger 产物一致性、带竞态检测的测试与覆盖率门槛、前端类型检查与单测。覆盖率门槛为 45%。

## 许可

本仓库未声明开源许可证，默认保留所有权利。
