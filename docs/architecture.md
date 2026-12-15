# Architecture

Hexagonal, with the use cases split into commands (writes) and queries (reads). The domain knows the rules and
nothing else; the use cases see the world only through ports; adapters implement the ports. `internal/archtest`
fails the build if an import breaks the direction.

```
cmd/mergefs/main.go            settings and wiring only
internal/
  domain/                      standard library only
    file.go                    File, Location, Stat, State (new, ready, changed, unverified, stored)
    rules.go                   CheckToSlow, CanDropFast, CanReplaceSlow, NeedsProtect, Margin and CheckRoom
    job.go                     Job, kinds (protect, verify, to_fast, to_slow), states, queue priority
    path.go                    CleanPath, Under, the service's own names (.mergefs-part, markers)
    drive.go                   Space, Counts, Event
    group.go                   Group (one move as one line), its state, Rate (speed over 10 s), SecondsLeft
    settings.go                Settings (SMB and Windows addresses) and their check, WindowsAddress
    search.go                  SearchText, MatchName
  ports/
    in/                        the shapes the adapters send and get, the use cases' errors, Changes (the watcher),
                               Events (the live feed)
    in/commands/<use case>/    one package per write: move_to_fast, move_to_slow, pin, fast_only, delete, rename,
                               cancel_job, scan, settings_update. Each: Command (the request as data), Handler
    in/queries/<use case>/     one package per read: drives, tree, file_info, jobs, job, health, search, totals,
                               settings, activity. Each: Query, Handler
    in/usecases/               the bundle of every handler: what REST and MCP get
    out/                       FileStore, SettingsStore, Tokens, Branches, Hasher, Clock, Events, Mount
  app/                         the use cases
    handlers.go                one handler per command and query; UseCases() builds the bundle
    service.go                 Service (what the handlers share), Config, Run (recover, then jobs, watcher changes,
                               full scans, the speed meter)
    scan.go                    reconcile the index with both branches; renames through the merged folder; queue work
    jobs.go                    the runner (one job at a time) and protect, verify, to_fast, to_slow
    read.go                    drives, tree pages, file, jobs, cancel, health
    manage.go                  move (as a group), rename, delete, pin, fast only
    search.go, activity.go     search, totals; moves as activity lines, cancel a move
    settings.go                settings, settings update, token rotation
  adapters/
    fs/                        the branches: verified copy, renameat2, fsync, statfs, ioprio, markers, mount check
    sqlite/                    the index (modernc.org/sqlite), embedded migrations
    hash/                      BLAKE3 (zeebo/blake3)
    http/                      REST, the token check, server-sent events, the embedded web app (dist/)
    mcp/                       ten tools over streamable HTTP
    token/                     the access token: MERGEFS_TOKEN, or a file in the data folder; rotation
    watch/                     fsnotify on fast
    events/                    fan-out of events to listeners
    clock/                     time.Now
web/                           Vite + React + TypeScript + shadcn/ui: App.tsx, List.tsx, Storages.tsx, Dialogs.tsx,
                               rows.ts (the row labels), api.ts; drawings and icons in src/art, src/icons
mac/                           the macOS menu-bar app (SwiftUI), a REST client only
  Sources/MergefsKit/          client, models, what the panel shows, settings (token in the Keychain)
  Sources/MergefsApp/          the menu-bar panel, a window with the same panel, Settings
deploy/
  compose.yml, .env.example    mergefs-mount + mergefs
  mount/                       the mergerfs container
  mount/test/, test/           both on a throwaway Docker host
Dockerfile                     node build, go build, distroless
```

## Rules

- The files on disk are the truth. The index is a cache plus the hashes of the slow copies: everything else that
  matters (pins, fast-only folders) is a file on fast, so a rebuilt index loses nothing but time.
- Only the service writes the slow branch, directly; the merged folder mounts it read-only.
- A slow copy is replaced only when the index marks it stale (the fast copy changed since). Nothing else on slow is
  ever written over.
- A fast copy is dropped only right after its last check, with the index locked: the record still describes the
  file on disk, the slow copy is current, and both copies read back as the recorded hash.
- Only `DELETE /api/v1/files` removes a slow copy (a file, or a folder with everything in it).
- A command or query package imports only the standard library, the domain and the shapes in `ports/in`, never
  another use case. The outbound ports never import the inbound ones. REST and MCP call the use case bundle, never
  the outbound ports. Every use case package is in the bundle, and app sets every handler (tests check all four).
- `Service.mu` guards every read-modify-write of the index and the running job; it is never held during a copy or a
  hash. Scans skip the path of the running job.

## A move to slow, step by step

1. `MoveToSlow` checks the rules (pinned, fast only, changed recently unless forced) and queues a `to_slow` job per file.
2. The runner takes it (moves before background jobs). If the file has no current slow copy, it is copied now:
   read and hash, write `name.mergefs-part`, fsync, drop the cached pages, read the part back and compare,
   `renameat2(RENAME_NOREPLACE)` (or replace a stale copy), fsync the folder.
3. Otherwise both copies are read again, at once (two drives).
4. With the index locked: stat the fast copy, check it still matches the record and was not changed recently, check
   both hashes against the recorded one, unlink the fast copy (open handles keep reading it), prune folders left
   empty on fast that slow still has, save the record and the job in one transaction.

## Renames through the merged folder

mergerfs renames only the fast copy, so the old name would show again from slow. The scan keeps fast copies that
vanished for 10 minutes. A new fast-only file with the same size and mtime (to the nanosecond), and the same name
when several match (a folder rename), is a candidate; it is taken as the renamed file only if its fast copy hashes to
the vanished file's recorded hash. Then the slow copy is renamed too, and a verify job (which remembers the old path,
also across a restart) reads both copies again. If they differ, the slow copy goes back to its old path (or next to
it as "name (kept n)" if that is taken): it is never marked stale, so never overwritten.

## Tests

- `internal/domain`: the rules.
- `internal/app`: the use cases on temp folders with the real filesystem and SQLite adapters and a set clock: crash
  and cancel mid-copy, hash mismatches, open files, writes between verify and unlink, edits after protect, renames,
  rebuilt index, pins, fast-only folders, space, rename and delete (files and folders), tree pages, search, totals,
  settings and token rotation, moves as activity lines (running with a speed, cancelled, partly failed).
- Adapters: SQLite path ranges and the queue, the copier, pins and markers, mount info, the watcher after a rename,
  the token file, every REST handler with fake handlers, every MCP tool through the SDK client.
- `web/e2e`: Playwright on the real binary. `deploy/mount/test`, `deploy/test`: the containers on docker:dind.
- `mac/Tests`: the Swift client and panel against a stub HTTP server on 127.0.0.1.
