# Setup and rules

mergefs keeps files on two drives behind one folder. **Fast** (NVMe) holds working copies and every new file.
**Slow** (HDD) holds a verified copy of every file. You work from the merged folder; a file keeps its path whether
its working copy is on fast or it is stored on slow only.

Two containers:

| Container | What |
|---|---|
| `mergefs-mount` | mergerfs: fast (read-write) over slow (read-only) at `MEDIA_PARENT/MEDIA_NAME`. Its own process, so updating the service never drops the mount. |
| `mergefs` | One Go binary: REST API, MCP, the web app, SQLite. Copies between the branches directly, never through the merged folder. |

## Requirements

- Linux host with Docker and Compose v2, `/dev/fuse`, and a shared root mount (the default on systemd hosts; check
  with `findmnt -o PROPAGATION /`, it should say `shared`).
- Two folders: one on the fast drive, one on the slow drive. And a folder to hold the merged folder.
- amd64 or arm64.

## Three commands

```sh
git clone https://github.com/brushknight/mergefs && cd mergefs/deploy
cp .env.example .env            # set FAST, SLOW, MEDIA_PARENT (and MEDIA_NAME, PORT, MERGEFS_TOKEN)
docker compose up -d --build
```

Then open `http://<host>:8080`. With `MERGEFS_TOKEN` empty, the service makes a token on its first start, keeps it
in its data volume and prints it once: `docker logs mergefs`. The web app asks for it once and keeps it in the browser.

Point Finder, Resolve and other apps at the merged folder (`MEDIA_PARENT/MEDIA_NAME`), shared over SMB (see Samba
below). Never edit the branch folders directly.

## Settings

In `deploy/.env`:

| Variable | Default | What |
|---|---|---|
| `FAST`, `SLOW` | | The branch folders on the host |
| `MEDIA_PARENT` | | The folder that holds the merged folder (not the merged folder itself: a dead mount there would stop the container from starting again) |
| `MEDIA_NAME` | `media` | The merged folder's name |
| `PORT` | `8080` | API, MCP and web app |
| `MERGEFS_TOKEN` | made on first start | One token for the API, MCP and web app |
| `MERGEFS_SETTLE` | `60s` | A new or changed file gets its slow copy once it has not changed for this long |
| `MERGEFS_RECENT` | `10m` | "To safe" skips files changed this recently, unless forced |
| `MERGEFS_COPY_LIMIT_MBPS` | `0` (none) | Caps the copier's reads, in MB/s |
| `MERGEFS_FAST_MARGIN_PERCENT`, `MERGEFS_FAST_MARGIN_GB` | `5`, `50` | A move to fast is refused, before anything is copied, if fast would be left with less free space than the smaller of the two |

The binary also reads `MERGEFS_FAST`, `MERGEFS_SLOW`, `MERGEFS_DATA` (`/data`), `MERGEFS_MEDIA`, `MERGEFS_ADDR`
(`:8080`), `MERGEFS_SCAN_EVERY` (`10m`) and `MERGEFS_LOG` (`info` or `debug`); compose sets the first ones.

## How files move

| State | Where | What happens |
|---|---|---|
| new | fast only | Once it has not changed for `MERGEFS_SETTLE`, it is copied to slow. |
| ready | both | You edit the fast copy. "To safe" drops the fast copy. |
| stored | slow only | The merged folder shows the slow copy, read-only. "To fast" copies it back. |
| changed | both, slow is older | The fast copy changed after its slow copy was made; a new slow copy is made once it settles. |

Every copy is written to `name.mergefs-part`, hashed with BLAKE3 while it is read, synced, read back from the disk
and compared, then renamed into place (never over another file). "To safe" reads both copies again and drops the fast
copy only if both match the recorded hash and the fast copy has not changed. A copy cut short by a crash leaves a
`.mergefs-part` file, removed on the next start; the job runs again.

One copy runs at a time (every copy reads or writes the HDD), at idle IO priority, moves first, background copies
after.

### Rules of the merged folder

- **Deleting a file in the merged folder removes only its fast copy.** If it has a slow copy, that copy shows again
  in its place (the older version, if the file changed after its slow copy was made). Only `DELETE /api/v1/files?path=…&confirm=…` removes both copies.
- **Deleting a file, then creating a new one at the same path, fails** when the file had a slow copy: the path now
  shows the read-only slow copy ("Read-only file system"). Saving over a file in place, and "safe save" (write a
  temporary file, then rename it over), work. Apps that delete and re-create (render outputs, for example) belong in
  a **fast-only folder**.
- **Fast-only folders**: nothing under them is ever copied to slow or moved there. Mark one with
  `POST /api/v1/folders/fast-only {"path": "renders", "fast_only": true}`; the mark is a `.mergefs-fast-only` file in
  the folder on fast.
- **Renaming** a file or folder that has a slow copy renames its fast copy; the service sees the rename, checks by
  hash that the new name holds the same bytes, and renames the slow copy to match. Renaming something that is stored
  only (slow only) is refused in the merged folder: use `POST /api/v1/files/rename {"from": …, "to": …}`.
- **Pinned files** stay on fast; "To safe" skips them. `POST /api/v1/files/pin {"path": …, "pinned": true}` (a folder
  pins every file in it; pinning a stored file brings it to fast). Pins are kept in a `.mergefs-pinned` file per
  folder on fast.
- Names the service keeps for itself are never listed or moved: `*.mergefs-part`, `.mergefs-fast-only`,
  `.mergefs-pinned`, and macOS's `.DS_Store`. Symlinks are listed and never moved.

## Samba

Share the merged folder with its own share, with no oplocks or leases and no `fruit` or extended attributes. With
them, a Mac keeps cached bytes of a file that changed on the server (it re-renders under a new inode) and Finder's
metadata writes fail on stored (read-only) files, both ending in Finder error -8084.

```ini
[media]
   path = /srv/mergefs/media
   read only = no
   oplocks = no
   level2 oplocks = no
   smb2 leases = no
   ea support = no
   store dos attributes = no
   vfs objects =
```

Names are kept as bytes, never changed. macOS can write a name decomposed (NFD, "e" plus an accent mark): such a
file shows in a listing over SMB but a Mac cannot open it by its path. v1 does not rename such files; rename them
through the API if one shows up.

## Backups

The index lives in the `mergefs-data` volume (`/data/mergefs.db`, plus `/data/token`). The files on disk are the
truth: delete the index and the next start rebuilds it, but every slow copy is then hashed again (hours on a large
HDD). Back the volume up.

## API

Every call takes `Authorization: Bearer <token>`, except `/healthz`. Errors are `{"error": "…"}`.

| Call | What |
|---|---|
| `GET /healthz` | Service up, index answers, merged folder mounted. 503 when not. |
| `GET /api/v1/drives` | Fast and slow: path, total, used, free (bytes). |
| `GET /api/v1/tree?path=&offset=&limit=` | One page of a folder's children (default 500, at most 5000), folders first: name, size, on_fast, on_slow, state, counts for folders, the open job; `total` counts every child. |
| `GET /api/v1/search?q=&offset=&limit=` | Files and folders by name, case blind (with a slash: files by whole path), folders first, with `total`. |
| `GET /api/v1/totals` | Files, folders, bytes, and how many are on fast and in safe storage. |
| `GET /api/v1/files?path=` | One file: size, BLAKE3 of the slow copy, where it is, last verified. |
| `POST /api/v1/moves` | `{"paths": […], "to": "fast"\|"slow", "force": false}` → `{"group": …, "jobs": […], "skipped": [{"path", "reason"}]}`. Folders expand to their files. Instead of `paths`, `"query"` moves the files a search for it matches. A move to fast that would not fit is refused whole (409). |
| `GET /api/v1/jobs?state=queued,running&limit=` | Jobs, newest first, with bytes done of total and the reason a job failed. |
| `GET /api/v1/jobs/{id}`, `DELETE /api/v1/jobs/{id}` | One job; cancel a queued or running one (the source is never touched). |
| `GET /api/v1/activity?limit=` | Each move as one line, newest first: files, state, bytes done, the file moving now, `speed` (bytes a second) and `seconds_left`; background copies counted apart. |
| `DELETE /api/v1/activity/{id}` | Cancel every file of a move still waiting or moving. |
| `GET /api/v1/events` | Server-sent events: `job`, `file`, `drives`, `scan`, `settings`. |
| `POST /api/v1/files/rename` | `{"from", "to"}`: on both branches, never over anything. |
| `DELETE /api/v1/files?path=&confirm=&files=` | Removes a file, or a folder, from both storages; `confirm` repeats the path. A folder loses only the files the index counts, then the folders left empty; it is refused (409), with nothing deleted, when a storage holds a file there that is not counted yet, or when `files` (the count the person was shown) differs. Refused while a job inside is open, and for any path through a symlinked folder (400). |
| `POST /api/v1/files/pin` | `{"path", "pinned"}`. |
| `POST /api/v1/folders/fast-only` | `{"path", "fast_only"}`. |
| `POST /api/v1/scan` | Scan both branches now. |
| `GET /api/v1/settings` | The merged folder (path on the server, mounted, SMB and Windows addresses), both storage folders, where the token comes from. Never the token. |
| `PUT /api/v1/settings` | `{"smb_address", "windows_address", "rotate_token"}`, each optional. A rotation answers the new `token` once; the old one stops at once. Refused (409) when the token is set by `MERGEFS_TOKEN`. |

## MCP

Streamable HTTP at `http://<host>:8080/mcp`, the same token as a bearer header. Tools: `drives`, `list`,
`file_info`, `search`, `totals`, `move_to_fast`, `move_to_slow` (with `force`), `jobs`, `activity`, `cancel_job` (a job
or a whole move). No delete and no settings over MCP.

For Claude Code:

```sh
claude mcp add --transport http mergefs http://<host>:8080/mcp --header "Authorization: Bearer <token>"
```

## macOS app

A menu-bar app: both storages, the move that runs (with cancel), the last moves (each can go back the other way),
Open folder and Open mergefs (the web app). Settings: the server's address and token (kept in the Keychain), and
where the merged folder is mounted on this Mac; left empty, Open folder opens the server's SMB address.

`make mac` builds `bin/mergefs.app` (macOS 14 or later, Xcode command line tools). It is not signed: the first time,
right-click it and choose Open.

## Tests

| Command | What |
|---|---|
| `make test` | Go tests (domain, use cases on temp folders, adapters, import rules) |
| `make test-linux` | The same in a Linux container (the copier's Linux-only calls) |
| `make e2e` | Playwright on the real binary: sign in, moves, search, menu, delete, settings, trouble, dark |
| `make test-mount`, `make test-stack` | The containers on a throwaway Docker host (docker:dind): restarts, hard kills, renames and deletes through the merged folder, a kill in the middle of a copy |
| `make test-mac` | The macOS app's client and panel against a stub server |
| `make image-multiarch` | Both images for amd64 and arm64 |
