# Mall Backend

一个使用 Go 构建的商城系统，覆盖商品浏览、用户认证、购物车、订单、模拟支付、优惠券、退款售后和后台管理等核心流程。

项目重点不只是实现接口，而是把一个商城后端从业务建模、事务处理、缓存与限流，一直到 Docker 部署完整串起来。

## 功能概览

- 用户注册、登录、JWT 鉴权和管理员权限控制
- 商品分类、商品列表、详情、创建、编辑和删除
- 购物车增删改查
- 订单预览、创建、列表、详情、取消、发货和确认收货
- 订单超时自动关闭，并恢复库存和相关优惠券资源
- 模拟支付回调，支持签名校验和重复回调幂等处理
- 优惠券创建、启用、领取、查询和下单抵扣
- 用户申请退款、退款历史、管理员审核和模拟退款回调
- 退款完成后的订单状态变更、库存和销量回退
- Redis 商品详情缓存、空值缓存、缓存失效和缓存统计
- Redis Lua + Sorted Set 滑动窗口限流
- 管理员订单、退款和缓存统计接口
- Docker 多阶段构建、Nginx 反向代理和前端静态资源托管

## 技术栈

| 类别 | 技术 |
| --- | --- |
| 语言 | Go |
| Web | Gin |
| ORM | GORM |
| 数据库 | MySQL / MariaDB |
| 缓存与限流 | Redis |
| 鉴权 | JWT |
| 容器化 | Docker、Docker Compose |
| Web 入口 | Nginx |
| 测试 | Go testing、httptest |

## 系统架构

```mermaid
flowchart LR
    User["浏览器 / 管理员"]
    Nginx["Nginx"]
    App["Go + Gin<br/>mall-backend"]
    MySQL[("MySQL / MariaDB")]
    Redis[("Redis")]

    User -->|"页面与 /api/v1 请求"| Nginx
    Nginx --> App
    App -->|"GORM / 事务"| MySQL
    App -->|"商品缓存 / 限流"| Redis
```

应用内部采用分层设计：

```text
Router
  -> Middleware
  -> Handler
  -> Service
  -> Repository
  -> MySQL / Redis
```

- `router`：集中定义 API 路由和鉴权、限流规则
- `handler`：解析请求参数并返回统一响应
- `service`：承载订单、退款、库存、优惠券等业务规则
- `repository`：负责数据库查询和事务操作
- `model`：定义数据库模型和状态
- `dto`：定义接口请求和响应结构
- `pkg`：数据库、缓存、JWT、金额、日志和统一响应等基础设施

## 业务闭环

### 订单流程

```text
创建订单
  -> 待支付
  -> 支付回调
  -> 已支付
  -> 管理员发货
  -> 用户确认收货
```

订单超时后由后台 Worker 自动执行：

```text
待支付订单超时
  -> 自动取消
  -> 恢复商品库存
  -> 恢复销量
  -> 恢复已占用优惠券
```

### 退款流程

```text
用户申请退款
  -> 管理员审核
  -> 审核通过
  -> 模拟退款回调
  -> 退款完成
  -> 订单关闭并回退商品资源
```

支付和退款回调不依赖用户登录 Token，而是通过签名校验、状态机和条件更新保证回调安全及幂等。

## 本地运行

### 方式一：完整 Docker Compose 环境

需要安装 Docker Desktop：

```bash
docker compose up -d --build
```

该命令会启动：

- MySQL
- Redis
- Mall Go 应用

检查服务：

```bash
curl http://localhost:8080/healthz
```

预期响应：

```json
{"env":"dev","status":"ok"}
```

停止服务：

```bash
docker compose down
```

停止服务并删除本地数据库、Redis 数据：

```bash
docker compose down -v
```

### 方式二：本机运行 Go 服务

先启动 MySQL 和 Redis：

```bash
docker compose up -d mysql redis
```

复制配置文件：

```bash
cp .env.example .env
```

然后运行：

```bash
go run ./cmd/server
```

Windows PowerShell 可以使用：

```powershell
Copy-Item .env.example .env
go run .\cmd\server
```

## 常用命令

```bash
make test       # 运行全部测试
make vet        # 运行 go vet
make cover      # 查看测试覆盖率
make build      # 编译 Linux 二进制
make seed       # 写入本地测试数据
make up         # 启动 MySQL 和 Redis
make up-app     # 构建并启动完整 Compose 环境
make down       # 停止 Compose 服务
```

## API 示例

公开商品接口：

```bash
curl "http://localhost:8080/api/v1/products?page=1&page_size=10"
curl "http://localhost:8080/api/v1/products/1"
```

注册用户：

```bash
curl -X POST "http://localhost:8080/api/v1/auth/register" \
  -H "Content-Type: application/json" \
  -d '{"phone":"13800138001","password":"abc12345"}'
```

接口统一返回：

```json
{
  "code": 0,
  "message": "ok",
  "data": {}
}
```

金额统一使用整数分保存，避免浮点数计算带来的精度问题。

## 配置说明

配置通过环境变量读取，示例见 `.env.example`。

生产环境至少需要替换：

- `DB_DSN`
- `JWT_SECRET`
- `PAY_SECRET`
- `REDIS_ADDR`
- `HTTP_ADDR`

不要将 `.env`、生产密钥、数据库密码或镜像 tar 包提交到公开仓库。

## Docker 部署

项目提供多阶段 `Dockerfile`：

1. 使用 Go builder 镜像编译静态二进制。
2. 使用 Alpine 运行二进制和前端静态资源。
3. 使用非 root 用户运行应用。

构建镜像：

```bash
docker build \
  --build-arg GOPROXY=https://goproxy.cn,direct \
  -t mall-backend:latest .
```

生产环境通常由 Nginx 提供公网入口，再反向代理到 Go 容器。应用同时提供：

- `/healthz` 健康检查
- `/api/v1/...` 后端 API
- `web/` 目录中的前端静态资源

## 测试与质量检查

```bash
go test ./...
go vet ./...
```

项目包含 Service、Middleware、Cache、Router 和退款回调相关测试。订单、退款和库存等关键状态变更通过事务和条件更新处理，避免重复请求造成重复扣减或重复回退。

## 当前边界

- 支付使用模拟回调，不连接真实支付平台。
- 商品图片使用示例地址，不包含对象存储和图片上传服务。
- 订单超时关闭使用进程内定时 Worker，暂未引入消息队列。
- 商品上下架管理接口仍待补充。
- HTTPS、定时数据库备份和完整压测数据需要根据实际生产环境单独配置和验证。

## 项目目录

```text
cmd/server/          应用入口和依赖装配
internal/config/     配置加载
internal/model/      数据模型和开发环境迁移
internal/dto/        请求与响应 DTO
internal/handler/    HTTP Handler
internal/service/    业务服务
internal/repository/ 数据访问和事务
internal/middleware/ 鉴权、日志、限流、CORS
internal/router/     路由清单
pkg/                 数据库、缓存、JWT、金额、日志等基础设施
scripts/seed/        本地测试数据脚本
web/                 前端静态资源
deploy/              部署相关文件
Dockerfile           生产镜像构建
docker-compose.yml   本地完整环境
```

