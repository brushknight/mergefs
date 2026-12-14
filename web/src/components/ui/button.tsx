import * as React from "react";
import { Slot } from "@radix-ui/react-slot";
import { cva, type VariantProps } from "class-variance-authority";

import { cn } from "@/lib/utils";

// The shadcn button, in the v2 shapes: 32 high, radius 5; row buttons 72 x 26.
const buttonVariants = cva(
  "inline-flex items-center justify-center gap-2 whitespace-nowrap rounded-[5px] text-[14px] leading-[18px] font-semibold transition-colors focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-safe disabled:pointer-events-none disabled:opacity-40 cursor-pointer select-none",
  {
    variants: {
      variant: {
        main: "bg-ink text-on-ink hover:opacity-90",
        quiet: "bg-quiet text-ink hover:brightness-95",
        sheet: "bg-sheet text-ink hover:bg-quiet",
        outline: "border border-hair bg-sheet text-ink hover:bg-quiet",
        ghost: "text-ink hover:bg-quiet",
        danger: "bg-warn text-white hover:opacity-90",
      },
      size: {
        default: "h-8 px-3",
        row: "h-[26px] w-[72px] px-0 text-[13px] leading-4",
        icon: "size-8 px-0",
        small: "size-[26px] px-0",
      },
    },
    defaultVariants: { variant: "quiet", size: "default" },
  },
);

function Button({
  className,
  variant,
  size,
  asChild = false,
  ...props
}: React.ComponentProps<"button"> & VariantProps<typeof buttonVariants> & { asChild?: boolean }) {
  const Comp = asChild ? Slot : "button";
  return <Comp data-slot="button" className={cn(buttonVariants({ variant, size, className }))} {...props} />;
}

export { Button, buttonVariants };
