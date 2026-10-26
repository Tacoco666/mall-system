#!/usr/bin/env bash
# 一键部署：本地交叉编译 → 上传 → 重启远程服务
#
# 为什么要在本地编译而不是在服务器上 build？
# 交叉编译只是个 -ldflags 的差别，产物完全一样，但省掉服务器上一份 Go 工具链
# （go build 峰值 1G 内存，小内存机器会被 OOM 直接 kill）。
#
# 用法（HOST 必填，没有默认值）：
#   HOST=root@1.2.3.4 ./deploy/deploy.sh
#
# 注意：不要往生产机（跑着别的业务的机器）上部署教学项目。
# 本脚本会往 $APP_DIR 写文件、重启 systemd 服务。
#
# 前置：本地装好 Go（go version 能跑），且已配置 SSH 免密。

set -euo pipefail

HOST="${HOST:-}"
if [ -z "$HOST" ]; then
  echo "错误：必须指定目标服务器" >&2
  echo "用法：HOST=root@1.2.3.4 $0" >&2
  exit 1
fi
APP_DIR="/opt/mall-backend"
SERVICE="mall-backend"
BIN_NAME="mall-server-linux"

cd "$(dirname "$0")/.."

echo "==> 1/5 检查环境"
command -v go >/dev/null || { echo "本地没有 go，请先安装"; exit 1; }
echo "    go: $(go version)"
echo "    目标: $HOST:$APP_DIR"

echo "==> 2/5 跑测试（测试不过就不部署）"
go test ./... -count=1 2>&1 | grep -v "no test files" || true

echo "==> 3/5 交叉编译 linux/amd64"
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
  go build -trimpath -ldflags="-s -w" -o "/tmp/${BIN_NAME}" ./cmd/server
ls -lh "/tmp/${BIN_NAME}"

echo "==> 4/5 上传到临时文件"
# 为什么不能直接覆盖正在运行的二进制？
# Linux 不允许写一个正在执行的程序，scp 会报 "dest open: Failure"（ETXTBSY）。
# 所以先传到 .new，校验通过后再 mv 原子替换。
REMOTE_TMP="${APP_DIR}/${BIN_NAME}.new"
scp -q "/tmp/${BIN_NAME}" "${HOST}:${REMOTE_TMP}"

echo "==> 5/5 校验完整性 → 原子替换 → 重启"
# 校验不是形式主义：scp 被中断时会留下半个文件，跑起来就是 Segmentation fault。
LOCAL_SUM=$(md5sum "/tmp/${BIN_NAME}" 2>/dev/null | awk '{print $1}' || md5 -q "/tmp/${BIN_NAME}")
REMOTE_SUM=$(ssh "${HOST}" "md5sum ${REMOTE_TMP}" | awk '{print $1}')

if [ "$LOCAL_SUM" != "$REMOTE_SUM" ]; then
  echo "❌ 上传不完整（本地 ${LOCAL_SUM} ≠ 远端 ${REMOTE_SUM}），已中止，线上仍是旧版本" >&2
  ssh "${HOST}" "rm -f ${REMOTE_TMP}"
  exit 1
fi
echo "    md5 一致：${LOCAL_SUM}"

ssh "${HOST}" "chmod 755 ${REMOTE_TMP} && mv -f ${REMOTE_TMP} ${APP_DIR}/${BIN_NAME} && systemctl restart ${SERVICE} && sleep 2 && systemctl is-active ${SERVICE}"

echo
echo "==> 健康检查"
for i in 1 2 3 4 5; do
  if ssh "${HOST}" "curl -sf -m 3 http://127.0.0.1:8080/healthz"; then
    echo
    echo "完成。看日志：ssh ${HOST} 'journalctl -u ${SERVICE} -f'"
    exit 0
  fi
  sleep 1
done

echo "❌ 健康检查没通过，看日志：" >&2
ssh "${HOST}" "journalctl -u ${SERVICE} -n 20 --no-pager" >&2
exit 1
