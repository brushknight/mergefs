import { useCallback, useEffect, useRef, useState } from "react";

import {
  api,
  follow,
  token,
  Unauthorized,
  type Drive,
  type Entry,
  type Health,
  type JobBrief,
  type Location,
  type ServerEvent,
} from "@/api";
import { Drives } from "@/Drives";
import { Tree } from "@/Tree";
import { Button } from "@/components/ui/button";
import { Progress } from "@/components/ui/progress";
import { cn, percent } from "@/lib/utils";

function parentOf(p: string) {
  const i = p.lastIndexOf("/");
  return i < 0 ? "" : p.slice(0, i);
}

function nameOf(p: string) {
  return p.slice(p.lastIndexOf("/") + 1) || "everything";
}

/** Asked once; kept in this browser. */
function TokenForm({ onSave, wrong }: { onSave: (t: string) => void; wrong: boolean }) {
  const [value, setValue] = useState("");
  return (
    <form
      className="mx-auto mt-24 flex max-w-sm flex-col gap-3 rounded-xl border bg-card p-5"
      onSubmit={(ev) => {
        ev.preventDefault();
        if (value.trim()) onSave(value);
      }}
    >
      <h1 className="text-base font-semibold">mergefs</h1>
      <label htmlFor="token" className="text-sm text-muted-foreground">
        Token (MERGEFS_TOKEN, or the one the service printed on its first start)
      </label>
      <input
        id="token"
        type="password"
        autoComplete="off"
        className="h-9 rounded-md border bg-background px-3 font-mono text-sm focus-visible:outline-2 focus-visible:outline-ring"
        value={value}
        onChange={(ev) => setValue(ev.target.value)}
        aria-invalid={wrong}
      />
      {wrong && <p className="text-sm text-destructive">That token did not work.</p>}
      <Button type="submit">Open</Button>
    </form>
  );
}

interface Note {
  text: string;
  force?: string[]; // paths "Move anyway" sends again with force
}

export default function App() {
  const [hasToken, setHasToken] = useState(token.get() !== "");
  const [wrongToken, setWrongToken] = useState(false);
  const [health, setHealth] = useState<Health>();
  const [drives, setDrives] = useState<Drive[]>([]);
  const [folders, setFolders] = useState<Record<string, Entry[]>>({});
  const [open, setOpen] = useState<Set<string>>(new Set());
  const [live, setLive] = useState<Record<string, JobBrief>>({});
  const [running, setRunning] = useState<{ path: string; job: JobBrief }>();
  const [queued, setQueued] = useState(0);
  const [note, setNote] = useState<Note>();

  const openRef = useRef(open);
  openRef.current = open;

  const unauthorized = useCallback(() => {
    token.clear();
    setWrongToken(true);
    setHasToken(false);
  }, []);

  const guard = useCallback(
    async (fn: () => Promise<void>) => {
      try {
        await fn();
      } catch (err) {
        if (err instanceof Unauthorized) unauthorized();
        else setNote({ text: err instanceof Error ? err.message : String(err) });
      }
    },
    [unauthorized],
  );

  const load = useCallback(
    (path: string) =>
      guard(async () => {
        const t = await api.tree(path);
        setFolders((f) => ({ ...f, [path]: t.entries }));
      }),
    [guard],
  );

  const loadDrives = useCallback(() => guard(async () => setDrives(await api.drives())), [guard]);

  const loadJobs = useCallback(
    () =>
      guard(async () => {
        const js = await api.jobs("queued,running");
        const m: Record<string, JobBrief> = {};
        for (const j of js) m[j.path] = j;
        setLive(m);
        const r = js.find((j) => j.state === "running");
        setRunning(r ? { path: r.path, job: r } : undefined);
        setQueued(js.filter((j) => j.state === "queued").length);
      }),
    [guard],
  );

  // Folders to load again: every open folder on the way to a changed path. Collected, then loaded once.
  const pending = useRef(new Set<string>());
  const timer = useRef<number | undefined>(undefined);
  const refreshUp = useCallback(
    (path: string) => {
      for (let p = parentOf(path); ; p = parentOf(p)) {
        if (p === "" || openRef.current.has(p)) pending.current.add(p);
        if (p === "") break;
      }
      window.clearTimeout(timer.current);
      timer.current = window.setTimeout(() => {
        const paths = [...pending.current];
        pending.current.clear();
        paths.forEach((p) => void load(p));
      }, 300);
    },
    [load],
  );

  const refreshAll = useCallback(() => {
    void load("");
    openRef.current.forEach((p) => void load(p));
    void loadDrives();
    void loadJobs();
  }, [load, loadDrives, loadJobs]);

  useEffect(() => {
    if (!hasToken) return;
    void api.health().then(setHealth).catch(() => setHealth(undefined));
    const h = window.setInterval(() => void api.health().then(setHealth).catch(() => setHealth(undefined)), 30000);
    const onEvent = (e: ServerEvent) => {
      switch (e.type) {
        case "job": {
          const j = e.job;
          const isOpen = j.state === "queued" || j.state === "running";
          setLive((l) => {
            const n = { ...l };
            if (isOpen) n[j.path] = j;
            else if (n[j.path]?.id === j.id) delete n[j.path];
            return n;
          });
          if (j.state === "running") setRunning({ path: j.path, job: j });
          else setRunning((r) => (r?.job.id === j.id ? undefined : r));
          if (!isOpen) {
            refreshUp(j.path);
            if (j.kind === "to_fast" || j.kind === "to_slow") {
              const where = j.kind === "to_fast" ? "to fast" : "to slow";
              if (j.state === "done") setNote({ text: `Moved ${nameOf(j.path)} ${where} · verified` });
              else if (j.state === "failed") setNote({ text: `${nameOf(j.path)} not moved: ${j.error ?? "failed"}` });
            }
            void loadJobs();
          } else if (j.state === "queued") {
            void loadJobs();
          }
          break;
        }
        case "file":
          refreshUp(e.path);
          break;
        case "drives":
          void loadDrives();
          break;
        case "scan":
          refreshAll();
          break;
      }
    };
    const stop = follow(onEvent, refreshAll, unauthorized);
    return () => {
      stop();
      window.clearInterval(h);
    };
  }, [hasToken, refreshAll, refreshUp, loadDrives, loadJobs, unauthorized]);

  const toggle = (path: string) => {
    setOpen((o) => {
      const n = new Set(o);
      if (n.has(path)) n.delete(path);
      else {
        n.add(path);
        void load(path);
      }
      return n;
    });
  };

  const move = (paths: string[], to: Location, force = false) =>
    guard(async () => {
      const res = await api.move(paths, to, force);
      const label = paths.length === 1 ? nameOf(paths[0]) : `${paths.length} items`;
      const recent = res.skipped.filter((s) => s.reason === "changed recently").map((s) => s.path);
      if (res.skipped.length > 0) {
        const reasons = [...new Set(res.skipped.map((s) => s.reason))].join(", ");
        setNote({
          text: `${res.jobs.length} queued, ${res.skipped.length} left (${reasons})`,
          force: to === "slow" && recent.length > 0 ? recent : undefined,
        });
      } else {
        setNote({ text: `Moving ${label} to ${to} …` });
      }
      void loadJobs();
      paths.forEach(refreshUp);
    });

  if (!hasToken) {
    return (
      <TokenForm
        wrong={wrongToken}
        onSave={(t) => {
          token.set(t);
          setWrongToken(false);
          setHasToken(true);
        }}
      />
    );
  }

  const media = health?.media ?? "not checked";
  return (
    <main className="mx-auto max-w-[920px] p-4 sm:py-8">
      <div className="overflow-hidden rounded-xl border bg-card">
        <div className="flex items-center gap-2.5 border-b px-3.5 py-2.5 text-sm font-semibold">
          <span
            className={cn(
              "size-2 rounded-full",
              !health ? "bg-muted-foreground" : media === "not mounted" || !health.ok ? "bg-destructive" : "bg-ok",
            )}
            aria-hidden
          />
          <h1>mergefs</h1>
          <span className="ml-auto font-mono text-xs font-normal text-muted-foreground" data-testid="media">
            {health ? `merged folder · ${media}` : "service unreachable"}
          </span>
        </div>
        <Drives drives={drives} />
        <Tree
          folders={folders}
          open={open}
          live={live}
          onToggle={toggle}
          onMove={(e, to) => void move([e.path], to)}
        />
        <div className="border-t px-3.5 py-2.5 font-mono text-xs text-muted-foreground" role="status" aria-live="polite" data-testid="foot">
          {running ? (
            <div className="flex items-center gap-3">
              <span className="truncate">
                {running.job.kind === "to_fast" ? "Moving" : running.job.kind === "to_slow" ? "Moving" : running.job.kind === "verify" ? "Verifying" : "Copying"}{" "}
                {nameOf(running.path)}
                {running.job.kind === "to_fast" ? " to fast" : running.job.kind === "to_slow" ? " to slow" : running.job.kind === "protect" ? " to slow" : ""} ·{" "}
                {percent(running.job.bytes_done, running.job.bytes_total)}%
                {queued > 0 ? ` · ${queued} queued` : ""}
              </span>
              <Progress
                className="ml-auto w-32 shrink-0"
                value={percent(running.job.bytes_done, running.job.bytes_total)}
                aria-label="Move progress"
              />
            </div>
          ) : note ? (
            <div className="flex items-center gap-3">
              <span className="truncate">{note.text}</span>
              {note.force && (
                <Button variant="outline" size="sm" className="ml-auto" onClick={() => void move(note.force!, "slow", true)}>
                  Move anyway
                </Button>
              )}
            </div>
          ) : queued > 0 ? (
            `${queued} queued`
          ) : (
            "No moves running"
          )}
        </div>
      </div>
      <div className="mt-2.5 flex flex-wrap gap-3 text-xs text-muted-foreground">
        <span>
          <span className="text-fast">fast</span> a working copy is on NVMe
        </span>
        <span>
          <span className="text-slow">slow</span> the safe copy is on HDD
        </span>
        <span>"To slow" never deletes the safe copy; it only drops the fast one.</span>
      </div>
    </main>
  );
}
