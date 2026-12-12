#!/bin/sh
# Tests the whole stack (mergefs-mount + mergefs) on a throwaway Docker host: a privileged docker:dind container,
# so only Docker is needed and no real disk is touched. Builds both images here, loads them into the host, runs
# deploy/test/inside.sh there. Usage: deploy/test/run.sh
set -eu
here=$(cd "$(dirname "$0")" && pwd)
repo=$(cd "$here/../.." && pwd)
name=mergefs-stack-test-host
docker build -q -t mergefs:latest "$repo" >/dev/null
docker build -q -t mergefs-mount:latest "$repo/deploy/mount" >/dev/null
docker rm -f "$name" >/dev/null 2>&1 || true
docker run -d --privileged --name "$name" -v "$repo/deploy:/deploy:ro" docker:27-dind >/dev/null
trap 'docker rm -f "$name" >/dev/null 2>&1 || true' EXIT
i=0
until docker exec "$name" docker info >/dev/null 2>&1; do
  i=$((i + 1)); [ "$i" -lt 60 ] || { echo "dockerd did not start"; exit 1; }; sleep 1
done
docker save mergefs:latest mergefs-mount:latest | docker exec -i "$name" docker load -q >/dev/null
docker exec "$name" sh /deploy/test/inside.sh
