<p align="center">
  <picture>
    <source media="(prefers-reduced-motion: reduce)" srcset="assets/hero.png">
    <img src="assets/hero.webp" width="100%" alt="mergefs: your apps open one folder. Four apps connect to one merged folder, /media/2026-12-04_shoot. New clips land on the fast SSD, a copy goes to safe storage on an 8-bay NAS and is read back and checked, then the fast copy is released. DaVinci Resolve plays the clip from safe storage at the same path.">
  </picture>
</p>
<p align="center"><sub>The same loop as <a href="assets/hero.mp4">a video</a>.</sub></p>

# mergefs

Fast storage and safe storage behind one folder. Files move between them, and their paths never change.

## The problem

You edit from a fast SSD and archive to a big RAID. When you move finished footage to the archive, its path
changes. Your editing app shows "Media Offline", and you re-link every project by hand.

With mergefs you don't. Your apps open one folder. A file stays at the same path whether its working copy is on
fast or it lives only in safe storage. It still opens from safe storage, and one click copies it back to fast for
editing.

## How it works

```mermaid
flowchart LR
  subgraph apps["your apps"]
    direction TB
    fcp["Final Cut Pro"]
    dvr["DaVinci Resolve"]
    ppro["Premiere Pro"]
    finder["Finder"]
  end
  fcp --> media
  dvr --> media
  ppro --> media
  finder --> media
  media["/media<br/>merged folder<br/><i>a view: holds no files</i>"] --> engine["mergerfs engine<br/>(container)"]
  engine --> fast["fast<br/>working copy<br/>SSD / NVMe"]
  engine --> safe["safe storage<br/>every file, checked<br/>RAID / archive"]
  cp["mergefs<br/>control plane<br/>web app, REST, MCP"] -.-> engine
  cp -. "managing" .-> safe
  cp -.-> fast
  linkStyle 7,8,9 stroke-dasharray: 6 4
```

Left to right:

1. **Your apps** open files in `/media`, as on any share. They never see the drives behind it.
2. **The merged folder is ephemeral.** It is a view, not storage: it holds no data of its own. Stop the mount and
   every file is still on the drives; start it again and the same tree is back.
3. **The mergerfs engine** draws that view. It is a [mergerfs](https://github.com/trapexit/mergerfs) mount in its
   own container, fed two folders: fast (read-write) over safe storage (read-only). Each file shows its fast copy
   when there is one, otherwise its safe copy, at the same path either way.
4. **The drives** hold the real files. Fast is the working copy, like a cache. Safe storage keeps every file, checked.
5. **The control plane** (dashed lines) manages the two folders: it copies to safe storage, checks, releases fast
   copies and brings files back. It also watches that the engine's mount is up. It is one Go binary in a second
   container (the web app, a REST API, MCP and a SQLite index), and it copies between the drives directly, never
   through the merged folder, so it never slows down editing.

## Rules

- **Every file gets a checked copy in safe storage.** Once a new or changed file stops changing, it is copied, the
  copy is read back from disk, and its BLAKE3 hash is compared.
- **"To safe" only releases the fast copy.** It reads both copies again and drops the fast one only if both match
  and the file has not changed. It skips files changed in the last 10 minutes unless forced.
- **Only an explicit API delete touches the safe copy.** Deleting a file in the merged folder removes its fast copy
  only; the safe copy shows again in its place.
- **The files on disk are the truth.** Pins and fast-only folders are small marker files on fast. Lose the index
  and the next start rebuilds it.

## Features

Captures of the running v2 binary with demo files.

**Where every file is, at a glance.** Each file and folder has two labels: one for fast, one for safe storage. Safe
shows only after the copy is checked. One button moves it, **To fast** or **To safe**, and the bar at the bottom
shows the move with the time left.

<p align="center"><img src="assets/ui-light.png" width="100%" alt="The mergefs web app in light mode. At the top, the Fast SSD and the Safe storage NAS with their used space, and the merged folder address smb://nas.example/media. Below, a folder tree: C0103.MP4 is being copied to fast at 19 percent, C0104.MP4 is next, the other clips show Safe, and folders show All or a count. A bar at the bottom reads 2 files to fast, 13 percent, 1 min left, 1 waiting."></p>

<table>
<tr>
<td width="50%"><b>Light and dark</b>, following the system.<br><br><img src="assets/ui-dark.png" alt="The web app in dark mode: the 2026-12-04_shoot folder open, its four clips labelled Fast and Safe, C0001.MP4 pinned to fast."></td>
<td width="50%"><b>A menu on every row</b>, by right-click or the dots: To fast, To safe, Pin to fast, Keep on fast only, Get info, Copy path, Delete from both storages.<br><br><img src="assets/ui-menu.png" alt="The row menu open on C0003.MP4, with To fast greyed out because the file is already on fast, and Delete from both storages in red."></td>
</tr>
<tr>
<td width="50%"><b>Settings</b>: the merged folder's addresses to copy and whether it is mounted, both storage folders, the token and the MCP command, and Scan now.<br><br><img src="assets/ui-settings.png" alt="The Settings sheet: the merged folder on your computers, on Windows and on the server, marked Mounted; Fast SSD and Safe storage with their folders and free space; the token hidden with Sign out; the command to add mergefs to Claude over MCP; Scan now."></td>
<td width="50%"><b>A macOS menu-bar app</b>: both storages and what is moving, one click from the menu bar. <code>make mac</code> builds it (see <a href="docs/setup.md">setup</a>).<br><br><img src="assets/ui-mac.png" alt="The mergefs menu-bar panel on macOS: Fast SSD with 285 MB free, Safe storage with 2.6 GB free, 2 files moving to fast at 8 percent with 1 min left and 1 waiting, and the buttons Open folder and Open mergefs."></td>
</tr>
</table>

## Quick start

You need Linux with Docker Compose v2 and `/dev/fuse`, a folder on the fast drive and one on the safe storage
drive. Both amd64 and arm64 work.

```sh
git clone https://github.com/brushknight/mergefs && cd mergefs/deploy
cp .env.example .env    # set FAST, SLOW, MEDIA_PARENT, MERGEFS_TOKEN
docker compose up -d --build
```

Two containers start: `mergefs-mount` (the merged folder) and `mergefs` (the control plane on port 8080).

| `.env` | What |
|---|---|
| `FAST` | The folder on the fast drive |
| `SLOW` | The folder on safe storage (the API and settings call it "slow") |
| `MEDIA_PARENT` | The folder that holds the merged folder; `MEDIA_NAME` (default `media`) names it |
| `MERGEFS_TOKEN` | One token for the web app, API and MCP. Leave it empty and one is made: `docker logs mergefs` |

Share the merged folder, never the branch folders. More settings, and what each file state means, are in
[docs/setup.md](docs/setup.md).

## REST API

Every call takes `Authorization: Bearer <token>`, except `/healthz`.

| Call | What |
|---|---|
| `GET /healthz` | Up, index answers, merged folder mounted (503 when not) |
| `GET /api/v1/drives` | Both drives: total, used, free |
| `GET /api/v1/tree?path=&offset=&limit=` | One page of a folder's children, where each one is, the open job |
| `GET /api/v1/search?q=`, `GET /api/v1/totals` | Find files and folders by name; count everything |
| `GET /api/v1/files?path=` | One file: size, hash, where it is, last checked |
| `POST /api/v1/moves` | `{"paths": [...], "to": "fast" \| "slow", "force": false}`, or `"query"` instead of `paths` |
| `GET /api/v1/activity`, `DELETE /api/v1/activity/{id}` | Each move as one line, with speed and time left; cancel a move |
| `GET /api/v1/jobs`, `GET/DELETE /api/v1/jobs/{id}` | Jobs with progress; cancel one |
| `GET /api/v1/events` | Server-sent events: jobs, files, drives |
| `POST /api/v1/files/rename`, `DELETE /api/v1/files` | Rename on both drives; delete a file or folder from both (`confirm` repeats the path; a folder only as counted, `files`) |
| `POST /api/v1/files/pin`, `POST /api/v1/folders/fast-only` | Keep a file on fast; never move a folder to safe storage |
| `POST /api/v1/scan` | Scan both drives now |
| `GET/PUT /api/v1/settings` | The merged folder's addresses, both folders; rotate the token |

## MCP

Streamable HTTP at `/mcp`, with the same token. Tools: `drives`, `list`, `file_info`, `search`, `totals`,
`move_to_fast`, `move_to_slow`, `jobs`, `activity`, `cancel_job`. There is no delete and no settings change over MCP.

```sh
claude mcp add --transport http mergefs http://<host>:8080/mcp --header "Authorization: Bearer <token>"
```

## Samba

Give the merged folder its own share, with no oplocks or leases and no `fruit` or extended attributes. Otherwise a
Mac keeps stale cached bytes, and Finder's metadata writes fail on files that live only in safe storage (error
-8084).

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

**FUSE passthrough:** mergerfs 2.40+ on Linux 6.9+ can hand reads to the kernel for near-native speed. The mount
image uses Debian bookworm's mergerfs 2.33, which does not have it. Passthrough is not tested with mergefs yet.

## FAQ

**Is this mergerfs?** No. mergefs uses [mergerfs](https://github.com/trapexit/mergerfs) for the merged folder; that is
a different project. mergefs adds the control plane: checked copies, moves, the web app, the API and MCP.

**What if the SSD dies?** Every file that has settled has a checked copy in safe storage, and the merged folder
shows it in place. Files still changing, or in a fast-only folder, exist only on fast.

**I deleted a file and saved a new one with the same name, and it failed.** The delete brought the read-only safe
copy back at that path. Saving in place and "safe save" work. Put folders where apps delete and re-create files
(render outputs) in a fast-only folder. See [docs/setup.md](docs/setup.md#rules-of-the-merged-folder).

**Can I rename in Finder?** Yes for files with a fast copy: mergefs notices and renames the safe copy too, after
checking by hash that it is the same file. Files that live only in safe storage are renamed through the API.

**How does it fit together?** See [docs/architecture.md](docs/architecture.md).

## Status

Early development. Tested in containers and on Docker Desktop, not yet on real disks or a NAS. Expect changes.

## License

[MIT](LICENSE)
