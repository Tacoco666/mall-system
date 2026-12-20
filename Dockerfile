# 多阶段构建：第一阶段编译，第二阶段只带二进制。
#
# 为什么必须分阶段？单阶段构建出来的镜像有 800MB+（整个 Go 工具链都在里面），
# 分阶段之后只有 20MB 左右。镜像小意味着：部署快、拉取快、攻击面小。

FROM golang:1.27-alpine AS builder

WORKDIR /src

ARG GOPROXY=https://proxy.golang.org,direct
ENV GOPROXY=${GOPROXY}

# 先只拷依赖清单再下载。这样只要你没改依赖，这一层就能命中缓存，
# 后面改业务代码时不用每次重新下载几百兆的模块。
COPY go.mod go.sum ./
RUN go mod download

COPY . .

# CGO_ENABLED=0 编出静态二进制，才能跑在 alpine 甚至 scratch 里
# -trimpath 去掉本机路径（避免泄露目录结构，也让构建可复现）
# -s -w 去掉符号表和调试信息，体积能小 30%
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/server ./cmd/server

FROM alpine:3.20

# 时区数据 + CA 证书（调第三方 https 接口时需要）
RUN apk add --no-cache ca-certificates tzdata \
    && adduser -D -u 10001 app

ENV TZ=Asia/Shanghai

WORKDIR /app
COPY --from=builder /out/server /app/server
COPY --from=builder /src/web /app/web

# 不要用 root 跑服务。容器里逃逸的前提之一就是进程有 root 权限。
USER app

EXPOSE 8080
ENTRYPOINT ["/app/server"]
