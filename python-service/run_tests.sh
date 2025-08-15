#!/bin/sh
set -eu

IMAGE="local/python-service"
CONTAINER="py-svc"
HOST_PORT=8081
CTR_PORT=8080

echo "==> docker build"
docker build -t "$IMAGE" ./python-service

echo "==> docker run (background)"
docker rm -f "$CONTAINER" >/dev/null 2>&1 || true
docker run --rm -d --name "$CONTAINER" -p ${HOST_PORT}:${CTR_PORT} -e SERVICE_NAME=python-service "$IMAGE"

# wait for readiness (timeout ~20s)
echo "==> waiting for service readiness on http://localhost:${HOST_PORT}/v1/health"
ready=0
for i in $(seq 1 20); do
  sleep 1
  if curl -s "http://localhost:${HOST_PORT}/v1/health" >/dev/null 2>&1; then
    ready=1
    break
  fi
done
if [ "$ready" -ne 1 ]; then
  echo "Service did not become ready within timeout" >&2
  exit 2
fi

# 1) health (JSON)
echo "==== CMD: curl -s http://localhost:${HOST_PORT}/v1/health"
curl -s "http://localhost:${HOST_PORT}/v1/health"
echo

# 2) POST /v1/process (valid JSON)
echo "==== CMD: curl -s -X POST http://localhost:${HOST_PORT}/v1/process -H 'Content-Type: application/json' -d '{\"user_id\":\"u1\",\"action\":\"login\",\"delay_ms\":10,\"payload\":{\"k\":\"v\"}}'"
curl -s -X POST "http://localhost:${HOST_PORT}/v1/process" -H 'Content-Type: application/json' -d '{"user_id":"u1","action":"login","delay_ms":10,"payload":{"k":"v"}}'
echo

# 3) POST /v1/process (invalid JSON) — verbose (headers + body)
echo "==== CMD: curl -v -s -X POST http://localhost:${HOST_PORT}/v1/process -H 'Content-Type: application/json' -d 'not json' 2>&1"
curl -v -s -X POST "http://localhost:${HOST_PORT}/v1/process" -H 'Content-Type: application/json' -d 'not json' 2>&1 || true
echo

# 4) docker logs (first ~200 lines)
echo "==== CMD: docker logs ${CONTAINER} | sed -n '1,200p'"
docker logs "$CONTAINER" | sed -n '1,200p'

# cleanup note
echo
echo "Container '$CONTAINER' is still running. Stop it with:"
echo "  docker rm -f $CONTAINER"
