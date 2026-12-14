// The list: one row per file or folder, with the fast label, the safe label, the button and the menu button.
// Columns from the spec: name (rest), size 84, fast 100, safe 100, button 78, more 30. Rows 36 high, indent 20.
import type { MouseEvent, ReactNode } from "react";

import type { Location } from "@/api";
import { Button } from "@/components/ui/button";
import { cn, count, size } from "@/lib/utils";
import { rowView, type RowData } from "@/rows";
import { Icon, Label } from "@/ui";

export interface Row extends RowData {
  name: string;
  size: number;
  folder?: string; // search results: the folder it sits in
}

export interface RowActions {
  move: (row: Row, to: Location) => void;
  cancel: (job: number) => void;
  menu: (row: Row, at: { x: number; y: number }) => void;
  toggle?: (path: string) => void;
}

const grid = "grid grid-cols-[minmax(0,1fr)_84px_100px_100px_78px_30px] items-center";

export function Header({ children }: { children?: ReactNode }) {
  return (
    <div className={cn(grid, "h-9 px-4 text-text-2")}>
      <div>{children}</div>
      <div className="pr-4 text-right">Size</div>
      <div>On fast</div>
      <div className="whitespace-nowrap">In safe storage</div>
      <div />
      <div />
    </div>
  );
}

/** The name with the matched letters marked, for search. */
function Marked({ text, mark }: { text: string; mark?: string }) {
  if (!mark) return <>{text}</>;
  const lower = text.toLowerCase();
  const m = mark.toLowerCase();
  const out: ReactNode[] = [];
  let at = 0;
  for (let i = lower.indexOf(m); i >= 0 && m; i = lower.indexOf(m, at)) {
    if (i > at) out.push(text.slice(at, i));
    out.push(
      <mark key={i} className="rounded-[2px] bg-fast-label text-ink">
        {text.slice(i, i + m.length)}
      </mark>,
    );
    at = i + m.length;
  }
  out.push(text.slice(at));
  return <>{out}</>;
}

export function RowLine({
  row,
  depth,
  open,
  mark,
  act,
}: {
  row: Row;
  depth: number;
  open?: boolean;
  mark?: string;
  act: RowActions;
}) {
  const v = rowView(row);
  const folder = row.kind === "folder";
  const menuAt = (e: MouseEvent) => {
    e.preventDefault();
    act.menu(row, { x: e.clientX, y: e.clientY });
  };
  const b = v.button;
  const toName = (to: Location) => (to === "fast" ? "To fast" : "To safe");
  return (
    <div
      role="treeitem"
      aria-expanded={folder && act.toggle ? !!open : undefined}
      aria-level={depth + 1}
      data-path={row.path}
      className={cn(grid, "group h-9 rounded-[5px] px-4 hover:bg-quiet/60")}
      onContextMenu={menuAt}
    >
      <div className="flex min-w-0 items-center gap-2" style={{ paddingLeft: depth * 20 }}>
        {folder && act.toggle ? (
          <button
            aria-label={`${open ? "Close" : "Open"} ${row.name}`}
            className="flex size-5 shrink-0 items-center justify-center text-text-2 hover:text-ink"
            onClick={() => act.toggle!(row.path)}
          >
            <Icon name={open ? "chevron-down" : "chevron-right"} size={18} />
          </button>
        ) : (
          <span className="w-5 shrink-0" />
        )}
        <Icon name={folder ? "folder" : "file"} className="text-ink" />
        <span
          className={cn("truncate", folder && "font-semibold", folder && act.toggle && "cursor-pointer")}
          onClick={folder && act.toggle ? () => act.toggle!(row.path) : undefined}
        >
          <Marked text={row.name} mark={mark} />
        </span>
        {row.pinned && <Icon name="pin" size={16} className="text-text-2" />}
        {row.folder !== undefined && (
          <span className="truncate text-text-2">{row.folder.split("/").filter(Boolean).join(" / ")}</span>
        )}
      </div>
      <div className="pr-4 text-right whitespace-nowrap text-text-2">
        {folder ? size(row.counts?.bytes ?? 0) : size(row.size)}
      </div>
      <Label slot="fast" spec={v.fast} testId="fast-label" />
      <Label slot="safe" spec={v.safe} testId="safe-label" />
      <div>
        {b.kind === "move" && (
          <Button
            variant="quiet"
            size="row"
            disabled={b.disabled}
            aria-label={`${row.name} ${toName(b.to).toLowerCase()}`}
            onClick={() => act.move(row, b.to)}
          >
            {toName(b.to)}
          </Button>
        )}
        {b.kind === "cancel" && (
          <Button variant="outline" size="row" aria-label={`Cancel ${row.name}`} onClick={() => act.cancel(b.job)}>
            Cancel
          </Button>
        )}
      </div>
      <Button
        variant="ghost"
        size="small"
        aria-label={`More for ${row.name}`}
        className="text-text-2"
        onClick={(e) => {
          const r = e.currentTarget.getBoundingClientRect();
          act.menu(row, { x: r.right - 228, y: r.bottom + 4 });
        }}
      >
        <Icon name="more" size={18} />
      </Button>
    </div>
  );
}

export function More({ left, depth, onClick }: { left: number; depth: number; onClick: () => void }) {
  return (
    <div className="flex h-9 items-center px-4">
      <button
        className="text-text-2 hover:text-ink"
        style={{ paddingLeft: depth * 20 + 28 }}
        onClick={onClick}
      >
        {count(left)} more
      </button>
    </div>
  );
}
