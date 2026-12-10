import type * as React from "react";
import { cn } from "@/lib/utils";

const STYLES = {
  muted: "bg-muted text-muted-foreground ring-border/60",
  ink: "bg-primary text-primary-foreground ring-transparent",
  brand: "bg-brand-soft text-brand-ink ring-brand/25",
} as const;

// One pill recipe for kinds, sources and counts, so every non-status label in
// the console has the same weight and shape.
export function Chip({
  variant = "muted",
  className,
  ...props
}: React.ComponentProps<"span"> & { variant?: keyof typeof STYLES }) {
  return (
    <span
      className={cn(
        "inline-flex items-center gap-1 rounded-full px-2 py-0.5 text-xs font-medium ring-1 ring-inset",
        STYLES[variant],
        className,
      )}
      {...props}
    />
  );
}
