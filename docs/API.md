# 接口文档 · Starfolio

Base URL：`http://localhost:8080`（生产环境换成自己的域名）。所有接口都以 `/api` 开头，前端构建产物由同一端口托管。

## 约定

**响应格式**

```jsonc
// 成功（HTTP 200）
{ "data": { ... } }

// 失败（HTTP 4xx / 5xx）
{ "error": "可读的错误说明" }
```

**鉴权**

除 `health` / `config` / `auth/login` / `auth/callback` 外，所有接口都需要会话 Cookie `starfolio_session`。它由登录回调自动写入（`HttpOnly`、`SameSite=Lax`，HTTPS 下 `Secure`）。未登录返回 `401`。

**状态码**

| 状态 | 含义 |
| --- | --- |
| `200` | 成功 |
| `302` | OAuth 跳转（登录 / 回调） |
| `400` | 参数错误（ID 非法、JSON 格式错误、标签不属于当前用户） |
| `401` | 未登录或会话已失效 |
| `404` | 资源不存在，或不属于当前用户 |
| `409` | 同名标签已存在 |
| `503` | 未配置 GitHub OAuth |
| `502` | 调用 GitHub API 失败（网络 / 限流 / token 失效） |

---

## 系统

### `GET /api/health`

健康检查，无需登录。

```json
{ "data": { "status": "ok", "product": "Starfolio" } }
```

### `GET /api/config`

前端启动配置，无需登录。

```json
{ "data": { "product": "Starfolio", "oauth_configured": true, "ai_configured": true,
            "user_count": 6, "year_report_enabled": true,
            "site_url": "https://starfolio.yantongxue.work" } }
```

`oauth_configured=false` 时前端登录页会显示 `.env` 配置指引；`ai_configured=false` 时 AI 接口返回 `503`。

`year_report_enabled` 只有在 `ENABLE_YEAR_REPORT=true` 且 `PUBLIC_BASE_URL` 非空时才为 `true`，前端据此决定是否渲染工具栏的「年度报告」按钮；`site_url` 是卡片刻印并编码进二维码的地址。

---

## 认证

### `GET /api/auth/login`

跳转到 GitHub 授权页。服务端生成随机 `state` 写入短时效 Cookie。未配置 OAuth 时返回 `503`。

前端直接用链接：`<a href="/api/auth/login">使用 GitHub 登录</a>`。

### `GET /api/auth/callback`

GitHub 回调地址，由 OAuth App 配置。**不需要手动调用**。

| Query | 说明 |
| --- | --- |
| `code` | 授权码 |
| `state` | 与登录时写入的 Cookie 比对 |

成功后写入会话 Cookie 并 `302` 到 `/`；失败 `302` 到 `/?auth_error=...`，前端会展示错误。

### `GET /api/me`

当前登录用户。

```json
{
  "data": {
    "user": {
      "id": 1, "github_id": 12345, "login": "octocat",
      "name": "The Octocat", "avatar_url": "https://...",
      "created_at": "2026-11-23T20:00:00+08:00",
      "updated_at": "2026-11-23T20:00:00+08:00"
    },
    "oauth_configured": true,
    "ai_configured": true
  }
}
```

### `POST /api/auth/logout`

删除服务端会话并清除 Cookie。

```json
{ "data": { "ok": true } }
```

---

## 仓库

### `POST /api/repositories/sync`

拉取当前账号的全部 Star 仓库并合并到本地。无请求体。

```json
{ "data": { "created": 12, "updated": 240, "unstarred": 3, "total": 252 } }
```

| 字段 | 含义 |
| --- | --- |
| `created` | 新增记录数 |
| `updated` | 更新记录数 |
| `unstarred` | 本次发现已在 GitHub 取消 Star、被标记的记录数 |
| `total` | 本次从 GitHub 拉取到的仓库总数 |

可能较慢（Star 多、分页多），服务端 `WriteTimeout` 设为 5 分钟。同步不会删除任何本地记录，也不会覆盖标签与备注。

同一账号同时只允许一个同步在跑，手动点「同步」撞上正在进行的自动同步会返回 `409`。

### `GET /api/sync/settings`

读取当前账号的自动同步设置与上次运行结果。

```json
{
  "data": {
    "enabled": true,
    "interval_seconds": 300,
    "next_run_at": "2026-11-25T10:08:54+08:00",
    "last_run_at": "2026-11-25T10:03:54+08:00",
    "last_trigger": "auto",
    "last_status": "ok",
    "last_message": "",
    "last_created": 2,
    "last_updated": 240,
    "last_unstarred": 3,
    "last_total": 252
  }
}
```

| 字段 | 含义 |
| --- | --- |
| `enabled` | 自动同步是否开启，默认 `false` |
| `interval_seconds` | 同步间隔（秒），默认 `60`，范围 60–86400 |
| `next_run_at` | 下次预计运行时间；未开启时为 `null` |
| `last_run_at` | 上次运行时间（手动与自动共用） |
| `last_trigger` | `manual` / `auto` |
| `last_status` | `ok` / `error` / 空（从未运行） |
| `last_message` | `error` 时的错误说明 |
| `last_created` / `last_updated` / `last_unstarred` / `last_total` | 上次运行的同步结果 |

### `PUT /api/sync/settings`

开启 / 关闭自动同步，或修改间隔。两个字段都可选，只传一个则只改那一项。

```json
{ "enabled": true, "interval_seconds": 300 }
```

返回与 `GET` 相同的完整对象。参数说明：

- `enabled=false` 后 `next_run_at` 变为 `null`，但 `interval_seconds` 会保留，下次开启沿用。
- `interval_seconds` 超出 60–86400 返回 `400`；两个字段都未提供也返回 `400`。

自动同步由服务进程内的调度器执行（每 15 秒扫一次到期账号），**关闭浏览器也会继续运行**。它借用该账号最新的有效登录会话里的 GitHub token，因此会话过期后自动同步会失败并在 `last_message` 里提示重新登录，开关本身不会被关闭。间隔越短越容易触达 GitHub API 的配额，默认 1 分钟仅供少数 Star 的账号使用。

### `GET /api/repositories`

搜索 / 分页列表。

| Query | 默认 | 说明 |
| --- | --- | --- |
| `q` | 空 | 关键词，匹配 `name` / `full_name` / `description` / `note` |
| `language` | 空 | 精确匹配编程语言 |
| `tag_id` | 空 | 标签 ID，按多对多关联过滤 |
| `starred` | 空 | 空=全部，`1`=仍 Star，`0`=已取消 Star |
| `category` | 空 | AI 分类 slug，见 `GET /api/categories` |
| `source` | 空 | 空=全部，`github`=在 GitHub 真实 Star 的，`import`=从分享文件导入的 |
| `batch` | 空 | 导入批次 key（见 `GET /api/import/batches`），只看某一次导入带来的仓库 |
| `sort` | `starred` | `starred`(最近 Star) / `stars`(Star 数) / `recent`(最近更新) / `name` / `category` |
| `page` | `1` | 页码，从 1 开始 |
| `page_size` | `20` | 每页条数，最大 100 |

```json
{
  "data": {
    "items": [
      {
        "id": 2, "user_id": 1, "github_id": 1, "full_name": "golang/go",
        "name": "go", "owner": "golang", "description": "The Go programming language",
        "html_url": "https://github.com/golang/go", "homepage": "",
        "language": "Go", "topics": "go,language",
        "stargazers": 128000, "forks": 19000, "open_issues": 0,
        "is_fork": false, "archived": false,
        "pushed_at": "2026-11-20T10:00:00Z", "starred_at": "2026-01-02T10:00:00Z",
        "starred": true, "note": "标准库写法参考",
        "category": "backend", "ai_summary": "{\"tagline\":\"...\"}", "ai_summary_at": "...",
        "tags": [{ "id": 1, "user_id": 1, "name": "必读源码", "color": "#4ade80", "created_at": "...", "count": 0 }],
        "created_at": "...", "updated_at": "..."
      }
    ],
    "total": 252, "page": 1, "page_size": 20
  }
}
```

`topics` 是逗号分隔字符串，前端自行切分。`tags[].count` 在列表响应里固定为 0，标签真实数量请从 `GET /api/tags` 获取。

### `GET /api/repositories/starmap`

3D 星图的节点数据源，供前端星图视图使用。**不分页、不排序**，固定按 `stargazers DESC, id DESC` 取前 `800` 条（上限 `starMapLimit`），返回的是精简字段而非完整仓库对象。

支持的 Query 与 `GET /api/repositories` 的过滤参数一致（`q` / `language` / `tag_id` / `starred` / `category`），忽略 `sort` / `page` / `page_size`。

```json
{
  "data": {
    "nodes": [
      {
        "id": 2, "full_name": "golang/go", "name": "go", "owner": "golang",
        "language": "Go", "category": "backend",
        "stargazers": 128000, "forks": 19000, "starred": true,
        "html_url": "https://github.com/golang/go"
      }
    ],
    "limit": 800
  }
}
```

前端约定：`stargazers` 决定节点大小，`category` 决定节点颜色（空 `category` 统一显示为中性灰），`limit` 用于在节点数触顶时提示视图已裁剪。

### `GET /api/repositories/languages`

当前用户的语言列表，用于筛选侧栏。

```json
{ "data": { "languages": ["Go", "Rust", "TypeScript"] } }
```

### `PATCH /api/repositories/{id}`

更新用户自有字段：个人备注与分类。两个字段都**可选**，只传要改的。

```jsonc
// 只改备注
{ "note": "下次重构参考这个实现" }
// 只改分类（slug 必须来自 GET /api/categories 的固定集合）
{ "category": "backend" }
// 两个字段一起改
{ "note": "...", "category": "tools" }
// 响应
{ "data": { "ok": true } }
```

| 字段 | 规则 |
| --- | --- |
| `note` | 缺省（`null` / 不传）则不动；传空字符串清空备注 |
| `category` | 缺省则不动；传空字符串**清除分类**（仓库回到「待分类」，可再次被 AI 归类）；传非空 slug 必须属于固定 11 类，否则 `400` |

仓库不存在或不属于当前用户时返回 `404`。

### `DELETE /api/repositories/{id}`

删除本地记录及其标签关联。**不会**取消 GitHub 上的 Star。

```json
{ "data": { "ok": true } }
```

### `DELETE /api/repositories/unstarred`

**批量清理**：删除当前用户所有 `starred = false`（在 GitHub 上已取消 Star）的本地记录，连同它们的标签关联一起移除。备注、AI 分类随行一起删除，**不可撤销**；GitHub 上不会有任何变化。

```json
{ "data": { "removed": 8 } }
```

| 字段 | 说明 |
| --- | --- |
| `removed` | 本次实际删除的行数；没有可清理的记录时返回 `0`，接口仍为 `200`（可安全重复调用） |

只影响调用者自己的数据。想先确认数量，读 `GET /api/categories` 的 `unstarred` 字段。

### `PUT /api/repositories/{id}/tags`

**整体替换**该仓库的标签（不是追加）。

```json
// 请求
{ "tag_ids": [1, 3] }
// 传空数组表示清空标签
{ "tag_ids": [] }
// 响应
{ "data": { "ok": true } }
```

传入不属于当前用户的标签 ID 会返回 `400`。

---

## AI

所有 AI 接口都要求登录。未配置 `DEEPSEEK_API_KEY` 时统一返回 `503`，并给出 `.env` 配置提示。模型调用只发生在用户主动触发时（悬浮 / 点击按钮），同步仓库不会调用。

### `GET /api/repositories/{id}/summary`

返回仓库的 AI 简介。首次调用会读取 GitHub README 并请求 DeepSeek，随后**落库缓存**；再次调用直接命中缓存。加 `?refresh=1` 可强制重新生成。

```json
{
  "data": {
    "summary": {
      "tagline": "高并发场景下的 Go 微服务框架",
      "summary": "以 ... 为核心的 ...，适合 ...",
      "highlights": ["内置服务注册发现", "支持链路追踪", "配置零侵入"],
      "audience": "Go 后端与基础架构团队"
    },
    "cached": false,
    "generated_at": "2026-11-24T09:00:00+08:00"
  }
}
```

| 状态码 | 含义 |
| --- | --- |
| `404` | 仓库不存在或不属于当前用户 |
| `502` | README 读取或模型调用失败 |
| `503` | 未配置 DeepSeek |

### `POST /api/repositories/ai-classify`

按固定类别做一次分类。**只处理尚未分类的仓库**；单次最多 120 个，可重复点击继续。请求体可选：

```json
{ "all": true }   // 省略或 false：只分类未分类的仓库；true：全部重新分类
```

```json
{ "data": { "classified": 40, "scanned": 40, "remaining": 120 } }
```

| 字段 | 含义 |
| --- | --- |
| `classified` | 本次写入分类的数量 |
| `scanned` | 本次送入模型的仓库数 |
| `remaining` | 仍未分类的仓库数，`0` 表示完成 |

类别是**封闭集合**，模型只能返回下列 slug，非法值回退为 `other`：

| slug | 名称 |
| --- | --- |
| `ai` | AI / 机器学习 |
| `frontend` | 前端 / 界面 |
| `backend` | 后端 / 服务 |
| `mobile` | 移动端 |
| `data` | 数据 / 数据库 |
| `devops` | DevOps / 基础设施 |
| `tools` | 开发工具 / 效率 |
| `systems` | 系统 / 底层 |
| `security` | 安全 / 隐私 |
| `learning` | 学习 / 资源 |
| `other` | 其他 |

### `GET /api/categories`

固定类别 + 每个类别的仓库数，供筛选侧栏使用。

```json
{
  "data": {
    "categories": [
      { "slug": "ai", "name": "AI / 机器学习", "count": 12 },
      { "slug": "frontend", "name": "前端 / 界面", "count": 8 }
    ],
    "classified": 20,
    "remaining": 232,
    "total": 252,
    "unstarred": 8,
    "imported": 40,
    "import_batches": 2,
    "ai_configured": true
  }
}
```

| 字段 | 说明 |
| --- | --- |
| `categories` | 固定 11 类，每类附带仓库数 |
| `classified` | 已分类的 starred 仓库数 |
| `remaining` | 尚未分类的 starred 仓库数 |
| `total` | 该用户全部仓库记录数，**与任何筛选条件无关**；首页统计条用它作分母，避免筛选后出现「已分类 33 / 5」这类错误比值 |
| `unstarred` | 已被标记为「已取消 Star」且来源为 GitHub 的记录数，供侧栏的清理按钮显示数量与启用状态。导入行不计入 |
| `imported` | 来源为导入、且仍在星集里的仓库数。侧栏的「03 · 来源」区块据此决定是否出现 |
| `import_batches` | 该用户导入过的文件数 |

---

## 导入 / 导出

把星集导出成一个 `.starfolio.json` 文件分享给别人，对方导入后能看到一个独立的「导入的仓库」列表，并且可以整批撤销。

**为什么导入不会破坏你的数据**：导入的仓库带 `source = "import"` 标记，与 GitHub 同步来的行（`source = "github"`）区分开。同步只会把 `source = "github"` 的行标记成「已取消 Star」，一键清理也只删这类行 —— 所以导入的仓库既不会被下一次同步漏掉，也不会被误删。

### `GET /api/repositories/export`

导出当前账号的全部收藏为文件。**响应不是 `{data}` 包装，而是直接的 JSON 文件**（带 `Content-Disposition: attachment`），文件名形如 `starfolio-<login>-2026-12-12.json`。

| Query | 说明 |
| --- | --- |
| `notes` | `0` 时不导出个人备注（只分享仓库与标签）；其余值或不传则包含备注 |

```jsonc
{
  "format": "starfolio.export",       // 固定值，导入时校验
  "version": 1,                       // 格式版本，未来不兼容的变更会递增
  "exported_at": "2026-12-12T10:00:00+08:00",
  "owner": { "login": "octocat", "name": "The Octocat" },
  "counts": { "repos": 252, "tags": 8 },   // 仅供参考，导入时以数组为准
  "tags": [{ "name": "必读源码", "color": "#4ade80" }],
  "repos": [{
    "full_name": "golang/go",
    "name": "go", "owner": "golang",
    "description": "...", "html_url": "...", "homepage": "",
    "language": "Go", "topics": "go,language",
    "stargazers": 128000, "forks": 19000, "open_issues": 0,
    "is_fork": false, "archived": false,
    "pushed_at": "2026-11-20T10:00:00Z", "starred_at": "2026-01-02T10:00:00Z",
    "note": "标准库写法参考",
    "category": "backend",
    "tags": ["必读源码"]                 // 按名称引用，不按 ID
  }]
}
```

导出规则：

- 只导出仍在星集里的行（`starred = true`）。已取消 Star 的本地记录不进入分享文件
- 标签按**名称**引用，不导出 ID —— ID 在对方实例里没有意义
- `tags` 数组只包含导出仓库真正用到的标签，不会夹带没用上的私有标签
- **不导出 AI 简介**：它由 README 生成、与用户无关，对方需要的自己生成即可（也省得文件臃肿）
- `starred_at` 原样导出。年度报告按这个时间统计，导入时若改写成「现在」，对方会凭空多出一整年的收藏记录

### `POST /api/import/preview`

**先看差异，不写库**。强烈建议客户端先调这个，让用户确认后再导入。

请求体（与 `POST /api/import` 相同）：

```json
{ "payload": { /* 完整的 .starfolio.json 内容 */ }, "note": "可选标记" }
```

```json
{ "data": {
    "owner_login": "octocat",
    "exported_at": "2026-12-12T10:00:00+08:00",
    "total": 252,
    "new": 180,
    "skipped": 72,
    "skipped_unstarred": 3,
    "tags_to_create": ["必读源码", "AI 工具"],
    "tags_reused": ["前端"]
} }
```

| 字段 | 说明 |
| --- | --- |
| `new` | 会新增的仓库数 |
| `skipped` | 你库里已有、将被跳过的仓库数（不覆盖你已有的备注与标签） |
| `skipped_unstarred` | 其中已被标记为「已取消 Star」的数量，前端会提示这一部分 |
| `tags_to_create` / `tags_reused` | 按名称新建 / 复用你已有的标签 |

**文件格式**：`format` 必须等于 `starfolio.export`，`version` 必须在 `1..当前版本` 之间，否则 `400`。单次最多 5000 个仓库。

### `POST /api/import`

真正写入。请求体同上，`note` 最多 200 字。请求体上限为 **10MB**（其他接口是 1MB，一个真实书库会超过）。

```json
{ "data": {
    "batch_key": "d768c689894ba49fb683384c58a1eeac",
    "new": 180, "skipped": 72, "skipped_unstarred": 3,
    "tags_created": 2, "tags_reused": 1
} }
```

导入行为：

- 你的库里**已存在**的仓库一律跳过，**不覆盖**你自己的备注、标签和分类
- 新增的仓库带 `source = "import"` 与 `import_batch = batch_key`
- 标签按名称匹配：已有同名标签就复用（不改颜色），没有就按文件里的颜色新建（非法颜色回退为默认 `#38bdf8`）
- 带你自己的 `starred_at`，不写成导入时刻
- 同一个文件重复导入是幂等的：第二次全部 `skipped`，不会产生重复行

**状态码**：`400` 文件格式/版本不对或超限；`409` 同步或另一次导入正在进行；`503` 见下方说明（无）。

### `GET /api/import/batches`

我导入过哪些文件。`remaining` 是该批次里尚未被同步「认领」的仓库数：你在 GitHub 上真 Star 了其中一个，下次同步会把它变成 `source = "github"`，`remaining` 随之减少。

```json
{ "data": { "items": [{
    "batch_key": "d768c689894ba49fb683384c58a1eeac",
    "source_login": "octocat",
    "exported_at": "2026-12-12T10:00:00+08:00",
    "note": "来自 octocat 的星单",
    "new_count": 180, "skipped_count": 72, "tag_count": 2,
    "created_at": "2026-12-12T10:05:00+08:00",
    "remaining": 180
}] } }
```

### `DELETE /api/import/batches/{batch}`

撤销一整批导入：删除该批次里**仍然**属于导入来源的仓库及其标签关联，然后删除批次记录。

```json
{ "data": { "removed": 180 } }
```

- 只删 `source = "import" AND import_batch = 该 key` 的行。你后来在 GitHub 上真 Star 过、被同步认领的行不会删
- **不可撤销**：如果导入后你给某些行加过备注或改过分类，它们会一起丢失
- 不影响 GitHub 上的任何东西
- 批次不存在（或不属于当前用户）返回 `404`；对同一批次重复调用，第二次也是 `404`

---

## 年度报告

### `GET /api/report/year`

返回某一年收藏的统计口径，供前端绘制分享卡片。需要登录。

**受开关控制**：`ENABLE_YEAR_REPORT=true` 且 `PUBLIC_BASE_URL` 非空时才开放，否则一律返回 `404`（不区分「未登录」与「功能关闭」之外的信息）。

| 参数 | 必填 | 说明 |
| --- | --- | --- |
| `year` | 否 | 目标年份，缺省或非法值回落当前年；超出 `2008–2100` 返回 `400` |

年份按**东八区自然年**划分：Star 在库里是 UTC 瞬时，北京时间 1 月 1 日 00:30 收藏的仓库属于当年，不会因 UTC 换算落到上一年。

```json
{ "data": {
    "year": 2026, "total": 23, "kept": 23,
    "active_days": 21, "longest_streak": 1,
    "busiest_day": "2026-01-22", "busiest_count": 2,
    "months": [5, 0, 4, 1, 0, 3, 3, 1, 1, 2, 3, 0],
    "languages": [{ "label": "TypeScript", "count": 9 }],
    "categories": [{ "label": "ai", "count": 13 }],
    "uncategorized": 2, "sum_stars": 944032,
    "top_repo": { "full_name": "openclaw/openclaw", "stargazers": 395172 },
    "first_repo": { "full_name": "co-pine/ai-excalidraw", "starred_at": "2026-01-05" } } }
```

| 字段 | 说明 |
| --- | --- |
| `total` / `kept` | 当年收藏数 / 其中至今仍在库的数量 |
| `active_days` / `longest_streak` | 有收藏动作的天数 / 最长连续天数 |
| `busiest_day` / `busiest_count` | 单日收藏最多的日期与数量；`total=0` 时为空字符串与 `0` |
| `months` | 固定 12 个桶，1 月起 |
| `languages` / `categories` | 各取前 5 名 |
| `uncategorized` | **剩余桶**：既包含尚未分类的仓库，也包含被前 5 名截断掉的小分类。`categories + uncategorized` 恒等于 `total`，卡片据此保证色条铺满整条 |

---

GitHub 没有官方的 trending API，这两个接口读取**官方 Trending 页面**并解析成结构化数据。服务端按周期缓存 10 分钟，多个访客共享同一份快照，不会每次请求都去打 GitHub。

### `GET /api/trending`

返回某个周期的 Star 增长榜前十（`limit` 可放宽到 25）。

| 参数 | 必填 | 说明 |
| --- | --- | --- |
| `period` | 是 | `daily` / `weekly` / `monthly`，其他值返回 `400` |
| `limit` | 否 | 1–25，默认 10 |

```jsonc
{
  "data": {
    "period": "daily",
    "fetched_at": "2026-11-25T11:04:00+08:00",
    "can_star": true,          // 当前授权的 GitHub token 是否带 public_repo
    "scope_hint": "",          // can_star=false 时的可操作提示
    "items": [
      {
        "rank": 1,
        "full_name": "elementalsouls/Claude-BugHunter",
        "owner": "elementalsouls",
        "name": "Claude-BugHunter",
        "description": "A Claude Code skill bundle for bug hunting…",
        "language": "Python",
        "language_color": "#3572A5",
        "stars": 21613,        // 总 Star 数
        "gained": 1826,        // 本周期新增
        "html_url": "https://github.com/elementalsouls/Claude-BugHunter",
        "in_library": false    // 是否已在本人的仓库库中（本地查询，不消耗 GitHub 配额）
      }
    ]
  }
}
```

> GitHub 自身的排序是私有热度分，**不严格等于新增 Star 数**，所以榜单顺序以 GitHub 页面为准，`rank` 即页面上从上到下的位置。
>
> 上游页面无法解析时返回 `502`；若已有旧快照，则继续返回旧数据而不是报错。

### `POST /api/trending/star`

代表当前登录用户在 GitHub 上加星 / 取消加星，并同步更新本地记录的 `starred` 状态。

```jsonc
// 请求
{ "full_name": "owner/repo", "starred": true } // starred=false 表示取消
// 响应
{ "data": { "full_name": "owner/repo", "starred": true } }
```

| 状态 | 场景 |
| --- | --- |
| `400` | `full_name` 不是 `owner/repo` 形式，或缺少 `starred` |
| `401` | 存储的 GitHub token 已失效，需要重新登录 |
| `403` | 授权缺少 `public_repo`，或触达 GitHub 限流 |
| `404` | 仓库不存在 / 已转私有 |
| `502` | 其他 GitHub 调用失败 |

**权限要求**：加星属于写操作，OAuth 必须带 `public_repo`。把 `.env` 里的 `GITHUB_SCOPES` 设为 `read:user public_repo` 后**重新登录**才会生效（旧 token 的范围不会自动扩大）。未具备该范围时，`GET /api/trending` 会返回 `can_star: false` 与 `scope_hint`，前端据此禁用按钮。

### `POST /api/trending/summary`

给星榜中的仓库生成 AI 简介，供鼠标悬浮时展示。排行榜里的仓库不一定在用户的收藏里，所以简介**按仓库全名缓存、所有用户共享**：谁先看谁付模型费用，之后所有人都是缓存命中。若该仓库同时存在于当前用户的收藏中，生成结果会自动写回该行，后续在仓库卡片上悬浮也是命中。

```jsonc
// 请求
{
  "full_name": "owner/repo",
  "description": "页面上的官方描述，仅作提示词素材，超过 400 字会被截断",
  "language": "Shell",
  "stars": 325000,
  "refresh": false          // true 强制重新生成
}
// 响应
{
  "data": {
    "cached": false,        // true 表示命中缓存，没调用模型
    "summary": {
      "tagline": "一句话定位",
      "summary": "60-120 字的简介",
      "highlights": ["要点一", "要点二", "要点三"],
      "audience": "适合谁用"
    },
    "generated_at": "2026-11-25T13:40:00Z"   // 仅命中缓存时返回
  }
}
```

| 状态 | 场景 |
| --- | --- |
| `400` | JSON 非法，或 `full_name` 不是 `owner/repo` 形式 |
| `401` | 未登录 |
| `503` | 未配置 `DEEPSEEK_API_KEY` |
| `502` | DeepSeek 调用或结果解析失败 |

同一仓库的并发请求在服务端串行化（按全名加锁），所以快速来回悬浮不会重复计费。README 读取失败（404 / 私有）不算错误，简介会只依据元数据生成。

---

## 标签

### `GET /api/tags`

```json
{
  "data": {
    "items": [
      { "id": 1, "user_id": 1, "name": "前端", "color": "#38bdf8", "created_at": "...", "count": 12 }
    ]
  }
}
```

`count` 是该标签下属于当前用户的仓库数量。

### `POST /api/tags`

```json
// 请求
{ "name": "必读源码", "color": "#4ade80" }
// 响应
{ "data": { "id": 3, "user_id": 1, "name": "必读源码", "color": "#4ade80", "created_at": "...", "count": 0 } }
```

`name` 必填、去空格后不超过 30 个字符；`color` 省略时默认 `#38bdf8`。同一用户下同名标签返回 `409`。

### `PATCH /api/tags/{id}`

```json
{ "name": "新名字", "color": "#fbbf24" }
```

两个字段都可选，传空字符串表示不修改该项。

### `DELETE /api/tags/{id}`

删除标签并自动从所有仓库上解除关联。

```json
{ "data": { "ok": true } }
```

---

## 快速自测

```bash
# 健康检查
curl http://localhost:8080/api/health

# 前端配置
curl http://localhost:8080/api/config

# 浏览器登录后从 DevTools 复制 Cookie，再调用需登录接口
curl -b 'starfolio_session=<cookie>' http://localhost:8080/api/me
curl -b 'starfolio_session=<cookie>' -X POST http://localhost:8080/api/repositories/sync
curl -b 'starfolio_session=<cookie>' 'http://localhost:8080/api/repositories?q=go&language=Go&page_size=5'
curl -b 'starfolio_session=<cookie>' -H 'Content-Type: application/json' \
  -d '{"name":"工具链","color":"#a78bfa"}' http://localhost:8080/api/tags

# Trending 星榜（daily / weekly / monthly）
curl -b 'starfolio_session=<cookie>' 'http://localhost:8080/api/trending?period=daily&limit=10'
curl -b 'starfolio_session=<cookie>' -H 'Content-Type: application/json' \
  -d '{"full_name":"obra/superpowers","starred":true}' http://localhost:8080/api/trending/star
```
