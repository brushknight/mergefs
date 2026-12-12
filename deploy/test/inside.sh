#!/bin/sh
# Runs inside the throwaway host (see run.sh). Each check prints ok or FAIL; exits 1 on any FAIL.
set -u
fails=0
ok() { echo "ok    $1"; }
fail() { echo "FAIL  $1"; fails=$((fails + 1)); }
check() { name=$1; shift; if "$@" >/dev/null 2>&1; then ok "$name"; else fail "$name"; fi; }
# until <seconds> <command...>: retries the command once a second
until_ok() { n=$1; shift; i=0; until "$@" >/dev/null 2>&1; do i=$((i + 1)); [ "$i" -lt "$n" ] || return 1; sleep 1; done; }

apk add -q --no-cache curl jq >/dev/null 2>&1
mount --make-rshared /
R=/srv/mergefs
M=$R/media
F=$R/fast
S=$R/slow
mkdir -p $F $S
cp -r /deploy /work
cd /work
cat > .env <<ENV
FAST=$F
SLOW=$S
MEDIA_PARENT=$R
MEDIA_NAME=media
PORT=8080
MERGEFS_TOKEN=stack-token
MERGEFS_SETTLE=2s
MERGEFS_RECENT=5s
MERGEFS_FAST_MARGIN_PERCENT=0
MERGEFS_FAST_MARGIN_GB=0
ENV
API=http://127.0.0.1:8080
api() { method=$1; path=$2; shift 2; curl -sf -X "$method" -H "Authorization: Bearer stack-token" "$API$path" "$@"; }
state() { api GET "/api/v1/files?path=$1" | jq -r .state; }
is_state() { [ "$(state "$1")" = "$2" ]; }
open_jobs() { api GET "/api/v1/jobs?state=queued,running" | jq '.jobs | length'; }
idle() { [ "$(open_jobs)" = 0 ]; }

docker compose --env-file .env up -d --no-build >/dev/null 2>&1
check "both containers start; the service sees the mount" until_ok 60 sh -c "curl -sf $API/healthz | jq -e '.media == \"mounted\"'"
check "the API needs the token" sh -c "[ \$(curl -s -o /dev/null -w '%{http_code}' $API/api/v1/drives) = 401 ]"
check "the web app is served" sh -c "curl -sf $API/ | grep -q '<div id=\"root\">'"
drives_ok() { api GET /api/v1/drives | jq -e '.drives | length == 2'; }
check "the drives answer" drives_ok

echo "== a new file gets its slow copy"
mkdir -p $M/shoot
head -c 5000000 /dev/urandom > $M/shoot/a.mov
touch -d '2026-01-01 00:00' $M/shoot/a.mov
check "it lands on fast" test -f $F/shoot/a.mov
check "protected once settled (ready)" until_ok 60 is_state shoot/a.mov ready
check "the slow copy is the same bytes" cmp $F/shoot/a.mov $S/shoot/a.mov

echo "== to slow and back"
api POST /api/v1/moves -d '{"paths":["shoot"],"to":"slow"}' >/dev/null
check "moved to slow (stored)" until_ok 60 is_state shoot/a.mov stored
check "the fast copy is gone" sh -c "! test -e $F/shoot/a.mov"
check "the merged folder still shows it, same path" cmp $M/shoot/a.mov $S/shoot/a.mov
api POST /api/v1/moves -d '{"paths":["shoot/a.mov"],"to":"fast"}' >/dev/null
check "back on fast (ready)" until_ok 60 is_state shoot/a.mov ready
check "same bytes on both" cmp $F/shoot/a.mov $S/shoot/a.mov

echo "== edit after protect"
echo "edited" >> $M/shoot/a.mov
touch -d '2026-01-02 00:00' $M/shoot/a.mov
edited_safe() { is_state shoot/a.mov ready && cmp $F/shoot/a.mov $S/shoot/a.mov; }
check "the edit marks the slow copy older, then protect replaces it" until_ok 60 edited_safe

echo "== fast-only folder (renders)"
mkdir -p $M/renders
api POST /api/v1/folders/fast-only -d '{"path":"renders","fast_only":true}' >/dev/null
echo v1 > $M/renders/cut.mov && rm $M/renders/cut.mov && echo v2 > $M/renders/cut.mov
check "render, delete, render again through the merged folder" grep -q v2 $M/renders/cut.mov
sleep 5
check "never copied to slow" sh -c "! test -e $S/renders/cut.mov"

echo "== rename through the merged folder"
until_ok 60 idle
mv $M/shoot $M/shoot-renamed
check "the slow copy follows" until_ok 60 sh -c "test -f $S/shoot-renamed/a.mov && ! test -e $S/shoot"
check "the old name is gone from the merged folder" sh -c "! test -e $M/shoot"
check "the renamed file is ready" until_ok 60 is_state shoot-renamed/a.mov ready

echo "== delete through the merged folder keeps the slow copy"
rm $M/shoot-renamed/a.mov
stored_again() { test -f $M/shoot-renamed/a.mov && is_state shoot-renamed/a.mov stored; }
check "the stored copy shows again" until_ok 30 stored_again

echo "== the mount restarts under the service"
docker restart mergefs-mount >/dev/null
check "healthz follows the remount (rslave)" until_ok 60 sh -c "curl -sf $API/healthz | jq -e '.media == \"mounted\"'"
docker kill -s KILL mergefs-mount >/dev/null
check "healthz says not mounted while the mount is dead" until_ok 20 sh -c "[ \$(curl -s -o /dev/null -w '%{http_code}' $API/healthz) = 503 ]"
docker start mergefs-mount >/dev/null
check "and mounted again after a start" until_ok 60 sh -c "curl -sf $API/healthz | jq -e '.media == \"mounted\"'"

echo "== the service is killed in the middle of a copy"
head -c 40000000 /dev/urandom > $M/big.mov
touch -d '2026-01-01 00:00' $M/big.mov
sed -i 's/^MERGEFS_SETTLE=.*/MERGEFS_SETTLE=2s\nMERGEFS_COPY_LIMIT_MBPS=5/' .env
docker compose --env-file .env up -d --no-build mergefs >/dev/null 2>&1
check "a copy starts" until_ok 60 sh -c "ls $S/big.mov.mergefs-part"
docker kill -s KILL mergefs >/dev/null
check "a part file is left behind" test -e $S/big.mov.mergefs-part
sed -i '/^MERGEFS_COPY_LIMIT_MBPS=/d' .env
docker compose --env-file .env up -d --no-build mergefs >/dev/null 2>&1
check "after a start the copy completes" until_ok 90 is_state big.mov ready
check "no part file left" sh -c "! test -e $S/big.mov.mergefs-part"
check "the copy is whole" cmp $F/big.mov $S/big.mov

docker compose --env-file .env down >/dev/null 2>&1
check "unmounted cleanly" sh -c "! mountpoint -q $M"
echo
[ "$fails" -eq 0 ] && echo "all checks passed" || { echo "$fails checks failed"; exit 1; }
