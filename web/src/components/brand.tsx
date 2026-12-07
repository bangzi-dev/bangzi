import { cn } from "@/lib/utils";

// A pulse on a soft tile: the wordmark's only decoration, and the same shape
// the status page uses for a live monitor.
export function BrandMark({ className }: { className?: string }) {
  return (
    <svg viewBox="0 0 24 24" className={cn("size-7 shrink-0", className)} aria-hidden>
      <rect width="24" height="24" rx="7" className="fill-brand-soft" />
      <path
        d="M4.5 13h3l2-5 3.2 8.4 2.2-5.4h4.6"
        className="stroke-brand"
        fill="none"
        strokeWidth="1.7"
        strokeLinecap="round"
        strokeLinejoin="round"
      />
    </svg>
  );
}
