#!/bin/sh
# 仅首次创建本地配置。保留已有密码，避免重启后无法连接原数据卷。
set -eu
if [ -f .env ]; then exit 0; fi
umask 077
password=$(openssl rand -hex 24)
alice=$(openssl rand -hex 32)
bob=$(openssl rand -hex 32)
set -C
cat > .env <<ENV
POSTGRES_PASSWORD=$password
ALICE_TOKEN=$alice
BOB_TOKEN=$bob
HTTP_ADDR=127.0.0.1:18080
DB_PORT=15439
ENV
echo '已为本机生成 .env，请勿提交或分享。'
