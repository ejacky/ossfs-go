#!/usr/bin/env bash
# Start a local S3-compatible server for the integration tests.
#
# MinIO is used instead of S3Proxy: it is a single static binary (no Java) and
# supports the x-amz-meta-* headers that the "compat" mode maps POSIX metadata
# onto. The ossfs 1.x shell suite is run against it with:
#
#   OSSFS=... S3PROXY_BINARY="" OSS_URL=http://127.0.0.1:9000 \
#     ./test/v1-suite/small-integration-test.sh
set -euo pipefail

BIN_DIR="${BIN_DIR:-$HOME/.local/bin}"
DATA_DIR="${DATA_DIR:-/tmp/ossfs-go-minio}"
PORT="${PORT:-9000}"
ACCESS_KEY="${MINIO_ROOT_USER:-local-identity}"
SECRET_KEY="${MINIO_ROOT_PASSWORD:-local-credential}"

mkdir -p "$BIN_DIR" "$DATA_DIR"

if [ ! -x "$BIN_DIR/minio" ]; then
  echo "downloading minio to $BIN_DIR/minio"
  curl -fsSL -o "$BIN_DIR/minio" \
    https://dl.min.io/server/minio/release/linux-amd64/minio
  chmod +x "$BIN_DIR/minio"
fi

echo "starting minio on :$PORT (data $DATA_DIR)"
MINIO_ROOT_USER="$ACCESS_KEY" MINIO_ROOT_PASSWORD="$SECRET_KEY" \
  "$BIN_DIR/minio" server "$DATA_DIR" --address ":$PORT" >"$DATA_DIR/minio.log" 2>&1 &
echo $! >"$DATA_DIR/minio.pid"

for _ in $(seq 30); do
  if curl -fsS "http://127.0.0.1:$PORT/minio/health/live" >/dev/null 2>&1; then
    echo "minio is up: http://127.0.0.1:$PORT (ak=$ACCESS_KEY sk=$SECRET_KEY)"
    exit 0
  fi
  sleep 1
done

echo "minio failed to start, see $DATA_DIR/minio.log" >&2
exit 1
