# 服务器环境说明（历史记录：8.141.98.225）

> **这个 IP 现在不是本项目的部署目标。** 该机器上跑着用户的其它业务（Dify 全家桶等），
> 教学项目已于 2026-10-18 完全移除（服务、`/opt/mall-backend`、`mall` 库与账号、`mall-redis` 容器）。
>
> 这份文档保留的价值是：**一份小内存机器上装 Go + MySQL + Redis 的完整可复现步骤**，
> 可以照搬到任意新服务器（把 IP 换掉即可）。其中「机器现状」一节写的是那台机器的实况，
> 新机器大概率比它宽裕，那么 swap、MariaDB 调优那两步可以按实际情况省略。
>
> 两处**故意留在了那台机器上**（因为它们修的是那台机器原有的 OOM 问题，不是本项目的需求）：
> `/swapfile`（2 GB）与 `/etc/my.cnf.d/99-mall-tuning.cnf`（MariaDB 小内存配置）。

> 记录 2026-10-17 这次装机的全部动作、关键参数和已知风险。换机器时照这份文档可以复现。

## 一、机器现状（装机前）

| 项 | 值 |
|---|---|
| 系统 | Alibaba Cloud Linux 3（Anolis，RHEL 8 系）x86_64 |
| 规格 | 2 vCPU / **1.87 GB 内存** / 40 GB 磁盘（已用 78%） |
| 已有 | Docker 26.1.3 + Compose v2.27.0、nginx（80/443）、Dify 全家桶 13 个容器、physics-lab（node:3001） |
| Swap | **无** |
| 内存实况 | 可用仅 **130 MB**，`dmesg` 里持续出现 OOM kill |

### 装机前最严重的问题

MariaDB 虽然装了，但处于**无限崩溃重启**状态：

```
NRestarts=174058          # 重启了 17 万次
Process: ExecStart=/usr/libexec/mysqld ... (code=killed, signal=KILL)
```

原因是默认配置的内存需求超过了这台机器的余量，每次启动几秒内就被 OOM killer 杀掉，systemd 再拉起，无限循环。**这个循环本身也在持续消耗 CPU 和 IO。**

---

## 二、这次做了什么

### 1. 加了 2 GB swap（最关键的一步）

```bash
dd if=/dev/zero of=/swapfile bs=1M count=2048
chmod 600 /swapfile && mkswap /swapfile && swapon /swapfile
echo '/swapfile none swap sw 0 0' >> /etc/fstab
# /etc/sysctl.d/99-mall-tuning.conf
vm.swappiness = 20
vm.vfs_cache_pressure = 50
vm.overcommit_memory = 1
```

效果：可用内存从 130 MB 恢复到 300~670 MB，MariaDB 才具备了「能活下来」的条件。

> 注意：swap 是**止痛药不是解药**。它让 1.8G 的机器能跑 1.8G 的活，但一旦真正吃满，全机都会卡。见第六节。

### 2. 把 MariaDB 调成「小内存模式」

文件：`/etc/my.cnf.d/99-mall-tuning.cnf`

| 参数 | 默认 | 现在 | 原因 |
|---|---|---|---|
| `innodb_buffer_pool_size` | 128M | **64M** | 最大内存头 |
| `max_connections` | 151 | **30** | 每个连接都预留缓冲 |
| `performance_schema` | 部分开启 | **OFF** | 占几十 MB，教学项目用不上 |
| `key_buffer_size` | 128M | **8M** | MyISAM 用不到 |
| `sort/read/join_buffer_size` | 256K~2M | **512K** | 都是 per-connection |
| `bind-address` | 未指定 | **127.0.0.1** | 绝不对外暴露 3306 |

顺带开了慢查询日志（`long_query_time=1`），第 5 周讲索引时可以直接用。

结果：MariaDB 从「0 秒活」变成稳定运行，`NRestarts=0`。

### 3. 装了 Redis（用容器，不用 dnf）

`dnf install redis` **被 OOM kill 掉了**（dnf 是 Python 程序，峰值要 500MB）。改用 Docker，且复用了本地已有的 `redis:6-alpine` 镜像（Dify 拉的），零下载：

```bash
docker run -d --name mall-redis --restart unless-stopped \
  --memory 96m --memory-swap 128m \
  -p 127.0.0.1:6379:6379 \
  redis:6-alpine redis-server --maxmemory 64mb --maxmemory-policy allkeys-lru \
  --appendonly no --save ""
```

`--save ""` + `--appendonly no`：纯缓存用途，不做持久化，也就不会有 fork 带来的内存峰值。

### 4. 建库建账号

```sql
CREATE DATABASE mall CHARACTER SET utf8mb4 COLLATE utf8mb4_general_ci;
CREATE USER 'mall'@'127.0.0.1' IDENTIFIED BY '<随机>';
GRANT ALL ON mall.* TO 'mall'@'127.0.0.1';
```

**没有用 root**。root 保持 unix_socket 认证（只能在机器上 `mysql` 直连），应用用专用账号，最小权限。

密码存在 `/opt/mall-backend/.env.db.pass`（600）。

### 5. 部署应用

服务器上**没有装 Go**——`go build` 峰值内存 1G+，这台机器扛不住，会重演 dnf 被杀的剧情。
所以走**本地交叉编译 + 上传二进制**：

```bash
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o mall-server-linux ./cmd/server
scp mall-server-linux root@8.141.98.225:/opt/mall-backend/
```

用 `deploy/deploy.sh` 一条命令搞定（测试 → 编译 → 上传 → 重启 → 健康检查）。

systemd 托管，带 `MemoryMax=192M`：万一内存泄漏，牺牲它自己，不连累同机的 Dify。

---

## 三、装完之后的清单

| 组件 | 版本 | 位置 | 端口 | 常驻内存 |
|---|---|---|---|---|
| MariaDB | 10.5.29 | systemd `mariadb` | 127.0.0.1:3306 | ~90 MB |
| Redis | 6-x (容器) | `docker mall-redis` | 127.0.0.1:6379 | ~3 MB |
| mall-backend | 自建 | systemd `mall-backend`，`/opt/mall-backend` | **127.0.0.1:8080** | ~25 MB |
| Docker / Compose | 26.1.3 / v2.27.0 | 系统自带 | — | — |
| git | 系统自带 | — | — | — |

应用目录：

```
/opt/mall-backend/
├── mall-server-linux      # 主程序
├── mall-seed-linux        # 灌数据的独立程序
├── .env                   # 全部配置（600，含 JWT_SECRET 和 DB 密码）
└── .env.db.pass           # 只有数据库密码（600）
```

### 常用命令

```bash
systemctl status mall-backend          # 看状态
journalctl -u mall-backend -f          # 跟日志
journalctl -u mall-backend -n 100      # 最近 100 行
systemctl restart mall-backend         # 重启
systemctl stop mall-backend            # 停

docker logs mall-redis                 # Redis 日志
docker exec -it mall-redis redis-cli   # Redis 命令行

mysql -h 127.0.0.1 -u mall -p mall     # 数据库（密码见 .env.db.pass）
docker stats --no-stream               # 看各容器内存
free -m; swapon --show                 # 看内存和 swap
```

从本机访问接口（因为只监听 127.0.0.1）：

```bash
ssh -L 8080:127.0.0.1:8080 root@8.141.98.225
curl localhost:8080/healthz
```

---

## 四、自测结果（2026-10-17 14:44）

| 测试 | 期望 | 实际 |
|---|---|---|
| `GET /healthz` | 200 | ✅ `{"env":"prod","status":"ok"}` |
| `GET /api/v1/categories` | 200 + 5 条 | ✅ |
| `GET /api/v1/products` | 501 + 提示 W5 | ✅ |
| `POST /api/v1/categories` | 201 + 入库 | ✅ |
| `POST` 空 name | 400 + 校验详情 | ✅ |
| 不存在的路径 | 404 | ✅ |
| 响应头 `X-Request-Id` | 存在 | ✅ |
| 建表 | 6 张表 | ✅ `categories/products/users/cart_items/orders/order_items` |
| 种子数据 | 50 条（45 在售 5 下架） | ✅ |
| 联合唯一索引 | `uk_user_product(user_id, product_id)` | ✅ |
| 金额字段类型 | `bigint` 不是 float | ✅ |

---

## 五、为什么是 MariaDB 10.5 而不是 MySQL 8

| | MariaDB 10.5 | MySQL 8 |
|---|---|---|
| 常驻内存（调优后） | ~90 MB | ~350 MB |
| 这台机器能不能扛 | 能 | 大概率再进 OOM 循环 |
| 本项目用到的功能 | 完全兼容 | 完全兼容 |

差异点（本项目都不涉及）：MySQL 8 的 `utf8mb4_0900_ai_ci` 排序规则、`JSON` 函数细节、窗口函数语法微差、`caching_sha2_password`。

**影响**：她本地用 docker-compose 起的是 MySQL 8，服务器上是 MariaDB 10.5。为了让两边不出现诡异差异，`.env.example` 里的字符集显式写了 `utf8mb4`，模型里也没有用任何 MariaDB 不支持的语法。真遇到两边行为不一致，优先怀疑排序规则和版本。

---

## 六、已知风险（重要）

1. **这台机器内存长期在临界点。**
   Dify 13 个容器 + next-server + 若干 gunicorn/flask 已经吃掉 1.7 GB。加 swap 只是让系统不再频繁 OOM，并没有解决「东西太多」。
   **建议**：① 阿里云控制台把内存升到 4 GB（2 核 4G，需重启）；② 或者把 Dify 那套迁走。教学项目跑得动，但它不该和一堆生产服务挤在一起。

2. **8080 只监听本机，没有对外暴露。**
   这是故意的：第 6 周鉴权还没做，`POST /api/v1/categories` 现在是裸奔的，暴露到公网等于让人随便写数据。等 W6 做完鉴权、W11 再挂 nginx + HTTPS，那时才对外。

3. **`AUTO_MIGRATE=true` 还开着。**
   第一次部署用它建了表。等她学会写迁移脚本（W5）后要改成 `false`，否则某次改模型可能悄悄改掉线上表结构。

4. **没有自动备份。**
   教学数据丢了无所谓，但如果要开始录真实数据，记得加 `mysqldump` 定时任务（W11 的内容）。

5. **没有改动原有服务。**
   Dify、nginx、physics-lab 全部未动。唯一的影响是加了 swap 和调了 MariaDB——而 MariaDB 在装机前本来就是死的，不存在「影响到别的业务」。

---

## 七、从零复现（换服务器时照这个走）

```bash
# 1. swap
dd if=/dev/zero of=/swapfile bs=1M count=2048 && chmod 600 /swapfile
mkswap /swapfile && swapon /swapfile
echo '/swapfile none swap sw 0 0' >> /etc/fstab

# 2. MariaDB
dnf install -y mariadb-server
cp deploy/my.cnf /etc/my.cnf.d/99-mall-tuning.cnf   # 仓库里那份
systemctl enable --now mariadb

# 3. 建库
mysql -e "CREATE DATABASE mall CHARACTER SET utf8mb4 COLLATE utf8mb4_general_ci;"

# 4. Redis
docker run -d --name mall-redis --restart unless-stopped \
  --memory 96m -p 127.0.0.1:6379:6379 redis:7-alpine \
  redis-server --maxmemory 64mb --maxmemory-policy allkeys-lru --save ""

# 5. 应用
mkdir -p /opt/mall-backend
cp deploy/mall-backend.service /etc/systemd/system/
# 写 /opt/mall-backend/.env（见 .env.example），然后
systemctl enable --now mall-backend

# 6. 之后每次发版
./deploy/deploy.sh
```

---

# 附：当前部署机 8.137.199.18（2026-10-18）

上一台（8.141.98.225）是另一个业务的生产机，已按要求把本项目移走。当前用的是这台。

## 这台的实际情况

| 项 | 值 |
|---|---|
| 系统 | Alibaba Cloud Linux 3 (OpenAnolis) x86_64，内核 5.10 |
| 规格 | 2 vCPU / **1.8 GB 内存** / 40 GB 盘（用 19%） |
| 内存余量 | 已用 626 MB，可用 **1.2 GB**（比上一台宽裕得多，所以不需要 swap） |
| **已有业务（不能碰）** | nginx 80/443 服务 `xiaoyi.homes` → node `real-estate-mini-program` (3000)；MariaDB 10.5 在 3306，库 `real_estate`（7 张表） |
| 已有软件 | nginx、MariaDB 10.5.29、curl；**没有** Docker、Redis、Go、git |

## 和上一台的做法区别

1. **不装 Docker、不装 MySQL。** MariaDB 已经在跑且有余量，直接复用：只新建 `mall` 库 + `mall@127.0.0.1` 专用账号。装 Docker 纯属给别人的机器添负担。
2. **不动 MariaDB 配置。** 上一台改 `my.cnf` 是因为它被 OOM 打到崩溃循环；这台 RSS 只有 79 MB，没有任何必要调参。
3. **不装 Redis**（`REDIS_ADDR=` 留空）。缓存逻辑本身是可选的，第 9 周讲到再装。
4. **不用 root 跑服务。** 建系统用户 `mallapp`（nologin），`.env` 归它所有（600），unit 里再加 `ProtectSystem=full` / `ProtectHome` / `PrivateTmp` / `NoNewPrivileges`。

## 实际执行的步骤

```bash
# 1. 建库 + 专用账号（密码随机 32 位 hex，存 /opt/mall-backend/.env.db.pass，600）
mysql -e "CREATE DATABASE mall CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci;
  CREATE USER 'mall'@'127.0.0.1' IDENTIFIED BY '<random>';
  GRANT ALL PRIVILEGES ON mall.* TO 'mall'@'127.0.0.1'; FLUSH PRIVILEGES;"

# 2. 本地交叉编译 + 上传（这台也没装 Go，服务器上 build 没必要）
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o /tmp/mall-server-linux ./cmd/server
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o /tmp/mall-seed-linux  ./scripts/seed
scp /tmp/mall-{server,seed}-linux root@8.137.199.18:/opt/mall-backend/

# 3. 写 /opt/mall-backend/.env —— 注意 APP_ENV=prod、HTTP_ADDR=127.0.0.1:8080、REDIS_ADDR 留空
#    .env 里 DSN 含括号，**不能用 source 读取**，要逐行解析：
while IFS= read -r line; do case "$line" in ''|\#*) continue;; esac; export "${line%%=*}=${line#*=}"; done < .env

# 4. 灌种子数据（只需一次；重复跑会插重复商品）
./mall-seed-linux

# 5. 装服务
cp deploy/mall-backend.service /etc/systemd/system/
systemctl enable --now mall-backend

# 6. 以后发版
make deploy HOST=root@8.137.199.18
```

## 验收结果（2026-10-18）

| 检查 | 结果 |
|---|---|
| 建表 | 6 张（categories / products / users / cart_items / orders / order_items） |
| 金额字段 | `bigint(20)` ✅ |
| `uk_user_product` | 联合唯一索引存在 ✅ |
| 种子数据 | 50 商品（45 在售 / 5 下架）、5 分类 ✅ |
| `/healthz` | 200 `{"env":"prod","status":"ok"}` |
| 分类列表 | 200，返回 5 条 ✅ |
| 商品列表 | **501** + 「该接口尚未实现：商品列表…」✅ |
| 创建分类 | 201 且入库 ✅ |
| 参数校验 | 400 + 具体字段错误 ✅ |
| 未知路由 | 404 ✅ |
| `X-Request-Id` | 存在 ✅ |
| 常驻内存 | **7 MB**，`NRestarts=0` |

**邻居服务确认未受影响**：`xiaoyi.homes` HTTPS 仍 200、node 进程仍在（pid 201432）、`real_estate` 7 张表完好、MariaDB `NRestarts=0`。

## 踩到的一个坑（值得记住）

第一次上传后 `mall-seed-linux` 一跑就 `Segmentation fault`（exit 139），而 `mall-server-linux` 正常。

原因不是代码，是**上传被中断**：服务器上那个文件只有 1.6 MB，本地是 8.8 MB —— scp 在上一条命令被 SIGTERM 打断时只传了一半。

**教训**：传完二进制要对比大小/md5，别直接运行。`scp` 没报错不等于传完整了。

第二个：`make deploy` 第一次跑报 `scp: dest open "...mall-server-linux": Failure`。
原因是 **Linux 不允许覆盖正在执行的二进制**（`ETXTBSY`）。`deploy.sh` 已改成「传 `.new` → 校验 md5 → `mv` 原子替换 → 重启」，替换失败时线上仍是旧版本，不会出现半新半旧。

## 遗留事项

- **对外访问**：8080 只绑 `127.0.0.1`，从外面看不了。临时用 `ssh -L 8080:127.0.0.1:8080 root@8.137.199.18`；如果要长期给域名，再给 nginx 加一个 vhost（需要动那台机器上别人在用的 nginx，先确认）。
- **MariaDB 3306 对外监听**（`*:3306`）：这是装机前就存在的状况，不是我改的。建议只留 `127.0.0.1`，但改之前要确认 `real_estate` 那边没有远程连接。
- **Redis 未装**：第 9 周前装上即可。
