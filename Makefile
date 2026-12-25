# 一行命令跑测试 / 起服务 / 造数据。
# 习惯用它之后，你就不会再去翻文档记那些又长又容易打错的命令了。

APP := mall-backend
BIN := ./bin/$(APP)

.PHONY: help
help: ## 显示所有可用命令
	@grep -E '^[a-zA-Z_-]+:.*?## .*$$' $(MAKEFILE_LIST) | awk 'BEGIN {FS = ":.*?## "}; {printf "  \033[36m%-10s\033[0m %s\n", $$1, $$2}'

.PHONY: run
run: ## 启动服务（热改代码需手动重启）
	go run ./cmd/server

.PHONY: build
build: ## 编译出 Linux 可用的二进制
	CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o $(BIN) ./cmd/server

.PHONY: test
test: ## 跑全部测试
	go test ./... -count=1

.PHONY: race
race: ## 用竞态检测器跑测试（第 7 周查并发 bug 必用）
	go test ./... -count=1 -race

.PHONY: cover
cover: ## 看测试覆盖率
	go test ./... -coverprofile=coverage && go tool cover -func=coverage

.PHONY: vet
vet: ## 静态检查
	go vet ./...

.PHONY: tidy
tidy: ## 整理依赖
	go mod tidy

.PHONY: seed
seed: ## 灌 50 条测试数据
	go run ./scripts/seed

.PHONY: up
up: ## 启动 MySQL + Redis
	docker compose up -d

.PHONY: up-app
up-app: ## 构建并启动 MySQL + Redis + app
	docker compose up -d --build

.PHONY: down
down: ## 停止 Compose 服务（数据保留）
	docker compose down

.PHONY: reset
reset: ## 清空数据库重来（数据会全部丢失！）
	docker compose down -v && docker compose up -d

.PHONY: deploy
deploy: ## 当前生产使用 Docker 镜像发布；旧 systemd 脚本不适用
	@echo "当前线上由 Docker 容器提供服务；deploy/deploy.sh 只适用于旧 systemd/8080 部署。请按 deploy/server-setup.md 的当前 Docker 发布说明操作。"
	@exit 1

.PHONY: logs-server
logs-server: ## 看线上容器日志（用法：make logs-server HOST=root@1.2.3.4）
	@test -n "$(HOST)" || { echo "请指定目标服务器：make logs-server HOST=root@1.2.3.4"; exit 1; }
	ssh $(HOST) 'docker logs -f --tail 100 mall-backend'

.PHONY: logs
logs: ## 看 MySQL 日志
	docker compose logs -f mysql
