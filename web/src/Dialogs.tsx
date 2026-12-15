// Sign in, Settings, Get info and Delete.
import { useEffect, useState, type ReactNode } from "react";

import { api, ApiError, NoAnswer, Unauthorized, type Drive, type FileInfo, type Settings } from "@/api";
import { Button } from "@/components/ui/button";
import { cn, plural, size, when } from "@/lib/utils";
import type { Row } from "@/List";
import { Art, CopyButton, Dialog, Icon, Sheet } from "@/ui";

export function SignIn({ onOpen }: { onOpen: (token: string) => void }) {
  const [text, setText] = useState("");
  const [wrong, setWrong] = useState<string>();
  const [busy, setBusy] = useState(false);
  const open = async () => {
    setBusy(true);
    try {
      await api.check(text.trim());
      onOpen(text.trim());
    } catch (e) {
      setWrong(e instanceof Unauthorized ? "That token did not work" : e instanceof NoAnswer ? "No answer from mergefs" : String((e as Error).message));
    } finally {
      setBusy(false);
    }
  };
  return (
    <div className="flex min-h-screen items-start justify-center p-4 pt-[12vh]">
      <form
        className="w-full max-w-[460px] rounded-[14px] bg-glass p-2 shadow-2xl backdrop-blur-xl"
        onSubmit={(e) => {
          e.preventDefault();
          void open();
        }}
      >
        <div className="flex h-[38px] items-center px-3 font-semibold">mergefs</div>
        <div className="flex justify-center gap-6 px-3 py-6">
          <Art kind="ssd" width={170} />
          <Art kind="nas" width={170} />
        </div>
        <Sheet className="px-4 pt-4 pb-3">
          <label htmlFor="token" className="block pb-2">
            Token
          </label>
          <input
            id="token"
            type="password"
            autoFocus
            autoComplete="current-password"
            value={text}
            onChange={(e) => {
              setText(e.target.value);
              setWrong(undefined);
            }}
            className={cn(
              "h-[34px] w-full rounded-[5px] border-2 bg-quiet px-3 outline-none",
              wrong ? "border-warn" : "border-fast",
            )}
          />
          <div className={cn("pt-2", wrong ? "text-warn" : "text-text-2")}>
            {wrong ?? (
              <>
                From .env, or <span className="mono">docker logs mergefs</span>
              </>
            )}
          </div>
        </Sheet>
        <Sheet className="mt-1 flex justify-end p-2">
          <Button variant="main" type="submit" disabled={busy || !text.trim()}>
            Open
          </Button>
        </Sheet>
      </form>
    </div>
  );
}

function Line({ label, children, end }: { label: string; children: ReactNode; end?: ReactNode }) {
  return (
    <div className="flex min-h-10 items-center gap-3">
      <div className="w-[170px] shrink-0 text-text-2">{label}</div>
      <div className="min-w-0 flex-1 truncate">{children}</div>
      {end}
    </div>
  );
}

function Group({ title, children }: { title: string; children: ReactNode }) {
  return (
    <Sheet className="mt-1 px-4 pt-3 pb-2">
      <h3 className="pb-1 text-[17px] leading-[22px] font-semibold">{title}</h3>
      {children}
    </Sheet>
  );
}

export function SettingsDialog({
  settings,
  drives,
  token,
  onClose,
  onSaved,
  onSignOut,
}: {
  settings: Settings;
  drives: Drive[];
  token: string;
  onClose: () => void;
  onSaved: (s: Settings) => void;
  onSignOut: () => void;
}) {
  const mf = settings.merged_folder;
  const [edit, setEdit] = useState<string>();
  const [error, setError] = useState<string>();
  const [scan, setScan] = useState(false);
  const save = async () => {
    try {
      const r = await api.saveSettings({ smb_address: edit!.trim() });
      onSaved(r.settings);
      setEdit(undefined);
      setError(undefined);
    } catch (e) {
      setError(e instanceof ApiError ? e.message : String(e));
    }
  };
  const mcp = `claude mcp add --transport http mergefs ${location.origin}/mcp --header "Authorization: Bearer <token>"`;
  const minutes = Math.round(settings.scan_every_seconds / 60);
  return (
    <Dialog
      title="Settings"
      wide
      onClose={onClose}
      action={
        <Button variant="main" onClick={onClose}>
          Done
        </Button>
      }
    >
      <Group title="Merged folder">
        <Line
          label="On your computers"
          end={
            edit === undefined ? (
              <>
                {mf.smb_address && <CopyButton text={mf.smb_address} label="Copy the SMB address" />}
                <Button onClick={() => setEdit(mf.smb_address)}>Edit</Button>
              </>
            ) : (
              <>
                <Button variant="ghost" onClick={() => (setEdit(undefined), setError(undefined))}>
                  Cancel
                </Button>
                <Button variant="main" onClick={() => void save()}>
                  Save
                </Button>
              </>
            )
          }
        >
          {edit === undefined ? (
            <span className="mono">{mf.smb_address || <span className="text-text-2">not set</span>}</span>
          ) : (
            <input
              aria-label="SMB address"
              autoFocus
              placeholder="smb://server/share"
              value={edit}
              onChange={(e) => setEdit(e.target.value)}
              onKeyDown={(e) => e.key === "Enter" && void save()}
              className={cn("mono h-[34px] w-full rounded-[5px] border-2 bg-quiet px-3 outline-none", error ? "border-warn" : "border-fast")}
            />
          )}
        </Line>
        {error && <div className="pb-2 pl-[182px] text-warn">{error}</div>}
        <Line label="On Windows" end={mf.windows_address && <CopyButton text={mf.windows_address} label="Copy the Windows address" />}>
          <span className="mono">{mf.windows_address || <span className="text-text-2">not set</span>}</span>
        </Line>
        <Line
          label="On the server"
          end={
            <span className={cn("flex items-center gap-1.5", mf.mounted === "not mounted" && "text-warn")}>
              {mf.mounted === "mounted" && <Icon name="check" size={18} />}
              {mf.mounted === "mounted" ? "Mounted" : mf.mounted === "not mounted" ? "Not mounted" : "Not checked"}
            </span>
          }
        >
          <span className="mono">{mf.server_path}</span>
        </Line>
      </Group>
      <Group title="Storages">
        {settings.storages.map((s) => {
          const d = drives.find((x) => x.name === s.name);
          return (
            <div key={s.name} className="flex items-center gap-4 py-1.5">
              <Art kind={s.name === "fast" ? "ssd" : "nas-small"} width={128} />
              <div className="min-w-0 flex-1">
                <div className="font-semibold">{s.name === "fast" ? "Fast SSD" : "Safe storage"}</div>
                <div className="mono truncate">{s.path}</div>
              </div>
              {d && (
                <span className="whitespace-nowrap text-text-2">
                  {size(d.free)} of {size(d.total)} free
                </span>
              )}
            </div>
          );
        })}
        <div className="py-1.5 text-text-2">Set in .env on the server</div>
      </Group>
      <Group title="Access">
        <Line
          label="Token"
          end={
            <>
              <CopyButton text={token} label="Copy the token" />
              <Button onClick={onSignOut}>Sign out</Button>
            </>
          }
        >
          <span aria-label="Token, hidden" className="text-[18px] tracking-[2px]">{"•".repeat(20)}</span>
        </Line>
        <div className="pt-2 pb-1.5 text-text-2">Let Claude manage it (MCP)</div>
        <div className="flex items-start gap-2 rounded-[5px] bg-quiet px-3 py-2">
          <code className="mono flex-1 break-words">{mcp}</code>
          <CopyButton text={mcp} label="Copy the MCP command" />
        </div>
        <div className="h-2" />
      </Group>
      <Sheet className="mt-1 flex items-center justify-between px-4 py-2">
        <span className="text-text-2">All files are read again every {plural(minutes, "minute")}</span>
        <Button
          disabled={scan}
          onClick={() => {
            setScan(true);
            void api.scan().finally(() => setTimeout(() => setScan(false), 1500));
          }}
        >
          {scan ? "Scanning" : "Scan now"}
        </Button>
      </Sheet>
    </Dialog>
  );
}

function Place({ kind, title, text, ok, warn }: { kind: "ssd" | "nas-small"; title: string; text: string; ok?: boolean; warn?: boolean }) {
  return (
    <div className="flex items-center gap-4 py-2">
      <Art kind={kind} width={92} />
      <div className="min-w-0 flex-1">
        <div className="font-semibold">{title}</div>
        <div className={warn ? "text-warn" : "text-text-2"}>{text}</div>
      </div>
      {ok && <Icon name="check" size={18} />}
    </div>
  );
}

function short(hash: string): string {
  return `${hash.slice(0, 4)} ${hash.slice(4, 8)} … ${hash.slice(-4)}`;
}

export function InfoDialog({ row, onClose }: { row: Row; onClose: () => void }) {
  const [info, setInfo] = useState<FileInfo>();
  const folder = row.kind === "folder";
  useEffect(() => {
    if (!folder) void api.file(row.path).then(setInfo, () => {});
  }, [row.path, folder]);
  const c = row.counts;
  let fast: string, safe: string;
  let fastOk = false,
    safeOk = false,
    safeWarn = false;
  if (folder && c) {
    fast = c.on_fast ? `${plural(c.on_fast, "file")} of ${c.files}, ${size(c.fast_bytes)}` : "nothing here";
    safe = c.on_slow ? `${plural(c.on_slow, "file")} of ${c.files}, ${size(c.slow_bytes)}` : row.fast_only ? "never: kept on fast only" : "nothing here";
    fastOk = c.files > 0 && c.on_fast === c.files;
    safeOk = c.files > 0 && c.on_slow === c.files;
  } else {
    const f = info ?? { on_fast: row.on_fast, on_slow: row.on_slow, state: row.state, slow_stale: row.state === "changed", slow_verified_at: undefined };
    fast = f.on_fast ? "working copy" : "not here";
    fastOk = f.on_fast;
    if (!f.on_slow) safe = row.fast_only ? "never: kept on fast only" : "no copy yet";
    else if (f.slow_stale) {
      safe = "older than the one on fast";
      safeWarn = true;
    } else if (f.state === "unverified") safe = "copied, checking";
    else {
      safe = f.slow_verified_at ? `checked ${when(f.slow_verified_at)}` : "checked";
      safeOk = true;
    }
  }
  return (
    <Dialog title={row.name} onClose={onClose}>
      <Sheet className="px-4 py-1">
        <div className="flex min-h-10 items-center gap-3">
          <span className="w-[120px] shrink-0 text-text-2">Path</span>
          <span className="min-w-0 flex-1 truncate">{row.path}</span>
          <CopyButton text={row.path} label="Copy the path" />
        </div>
        <div className="flex min-h-10 items-center gap-3">
          <span className="w-[120px] shrink-0 text-text-2">Size</span>
          <span>{size(folder ? (c?.bytes ?? 0) : row.size)}</span>
          {folder && c && <span className="text-text-2">{plural(c.files, "file")}</span>}
        </div>
      </Sheet>
      <Sheet className="mt-1 px-4 py-1">
        <Place kind="ssd" title="On fast" text={fast} ok={fastOk} />
        <Place kind="nas-small" title="In safe storage" text={safe} ok={safeOk} warn={safeWarn} />
      </Sheet>
      {info?.blake3 && (
        <Sheet className="mt-1 flex min-h-11 items-center gap-3 px-4">
          <span className="w-[120px] shrink-0 text-text-2">BLAKE3</span>
          <span className="mono flex-1" title={info.blake3}>
            {short(info.blake3)}
          </span>
          <CopyButton text={info.blake3} label="Copy the BLAKE3 hash" />
        </Sheet>
      )}
    </Dialog>
  );
}

export function DeleteDialog({ row, onClose, onDeleted }: { row: Row; onClose: () => void; onDeleted: () => void }) {
  const folder = row.kind === "folder";
  const [typed, setTyped] = useState("");
  const [error, setError] = useState<string>();
  const [busy, setBusy] = useState(false);
  const c = row.counts;
  const fast = folder ? (c && c.on_fast ? `${plural(c.on_fast, "file")}, ${size(c.fast_bytes)}` : "") : row.on_fast ? size(row.size) : "";
  const safe = folder ? (c && c.on_slow ? `${plural(c.on_slow, "file")}, ${size(c.slow_bytes)}` : "") : row.on_slow ? size(row.size) : "";
  const ready = !folder || typed === row.name;
  const go = async () => {
    setBusy(true);
    try {
      await api.remove(row.path, folder ? (c?.files ?? 0) : undefined);
      onDeleted();
      onClose();
    } catch (e) {
      setError(e instanceof ApiError ? e.message : String(e));
      setBusy(false);
    }
  };
  return (
    <Dialog title={`Delete ${row.name}?`} onClose={onClose}>
      <Sheet className="px-4 py-2">
        <Place kind="ssd" title="Fast" text={fast || "nothing here"} warn={!!fast} />
        <Place kind="nas-small" title="Safe storage" text={safe || "nothing here"} warn={!!safe} />
      </Sheet>
      <Sheet className="mt-1 px-4 py-3">
        <div className="text-warn">This can't be undone</div>
        {folder && (
          <>
            <label htmlFor="confirm" className="block pt-3 pb-2">
              Type the folder name
            </label>
            <input
              id="confirm"
              autoFocus
              autoComplete="off"
              spellCheck={false}
              value={typed}
              onChange={(e) => setTyped(e.target.value)}
              onKeyDown={(e) => e.key === "Enter" && ready && void go()}
              className="h-[34px] w-full rounded-[5px] border-2 border-fast bg-quiet px-3 outline-none"
            />
          </>
        )}
        {error && <div className="pt-2 text-warn">{error}</div>}
      </Sheet>
      <Sheet className="mt-1 flex justify-end gap-2 p-2">
        <Button variant="main" autoFocus={!folder} onClick={onClose}>
          Cancel
        </Button>
        <Button variant="danger" disabled={!ready || busy} onClick={() => void go()}>
          Delete from both
        </Button>
      </Sheet>
    </Dialog>
  );
}
