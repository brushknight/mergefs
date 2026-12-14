// What a row shows, from the spec's table "Row labels": the fast slot, the safe slot and the button. Pure, so the
// rules sit in one place.
import type { Counts, JobBrief, Location, State } from "@/api";
import type { LabelSpec } from "@/ui";
import { count, percent } from "@/lib/utils";

export interface RowData {
  path: string;
  kind: "file" | "folder" | "symlink" | "other";
  on_fast: boolean;
  on_slow: boolean;
  state?: State;
  pinned?: boolean;
  fast_only?: boolean;
  counts?: Counts;
  job?: JobBrief;
}

export type RowButton =
  | { kind: "move"; to: Location; disabled?: boolean }
  | { kind: "cancel"; job: number }
  | { kind: "none" };

export interface RowView {
  fast: LabelSpec;
  safe: LabelSpec;
  button: RowButton;
}

const empty: LabelSpec = { look: "empty" };
const full = (text: string): LabelSpec => ({ look: "fill", text, share: 1 });

function share(n: number, of: number): LabelSpec {
  if (of === 0 || n === 0) return empty;
  if (n >= of) return full("All");
  return { look: "fill", text: count(n), share: n / of };
}

function running(j: JobBrief): number {
  return percent(j.bytes_done, j.bytes_total) / 100;
}

export function rowView(r: RowData): RowView {
  if (r.kind === "folder") {
    const c = r.counts ?? { files: 0, on_fast: 0, on_slow: 0, bytes: 0, fast_bytes: 0, slow_bytes: 0, pinned: 0 };
    const fast = share(c.on_fast, c.files);
    const safe = r.fast_only ? ({ look: "plain", text: "Never" } as LabelSpec) : share(c.on_slow, c.files);
    if (c.files === 0) return { fast, safe, button: { kind: "none" } };
    const allFast = c.on_fast >= c.files;
    return {
      fast,
      safe,
      button: allFast ? { kind: "move", to: "slow", disabled: r.fast_only } : { kind: "move", to: "fast" },
    };
  }
  if (r.kind !== "file") return { fast: empty, safe: empty, button: { kind: "none" } };

  let fast: LabelSpec = r.on_fast ? full("Fast") : empty;
  let safe: LabelSpec = empty;
  switch (r.state) {
    case "ready":
    case "stored":
      safe = full("Safe");
      break;
    case "new":
      safe = { look: "plain", text: r.fast_only ? "Never" : "Waiting" };
      break;
    case "unverified":
      safe = { look: "outline", text: "Checking", tone: "safe" };
      break;
    case "changed":
      safe = { look: "outline", text: "Older", tone: "warn" };
      break;
    case "missing":
      return { fast: empty, safe: { look: "outline", text: "Missing", tone: "warn" }, button: { kind: "none" } };
  }
  const j = r.job;
  if (j) {
    const pct = `${percent(j.bytes_done, j.bytes_total)}%`;
    if (j.kind === "to_fast") {
      fast = j.state === "running" ? { look: "fill", text: pct, share: running(j) } : { look: "plain", text: "Next" };
      return { fast, safe, button: { kind: "cancel", job: j.id } };
    }
    if (j.kind === "to_slow") {
      if (j.state === "running") safe = { look: "fill", text: pct, share: running(j) };
      return { fast, safe, button: { kind: "cancel", job: j.id } };
    }
    if (j.kind === "protect" && j.state === "running") {
      return { fast, safe: { look: "fill", text: pct, share: running(j) }, button: { kind: "cancel", job: j.id } };
    }
    if (j.kind === "verify" && j.state === "running") safe = { look: "outline", text: "Checking", tone: "safe" };
  }
  if (!r.on_fast) return { fast, safe, button: { kind: "move", to: "fast" } };
  return { fast, safe, button: { kind: "move", to: "slow", disabled: r.pinned || r.fast_only } };
}
