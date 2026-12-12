#!/bin/sh
# Runs inside the throwaway host (see run.sh). Each check prints ok or FAIL; the script exits 1 on any FAIL.
set -u
fails=0
ok() { echo "ok    $1"; }
fail() { echo "FAIL  $1"; fails=$((fails + 1)); }
check() { name=$1; shift; if "$@" >/dev/null 2>&1; then ok "$name"; else fail "$name"; fi; }
refuse() { name=$1; shift; if "$@" >/dev/null 2>&1; then fail "$name"; else ok "$name"; fi; }
wait_mounted() {
  i=0
  until mountpoint -q "$M" && ls "$M" >/dev/null 2>&1; do
    i=$((i + 1)); [ "$i" -lt 30 ] || return 1; sleep 1
  done
}

# A host like a NAS: the root shared, so the rshared bind reaches it.
mount --make-rshared /
R=/srv/mergefs
M=$R/media
mkdir -p $R/fast $R/slow
cp -r /deploy /work
cd /work
cat > .env <<ENV
FAST=$R/fast
SLOW=$R/slow
MEDIA_PARENT=$R
MEDIA_NAME=media
ENV

# Files as the service leaves them: "stored" is on slow only, "ready" on both.
mkdir -p $R/slow/shoot $R/fast/shoot
echo stored > $R/slow/shoot/stored.mov
echo ready > $R/slow/shoot/ready.mov
echo ready > $R/fast/shoot/ready.mov

docker compose --env-file .env build -q mergefs-mount || { echo "FAIL  build"; exit 1; }
docker compose --env-file .env up -d mergefs-mount >/dev/null 2>&1
check "mounted, and the host sees it (rshared)" wait_mounted

# A second container bound like the service (read-only, rslave), started now: it must see later remounts too.
docker pull -q alpine >/dev/null 2>&1
docker run -d --name watcher -v $R:/host:ro,rslave alpine sleep 600 >/dev/null

echo "== the merged folder"
check "a stored file shows" grep -q stored $M/shoot/stored.mov
check "a ready file shows the fast copy" grep -q ready $M/shoot/ready.mov
refuse "a stored file cannot be written" sh -c "echo x >> $M/shoot/stored.mov"
refuse "a stored file cannot be deleted" rm $M/shoot/stored.mov
check "a stored file is still on slow" test -f $R/slow/shoot/stored.mov
check "a new file lands on fast" sh -c "echo new > $M/shoot/new.mov && test -f $R/fast/shoot/new.mov && ! test -e $R/slow/shoot/new.mov"
check "a new folder under a stored-only folder lands on fast" sh -c "mkdir -p $R/slow/old && mkdir $M/old/sub && echo n > $M/old/sub/n.txt && test -f $R/fast/old/sub/n.txt"
check "an in-place save of a ready file writes the fast copy" sh -c "echo edited > $M/shoot/ready.mov && grep -q edited $R/fast/shoot/ready.mov && grep -q ready $R/slow/shoot/ready.mov"
echo ready > $R/fast/shoot/ready.mov
check "a write through the watcher's view is refused (ro)" sh -c "! docker exec watcher sh -c 'echo x > /host/media/w.txt'"

echo "== delete + create of a ready file (questions.md 9)"
rm -f $M/shoot/ready.mov
check "delete removes only the fast copy" sh -c "! test -e $R/fast/shoot/ready.mov && test -f $R/slow/shoot/ready.mov"
check "the slow copy shows again" grep -q ready $M/shoot/ready.mov
if sh -c "echo rerendered > $M/shoot/ready.mov" 2>/dev/null; then
  echo "info  (b): create at that path WORKS with the default options"
else
  echo "info  (b): create at that path FAILS with the default options: $(sh -c "echo x > $M/shoot/ready.mov" 2>&1 | tail -1)"
fi
if sh -c "rm -f $M/shoot/ready.mov; echo x > $M/shoot/ready.tmp && mv $M/shoot/ready.tmp $M/shoot/ready.mov" 2>/dev/null; then
  echo "info  (b): safe-save (write temp, rename over) WORKS"
else
  echo "info  (b): safe-save (write temp, rename over) FAILS"
fi
rm -f $R/fast/shoot/ready.tmp $R/fast/shoot/ready.mov
echo ready > $R/fast/shoot/ready.mov

echo "== renames (questions.md 10)"
if mv $M/shoot/ready.mov $M/shoot/renamed.mov 2>/dev/null; then
  echo "info  rename of a ready file WORKS: fast=$(ls $R/fast/shoot | tr '\n' ' ') slow=$(ls $R/slow/shoot | tr '\n' ' ')"
  mv $M/shoot/renamed.mov $M/shoot/ready.mov 2>/dev/null || true
else
  echo "info  rename of a ready file FAILS"
fi
refuse "rename of a stored file is refused" mv $M/shoot/stored.mov $M/shoot/stored2.mov
check "the stored file is untouched" test -f $R/slow/shoot/stored.mov

echo "== a fast-only folder (re-renders)"
mkdir -p $M/renders
check "render, delete, render again" sh -c "echo v1 > $M/renders/cut.mov && rm $M/renders/cut.mov && echo v2 > $M/renders/cut.mov && grep -q v2 $R/fast/renders/cut.mov"

echo "== restart and kill"
docker restart mergefs-mount >/dev/null
check "mounted again after a restart" wait_mounted
check "the watcher sees the new mount (rslave)" docker exec watcher sh -c "grep -q stored /host/media/shoot/stored.mov"
docker kill -s KILL mergefs-mount >/dev/null
sleep 1
if ls $M >/dev/null 2>&1; then echo "info  after a hard kill the mount still answers"; else echo "info  after a hard kill the mount is dead: $(ls $M 2>&1 | tail -1)"; fi
docker start mergefs-mount >/dev/null
check "mounted again after a hard kill and a start" wait_mounted
check "the files are all there" sh -c "grep -q stored $M/shoot/stored.mov && grep -q ready $M/shoot/ready.mov"
check "the watcher sees it again" docker exec watcher sh -c "grep -q stored /host/media/shoot/stored.mov"
i=0; until [ "$(docker inspect -f '{{.State.Health.Status}}' mergefs-mount)" = healthy ]; do i=$((i+1)); [ $i -lt 40 ] || break; sleep 1; done
check "health check passes" sh -c "[ \"\$(docker inspect -f '{{.State.Health.Status}}' mergefs-mount)\" = healthy ]"
docker stop mergefs-mount >/dev/null
check "unmounted cleanly on stop" sh -c "! mountpoint -q $M"

echo
[ "$fails" -eq 0 ] && echo "all checks passed" || { echo "$fails checks failed"; exit 1; }
