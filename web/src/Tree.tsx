import type { ReactNode } from "react";
import { ChevronDown, ChevronRight, File, Folder, Link2 } from "lucide-react";

import type { Entry, JobBrief, Location } from "@/api";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { percent, size } from "@/lib/utils";

export interface TreeProps {
  folders: Record<string, Entry[]>;
  open: Set<string>;
  live: Record<string, JobBrief>;
  onToggle: (path: string) => void;
  onMove: (entry: Entry, to: Location) => void;
}

const jobLabel: Record<JobBrief["kind"], string> = {
  to_slow: "to slow",
  to_fast: "to fast",
  protect: "copying to slow",
  verify: "verifying",
};

function jobOf(e: Entry, live: Record<string, JobBrief>): JobBrief | undefined {
  const j = live[e.path] ?? e.job;
  return j && (j.state === "queued" || j.state === "running") ? j : undefined;
}

function busyInside(e: Entry, live: Record<string, JobBrief>): number {
  const prefix = e.path + "/";
  const n = Object.entries(live).filter(
    ([p, j]) => p.startsWith(prefix) && (j.state === "queued" || j.state === "running"),
  ).length;
  return Math.max(n, e.jobs ?? 0);
}

function Pills({ e, live }: { e: Entry; live: Record<string, JobBrief> }) {
  const pills: ReactNode[] = [];
  if (e.kind === "folder") {
    const c = e.counts;
    const busy = busyInside(e, live);
    if (busy > 0) pills.push(<Badge key="busy" variant="busy">{busy} moving</Badge>);
    if (c && c.on_fast > 0) pills.push(<Badge key="f" variant="fast">fast {c.on_fast}/{c.files}</Badge>);
    if (c && c.on_slow > 0) pills.push(<Badge key="s" variant="slow">slow {c.on_slow}/{c.files}</Badge>);
    if (e.fast_only) pills.push(<Badge key="fo">fast only</Badge>);
    return <>{pills}</>;
  }
  if (e.kind !== "file") return <Badge>{e.kind}</Badge>;
  const j = jobOf(e, live);
  if (j) {
    const pct = j.state === "running" ? ` ${percent(j.bytes_done, j.bytes_total)}%` : " queued";
    pills.push(
      <Badge key="job" variant="busy" data-testid="job-pill">
        {jobLabel[j.kind]}
        {pct}
      </Badge>,
    );
  }
  if (e.on_fast) pills.push(<Badge key="f" variant="fast">fast</Badge>);
  if (e.state === "ready" || e.state === "stored") pills.push(<Badge key="s" variant="slow">slow</Badge>);
  if (e.state === "changed") pills.push(<Badge key="c" variant="warn" title="The slow copy is an older version">slow: older</Badge>);
  if (!j && e.state === "new" && !e.fast_only) pills.push(<Badge key="n" variant="busy">no slow copy yet</Badge>);
  if (!j && e.state === "unverified") pills.push(<Badge key="u" variant="busy">not verified</Badge>);
  if (e.pinned) pills.push(<Badge key="p">pinned</Badge>);
  if (e.on_fast && e.changed_recently) pills.push(<Badge key="r" variant="warn">changed recently</Badge>);
  return <>{pills}</>;
}

/** Which way the row's one button moves, and whether it can. */
function action(e: Entry, live: Record<string, JobBrief>): { to: Location; disabled: boolean } | undefined {
  if (e.kind === "folder") {
    const c = e.counts;
    if (!c || c.files === 0) return undefined;
    const allFast = c.on_fast === c.files;
    return { to: allFast ? "slow" : "fast", disabled: (allFast && !!e.fast_only) || (allFast && c.pinned === c.files) };
  }
  if (e.kind !== "file") return undefined;
  const j = jobOf(e, live);
  const moving = !!j && (j.kind === "to_fast" || j.kind === "to_slow");
  if (e.on_fast) return { to: "slow", disabled: moving || !!e.pinned || !!e.fast_only };
  return { to: "fast", disabled: moving };
}

function Row({ e, depth, props }: { e: Entry; depth: number; props: TreeProps }) {
  const isOpen = props.open.has(e.path);
  const act = action(e, props.live);
  const Icon = e.kind === "folder" ? Folder : e.kind === "symlink" ? Link2 : File;
  return (
    <>
      <div
        role="treeitem"
        aria-level={depth + 1}
        aria-expanded={e.kind === "folder" ? isOpen : undefined}
        data-path={e.path}
        className="grid grid-cols-[minmax(0,1fr)_auto] items-center gap-x-2.5 gap-y-1 px-3.5 py-1.5 hover:bg-muted sm:grid-cols-[minmax(0,1fr)_auto_auto_84px]"
      >
        <div className="flex min-w-0 items-center gap-1.5" style={{ paddingLeft: depth * 16 }}>
          {e.kind === "folder" ? (
            <Button
              variant="ghost"
              size="icon"
              className="size-5 text-muted-foreground"
              aria-label={`${isOpen ? "Close" : "Open"} ${e.name}`}
              onClick={() => props.onToggle(e.path)}
            >
              {isOpen ? <ChevronDown className="size-3.5" /> : <ChevronRight className="size-3.5" />}
            </Button>
          ) : (
            <span className="w-5 shrink-0" aria-hidden />
          )}
          <Icon className="size-3.5 shrink-0 text-muted-foreground" aria-hidden />
          <span className="truncate text-[13.5px]" title={e.path}>
            {e.name}
          </span>
        </div>
        <div className="col-start-2 row-start-2 text-right font-mono text-xs text-muted-foreground tabular-nums sm:col-start-auto sm:row-start-auto">
          {e.kind === "symlink" ? "" : size(e.size)}
        </div>
        <div
          className="col-start-1 row-start-2 flex flex-wrap gap-1 sm:col-start-auto sm:row-start-auto sm:justify-end sm:pl-0!"
          style={{ paddingLeft: depth * 16 + 26 }}
        >
          <Pills e={e} live={props.live} />
        </div>
        <div className="col-start-2 row-start-1 sm:col-start-auto sm:row-start-auto">
          {act && (
            <Button
              variant="outline"
              size="sm"
              className="w-[84px]"
              disabled={act.disabled}
              onClick={() => props.onMove(e, act.to)}
              aria-label={`Move ${e.name} to ${act.to}`}
            >
              {act.to === "slow" ? "To slow" : "To fast"}
            </Button>
          )}
        </div>
      </div>
      {e.kind === "folder" && isOpen && <Children path={e.path} depth={depth + 1} props={props} />}
    </>
  );
}

function Children({ path, depth, props }: { path: string; depth: number; props: TreeProps }) {
  const entries = props.folders[path];
  if (!entries) {
    return <div className="px-3.5 py-1.5 text-xs text-muted-foreground" style={{ paddingLeft: 14 + depth * 16 + 26 }}>Loading…</div>;
  }
  if (entries.length === 0) {
    return <div className="px-3.5 py-1.5 text-xs text-muted-foreground" style={{ paddingLeft: 14 + depth * 16 + 26 }}>Empty folder</div>;
  }
  return (
    <div role="group">
      {entries.map((e) => (
        <Row key={e.path} e={e} depth={depth} props={props} />
      ))}
    </div>
  );
}

/** The file tree: folders open in place; each row has one button, To fast or To slow. */
export function Tree(props: TreeProps) {
  return (
    <div role="tree" aria-label="Files" className="py-1.5">
      <Children path="" depth={0} props={props} />
    </div>
  );
}
