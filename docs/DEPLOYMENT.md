# 部署文档 · Starfolio

## 1. 部署要求

| 场景 | 需要什么 |
| --- | --- |
| **运行**（生产） | 只有编译好的 `starfolio` 二进制 + `web/dist` 静态目录 + 一个可写的数据目录 |
| **从源码构建** | Go 1.23+、Node.js 18+（推荐 22）、npm |
| **Docker 部署** | Docker + Docker Compose v2 |
| **SQLite** | 无需安装任何东西；纯 Go 驱动，无 CGO、无系统库 |
| **MySQL（可选）** | MySQL 8.0+（或兼容 MariaDB），预先建好数据库 |
| **GitHub** | 一个 OAuth App，回调地址与 `GITHUB_REDIRECT_URL` 完全一致 |

运行时镜像不依赖 Go、Node、gcc 或系统 SQLite 库。默认监听 `8080`。

**自动同步**：调度器跑在服务进程内，不需要额外配置 cron 或 systemd timer。但它是**单进程内**的设计，请确保只运行一个实例（`docker compose` 不要 `scale`，systemd 不要起多份）；多副本会让每个实例都扫到同一批到期账号，重复消耗 GitHub 配额。服务重启后调度器随之恢复，`last_run_at` 存在数据库里，重启不会让已到期的账号跳过一轮。

**端口与防火墙**：只需开放 `8080`（或反向代理的 443）。不需要额外开放数据库端口，SQLite 是本地文件；使用独立 MySQL 时数据库端口不必对公网开放。

---

## 2. 部署前必做：OAuth App 与 `.env`

1. 在 <https://github.com/settings/developers> 创建 OAuth App：
   - Homepage URL：`https://你的域名`
   - Authorization callback URL：`https://你的域名/api/auth/callback`
2. `cp .env.example .env`，至少填写：

```dotenv
GITHUB_CLIENT_ID=...
GITHUB_CLIENT_SECRET=...
GITHUB_REDIRECT_URL=https://你的域名/api/auth/callback
SESSION_SECRET=<openssl rand -hex 32 的输出>
COOKIE_SECURE=true
```

> `SESSION_SECRET` 必须固定且保密。留空时服务会用临时密钥，每次重启都会让所有人重新登录。
> `GITHUB_REDIRECT_URL` 必须与 OAuth App 里填的**逐字符一致**，否则 GitHub 会报 `redirect_uri_mismatch`。

---

## 3. 方式一：本地 / 裸机二进制（最简单）

```bash
make build                 # 前端构建到 web/dist，后端编译到 bin/starfolio
mkdir -p data
./bin/starfolio            # 读取当前目录的 .env
```

目录布局必须保持：

```
/app/starfolio/
├── bin/starfolio
├── web/dist/              # 与 STATIC_DIR 对应
├── data/                  # SQLite 文件所在（自动创建）
├── logs/                  # 日志（自动创建，按天子目录）
└── .env
```

跨目录启动时用绝对路径更稳妥：

```dotenv
STATIC_DIR=/app/starfolio/web/dist
DB_DSN=/app/starfolio/data/starfolio.db
```

验证：

```bash
curl http://localhost:8080/api/health
# {"data":{"product":"Starfolio","status":"ok"}}
```

### systemd 单元

`/etc/systemd/system/starfolio.service`：

```ini
[Unit]
Description=Starfolio
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
User=starfolio
WorkingDirectory=/app/starfolio
ExecStart=/app/starfolio/bin/starfolio
Restart=always
RestartSec=5
EnvironmentFile=/app/starfolio/.env
NoNewPrivileges=true
PrivateTmp=true
ProtectSystem=strict
ReadWritePaths=/app/starfolio/data

[Install]
WantedBy=multi-user.target
```

```bash
sudo systemctl daemon-reload
sudo systemctl enable --now starfolio
sudo journalctl -u starfolio -f
```

---

## 4. 方式二：Docker / Docker Compose（推荐）

多阶段构建：Node 编译前端 → Go 编译纯静态二进制 → Alpine 运行时镜像。

```bash
cp .env.example .env      # 填好 OAuth 与 SESSION_SECRET
make docker               # 等价于 docker compose up -d --build
docker compose logs -f
docker compose down       # 停止（数据卷保留）
```

要点：

- `starfolio-data` 命名卷保存 SQLite 文件，容器重建不丢数据
- `.env` 中的变量由 Compose 插值后注入容器，**不会**被打包进镜像（已在 `.dockerignore` 排除）
- SQLite 路径在容器内固定为 `/app/data/starfolio.db`，由 `DB_DSN_CONTAINER` 控制
- 内置 `HEALTHCHECK` 请求 `/api/health`

**自定义端口**：修改 `docker-compose.yml` 的 `ports`，例如 `"3000:8080"`，同时同步更新 `.env` 的 `GITHUB_REDIRECT_URL`（路径仍是 `/api/auth/callback`）。

---

## 5. 方式三：HTTPS 反向代理（Nginx）

服务本身只说 HTTP，由 Nginx 终止 TLS：

```nginx
server {
    listen 443 ssl http2;
    server_name stars.example.com;

    ssl_certificate     /etc/ssl/stars.example.com.crt;
    ssl_certificate_key /etc/ssl/stars.example.com.key;

    client_max_body_size 1m;

    location / {
        proxy_pass         http://127.0.0.1:8080;
        proxy_http_version 1.1;
        proxy_set_header   Host              $host;
        proxy_set_header   X-Forwarded-For   $proxy_add_x_forwarded_for;
        proxy_set_header   X-Forwarded-Proto $scheme;
        proxy_read_timeout 300s;   # 全量同步可能较久
    }
}

server {
    listen 80;
    server_name stars.example.com;
    return 301 https://$host$request_uri;
}
```

对应 `.env`：

```dotenv
GITHUB_REDIRECT_URL=https://stars.example.com/api/auth/callback
COOKIE_SECURE=true
```

`proxy_read_timeout` 建议 ≥ 300 秒，避免 Star 数量很多时同步被代理提前断开（服务端 `WriteTimeout` 为 5 分钟）。

---

## 6. 使用 MySQL

先建库：

```sql
CREATE DATABASE starfolio CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci;
```

本地 / 裸机：

```dotenv
DB_DRIVER=mysql
DB_DSN=user:password@tcp(127.0.0.1:3306)/starfolio?charset=utf8mb4&parseTime=True&loc=Local
```

Docker Compose（启用内置 MySQL 服务）：

```dotenv
DB_DRIVER=mysql
DB_DSN_CONTAINER=root:starfolio@tcp(mysql:3306)/starfolio?charset=utf8mb4&parseTime=True&loc=Local
MYSQL_ROOT_PASSWORD=换成强密码
```

```bash
docker compose --profile mysql up -d --build
```

> 注意 `DB_DSN`（本机用）和 `DB_DSN_CONTAINER`（容器内用）是两个变量：前者给 `go run` 用，后者给 Compose 用。
> 表结构由 `AutoMigrate` 自动创建，无需手工导入 SQL。切换数据库不会迁移已有数据，需自行导出导入。

---

## 7. 数据、备份与升级

**SQLite 备份**

```bash
# 方式一：直接拷贝（建议先停服，或用 sqlite3 的在线备份）
sqlite3 data/starfolio.db ".backup /backup/starfolio-$(date +%F).db"

# 方式二：停服后打包
docker compose down
tar czf starfolio-backup.tar.gz data/ .env
```

**MySQL 备份**

```bash
mysqldump -u root -p starfolio > starfolio-$(date +%F).sql
```

**升级**

```bash
git pull
make build           # 或 make docker
# 重启服务；AutoMigrate 只增不删，兼容旧表
```

**健康检查**：`GET /api/health`；容器已配置自动 healthcheck。

**日志**：每条请求一行结构化日志，同时输出到 stdout 和 `logs/` 下的文件（`LOG_DIR` 可改）。目录按天、文件按小时切分，无需外部 logrotate：

```
/app/starfolio/logs/
└── 2026-11-23/
    ├── 09.log
    └── 21.log            # LOG_ROTATE=hour（默认）
```

- `LOG_ROTATE=day` 改为 `logs/2026-11-23/app.log`，每天一个文件；目录与文件在跨期后首次写入时自动创建
- `LOG_LEVEL` 控制最低级别；2xx/3xx 为 `INFO`、4xx 为 `WARN`、5xx 为 `ERROR`，失败请求在同一行带 `err` 原因
- 只记录白名单查询参数；OAuth `code` / `state`、GitHub token、Cookie 均不落盘
- 容器：`docker compose logs -f`（stdout）＋ 持久化卷 `starfolio-logs` 挂载到 `/app/logs`；systemd：`journalctl -u starfolio -f`
- 日志目录所在磁盘必须可写（启动时会创建并校验）；历史文件不会自动清理，建议 `find logs/ -name '*.log' -mtime +30 -delete`
- systemd 运行时，日志文件属主需与 `User=` 一致，或把 `LOG_DIR` 指向该用户可写的绝对路径

---

## 8. 安全清单

- [ ] `SESSION_SECRET` 使用 `openssl rand -hex 32` 生成并固定保存
- [ ] `.env` 权限收紧（`chmod 600 .env`），且确认没有被提交进 git
- [ ] HTTPS 部署时 `COOKIE_SECURE=true`、`GITHUB_REDIRECT_URL` 为 `https://`
- [ ] OAuth App 的 Client Secret 只存在 `.env` / 密钥管理系统中
- [ ] 数据库文件 / 数据卷只有服务账号可读写（里面存着加密的 token）
- [ ] 若不需要多账号，可在反向代理层再加一层访问控制
- [ ] 定期备份 `data/` 或 MySQL
- [ ] 定期归档 / 清理 `logs/`（默认保留全部历史文件）

> 数据库里存的是 **AES-GCM 加密后** 的 GitHub token 和会话 ID 的哈希，即使文件泄露也不会直接暴露明文 token。但密钥 `SESSION_SECRET` 泄露则等价于 token 泄露，务必保密。

---

## 9. 故障排查

| 现象 | 原因与处理 |
| --- | --- |
| 打开页面只有「前端尚未构建」提示 | 执行 `make web`；或检查 `STATIC_DIR` 是否指向含 `index.html` 的目录 |
| 登录页显示「等待配置 GitHub OAuth」 | `.env` 缺少 `GITHUB_CLIENT_ID` / `GITHUB_CLIENT_SECRET`，填好后重启 |
| GitHub 报 `redirect_uri_mismatch` | `GITHUB_REDIRECT_URL` 与 OAuth App 回调地址不一致（含协议、端口、结尾斜杠） |
| 回调后回到首页仍显示登录 | 检查 `COOKIE_SECURE` 与是否 HTTPS；检查浏览器是否拦截了 Cookie |
| 每次重启都要重新登录 | 没有设置 `SESSION_SECRET` |
| 同步返回 502 | 查看服务日志：多为 GitHub 限流 / 网络不通 / token 失效，重新登录可刷新 token |
| 同步很慢或超时 | Star 多时分页较久；调大 Nginx `proxy_read_timeout` 至 300s 以上 |
| 自动同步一直不跑 | 确认面板开关已开；日志里应有 `auto sync scheduler started`。若 `last_message` 提示会话过期，重新登录即可（自动同步借用最新登录会话的 token） |
| 自动同步报 403 / 429 | GitHub 限流。把间隔调大（Star 上千时建议 ≥15 分钟），或降低同步频率 |
| MySQL 连不上 | 确认 DSN 含 `parseTime=True`，且数据库已创建、账号有建表权限 |
| 端口被占用 | 修改 `PORT`，并同步修改 `GITHUB_REDIRECT_URL` 与 OAuth App 回调地址 |
