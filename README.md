# mall-backend

一个用 Go 写的商城后端骨架。**骨架的意思是：地基、水电、承重墙都打好了，房间要你自己隔。**

- 已经能用：服务启动、优雅关闭、日志、统一响应、错误码、数据库连接、分类模块（完整样板）、测试框架
- 还没写：商品、用户、鉴权、购物车、订单、支付、缓存、后台 —— 这些是你要写的

每周做什么，看 [docs/ROADMAP.md](docs/ROADMAP.md)。

---

## 5 分钟跑起来

```bash
# 1. 起数据库（需要先装 Docker Desktop）
docker compose up -d

# 2. 配置
cp .env.example .env

# 3. 建表 + 灌 50 条测试数据
make seed

# 4. 启动
make run
```

另开一个终端验证：

```bash
curl -s localhost:8080/healthz
# {"env":"dev","status":"ok"}

curl -s localhost:8080/api/v1/categories
# {"code":0,"message":"ok","data":[...]}

curl -s localhost:8080/api/v1/products
# {"code":50001,"message":"该接口尚未实现：商品列表：分页 + 分类筛选 + 关键词 + 价格排序",...}
```

最后那条 501 就是你的待办清单。**每实现一个接口，它就少一条。**

---

## 目录结构

```
.
├── cmd/server/main.go          程序入口：装配依赖 + 启动 + 优雅关闭
├── internal/
│   ├── config/                 配置（环境变量）
│   ├── model/                  表结构定义（GORM model）
│   ├── dto/                    接口入参出参（不是 model）
│   ├── repository/             数据访问层：只写 SQL，不做业务判断
│   ├── service/                业务层：所有规则都在这里
│   ├── handler/                HTTP 层：解析参数 → 调 service → 写响应
│   ├── middleware/             中间件：日志、recover、CORS、鉴权
│   └── router/router.go        全项目唯一的接口清单
├── pkg/                        可复用的通用包
│   ├── response/               统一响应格式
│   ├── errcode/                错误码表
│   ├── money/                  金额类型（int64 分）
│   ├── db/  cache/  logger/    基础设施封装
├── scripts/seed/               造测试数据的独立小程序
├── docs/ROADMAP.md             每周任务清单
├── docker-compose.yml          本地 MySQL + Redis
├── Dockerfile                  生产镜像（多阶段构建）
└── Makefile                    常用命令
```

**为什么这么分？** 一句话：让「改一个地方」时你不必读完全部代码。

| 你改的是 | 只改这一层 | 举例 |
|---|---|---|
| 表结构 | `model` | 商品加一个 `brand` 字段 |
| SQL / 查询 | `repository` | 商品列表要按销量排序 |
| 业务规则 | `service` | 库存不足时不允许下单 |
| 接口参数 | `dto` + `handler` | 列表接口加一个 `min_price` 筛选 |
| 接口地址 | `router` | 把 `/products` 改成 `/goods` |

---

## 三条硬约定（违反了会很难查）

### 1. 金额永远是 `money.Money`（= int64 分）

```go
price := money.Yuan(99)      // 99 元
total := price.Mul(3)        // 297.00 元，内部是 29700
fmt.Println(total)           // 297.00
```

不要用 `float64`。`0.1 + 0.2 != 0.3`，一分钱的误差足以让对账永远对不平。

### 2. 响应永远是 `{code, message, data}`

```go
response.OK(c, data)         // 200
response.Created(c, data)    // 201
response.Page(c, list, total, page, size)
response.Fail(c, err)        // 唯一的错误出口，别处不要 c.JSON(500, ...)
```

`code == 0` 表示成功，非 0 是业务错误码。HTTP 状态码表达大类，业务码表达细分。

### 3. 错误从 `errcode` 里取，不要临时 `errors.New`

```go
return errcode.ErrStockNotEnough   // 已经带好了 code / 文案 / HTTP 状态
```

要加新错误，先想清楚属于哪一段（10xxx 通用、20xxx 用户、30xxx 商品、40xxx 购物车、50xxx 订单），加到 `pkg/errcode/errcode.go`。

---

## 常见命令

```bash
make run      # 启动
make test     # 跑测试
make race     # 竞态检测（第 7 周查并发 bug 必用）
make seed     # 灌测试数据
make up/down  # 起停数据库
make reset    # 清库重来（数据全丢）

make deploy   # 部署到服务器（用法：make deploy HOST=root@1.2.3.4）
make logs-server  # 看线上日志（用法：make logs-server HOST=root@1.2.3.4）
```

## 线上环境

当前部署在 **8.137.199.18**，只监听 `127.0.0.1:8080`（故意不对外暴露），跑在 systemd 里，用低权限用户 `mallapp`。

```bash
make deploy HOST=root@8.137.199.18   # 重新部署
ssh -L 8080:127.0.0.1:8080 root@8.137.199.18   # 本地打开 http://localhost:8080
```

> 这台机器上还跑着别的业务（nginx + node 的 xiaoyi.homes、MariaDB 的 real_estate 库），
> 所以本项目只做加法：独立数据库、独立账号、独立 systemd 服务、内存上限 192 MB。
> 装机细节见 **[deploy/server-setup.md](deploy/server-setup.md)** 最后一节。

**Redis 目前没装**，`REDIS_ADDR` 留空（缓存逻辑本来就是可选的）。第 9 周讲缓存前再装，装上后把地址填进 `.env` 即可。

---

## 调试技巧

**看 SQL**：GORM 默认已经开了 `Info` 日志，每条 SQL 都会打在终端上。如果看不到，检查 `pkg/db/db.go` 里的 `LogMode`。

**看请求链路**：每个响应头都有 `X-Request-ID`，日志里也带，出问题时用它在日志里搜。

**断点调试**：VS Code 里按 F5（需要 `.vscode/launch.json`），比 `fmt.Println` 高效得多。卡住超过 20 分钟就用它。
