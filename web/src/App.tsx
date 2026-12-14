// The mergefs window: header, storages, trouble, the list (tree or search) and the running move.
import { useCallback, useEffect, useRef, useState } from "react";

import {
  api,
  ApiError,
  follow,
  NoAnswer,
  token,
  Unauthorized,
  type Activity,
  type Drive,
  type Entry,
  type Location,
  type Move,
  type Search,
  type Settings,
  type Totals,
} from "@/api";
import { Button } from "@/components/ui/button";
import { DeleteDialog, InfoDialog, SettingsDialog, SignIn } from "@/Dialogs";
import { Header, More, RowLine, type Row, type RowActions } from "@/List";
import { base, count, plural, timeLeft, when } from "@/lib/utils";
import { Storages } from "@/Storages";
import { Bar, copyText, CopyButton, Icon, Menu, Sheet } from "@/ui";

const PAGE = 200;
const EXPAND_MAX = 200; // Expand all opens at most this many folders

interface Folder {
  entries: Entry[];
  total: number;
}

interface Trouble {
  key: string;
  title: string;
  text: string;
  red: boolean;
  code?: string;
  action?: { label: string; run: () => void };
}

export default function App() {
  const [tok, setTok] = useState(token.get());
  if (!tok)
    return (
      <SignIn
        onOpen={(t) => {
          token.set(t);
          setTok(t);
        }}
      />
    );
  return (
    <Main
      tok={tok}
      onSignOut={() => {
        token.clear();
        setTok("");
      }}
    />
  );
}

function Main({ tok, onSignOut }: { tok: string; onSignOut: () => void }) {
  const [drives, setDrives] = useState<Drive[]>([]);
  const [totals, setTotals] = useState<Totals>();
  const [settings, setSettings] = useState<Settings>();
  const [activity, setActivity] = useState<Activity>({ moves: [], background: { queued: 0, running: 0 } });
  const [down, setDown] = useState(false);
  const [mounted, setMounted] = useState<string>();
  const [folders, setFolders] = useState<Record<string, Folder>>({});
  const [open, setOpen] = useState<Set<string>>(new Set());
  const [query, setQuery] = useState("");
  const [found, setFound] = useState<Search>();
  const [menu, setMenu] = useState<{ row: Row; at: { x: number; y: number } }>();
  const [info, setInfo] = useState<Row>();
  const [del, setDel] = useState<Row>();
  const [showSettings, setShowSettings] = useState(false);
  const [stayed, setStayed] = useState<string[]>([]);
  const [failure, setFailure] = useState<{ name: string; text: string; retry: () => void }>();
  const [dismissed, setDismissed] = useState<Set<number>>(new Set());

  const foldersRef = useRef(folders);
  foldersRef.current = folders;
  const openRef = useRef(open);
  openRef.current = open;
  const queryRef = useRef(query);
  queryRef.current = query;

  const guard = useCallback(
    (e: unknown) => {
      if (e instanceof Unauthorized) onSignOut();
      else if (e instanceof NoAnswer) setDown(true);
    },
    [onSignOut],
  );

  const load = useCallback(
    async (path: string, n = PAGE) => {
      const t = await api.tree(path, 0, Math.max(n, PAGE));
      setFolders((f) => ({ ...f, [path]: { entries: t.entries, total: t.total } }));
      return t;
    },
    [],
  );

  const runSearch = useCallback(async (q: string, n = 100) => {
    if (!q.trim()) {
      setFound(undefined);
      return;
    }
    const r = await api.search(q.trim(), 0, Math.max(n, 100));
    if (queryRef.current === q) setFound(r);
  }, []);

  const refreshActivity = useCallback(async () => {
    try {
      setActivity(await api.activity(5));
    } catch (e) {
      guard(e);
    }
  }, [guard]);

  /** Everything on screen again: what an event may have changed. */
  const refresh = useCallback(async () => {
    try {
      const paths = ["", ...[...openRef.current].filter((p) => foldersRef.current[p])];
      const [d, t] = await Promise.all([
        api.drives(),
        api.totals(),
        ...paths.map((p) => load(p, foldersRef.current[p]?.entries.length)),
        queryRef.current ? runSearch(queryRef.current, found?.items.length) : Promise.resolve(),
        refreshActivity(),
      ]);
      setDrives(d as Drive[]);
      setTotals(t as Totals);
      setDown(false);
    } catch (e) {
      guard(e);
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [load, runSearch, refreshActivity, guard]);

  const refreshSoon = useRef<ReturnType<typeof setTimeout>>(undefined);
  const soon = useCallback(() => {
    clearTimeout(refreshSoon.current);
    refreshSoon.current = setTimeout(() => void refresh(), 250);
  }, [refresh]);

  // first load, the event stream and the health check
  useEffect(() => {
    void refresh();
    void api.settings().then(setSettings, guard);
    const stop = follow(
      (e) => {
        if (e.type === "settings") void api.settings().then(setSettings, guard);
        soon();
      },
      () => {
        setDown(false);
        soon();
      },
      onSignOut,
    );
    const health = async () => {
      try {
        const h = await api.health();
        setMounted(h.media);
        setDown(false);
      } catch {
        setDown(true);
      }
    };
    void health();
    const t = setInterval(health, 10_000);
    return () => {
      stop();
      clearInterval(t);
    };
  }, [tok, refresh, soon, guard, onSignOut]);

  // while a move runs, the speed and time left need a fresh look every second
  const running = activity.moves.some((m) => m.state === "running" || m.state === "queued");
  useEffect(() => {
    if (!running) return;
    const t = setInterval(() => void refreshActivity(), 1000);
    return () => clearInterval(t);
  }, [running, refreshActivity]);

  // search as you type
  useEffect(() => {
    const t = setTimeout(() => void runSearch(query).catch(guard), 200);
    return () => clearTimeout(t);
  }, [query, runSearch, guard]);

  const toggle = (path: string) => {
    const next = new Set(open);
    if (next.has(path)) next.delete(path);
    else {
      next.add(path);
      if (!folders[path]) void load(path).catch(guard);
    }
    setOpen(next);
  };

  const expandAll = async () => {
    const next = new Set(open);
    let level = (folders[""]?.entries ?? []).filter((e) => e.kind === "folder").map((e) => e.path);
    try {
      while (level.length && next.size < EXPAND_MAX) {
        level = level.slice(0, EXPAND_MAX - next.size);
        level.forEach((p) => next.add(p));
        setOpen(new Set(next));
        const trees = await Promise.all(level.map((p) => (foldersRef.current[p] ? Promise.resolve(foldersRef.current[p]) : load(p))));
        level = trees.flatMap((t) => t.entries.filter((e) => e.kind === "folder").map((e) => e.path));
      }
    } catch (e) {
      guard(e);
    }
  };

  const move = async (paths: string[], to: Location, name: string, force = false) => {
    try {
      const r = await api.move(paths, to, force);
      const changed = r.skipped.filter((s) => s.reason === "changed recently").map((s) => s.path);
      setStayed(changed);
      setFailure(undefined);
      soon();
    } catch (e) {
      guard(e);
      if (e instanceof ApiError)
        setFailure({ name, text: e.message, retry: () => void move(paths, to, name, force) });
    }
  };

  const act: RowActions = {
    move: (row, to) => void move([row.path], to, row.name),
    cancel: (job) => void api.cancelJob(job).then(soon, guard),
    menu: (row, at) => setMenu({ row, at }),
    toggle,
  };

  // trouble: one sheet above the list
  const trouble: Trouble[] = [];
  if (down) trouble.push({ key: "down", title: "No answer from mergefs", text: "It tries again by itself", red: true });
  else if (mounted === "not mounted")
    trouble.push({
      key: "mount",
      title: "Merged folder not mounted",
      text: "Your files are still on both storages",
      red: true,
      code: "docker restart mergefs-mount",
    });
  const last = activity.moves[0];
  if (failure)
    trouble.push({
      key: "fail",
      title: `${failure.name} was not moved`,
      text: failure.text,
      red: true,
      action: { label: "Try again", run: failure.retry },
    });
  else if (last && (last.state === "failed" || last.state === "partial") && !dismissed.has(last.id)) {
    const path = last.failed_path ?? "";
    trouble.push({
      key: `move-${last.id}`,
      title: `${path ? base(path) : last.name || plural(last.failed, "file")} was not moved`,
      text: last.error ?? "",
      red: true,
      action: {
        label: "Try again",
        run: () => {
          setDismissed(new Set(dismissed).add(last.id));
          if (path) void move([path], last.to, base(path));
        },
      },
    });
  }
  if (stayed.length)
    trouble.push({
      key: "stayed",
      title: `${plural(stayed.length, "file")} stayed on fast`,
      text: stayed.length === 1 ? "It changed a moment ago" : "They changed a moment ago",
      red: false,
      action: { label: "Move anyway", run: () => void move(stayed, "slow", base(stayed[0]), true) },
    });

  const lights = activity.moves.some((m) => m.state === "running" && m.to === "fast")
    ? "out"
    : activity.moves.some((m) => m.state === "running" && m.to === "slow") || activity.background.running > 0
      ? "in"
      : undefined;

  const rows = (path: string, depth: number): React.ReactNode[] => {
    const f = folders[path];
    if (!f) return [];
    const out: React.ReactNode[] = [];
    for (const e of f.entries) {
      const isOpen = open.has(e.path);
      out.push(<RowLine key={e.path} row={e} depth={depth} open={isOpen} act={act} />);
      if (e.kind === "folder" && isOpen) out.push(...rows(e.path, depth + 1));
    }
    if (f.total > f.entries.length)
      out.push(
        <More
          key={`${path}/+more`}
          left={f.total - f.entries.length}
          depth={depth}
          onClick={() =>
            void api.tree(path, f.entries.length, PAGE).then(
              (t) => setFolders((all) => ({ ...all, [path]: { entries: [...all[path].entries, ...t.entries], total: t.total } })),
              guard,
            )
          }
        />,
      );
    return out;
  };

  const allOf = async (to: Location) => {
    if (!found) return;
    let items = found.items;
    for (let off = items.length; off < found.total; off += 1000) {
      const r = await api.search(found.query, off, 1000);
      items = items.concat(r.items);
    }
    const files = items.filter((i) => i.kind === "file").map((i) => i.path);
    void move(files, to, plural(files.length, "file"));
  };

  const menuRow = menu?.row;
  const folder = menuRow?.kind === "folder";
  const c = menuRow?.counts;

  return (
    <div className="mx-auto max-w-[1100px] p-4 sm:p-8">
      <div className="flex flex-col gap-1 rounded-[14px] bg-glass p-2 shadow-2xl backdrop-blur-xl">
        <header className="flex min-h-[38px] items-center gap-2 pl-3">
          <h1 className="font-semibold">mergefs</h1>
          <span className="flex-1" />
          <div className="flex h-8 w-[240px] items-center gap-2 rounded-[5px] bg-sheet px-2.5">
            <Icon name="search" size={18} className="text-text-2" />
            <input
              aria-label="Search"
              placeholder={totals ? `Search ${count(totals.files)} files` : "Search"}
              value={query}
              onChange={(e) => setQuery(e.target.value)}
              onKeyDown={(e) => e.key === "Escape" && setQuery("")}
              className="min-w-0 flex-1 bg-transparent outline-none placeholder:text-text-2"
            />
            {query && (
              <button aria-label="Clear the search" onClick={() => setQuery("")} className="text-text-2 hover:text-ink">
                <Icon name="close" size={18} />
              </button>
            )}
          </div>
          <Button variant="sheet" onClick={() => void expandAll()} disabled={!!query}>
            <Icon name="expand-all" size={18} />
            Expand all
          </Button>
          <Button variant="sheet" onClick={() => setOpen(new Set())} disabled={!!query}>
            <Icon name="collapse-all" size={18} />
            Collapse all
          </Button>
          <Button variant="ghost" size="icon" aria-label="Settings" onClick={() => setShowSettings(true)}>
            <Icon name="settings" />
          </Button>
        </header>

        <Storages drives={drives} settings={settings} lights={lights} />

        {trouble.length > 0 && (
          <Sheet className="px-4 py-2" data-testid="trouble">
            {trouble.map((t, i) => (
              <div key={t.key} className={i > 0 ? "mt-2 border-t pt-2" : ""}>
                <div className="flex items-center gap-3">
                  <div className="min-w-0 flex-1">
                    <div className={t.red ? "font-semibold text-warn" : "font-semibold"}>{t.title}</div>
                    <div className="text-text-2">{t.text}</div>
                  </div>
                  {t.action && <Button onClick={t.action.run}>{t.action.label}</Button>}
                </div>
                {t.code && (
                  <div className="mt-2 flex items-center gap-2 rounded-[5px] bg-quiet px-3 py-1">
                    <code className="mono flex-1">{t.code}</code>
                    <CopyButton text={t.code} label="Copy the command" />
                  </div>
                )}
              </div>
            ))}
          </Sheet>
        )}

        <Sheet className="overflow-x-auto py-2" aria-label="Files">
          <div role="tree" className="min-w-[760px]">
            {found ? (
              <>
                <div className="flex h-12 items-center gap-3 px-4">
                  <span className="font-semibold" data-testid="found">
                    {plural(found.files, "file")}
                  </span>
                  <span className="text-text-2">in {plural(found.in_folders, "folder")}</span>
                  <span className="flex-1" />
                  <Button disabled={found.files === 0} onClick={() => void allOf("fast")}>
                    All to fast
                  </Button>
                  <Button disabled={found.files === 0} onClick={() => void allOf("slow")}>
                    All to safe
                  </Button>
                </div>
                <Header />
                {found.items.map((it) => (
                  <RowLine
                    key={it.path}
                    row={{ ...it, folder: it.folder }}
                    depth={0}
                    mark={found.query.includes("/") ? undefined : found.query}
                    act={{ ...act, toggle: undefined }}
                  />
                ))}
                {found.total > found.items.length && (
                  <More
                    left={found.total - found.items.length}
                    depth={0}
                    onClick={() =>
                      void api.search(found.query, found.items.length, 100).then(
                        (r) => setFound({ ...found, items: [...found.items, ...r.items] }),
                        guard,
                      )
                    }
                  />
                )}
                {found.total === 0 && <div className="px-4 py-6 text-text-2">Nothing matches</div>}
              </>
            ) : (
              <>
                <Header />
                {rows("", 0)}
                {folders[""] && folders[""].total === 0 && (
                  <div className="px-4 py-6 text-text-2">No files yet. Put files in the merged folder.</div>
                )}
              </>
            )}
          </div>
        </Sheet>

        <Footer moves={activity.moves} onCancel={(id) => void api.cancelMove(id).then(soon, guard)} />
      </div>

      {menu && menuRow && (
        <Menu
          at={menu.at}
          onClose={() => setMenu(undefined)}
          groups={[
            [
              {
                label: "To fast",
                disabled: folder ? !c || c.files === 0 || c.on_fast >= c.files : menuRow.on_fast || !menuRow.on_slow,
                onSelect: () => act.move(menuRow, "fast"),
              },
              {
                label: "To safe",
                disabled: folder ? !c || c.on_fast === 0 || !!menuRow.fast_only : !menuRow.on_fast || !!menuRow.pinned || !!menuRow.fast_only,
                onSelect: () => act.move(menuRow, "slow"),
              },
            ],
            [
              {
                label: menuRow.pinned ? "Unpin" : "Pin to fast",
                disabled: folder,
                onSelect: () => void api.pin(menuRow.path, !menuRow.pinned).then(soon, guard),
              },
              {
                label: menuRow.fast_only ? "Stop keeping on fast only" : "Keep on fast only",
                disabled: !folder,
                onSelect: () => void api.fastOnly(menuRow.path, !menuRow.fast_only).then(soon, guard),
              },
            ],
            [
              { label: "Get info", onSelect: () => setInfo(menuRow) },
              { label: "Copy path", onSelect: () => copyText(menuRow.path) },
            ],
            [{ label: "Delete from both storages", danger: true, onSelect: () => setDel(menuRow) }],
          ]}
        />
      )}
      {info && <InfoDialog row={info} onClose={() => setInfo(undefined)} />}
      {del && <DeleteDialog row={del} onClose={() => setDel(undefined)} onDeleted={soon} />}
      {showSettings && settings && (
        <SettingsDialog
          settings={settings}
          drives={drives}
          token={tok}
          onClose={() => setShowSettings(false)}
          onSaved={setSettings}
          onSignOut={onSignOut}
        />
      )}
    </div>
  );
}

function moveName(m: Move): string {
  return m.name || plural(m.files, "file");
}

/** The running move, or the last one when none runs. */
function Footer({ moves, onCancel }: { moves: Move[]; onCancel: (id: number) => void }) {
  const now = moves.find((m) => m.state === "running") ?? moves.find((m) => m.state === "queued");
  if (now) {
    const waiting = moves.filter((m) => m.id !== now.id && (m.state === "queued" || m.state === "running")).length + now.waiting;
    const left = now.seconds_left !== undefined && now.seconds_left !== null ? `, ${timeLeft(now.seconds_left)}` : "";
    return (
      <Sheet className="flex h-12 items-center gap-4 px-4" data-testid="footer">
        <span className="min-w-0 truncate">
          <b className="font-semibold">{moveName(now)}</b> to {now.to === "fast" ? "fast" : "safe"}
        </span>
        <span className="flex-1" />
        <Bar share={now.percent / 100} tone={now.to === "fast" ? "fast" : "safe"} className="w-[260px] shrink" />
        <span className="whitespace-nowrap" data-testid="footer-progress">
          {now.state === "queued" ? "Next" : `${Math.floor(now.percent)}%${left}`}
        </span>
        {waiting > 0 && <span className="whitespace-nowrap text-text-2">{count(waiting)} waiting</span>}
        <Button size="default" variant="ghost" onClick={() => onCancel(now.id)}>
          Cancel
        </Button>
      </Sheet>
    );
  }
  const last = moves[0];
  if (!last) return null;
  const where = last.to === "fast" ? "on fast" : "in safe storage";
  const many = last.files !== 1 && !last.name;
  let text: React.ReactNode;
  if (last.state === "done")
    text = (
      <>
        <Icon name="check" />
        <span>
          <b className="font-semibold">{moveName(last)}</b> {many ? "are" : "is"} {where}, checked
        </span>
      </>
    );
  else if (last.state === "cancelled")
    text = (
      <span>
        <b className="font-semibold">{moveName(last)}</b> to {last.to === "fast" ? "fast" : "safe"}: cancelled
      </span>
    );
  else
    text = (
      <span>
        <b className="font-semibold">{moveName(last)}</b>: {count(last.done)} of {count(last.files)} moved
      </span>
    );
  return (
    <Sheet className="flex h-12 items-center gap-3 px-4" data-testid="footer">
      {text}
      <span className="flex-1" />
      {last.finished_at && <span className="text-text-2">{when(last.finished_at)}</span>}
    </Sheet>
  );
}
