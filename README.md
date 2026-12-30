<div align="center">

<img src="docs/favicon.png" alt="Starfolio logo" width="120" height="120">

<h1>Starfolio · 星集</h1>

<p><b>把散落在 GitHub 里的 Star，收进一座属于你自己的星图。</b></p>

<a href="https://starfolio.yantongxue.work/"><img src="https://img.shields.io/badge/%E5%9C%A8%E7%BA%BF%E4%BD%93%E9%AA%8C-starfolio.yantongxue.work-6f5cf0?style=for-the-badge&logo=rocket&logoColor=white" alt="在线体验"></a>
<a href="https://mp.weixin.qq.com/s/eC5DK7oyix7QU3qNGMjv1w"><img src="https://img.shields.io/badge/%E5%85%AC%E4%BC%97%E5%8F%B7%E9%95%BF%E6%96%87-Star%20%E6%94%92%E4%BA%86%E4%B8%80%E5%A0%86%E6%80%8E%E4%B9%88%E5%8A%9E-07C160?style=for-the-badge&logo=wechat&logoColor=white" alt="公众号长文"></a>
<a href="https://mp.weixin.qq.com/s/UFaiwHpVg0gyTovUtSwe4Q"><img src="https://img.shields.io/badge/%E5%85%AC%E4%BC%97%E5%8F%B7%E6%96%87%E7%AB%A0-%E5%B9%B4%E5%BA%A6%E6%8A%A5%E5%91%8A-07C160?style=for-the-badge&logo=wechat&logoColor=white" alt="年度报告文章"></a>

<br>

<a href="https://go.dev/"><img src="https://img.shields.io/badge/Go-1.23-00ADD8?logo=go&logoColor=white" alt="Go"></a>
<a href="https://vuejs.org/"><img src="https://img.shields.io/badge/Vue-3-42B883?logo=vue.js&logoColor=white" alt="Vue 3"></a>
<a href="https://sqlite.org/"><img src="https://img.shields.io/badge/SQLite-%E7%BA%AF%20Go%20%E9%A9%B1%E5%8A%A8-003B57?logo=sqlite&logoColor=white" alt="SQLite"></a>
<a href="docs/DEPLOYMENT.md"><img src="https://img.shields.io/badge/Docker-Ready-2496ED?logo=docker&logoColor=white" alt="Docker"></a>
<a href="LICENSE"><img src="https://img.shields.io/badge/License-MIT-yellow" alt="MIT License"></a>

</div>

一个自托管的 GitHub Stars 管理工具：配置好 OAuth App 后登录，一键拉取账号下的**全部** Star 仓库，之后可以分类、搜索、备注、删除。默认使用 SQLite，一个二进制 + 一个前端目录就能跑起来。

> 🚀 **不想自己部署？** 直接访问 **[starfolio.yantongxue.work](https://starfolio.yantongxue.work/)**，用 GitHub 账号登录即可开始整理你的星集。

**名字由来**：Star（GitHub Star）+ Portfolio（收藏集）→ *Starfolio*，中文名「星集」。前身项目叫 `easy-github`，重构后改成一个真正的产品名。

---

## 目录

- [在线体验](#在线体验)
- [功能特性](#功能特性)
- [技术栈](#技术栈)
- [快速开始（自托管）](#快速开始自托管)
- [配置项](#配置项)
- [数据库](#数据库)
- [常用命令](#常用命令)
- [日志](#日志)
- [项目结构](#项目结构)
- [文档](#文档)
- [安全说明](#安全说明)
- [FAQ](#faq)
- [关注公众号](#关注公众号)
  - [相关文章](#相关文章)
- [License](#license)

## 在线体验

<div align="center">

<h3>👉 <a href="https://starfolio.yantongxue.work/">starfolio.yantongxue.work</a> 👈</h3>

<p>用 GitHub 账号登录 → 授权 → 点「同步 Stars」，几秒后你的全部 Star 就都在这里了。</p>

</div>

无需安装任何东西，也不用填 API Key；想跑在自己的服务器上（数据完全私有），看下面的「快速开始」。

## 功能特性

- **GitHub OAuth 登录**：标准授权码流程，带 `state` 防 CSRF；服务端会话 + 加密存储 token
- **Trending 星榜**：点工具栏「Trending 星榜」，看今日 / 本周 / 本月 Star 增长最多的十个仓库，可一键 Star 或跳转 GitHub；**鼠标悬浮某一行也会弹出 AI 简介**（按仓库全名缓存，全站共享一份）
- **全量同步 Stars**：用官方 `go-github` SDK 自动翻页拉取全部 Star，幂等 upsert，不丢用户数据
- **自动同步**：顶栏开关 + 间隔选择（默认 1 分钟，可选 5/15/30 分钟、1/6 小时或自定义），由服务端定时执行，**关掉浏览器也继续跑**
- **智能分类**：自定义标签（颜色 + 名称），标签与仓库是多对多关系，一个仓库可挂多个标签
- **多维检索**：关键词（仓库名 / 描述 / 备注）、语言、标签、Star 状态筛选，4 种排序
- **侧栏可折叠**：四个筛选区块都能点标题折叠，桌面端与手机端一致；折叠状态记在本地，刷新后保持。折叠后标题行会显示当前生效的筛选值（如 `DevOps / 基础设施`、`C`），不会出现「列表变窄了但看不出为什么」
- **个人备注**：给任意仓库写备注，备注也能被搜索到
- **AI 仓库简介**：鼠标悬浮卡片时，展示 DeepSeek 阅读 README 后生成的短简介（首次生成后落库缓存，仓库卡片与星榜共用同一份）
- **AI 分类（按需）**：固定 11 个类别，点击「AI 分类」才执行；可重复点击分批完成，不会在同步时偷偷调用模型
- **删除记录**：本地移除仓库，不影响 GitHub 上的真实 Star
- **一键清理已取消 Star**：侧栏在「已取消 Star」筛选下显示数量与「清理这 N 个」按钮，二次确认后批量删除这些本地记录（标签关联一并移除），GitHub 上不会有任何变化
- **导出 / 导入星单**：把全部收藏导出成一个 `.starfolio.json`（含标签、备注、分类，可选是否带备注），发给朋友后对方导入即可看到你的星单。导入**先预览差异**再落库，只新增不覆盖；导入的仓库带独立来源标记，**不会被下一次同步误标为「已取消 Star」**，在 GitHub 上真 Star 了同一个仓库后会自动转为正式收藏并保留标签。侧栏「03 · 来源」可按来源筛选，也可按批次查看或**整批撤销**
- **Star 状态**：同步时发现已取消 Star 的仓库会被标记，而不是粗暴删除
- **多用户隔离**：每个账号只看得到自己的仓库和标签
- **3D 星图**：工具栏开关（默认关闭），开启后首页切换为一整片可拖拽旋转的 3D 星云网络 —— **Star 数决定节点大小、AI 分类决定节点颜色**（未分类为灰色），悬浮出卡片、点击进 GitHub，与列表共用同一套筛选；纯 Canvas 手写透视投影，零 3D 依赖
- **年度星图（可开关）**：按自然年（东八区边界）统计当年收藏，生成 **1080×1920（9:16）竖版卡片**，含活跃天数、最长连续、语言与兴趣分布、12 个月节奏、年度之最，右下角附带**可扫码的站点二维码**，下载即分享。该功能默认关闭，需在 `.env` 显式打开（见[配置项](#配置项)）
- **科技感界面**：Vue 3 单页应用，深色星图风格，响应式布局

## 技术栈

| 层 | 选择 | 说明 |
| --- | --- | --- |
| 后端 | Go 1.23，标准库 `net/http` ServeMux | 无 Web 框架，Go 1.22+ 原生支持 `GET /path/{id}` |
| 数据库 | GORM + SQLite（纯 Go 驱动，无 CGO）/ MySQL | 默认 SQLite，切换只改一个环境变量 |
| GitHub | `go-github/v61` + `golang.org/x/oauth2` | OAuth 与 API 全部走 SDK |
| 配置 | `.env` + 环境变量 | 环境变量优先，无硬编码密钥 |
| 前端 | Vue 3 + Vite | 组件化，无 UI 框架依赖 |
| 部署 | 多阶段 Dockerfile / Docker Compose | 运行时镜像只有二进制 + 静态文件 |

## 快速开始（自托管）

### 1. 创建 GitHub OAuth App

打开 <https://github.com/settings/developers> → **New OAuth App**，填写：

| 字段 | 值 |
| --- | --- |
| Application name | `Starfolio` |
| Homepage URL | `http://localhost:8080` |
| Authorization callback URL | `http://localhost:8080/api/auth/callback` |

创建后拿到 **Client ID** 和 **Client Secret**。

> 部署到公网时，把上面两个 URL 换成你的真实域名，且回调地址必须与 `GITHUB_REDIRECT_URL` 完全一致。

### 2. 配置 `.env`

```bash
cp .env.example .env
```

编辑 `.env`，至少填入：

```dotenv
GITHUB_CLIENT_ID=你的_client_id
GITHUB_CLIENT_SECRET=你的_client_secret
SESSION_SECRET=$(openssl rand -hex 32)
# 可选：启用 AI 简介与 AI 分类
DEEPSEEK_API_KEY=sk-你的_deepseek_key
```

其余项保持默认即可（默认 `PORT=8080`、`DB_DRIVER=sqlite`、`DB_DSN=data/starfolio.db`）。不填 `DEEPSEEK_API_KEY` 时 AI 接口返回 `503`，其他功能不受影响。

### 3. 构建并启动

```bash
make build          # 构建前端 + 后端二进制
./bin/starfolio     # 启动，浏览器打开 http://localhost:8080
```

或者不编译、直接跑：

```bash
make run            # 会自动检查 .env；前端需先 make web
```

首次打开会看到登录页。点击「使用 GitHub 登录」→ 授权 → 回到首页 → 点「同步 Stars」。

> 前端还没构建时，后端会显示一个提示页而不是空白 404；执行 `make web` 即可。

### 前端开发模式

两个终端分别启动：

```bash
make dev-backend    # Go 服务 :8080
make dev-frontend   # Vite :5173，/api 自动代理到 :8080
```

开发时访问 `http://localhost:5173`。生产环境由 Go 服务在**同一个端口**同时提供 API 和前端静态文件，不需要 Nginx 做前后端转发。

## 配置项

| 变量 | 默认值 | 说明 |
| --- | --- | --- |
| `PORT` | `8080` | 监听端口 |
| `LOG_LEVEL` | `info` | `debug` / `info` / `warn` / `error` |
| `LOG_DIR` | `logs` | 日志根目录，按天自动建子目录 |
| `LOG_ROTATE` | `hour` | `hour` 每小时一个文件，`day` 每天一个文件 |
| `STATIC_DIR` | `web/dist` | 前端构建产物目录 |
| `DB_DRIVER` | `sqlite` | `sqlite` 或 `mysql` |
| `DB_DSN` | `data/starfolio.db` | SQLite 文件路径，或 MySQL DSN |
| `SESSION_SECRET` | 空 | **生产必填**，加密 token / 会话密钥；留空则每次重启需重新登录 |
| `COOKIE_SECURE` | 按回调 URL 自动判断 | HTTPS 部署设为 `true` |
| `GITHUB_CLIENT_ID` | 空 | OAuth App Client ID |
| `GITHUB_CLIENT_SECRET` | 空 | OAuth App Client Secret |
| `GITHUB_REDIRECT_URL` | `http://localhost:8080/api/auth/callback` | 必须与 OAuth App 回调地址完全一致 |
| `GITHUB_SCOPES` | `read:user public_repo` | 授权范围，空格分隔。`public_repo` 是 Trending 星榜里「一键 Star」所需；去掉它则榜单只能浏览和跳转 |
| `DEEPSEEK_API_KEY` | 空 | DeepSeek API Key；留空则关闭 AI 简介与 AI 分类 |
| `DEEPSEEK_BASE_URL` | `https://api.deepseek.com` | OpenAI 兼容地址，可指向自建网关 |
| `DEEPSEEK_MODEL` | `deepseek-chat` | 使用的模型 |
| `DEEPSEEK_TIMEOUT` | `60` | 单次模型请求超时（秒） |
| `ENABLE_YEAR_REPORT` | `false` | 年度星图总开关。`true` 才显示工具栏按钮并开放接口 |
| `PUBLIC_BASE_URL` | 空 | 卡片刻印并编码进二维码的站点地址，需为可公网访问的完整 URL；留空则年度星图不生效 |
| `DB_DSN_CONTAINER` | 仅 Docker Compose 使用 | 覆盖容器内数据库路径，见部署文档 |

**优先级**：真实环境变量 > `.env` 文件 > 内置默认值。

> 年度星图需要 `ENABLE_YEAR_REPORT=true` **且** `PUBLIC_BASE_URL` 非空才生效。只开开关不填地址时功能保持关闭——一张二维码扫不回站点的卡片没有意义，宁可不出。

## 数据库

默认 **SQLite**，零依赖、零配置，数据库文件在 `data/starfolio.db`，目录自动创建，表结构由 GORM `AutoMigrate` 自动建立。

切换到 **MySQL**（需先建库）：

```sql
CREATE DATABASE starfolio CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci;
```

```dotenv
DB_DRIVER=mysql
DB_DSN=user:password@tcp(127.0.0.1:3306)/starfolio?charset=utf8mb4&parseTime=True&loc=Local
```

两种数据库共用同一套模型和查询，无需改代码。

## 常用命令

| 命令 | 作用 |
| --- | --- |
| `make env` | 从 `.env.example` 生成 `.env`（不覆盖已有文件） |
| `make web` | 安装前端依赖并构建到 `web/dist` |
| `make build` | 构建前端 + 后端二进制 `bin/starfolio` |
| `make run` | 直接运行服务 |
| `make dev-backend` / `make dev-frontend` | 前后端分离开发 |
| `make test` | 自动装依赖 + `go vet` + 编译检查 + 前端构建 |
| `make clean` | 清理 `bin/`、`web/dist`、`web/node_modules`，回到纯源码状态 |
| `make docker` | Docker Compose 构建并启动 |

> 仓库只保留源码与文档：`bin/`、`web/dist/`、`web/node_modules/` 都是可再生的构建产物，已被 `.gitignore` 排除。`make build` 重新生成，`make clean` 随时清回纯源码状态。

## 日志

**每个请求恰好一条结构化日志**，同时写到 stdout 和文件（`docker compose logs` 与磁盘历史都可用）：

```
time=2026-11-23T21:31:04+08:00 level=INFO msg=http method=GET path=/api/repositories status=200 ms=3 ip=127.0.0.1 query=q=go&page=1 user=octocat
time=2026-11-23T21:31:10+08:00 level=WARN msg=http method=POST path=/api/tags status=409 ... err=UNIQUE constraint failed
```

字段：`method` / `path` / `status` / `ms`（耗时）/ `ip` / `query`（仅白名单参数）/ `user`（登录用户）/ `err`（失败原因，panic 时含堆栈）。

**级别**：2xx、3xx 为 `INFO`，4xx 与 OAuth 失败为 `WARN`，5xx 为 `ERROR`；`LOG_LEVEL` 控制写入的最低级别。同步完成、OAuth 登录成功另有 `sync stars ok` / `oauth login ok` 事件行，GORM 慢查询与错误也进入同一日志流。

**按时间分目录保存**（`LOG_DIR` 默认 `logs`，`LOG_ROTATE` 默认 `hour`）：

```
logs/
└── 2026-11-23/          # 每天一个目录（本地时区）
    ├── 09.log
    ├── 10.log
    └── 21.log           # 每小时一个文件
```

`LOG_ROTATE=day` 时改为 `logs/2026-11-23/app.log`，每天一个文件。跨小时 / 跨天会在下一次写入时自动新建目录与文件，无需外部 logrotate；旧文件不会自动删除，建议定期归档：

```bash
find logs/ -name '*.log' -mtime +30 -delete
```

**安全**：只记录白名单查询参数且超长会截断，OAuth 的 `code` / `state`、GitHub token、Cookie 一律不写入日志；`logs/` 已被 `.gitignore` 排除。

## 项目结构

```
.
├── cmd/starfolio/main.go        # 入口：加载配置、初始化、优雅关闭
├── internal/
│   ├── config/                  # .env + 环境变量 → Config
│   ├── secretbox/               # AES-GCM 加密 GitHub token
│   ├── store/                   # 数据模型、建表、全部 SQL 查询
│   │   ├── models.go
│   │   ├── store.go             # 连接 / 迁移 / 会话 / 用户
│   │   ├── repositories.go      # 同步、搜索、删除、备注
│   │   ├── sync.go              # 自动同步设置表与到期判定
│   │   ├── summaries.go         # AI 简介的全站共享缓存（按仓库全名）
│   │   ├── transfer.go          # 导出成文件 / 导入合并 / 批次记录与撤销
│   │   └── tags.go              # 标签与多对多关联
│   ├── ghclient/                # OAuth + 全量拉取 Stars + 读取 README + 加星
│   ├── trending/                # 抓取并解析 GitHub Trending 页面（日/周/月榜）
│   ├── ai/                      # DeepSeek 客户端：README 简介、固定类别分类
│   ├── logging/                 # 单 logger：stdout + 按时间分目录的文件
│   └── api/                     # HTTP 路由、中间件、handler、静态托管
├── web/
│   ├── src/api.js               # 前端唯一请求入口
│   ├── src/App.vue              # 状态编排
│   ├── src/components/          # 登录页、顶栏、侧栏、卡片、弹窗、3D 星图
│   └── src/styles/main.css      # 设计系统
├── docs/
│   ├── favicon.png              # Logo / 站点图标
│   ├── wechat.jpg               # 公众号二维码
│   ├── DESIGN.md                # 设计文档
│   ├── API.md                   # 接口文档
│   └── DEPLOYMENT.md            # 部署文档
├── .env.example
├── Dockerfile / docker-compose.yml
└── Makefile
```

## 文档

- [设计文档](docs/DESIGN.md) — 架构、数据模型、认证流程、关键取舍
- [接口文档](docs/API.md) — 全部 API 的请求与响应
- [部署文档](docs/DEPLOYMENT.md) — 本地二进制 / Docker / systemd / HTTPS / MySQL / 备份

## 安全说明

- GitHub access token **加密后**（AES-GCM）才写入数据库，密钥来自 `SESSION_SECRET`；数据库里不存明文 token
- 会话 Cookie 为 `HttpOnly` + `SameSite=Lax`，HTTPS 下自动 `Secure`；服务端只保存会话 ID 的 SHA-256
- OAuth 使用随机 `state` 校验；所有数据查询都带 `user_id` 条件
- `.env` 已被 `.gitignore` 排除，**不要**把真实凭据提交到仓库
- 生产环境务必设置 `SESSION_SECRET`，并通过 HTTPS 提供服务

## FAQ

**Q：同步会删除我在 GitHub 上取消 Star 的仓库吗？**
不会。同步只做 upsert，并把不再 Star 的记录标记为「已取消 Star」，标签、备注都保留。要彻底移除请用页面上的删除按钮。

**Q：取消 Star 的仓库会一直留在库里吗？**
会，但只是被标记为「已取消 Star」——标签、备注都保留，不会自动删除。想清理就切到侧栏「01 · status」下的「已取消 Star」筛选，点下面的「清理这 N 个」，二次确认后批量删除这些本地记录。删除后如果又在 GitHub 上重新 Star，下次同步会重新出现。

**Q：删除记录会取消 GitHub 上的 Star 吗？**
不会。删除只影响本地数据库；下次同步时如果它仍被 Star，会重新出现。

**Q：为什么登录后又要求重新登录？**
多半是没设置 `SESSION_SECRET`，服务用了临时密钥，重启后旧会话失效。生成一个固定值写入 `.env` 即可。

**Q：能多人共用同一个实例吗？**
可以。每个 GitHub 账号的数据按 `user_id` 隔离，标签名也可以重复。

**Q：自动同步关了浏览器还会跑吗？**
会。调度器跑在服务进程里，不依赖页面。它借用你最近一次登录会话中的 GitHub token，所以会话过期（默认 30 天不使用）后自动同步会失败，面板上会提示重新登录；重新登录后自动恢复。

**Q：导入别人的星单后，下次同步会把它们删掉吗？**
不会。导入的仓库在库里带 `source = "import"` 标记，同步只会把 GitHub 来源的行标记为「已取消 Star」，「清理已取消 Star」也只删 GitHub 来源的行。导入的仓库既不会被误标，也不会被一键清理带走。

**Q：导入会覆盖我自己的备注和标签吗？**
不会。你库里已经存在的仓库一律跳过（预览里显示为「已存在，跳过」），只有你还没有的仓库会被新增。导入后可到侧栏「03 · 来源」只看这些新来的仓库。

**Q：我在 GitHub 上真 Star 了某个导入过的仓库，会变成两条吗？**
不会。下次同步会用仓库全名找到那条导入记录，就地转成正式收藏，并保留导入带来的标签与备注。

**Q：导出的文件里有没有我的私人备注？**
默认有 —— 这个功能的目的就是分享整理成果。如果只想分享清单，在导出菜单里取消勾选「包含我的备注」，或在接口上加 `?notes=0`。

**Q：撤销一次导入会删掉什么？**
只删那次导入带来的、且**至今仍在导入状态**的记录（连同标签关联）。你后来在 GitHub 真 Star 过、已被同步接管的行不受影响。但导入后你手动加在这些行上的备注、分类会一起丢失，所以撤销前的确认框会写明数量。

**Q：导入的仓库会算进年度报告吗？**
会，但用的是**原主人的 Star 时间**，不是你的导入时间。所以导入一份旧年份的星单，不会让你的「今年收藏」凭空变多。

**Q：自动同步间隔能设多短？**
最短 1 分钟，最长 24 小时。间隔越短越容易触达 GitHub API 的每小时配额，Star 数量多时建议 15 分钟以上。

**Q：线上站点的数据存在哪里？**
存在部署方的服务器上（SQLite 文件），只有你自己的 GitHub 账号能看到。想完全掌控数据就自托管一份。

**Q：Trending 星榜的数据从哪来，会不会很慢？**
来自 GitHub 官方的 Trending 页面（GitHub 没有公开的 trending API）。服务端把解析结果缓存 10 分钟，多个访客共用一份快照，所以只有第一枪会真的去抓页面。GitHub 的官方排序是私有热度分，不严格等于新增 Star 数。

**Q：星榜里的「Star」按钮点了没反应 / 提示缺少 public_repo？**
加星是写操作，必须带 `public_repo` 范围。把 `.env` 里的 `GITHUB_SCOPES` 改成 `read:user public_repo`，然后**退出重新登录**——旧 token 的权限不会自动变大。不加这个范围也行，榜单仍可浏览，点仓库名可直接去 GitHub 上手动 Star。

## 关注公众号

<div align="center">

<img src="docs/wechat.jpg" alt="公众号二维码" width="200" height="200">

<p><b>扫码关注公众号</b></p>

<p>项目更新、使用技巧与自托管踩坑记录都会先发在这里；部署或使用中碰到问题，也可以直接在公众号后台留言。</p>

</div>

### 相关文章

- [**Star 攒了一堆，要用的时候一个都找不到**](https://mp.weixin.qq.com/s/eC5DK7oyix7QU3qNGMjv1w) — 这个项目的来龙去脉：2024 年起意、搁置两年、删掉万行重写；顺带把第一次使用、自动同步、AI 简介与分类、Trending 星榜逐项讲了一遍，也写清了什么情况下**不建议**用它
- [**Star 攒了一年，可以生成一张卡片了**](https://mp.weixin.qq.com/s/UFaiwHpVg0gyTovUtSwe4Q) — 年度报告与 3D 星图的用法介绍：报告在哪打开、卡片上有什么、五个容易看错的地方（「其他」不等于未分类、语言条按第一名归一、取消 Star 的说明等），以及星图怎么配色、多大、能画多少个

## License

[MIT](LICENSE) © Starfolio contributors
