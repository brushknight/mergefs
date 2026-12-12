# mergefs-mount: the merged folder. mergerfs shows the fast branch (read-write) over the slow branch (read-only) at one
# path, so a file keeps its path whether its working copy is on fast or it is stored on slow only.
FROM debian:bookworm-slim
RUN apt-get update \
 && apt-get install -y --no-install-recommends mergerfs fuse3 tini util-linux \
 && rm -rf /var/lib/apt/lists/*
COPY entrypoint.sh /entrypoint.sh
RUN chmod +x /entrypoint.sh
ENTRYPOINT ["/usr/bin/tini", "--", "/entrypoint.sh"]
