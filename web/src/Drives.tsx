import type { Drive } from "@/api";
import { Progress } from "@/components/ui/progress";
import { cn, percent, size } from "@/lib/utils";

const label: Record<string, string> = { fast: "Fast · NVMe", slow: "Slow · HDD" };

/** The two capacity bars. */
export function Drives({ drives }: { drives: Drive[] }) {
  return (
    <div className="grid gap-3 border-b p-3.5 sm:grid-cols-2" aria-label="Drives">
      {drives.map((d) => (
        <div key={d.name} className="min-w-0" data-testid={`drive-${d.name}`}>
          <div className="flex justify-between gap-2 text-[13px]">
            <span className={cn("font-semibold", d.name === "fast" ? "text-fast" : "text-slow")}>{label[d.name]}</span>
            <span className="font-mono text-xs text-muted-foreground tabular-nums">
              {size(d.used)} of {size(d.total)}
            </span>
          </div>
          <Progress
            className="mt-1.5"
            value={percent(d.used, d.total)}
            aria-label={`${label[d.name]}: ${size(d.free)} free`}
            indicatorClassName={d.name === "fast" ? "bg-fast" : "bg-slow"}
          />
        </div>
      ))}
    </div>
  );
}
