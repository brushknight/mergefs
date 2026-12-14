// The small parts every screen uses: icons, the SSD and NAS drawings, row labels, copy buttons, sheets, dialogs and
// the row menu. Sizes follow docs/design-v2/spec.md.
import { useEffect, useRef, useState, type ReactNode } from "react";

import { Button } from "@/components/ui/button";
import { cn } from "@/lib/utils";

const icons = import.meta.glob("./icons/*.svg", { query: "?raw", import: "default", eager: true }) as Record<string, string>;
const art = import.meta.glob("./art/*.svg", { query: "?raw", import: "default", eager: true }) as Record<string, string>;

export type IconName =
  | "check" | "chevron-down" | "chevron-right" | "close" | "collapse-all" | "copy" | "expand-all" | "fast" | "file"
  | "folder" | "more" | "pin" | "safe" | "search" | "settings";

/** 20 x 20, stroke 1.5, currentColor. The SVGs are ours, bundled: safe to inline. */
export function Icon({ name, className, size = 20 }: { name: IconName; className?: string; size?: number }) {
  return (
    <span
      aria-hidden
      className={cn("inline-flex shrink-0 [&>svg]:size-full", className)}
      style={{ width: size, height: size }}
      dangerouslySetInnerHTML={{ __html: icons[`./icons/${name}.svg`] }}
    />
  );
}

export function useDark(): boolean {
  const mq = typeof window !== "undefined" ? window.matchMedia("(prefers-color-scheme: dark)") : undefined;
  const [dark, setDark] = useState(mq?.matches ?? false);
  useEffect(() => {
    if (!mq) return;
    const on = () => setDark(mq.matches);
    mq.addEventListener("change", on);
    return () => mq.removeEventListener("change", on);
  }, [mq]);
  return dark;
}

/** The SSD or NAS line drawing. lights: the NAS's bays while files come in (blue) or go to fast (orange). */
export function Art({
  kind,
  lights,
  className,
  width = 190,
}: {
  kind: "ssd" | "nas" | "nas-small";
  lights?: "in" | "out";
  className?: string;
  width?: number;
}) {
  const dark = useDark();
  const name = kind === "nas" && lights ? `nas-files-${lights}` : kind;
  const svg = art[`./art/${name}${dark ? "-dark" : ""}.svg`];
  return (
    <div
      aria-hidden
      className={cn("art shrink-0", lights && "bays-moving", className)}
      style={{ width }}
      dangerouslySetInnerHTML={{ __html: svg }}
    />
  );
}

export type LabelSpec =
  | { look: "empty" }
  | { look: "plain"; text: string } // Waiting, Next, Never
  | { look: "fill"; text: string; share: number } // Fast, Safe, All, 1,204, 62%: filled by share (0..1)
  | { look: "outline"; text: string; tone: "safe" | "warn" }; // Checking, Older, Missing

/** One storage's label: left slot fast, right slot safe. The label is also the progress bar. */
export function Label({ slot, spec, testId }: { slot: "fast" | "safe"; spec: LabelSpec; testId?: string }) {
  const box = "relative flex h-[22px] w-[92px] items-center gap-1.5 overflow-hidden rounded-[4px] px-2 text-[12.5px] leading-4 font-semibold";
  if (spec.look === "empty") return <span data-testid={testId} data-label="" className="block h-[22px] w-[92px]" />;
  if (spec.look === "plain")
    return (
      <span data-testid={testId} data-label={spec.text} className="flex h-[22px] w-[92px] items-center px-2 text-[13px] text-text-2">
        {spec.text}
      </span>
    );
  const icon = <Icon name={slot} size={16} className={slot === "fast" ? "text-fast-icon" : "text-safe-icon"} />;
  if (spec.look === "outline")
    return (
      <span
        data-testid={testId}
        data-label={spec.text}
        className={cn(box, "border", spec.tone === "warn" ? "border-warn text-warn" : "border-safe-icon text-ink")}
      >
        <Icon name={slot} size={16} className={spec.tone === "warn" ? "text-warn" : "text-safe-icon"} />
        <span className="relative">{spec.text}</span>
      </span>
    );
  const share = Math.max(0, Math.min(1, spec.share));
  return (
    <span data-testid={testId} data-label={spec.text} className={cn(box, "bg-quiet")}>
      <span
        className={cn("absolute inset-y-0 left-0", slot === "fast" ? "bg-fast-label" : "bg-safe-label")}
        style={{ width: `${share * 100}%` }}
      />
      <span className="relative flex items-center gap-1.5">
        {icon}
        {spec.text}
      </span>
    </span>
  );
}

/** A plain bar: 8 high, radius 4. */
export function Bar({ share, tone, className }: { share: number; tone: "fast" | "safe"; className?: string }) {
  return (
    <div className={cn("h-2 overflow-hidden rounded-[4px] bg-quiet", className)} role="progressbar" aria-valuenow={Math.round(share * 100)}>
      <div className={cn("h-full rounded-[4px]", tone === "fast" ? "bg-fast" : "bg-safe")} style={{ width: `${Math.min(100, share * 100)}%` }} />
    </div>
  );
}

export function copyText(text: string) {
  void navigator.clipboard?.writeText(text).catch(() => {});
}

export function CopyButton({ text, label }: { text: string; label: string }) {
  const [done, setDone] = useState(false);
  return (
    <Button
      variant="ghost"
      size="small"
      aria-label={label}
      title={label}
      onClick={() => {
        copyText(text);
        setDone(true);
        setTimeout(() => setDone(false), 1200);
      }}
    >
      <Icon name={done ? "check" : "copy"} size={18} className="text-text-2" />
    </Button>
  );
}

/** A sheet of the window: radius 7. */
export function Sheet({ children, className, ...rest }: { children: ReactNode; className?: string } & React.HTMLAttributes<HTMLElement>) {
  return (
    <section className={cn("rounded-[7px] bg-sheet", className)} {...rest}>
      {children}
    </section>
  );
}

/** A dialog over the window: a glass frame around a sheet, a title bar, Escape or the backdrop closes it. */
export function Dialog({
  title,
  onClose,
  children,
  wide,
  action,
}: {
  title: ReactNode;
  onClose: () => void;
  children: ReactNode;
  wide?: boolean;
  action?: ReactNode;
}) {
  useEffect(() => {
    const key = (e: KeyboardEvent) => e.key === "Escape" && onClose();
    window.addEventListener("keydown", key);
    return () => window.removeEventListener("keydown", key);
  }, [onClose]);
  return (
    <div className="fixed inset-0 z-40 flex items-start justify-center overflow-y-auto bg-black/20 p-4 pt-[8vh]" onMouseDown={onClose}>
      <div
        role="dialog"
        aria-label={typeof title === "string" ? title : undefined}
        className={cn("w-full rounded-[14px] bg-glass p-2 shadow-2xl backdrop-blur-xl", wide ? "max-w-[640px]" : "max-w-[520px]")}
        onMouseDown={(e) => e.stopPropagation()}
      >
        <div className="flex h-[38px] items-center justify-between pr-0.5 pl-3">
          <h2 className="font-semibold">{title}</h2>
          {action ?? (
            <Button variant="ghost" size="small" aria-label="Close" onClick={onClose}>
              <Icon name="close" size={18} />
            </Button>
          )}
        </div>
        {children}
      </div>
    </div>
  );
}

export interface MenuItem {
  label: string;
  onSelect: () => void;
  disabled?: boolean;
  danger?: boolean;
}

/** The row menu: 228 wide, items 30 high, groups split by a hairline. */
export function Menu({ at, groups, onClose }: { at: { x: number; y: number }; groups: MenuItem[][]; onClose: () => void }) {
  const ref = useRef<HTMLDivElement>(null);
  const [pos, setPos] = useState(at);
  useEffect(() => {
    const el = ref.current;
    if (el) {
      const r = el.getBoundingClientRect();
      setPos({
        x: Math.min(at.x, window.innerWidth - r.width - 8),
        y: at.y + r.height > window.innerHeight - 8 ? Math.max(8, at.y - r.height) : at.y,
      });
    }
    const away = (e: MouseEvent) => !el?.contains(e.target as Node) && onClose();
    const key = (e: KeyboardEvent) => e.key === "Escape" && onClose();
    window.addEventListener("mousedown", away);
    window.addEventListener("keydown", key);
    window.addEventListener("scroll", onClose, true);
    return () => {
      window.removeEventListener("mousedown", away);
      window.removeEventListener("keydown", key);
      window.removeEventListener("scroll", onClose, true);
    };
  }, [at, onClose]);
  return (
    <div
      ref={ref}
      role="menu"
      className="fixed z-50 w-[228px] rounded-[7px] border bg-sheet p-[5px] shadow-xl backdrop-blur-xl"
      style={{ left: pos.x, top: pos.y }}
    >
      {groups.map((g, i) => (
        <div key={i} className={cn(i > 0 && "mt-[5px] border-t pt-[5px]")}>
          {g.map((it) => (
            <button
              key={it.label}
              role="menuitem"
              disabled={it.disabled}
              className={cn(
                "flex h-[30px] w-full items-center rounded-[5px] px-2.5 text-left disabled:opacity-40",
                it.danger ? "text-warn" : "text-ink",
                !it.disabled && "hover:bg-menu-hover hover:text-white",
              )}
              onClick={() => {
                onClose();
                it.onSelect();
              }}
            >
              {it.label}
            </button>
          ))}
        </div>
      ))}
    </div>
  );
}
