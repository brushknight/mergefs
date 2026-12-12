#!/bin/sh
# Mounts /branches/fast (read-write: working copies and new files) over /branches/slow (read-only: the safe copies) at
# /host/<name> (default "media"). /host is the folder that holds the mount point, bound with propagation rshared, so
# the host (and anything that shares the folder, like Samba) sees the mount. A mount left dead by a killed container
# is cleared here before mounting again, and the mount is removed cleanly on stop.
set -eu
MNT=/host/${MERGEFS_MEDIA_NAME:-media}
OPTS=${MERGEFS_MOUNT_OPTS:-allow_other,use_ino,cache.files=off,dropcacheonclose=true,category.create=ff,moveonenospc=false,minfreespace=0}

# only ever a FUSE mount at MNT, never anything else
unmount() {
  if grep -qs " $MNT fuse" /proc/mounts; then
    fusermount3 -uz "$MNT" 2>/dev/null || umount -l "$MNT" 2>/dev/null || true
  fi
}

unmount # a dead mount left by a container that was killed
mkdir -p "$MNT"
trap 'unmount; exit 0' TERM INT
mergerfs -f -o "$OPTS,fsname=mergefs" /branches/fast=RW:/branches/slow=RO "$MNT" &
pid=$!
wait "$pid"
