#!/bin/sh
# Tests mergefs-mount on a throwaway Docker host: a privileged docker:dind container plays the host, so the test needs
# only Docker (Docker Desktop's VM is enough) and never touches real disks. Usage: deploy/mount/test/run.sh
set -eu
here=$(cd "$(dirname "$0")" && pwd)
deploy=$(cd "$here/../.." && pwd)
name=mergefs-mount-test-host
docker rm -f "$name" >/dev/null 2>&1 || true
docker run -d --privileged --name "$name" -v "$deploy:/deploy:ro" docker:27-dind >/dev/null
trap 'docker rm -f "$name" >/dev/null 2>&1 || true' EXIT
i=0
until docker exec "$name" docker info >/dev/null 2>&1; do
  i=$((i + 1)); [ "$i" -lt 60 ] || { echo "dockerd did not start"; exit 1; }; sleep 1
done
docker exec "$name" sh /deploy/mount/test/inside.sh
