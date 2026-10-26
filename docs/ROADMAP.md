# 每周任务清单

> 用法：每周只做**当周那一节**，做完的方框打勾，然后 `git commit`。
> 不要提前看后面的，也不要回头改前面的架构——欠的东西记在最后的「技术债」里，结课时一起处理。

## 每周固定流程

1. 先跑 `make test`，确认起点是绿的
2. 实现 → 每写完一个函数就 `go build ./...`
3. 用 `curl` 手工验证（不要等前端来告诉你接口不通）
4. `make test` + `make race`
5. `git commit -m "feat: 商品列表接口"`

---

## W1–W3 · 语言与 HTTP 基础

这三周**不动这个项目**，在 `~/go-practice` 另开一个练习仓库，做完计划里那三个小练习（命令行购物车 → 内存版购物车 → 内存版商品接口）。

> 为什么不在项目里练？因为项目里的每一行都有「为什么放这儿」的讲究，你现在还没到能判断的时候。先在空地上把球踢熟。

**进入 W4 前必须能做到**：不看教程，从空文件写出一个带结构体、接口、单测的内存版购物车。

---

## W4 · 把这个项目跑起来，读懂分类模块

这一周不写新功能，只做两件事：跑通、读懂。

- [ ] `docker compose up -d` + `make seed` + `make run`，用 curl 调通 5 个分类接口
- [ ] 画一张图：`curl POST /api/v1/categories` 这个请求，从进入 `main.go` 到写入 MySQL，依次经过了哪些函数
- [ ] 回答这四个问题（说不出来就说明没读懂）：
  1. 为什么 `repository` 里没有 `if 名字重复 return 409`？
  2. 为什么 `service` 里定义了一个 `CategoryRepo` 接口，而不是直接用 `*repository.CategoryRepo`？
  3. `handler` 里为什么每一处 `response.Fail` 后面都跟一个 `return`？
  4. `dto.UpdateCategoryReq` 的字段为什么要用指针？
- [ ] 改一个小功能练手：分类列表支持 `?keyword=` 模糊搜索（改 repo 一行 SQL + 一层参数透传）

**验收**：能对着自己画的图，把上面四个问题讲给别人听。

---

## W5 · 商品模块（照着分类抄）

这是你第一次独立造一个模块。**照抄 category 的结构，但不要照抄逻辑**——商品有分页、有多条件筛选，这些是分类没有的。

### 要新建的文件

- [ ] `internal/dto/product.go` —— `CreateProductReq` / `UpdateProductReq` / `ListProductQuery`
- [ ] `internal/repository/product.go` —— 至少这几个方法：`Create` / `GetByID` / `List`（带筛选分页）/ `Update` / `Delete` / `UpdateStock`
- [ ] `internal/service/product.go` —— 定义 `ProductRepo` 接口，业务规则放这里
- [ ] `internal/handler/product.go` —— 5 个方法，每个不超过 15 行

### 要改的地方

- [ ] `router.go` —— 把 5 行 `d.TODO.TODO(...)` 换成你的 handler
- [ ] `main.go` —— 加 3 行装配（repo → service → handler），并加进 `router.Deps`

### 商品列表的要求

```
GET /api/v1/products?category_id=2&keyword=耳机&min_price=1000&max_price=50000&sort=price_asc&page=1&page_size=10
```

- `min_price` / `max_price` 单位是**分**
- `sort` 支持 `price_asc` / `price_desc` / `sales_desc` / `new`
- **必须**只返回 `status=1`（在售）的商品；后台接口才看得到下架的
- 返回 `{list, total, page, page_size}`，`total` 是符合条件的总数，不是本页条数

### 验收

```bash
# 1. 分页正确：第 1 页和第 2 页不能有重复商品
curl -s "localhost:8080/api/v1/products?page=1&page_size=5" | jq '.data.list[].id'
curl -s "localhost:8080/api/v1/products?page=2&page_size=5" | jq '.data.list[].id'

# 2. total 正确
curl -s "localhost:8080/api/v1/products?page_size=5" | jq '.data.total'   # 应为 45（50 条里 5 条下架）

# 3. 已下架商品查详情要报错
curl -s localhost:8080/api/v1/products/<一个下架商品的id>   # code 30002

# 4. 不存在的分类返回空列表而不是 500
curl -s "localhost:8080/api/v1/products?category_id=999" | jq '.data.total'  # 0
```

### 踩坑提示

- `sort` 参数**绝对不能**直接拼进 `ORDER BY`。`sort` 只允许从白名单映射到固定的 SQL 片段，否则就是 SQL 注入。
- 分页的 `Offset` 用 `dto.PageQuery.Offset()`，别自己算。
- 软删除的商品 GORM 会自动过滤；但你如果写了原生 SQL，记得自己加 `deleted_at IS NULL`。

---

## W6 · 用户与鉴权

这是整个项目安全性的地基。**这周写完之前，不要往下做订单。**

### 要新建的文件

- [ ] `internal/dto/user.go` —— `RegisterReq` / `LoginReq`
- [ ] `internal/repository/user.go`
- [ ] `internal/service/user.go` —— 注册、登录、查用户
- [ ] `internal/handler/user.go`
- [ ] `pkg/jwt/jwt.go` —— 签发 + 解析（用 `github.com/golang-jwt/jwt/v5`）

### 要实现的两个中间件

- [ ] `internal/middleware/auth.go` 里的 `AuthRequired` —— 文件里有完整的四步说明
- [ ] `AdminRequired`

### 要改的地方

- [ ] `router.go`：`secured := v1.Group("", middleware.AuthRequired(cfg.JWTSecret))`
- [ ] `router.go`：`/users/me` 换成真 handler
- [ ] 给分类的 `POST/PUT/DELETE` 挂上 `middleware.AdminRequired()`

### 关键决定（先想清楚再写）

| 问题 | 你要做的选择 |
|---|---|
| 密码怎么存 | bcrypt，`cost=10`。绝不用 MD5/SHA1——它们算得太快，被拖库后几小时就能爆破出常见密码 |
| token 里放什么 | `user_id` + `role` + `exp`。**不要**放手机号、密码、余额 |
| token 过期怎么办 | 本期：7 天，过期让用户重新登录。不做 refresh token（那是另一个话题） |
| 密钥从哪来 | `cfg.JWTSecret`，绝不硬编码 |
| 重复注册怎么防 | DB 唯一索引 + 捕获 `repository.ErrDuplicate`。不要用「先查后插」 |

### 验收

```bash
# 1. 注册
curl -s -X POST localhost:8080/api/v1/auth/register \
  -H 'Content-Type: application/json' \
  -d '{"phone":"13800138000","password":"abc12345"}'

# 2. 重复注册 → 20001
# 3. 弱密码 → 10001
# 4. 登录拿 token
TOKEN=$(curl -s -X POST localhost:8080/api/v1/auth/login \
  -H 'Content-Type: application/json' \
  -d '{"phone":"13800138000","password":"abc12345"}' | jq -r '.data.token')

# 5. 带 token 访问
curl -s localhost:8080/api/v1/users/me -H "Authorization: Bearer $TOKEN"

# 6. 不带 token → 401 / 10002
curl -i localhost:8080/api/v1/users/me

# 7. 乱造 token → 401（而不是 500）
curl -i localhost:8080/api/v1/users/me -H "Authorization: Bearer abc.def.ghi"

# 8. 数据库里查一下，密码必须是 $2a$10$ 开头的哈希
docker exec -it mall-mysql mysql -uroot -proot123456 mall -e "select id,phone,password_hash from users;"
```

### 踩坑提示

- bcrypt 的 `GenerateFromPassword` 有 72 字节上限，超过会**静默截断**。校验密码长度 ≤ 64。
- 登录失败时，无论「用户不存在」还是「密码错」都返回同一个错误码。否则等于给人一个「手机号是否注册过」的查询接口。
- JWT 解析时必须显式校验签名算法（`token.Method.(*jwt.SigningMethodHMAC)`），否则存在 `alg=none` 伪造攻击。

---

## W7 · 购物车 + 下单 + 库存（最重要的一周）

### 要新建的文件

- [ ] `internal/repository/cart.go` / `service/cart.go` / `handler/cart.go`
- [ ] `internal/repository/order.go` / `service/order.go` / `handler/order.go`
- [ ] 下单相关的 DTO

### 下单流程（一个事务里做完，缺一不可）

```
1. 查购物车中选中的条目
2. 逐个校验：商品存在？在售？库存够？
3. 算总价（用 money.Money，从商品表读当前价格）
4. 扣库存  ← 关键
5. 创建 order + order_items（写入价格快照！）
6. 清空已下单的购物车条目
```

### 扣库存：先复现问题，再解决

```bash
# 1. 先把某个商品库存改成 10
# 2. 并发 100 个下单请求
seq 100 | xargs -P 100 -I{} curl -s -X POST localhost:8080/api/v1/orders ...

# 3. 查库存
# 如果变成负数，或者订单数 > 10 —— 恭喜，你复现了超卖
```

正确写法（任选一种，先能跑通再优化）：

```go
// 方案 A：条件更新（推荐先写这个，一条 SQL 就够，不需要锁）
res := tx.Model(&model.Product{}).
    Where("id = ? AND stock >= ?", id, qty).
    UpdateColumn("stock", gorm.Expr("stock - ?", qty))
if res.RowsAffected == 0 {
    return errcode.ErrStockNotEnough
}
```

方案 B：`SELECT ... FOR UPDATE` 悲观锁。方案 C：`version` 乐观锁。三种的取舍第 7 周课上对比。

### 验收

- [ ] 并发 100 单打 10 件库存：**最终库存 = 0，订单数 = 10，没有一个订单的明细数量超过实际扣减**
- [ ] 空购物车下单 → 40002
- [ ] 下架商品下单 → 30002
- [ ] 订单明细里的商品名和价格，是从商品表**快照**下来的（改一下商品价格，历史订单不受影响）
- [ ] 用 A 的 token 查 B 的订单 → 50003

### 踩坑提示

- 事务里**不要**做 HTTP 调用、不要发消息、不要写日志文件。事务持有行锁，任何慢操作都会放大锁等待。
- `defer tx.Rollback()` 要写在 `if err != nil` 判断之前，并且 `Commit` 成功后 Rollback 会返回 `ErrTxDone`（可以忽略）。
- 扣库存和建订单**必须在同一个事务**里。分成两次操作，中间进程被杀就会「钱付了货没扣」。

---

## W8 · 支付回调 + 订单状态机

### 要做的事

- [ ] `internal/service/payment.go` —— 处理回调
- [ ] 写一个 `mock-pay` 命令（`scripts/mockpay/main.go`），模拟支付平台发回调
- [ ] 定时关单：`time.Ticker` 每 1 分钟扫一次超时未支付订单

### 状态机

`model/order.go` 里的 `CanTransit` 已经写好了，你只需要在每个改状态的地方调用它：

```go
if !model.CanTransit(order.Status, model.OrderStatusPaid) {
    return errcode.ErrOrderStatus
}
```

### 幂等（这周的核心）

支付平台会**重复发送**同一个回调（网络超时它就重发）。你必须保证：

```bash
# 同一个回调发 3 次
for i in 1 2 3; do curl -s -X POST localhost:8080/api/v1/payments/mock/notify -d '...'; done
# 结果必须是：库存只扣一次、订单状态只变一次、销售数只加一次
```

实现方式：把「订单状态从 10 改成 20」做成**条件更新**：

```go
res := tx.Model(&model.Order{}).
    Where("id = ? AND status = ?", orderID, model.OrderStatusPending).
    Update("status", model.OrderStatusPaid)
if res.RowsAffected == 0 {
    return nil // 已经处理过了，直接返回成功，不要再扣库存
}
```

> 这就是幂等最常用的手法：**用「状态条件 + 影响行数」代替「先查再改」**。

### 验收

- [ ] 回调重放 3 次，结果不变
- [ ] 回调签名错误 → 50004
- [ ] 订单超时 30 分钟自动取消 + 库存回滚
- [ ] 已取消的订单收到支付回调 → 不能改成已支付（状态机拦住），并记录告警日志

---

## W9 · Redis 缓存与限流

### 要做的事

- [ ] 商品详情缓存（Cache-Aside）

```go
// 读：先查缓存 → 命中返回 → 未命中查库 → 写缓存
// 写：先更新数据库 → 再删缓存（注意：是删，不是改）
```

- [ ] 缓存 key 设计：`product:detail:{id}:v1`（带版本号，改了结构就改版本号）
- [ ] TTL 加随机抖动（`base + rand(0,60)` 秒），防止同一时刻集体过期
- [ ] 下单接口限流：`golang.org/x/time/rate`，每用户 10 QPS
- [ ] 压测对比

```bash
hey -n 5000 -c 50 localhost:8080/api/v1/products/1
# 记录 QPS 和 P99，加缓存前后各一次
```

### 验收

- [ ] 有数据对比：加缓存前后 QPS / P99 / 缓存命中率
- [ ] 能解释「缓存穿透 / 击穿 / 雪崩」分别是什么、你的代码怎么防的
- [ ] 更新商品价格后，缓存里的价格也变了（说明失效逻辑对）

---

## W10 · 工程化收尾

- [ ] `go vet ./...` 零告警
- [ ] 装 `golangci-lint`，跑通
- [ ] 下单主流程写一个集成测试（`httptest` + 真实数据库 或用 sqlite 内存库）
- [ ] 所有 handler / service 覆盖率 > 50%（`make cover`）
- [ ] `docker compose` 里加上 `app` 服务，`docker compose up` 能一把起全栈
- [ ] 把 `internal/handler/todo.go` 里剩下的 TODO 全部消灭

---

## W11 · 部署上线

- [ ] `docker build -t mall-backend:v1 .`，看镜像多大（应该 < 30MB）
- [ ] 云服务器上装 Docker，`docker compose -f docker-compose.prod.yml up -d`
- [ ] Nginx 反代 + HTTPS（Let's Encrypt）
- [ ] 外网能访问；`curl https://你的域名/healthz` 返回 200
- [ ] 服务器重启后自动恢复（`restart: unless-stopped`）
- [ ] `mysqldump` 定时备份（cron，每天凌晨）
- [ ] 故意把 `.env` 改错一个字符，观察服务报错 → 学会看 `docker compose logs`

---

## W12 · 后台 + 答辩

- [ ] 后台订单列表（分页 + 按状态筛选，需要 admin）
- [ ] 商品上下架接口
- [ ] `swag init` 生成接口文档
- [ ] README 补：架构图、部署说明、已知问题
- [ ] 20 分钟讲解：一个请求从浏览器到数据库再回来，经过哪些层
- [ ] 写 3 条简历可以用的技术点，**必须带数字**

---

## 技术债清单（现在不修，结课前统一处理）

- [ ] 鉴权中间件没做 token 刷新
- [ ] 缓存只有商品详情，购物车/订单没缓存
- [ ] 没有消息队列，关单靠定时轮询
- [ ] 图片上传还没做（现在用的是 picsum 占位图）
- [ ] 没有分布式追踪（只有 request_id）
- [ ] 后台接口没有操作审计日志
