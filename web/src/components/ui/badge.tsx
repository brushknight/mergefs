import * as React from "react";
import { cva, type VariantProps } from "class-variance-authority";

import { cn } from "@/lib/utils";

const badgeVariants = cva(
  "inline-flex items-center whitespace-nowrap rounded-full border px-1.5 py-0.5 font-mono text-[10.5px] leading-none font-medium",
  {
    variants: {
      variant: {
        outline: "text-muted-foreground",
        fast: "border-fast text-fast",
        slow: "border-slow text-slow",
        busy: "border-dashed text-muted-foreground",
        warn: "border-dashed border-fast text-fast",
      },
    },
    defaultVariants: { variant: "outline" },
  },
);

function Badge({ className, variant, ...props }: React.ComponentProps<"span"> & VariantProps<typeof badgeVariants>) {
  return <span data-slot="badge" className={cn(badgeVariants({ variant }), className)} {...props} />;
}

export { Badge, badgeVariants };
