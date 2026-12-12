# 设计文档 · Starfolio

本文说明系统**为什么这样设计**。接口细节见 [API.md](API.md)，部署见 [DEPLOYMENT.md](DEPLOYMENT.md)。

## 1. 目标与非目标

**目标**

- 配置 OAuth App 后，登录账号可拉取自己的**全部** Star 仓库并长期管理
- 分类（多对多标签）、搜索、备注、删除这些操作要自然、不丢数据
- 默认零依赖可运行（SQLite + 单二进制 + 静态文件）
- 代码清晰简洁：一个新贡献者能在半小时内读懂全链路
- 留好文档，便于后续扩展与自托管

**非目标**

- 不做 Red Star / Unstar 的批量代操作（Trending 星榜的单次加星是唯一例外，见 §6.2 与 API 文档）
- 不做团队协作、权限系统、公开主页。分享走**文件离线传递**：导出 `.starfolio.json`，对方自己导入。不做托管分享链接、不做访问控制，理由是那会引入一套账号体系之外的授权模型
- 不引入缓存、消息队列、服务注册、链路追踪等重型基础设施
- 不追求多实例水平扩展（SQLite 单文件场景优先）

## 2. 总体架构

```mermaid
flowchart TB
    B[浏览器 Vue 3 SPA] -->|同源 /api| H[Go HTTP Server]
    H --> M[中间件: recovery / access log / requireUser]
    M --> A[api handlers]
    A --> G[ghclient: OAuth + go-github SDK]
    A --> S[store: GORM]
    SCH[sync scheduler: in-process ticker] --> A
    SCH --> S
    G --> GH[(GitHub API)]
    S --> DB[(SQLite / MySQL)]
    H -.->|静态文件| B
```

只有一个进程。前端构建产物由 Go 直接托管，因此生产环境**不存在跨域**，`fetch` 不需要 CORS 配置。开发时由 Vite 把 `/api` 代理到 Go 服务，同样保持同源语义。

自动同步的调度器也在这个进程里（`StartAutoSync`），它和 HTTP handler 共用同一套 `store` / `ghclient`，因此不需要单独的服务、队列或 cron。

## 3. 分层与职责

| 包 | 职责 | 不允许做的事 |
| --- | --- | --- |
| `cmd/starfolio` | 组装依赖、启动、优雅关闭 | 写业务逻辑 |
| `internal/config` | 读 `.env` / 环境变量，校验 | 提供全局可变状态 |
| `internal/secretbox` | AES-GCM 加解密 token | 处理业务数据 |
| `internal/store` | 模型、建表、**全部 SQL** | 认识 HTTP / JSON |
| `internal/ghclient` | **唯一**与 GitHub 通信的地方 | 直接写数据库 |
| `internal/api` | 路由、鉴权、参数校验、响应 | 写 SQL、直接调 GitHub SDK |

依赖方向单向向下：`api → store / ghclient → config`。`store` 和 `ghclient` 互不依赖，二者的数据转换在 `api` 的同步 handler 里完成，避免出现环形引用。

## 4. 数据模型

```mermaid
erDiagram
    USERS ||--o{ REPOSITORIES : owns
    USERS ||--o{ TAGS : owns
    USERS ||--o{ SESSIONS : has
    USERS ||--|| SYNC_SETTINGS : "auto sync"
    USERS ||--o{ IMPORT_BATCHES : "imports"
    REPOSITORIES }o--o{ TAGS : "repository_tags"
    USERS {
        uint id PK
        int64 github_id UK
        string login UK
        string avatar_url
    }
    REPOSITORIES {
        uint id PK
        uint user_id FK
        int64 github_id
        string full_name
        string language
        string note
        bool starred
        string source "github | import"
        string import_batch
    }
    TAGS {
        uint id PK
        uint user_id FK
        string name
        string color
    }
    SESSIONS {
        string id PK
        uint user_id FK
        string token
        datetime expires_at
    }
    SYNC_SETTINGS {
        uint user_id PK
        bool enabled
        int interval_seconds
        datetime last_run_at
        string last_status
    }
    IMPORT_BATCHES {
        uint id PK
        uint user_id FK
        string batch_key UK
        string source_login
        int new_count
        int skipped_count
        int tag_count
    }
```

设计要点：

- `(user_id, github_id)` 联合唯一索引，保证同步幂等，也让不同用户能收藏同一个仓库
- `(user_id, name)` 联合唯一，标签名在不同账号下可重复
- `repository_tags` 由 GORM 自动维护，实现真正的多对多（旧版本只有一个 `tag_id` 列）
- `note` / `starred` / `tags` 是**用户数据**，同步时绝不覆盖
- 时间统一用 `time.Time`（旧版本混用 `varchar(50)` 字符串和 `bigint`）
- `SESSIONS.id` 存的是 Cookie 值的 SHA-256，`token` 存加密后的 GitHub token
- `SYNC_SETTINGS` 以 `user_id` 为主键（每人一行），同时保存开关、间隔与上次运行结果，界面的倒计时与状态徽章都只读这一行，无需额外表
- `REPOSITORIES.source` 记录这一行是怎么来的（见 §6.2）。**它是安全字段，不是展示字段**：同步与清理都靠它决定能动哪些行
- `REPOSITORIES.import_batch` 指向 `IMPORT_BATCHES.batch_key`，让「导入的」成为一个可筛选、可整批撤销的集合

## 5. 认证流程

```mermaid
sequenceDiagram
    participant B as 浏览器
    participant S as Starfolio
    participant G as GitHub
    B->>S: GET /api/auth/login
    S->>S: 生成随机 state，写入 HttpOnly Cookie
    S-->>B: 302 → GitHub 授权页
    B->>G: 授权
    G-->>B: 302 → /api/auth/callback?code&state
    B->>S: GET /api/auth/callback
    S->>S: 比对 state Cookie（失败即拒绝）
    S->>G: 用 code 换 access token（oauth2）
    S->>G: GET /user（go-github SDK）
    S->>S: upsert 用户，加密 token，创建会话
    S-->>B: Set-Cookie(starfolio_session) + 302 → /
    B->>S: 之后的请求带 Cookie
    S->>S: 查会话 → 解密 token → 注入 context
```

- `state` 防 CSRF，Cookie 短时效（10 分钟）
- 会话 30 天有效，服务端可注销（`DELETE session`），不是无状态 JWT
- `requireUser` 中间件把 `SessionCtx{User, Token}` 放进 `context`，handler 用 `sessionFrom(r)` 取
- token 只在服务端使用，浏览器永远拿不到

## 6. 同步算法

`POST /api/repositories/sync`：

1. `ghclient.Starred()` 用 `Activity.ListStarred` 按每页 100 条跟随 `resp.NextPage` 拉到最后一页
2. 转换为 `[]store.Repository`
3. `SyncRepos()` 在**一个事务**里：
   - 按 `(user_id, github_id)` 查找：不存在 → `Create`，存在 → 只更新 GitHub 拥有的字段（`full_name`、`stargazers` 等）
   - 用 `github_id NOT IN (本次拉到的 ID)` 把其余记录标记为 `starred = false`
4. 返回 `{created, updated, unstarred, total}`

**为什么不删除未 Star 的记录**：用户在本地加的标签和备注是有价值的数据，取消 Star 不等于想抹掉这些整理成果。标记状态后仍可筛选查看，用户需要时手动删除。

**为什么不逐条 `ON DUPLICATE KEY UPDATE`**：旧项目的 `resp_id` 没有唯一索引，那个 upsert 实际从未生效。现在用联合唯一索引 + 显式先查后写，逻辑可被直接读懂，且跨 SQLite / MySQL 行为一致。

### 6.1 自动同步

自动同步是同一套算法加上一个**服务端**调度器，而不是前端定时器：

- 设置存在 `sync_settings` 表（每用户一行，主键 `user_id`）：`enabled`、`interval_seconds`、以及上次运行的结果快照
- `StartAutoSync` 在进程内起一个 15 秒的 ticker，`DueSyncSettings` 逐行比较 `last_run_at + interval`，到期的账号各起一个 goroutine 跑同步
- 到期的判定放在 Go 里逐行比较，而不是写进 SQL：间隔是每行的值，且这张表在自托管场景下只有几个到几十行，不值得为方言差异写两套日期函数
- token 不额外存储：自动同步借用该账号**最新的有效会话**里的加密 token（`LatestLiveSession`）
- 每个账号一把 `sync.Mutex` + `TryLock`：手动点同步与自动同步撞车时，自动那次直接跳过、手动那次返回 `409`，不会出现两个事务同时 upsert 同一批行

**为什么不用前端 `setInterval`**：页面关掉就停，和「自动同步」的语义不符；且每个打开的标签页都会各跑一份，把 GitHub 配额消耗成倍放大。

**失败不自动关闭开关**：token 失效、限流、网络抖动都只写入 `last_status=error` 与 `last_message`，开关保持原状。否则一次临时故障就会让用户以为功能「自己坏了」，还得再回来手动开启。

### 6.2 导入与导出

把一个星集变成可分享的文件，再在另一台实例上重建出来。格式细节见 [API.md](API.md#导入--导出)。

**为什么需要 `source` 字段**：导入的仓库从未被这个账号在 GitHub 上 Star 过。而同步的收尾逻辑是「凡是不在本次拉取结果里的行，标记为已取消 Star」，清理按钮又是「删掉所有已取消 Star 的行」——如果不加区分，用户导入完就等着被下一次同步误标、再被一键清理删光。因此：

| 操作 | 只处理 |
| --- | --- |
| 同步标记未 Star | `source = 'github'` |
| 清理已取消 Star | `source = 'github' AND starred = false` |
| 导入写入 | `source = 'import'` |
| 撤销一批导入 | `source = 'import' AND import_batch = ?` |

这条约束在 `SyncRepos` / `PurgeUnstarred` / `CountUnstarred` 三处显式写上，并有专门的测试（`TestSyncDoesNotFlagImportedRows`）守着。`CountUnstarred` 也必须同步改，否则侧栏按钮承诺删除的数量会和实际不符。

**为什么导入的仓库能被同步「认领」**：用户后来真的在 GitHub 上 Star 了某个导入过的仓库，同步会用 `full_name` 找到那条导入行，就地改写成 `source = 'github'`、清空 `import_batch`，而不是插入一条重复行——否则 `(user_id, github_id)` 唯一索引会冲突，或者留下两条同名记录。认领时保留导入带来的标签与备注，这些是用户已经看到并接受的内容。

**为什么导入用合成的负数 `github_id`**：唯一索引要求每行都有 `github_id`，而导入行没有真实的。用 `full_name` 的 FNV 哈希取负号，既避开真实 ID（GitHub ID 恒为正），又保证同一个仓库重复导入能对应同一行。这让重复导入天然幂等。

**为什么先预览再导入**：导入是批量写操作，而删除只能一条条来（除「清理已取消 Star」外没有批量删除）。如果直接导入，用户要用逐条删除来纠正一次错误选择。预览把「新增多少、跳过多少、标签建几个」摆在确认按钮之前，代价是一次额外的请求，收益是不给用户挖坑。

**为什么分享按名称引用标签**：标签 ID 是每个实例私有的。用名称匹配，对方有同名标签就复用、没有就按文件里的颜色新建。同时导出的 `tags` 数组只含真正用到的标签，避免把没用的私有标签一起带出去。

**为什么 `starred_at` 原样搬运**：年度报告按 `starred_at` 划分年份。如果导入时写入「现在」，对方导入一份 2024 年的星单，年度报告会凭空多出几百个「今年收藏」。这是很容易在实现时忽略、但会直接毁掉另一个功能的细节。

**为什么不覆盖已存在的仓库**：对方库里已有的行带着自己的备注、标签、分类，是已经完成的工作。分享文件的作用是「补上你没有的」，不是「用我的覆盖你的」。所以 `skipped` 是正常结果而不是失败。

**为什么导出只给文件、不给 `{data}` 包装**：浏览器要的是可保存的附件，`curl` 用户要的是可重定向的流。这个 handler 自己写 `Content-Disposition`，代价是它不遵守统一响应约定，收益是前后端都不用处理 base64 或 blob 转存。

## 7. 多用户隔离

所有 `store` 方法的第一个参数都是 `userID`，查询都带 `user_id = ?`：

- 列表/搜索/语言统计：主查询即带用户条件
- 标签过滤：子查询 `repository_tags` 后仍受主表 `user_id` 限制
- 单条更新/删除：`WHERE id = ? AND user_id = ?`，越权返回 404 而不是 403（不泄露资源是否存在）
- 设置标签：校验传入的 `tag_ids` 全部属于当前用户

## 8. 关键设计决策

| 决策 | 原因 | 代价 |
| --- | --- | --- |
| 用标准库 `ServeMux` 而非 Gin/sponge | Go 1.22+ 原生支持方法与路径参数；少一个框架就少一层概念 | 无中间件生态，自己写了 3 个薄中间件（约 60 行） |
| 彻底移除 sponge 生成代码 | 旧代码三套 DTO、生成测试与手写模型脱节，`go test` 有 4 个包编译失败 | 手写 CRUD，总量从约 10k 行降到约 2.5k 行（Go 后端 1.4k + 前端 1.1k） |
| 默认 SQLite + 纯 Go 驱动 | 零安装、零 CGO、单文件；`glebarez/sqlite` 不依赖系统库 | 单写入场景，不适合多实例高并发写 |
| 全部配置走 `.env` | 不再有硬编码的密码 / OAuth Secret 进 git | 需要用户复制一次 `.env.example` |
| 服务端会话 + 加密 token | token 不出服务端，可即时注销；DB 泄露也不直接暴露 token | 多一次 DB 查询（已建索引，可忽略） |
| 不引入 Redis 缓存 | Star 列表是低频读、同步后才变的数据 | 大列表搜索直接走 SQL LIKE |
| 单 logger + 按天目录 / 按小时文件 | 每个请求一行结构化日志，stdout 与文件双写，无需外部 logrotate | 历史日志文件需自行归档或清理 |
| 统一 `{data}` / `{error}` 响应 | 前端 `api.js` 只有一个分支 | 无 HTTP 语义化的细粒度错误码 |
| 前端组件拆分 + 单一 `api.js` | 状态只在 `App.vue`，组件只负责展示与 emit | 组件间通过 props/emits 传递，层级略多 |

## 9. 接口约定

- 成功：`HTTP 200` + `{"data": ...}`
- 失败：`HTTP 4xx/5xx` + `{"error": "可读的中文说明"}`
- 所有 `/api/*` 响应带 `Cache-Control: no-store`
- 需要登录的接口返回 `401` 时，前端回到登录页
- 列表统一返回 `{items, total, page, page_size}`

完整列表见 [API.md](API.md)。

## 10. 扩展点

- **新增筛选维度**：`store.RepoFilter` 加字段 → `ListRepos` 加一个 `Where` → 前端侧栏加一组按钮
- **换数据库**：在 `store.Open` 增加一个 `gorm.Dialector` 分支即可
- **换前端**：只要保持 `/api` 契约，`web/` 可以整体替换
- **加缓存**：在 `api` 与 `store` 之间加一层装饰，不改变 `store` 接口
- **导出功能**：已实现，见 `store.ExportBundle` 与 §6.2；新增导出字段只需扩 `BundleRepo`
- **多实例部署**：当前调度器是进程内的，多副本时每个实例都会扫到同一批到期账号。要水平扩展需把 `DueSyncSettings` 改成基于单行 CAS 的抢占（先写 `last_run_at` 再跑），或把调度器单独拆成一个进程
- **导入格式升级**：`Bundle.Version` 已是显式字段，破坏性变更时递增版本，并在 `Validate` 里按版本分支；低于当前版本的文件可以在导入时补默认值

## 11. 与旧版本的差异

| 旧版 | 新版 |
| --- | --- |
| sponge 模板 + Gin + 三套 DTO | 标准库 + 单一模型 + 明确分层 |
| 配置文件硬编码密码 / Secret | `.env` + 环境变量，密钥不入库 |
| 只支持 MySQL | SQLite 默认，MySQL 可选 |
| 标签单列 `tag_id`，只取第一个 | `repository_tags` 多对多 |
| 无用户隔离，任意数据互通 | 所有查询按 `user_id` 隔离 |
| Cookie 明文放 GitHub token、每请求打 GitHub `/user` | 服务端加密会话，按请求上下文取用 |
| 同步不处理取消 Star | 标记 `starred=false`，保留用户数据 |
| 生成测试编译不过、端口 9910/8080 混用 | 全链路可编译可跑，统一 8080 |
| 单文件 560 行 Vue + 废弃 Vue2 示例 | 组件化 Vue 3，无死代码 |
