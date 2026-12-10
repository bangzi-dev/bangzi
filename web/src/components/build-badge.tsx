import { useState } from "react";
import { formatBuildDetail, formatBuildVersion } from "@/lib/format";
import type { BuildInfo } from "@/lib/types";
import { cn } from "@/lib/utils";

/**
 * The running build, with its commit hash and build date one interaction away.
 *
 * `title` alone hides that detail from keyboard and touch users, so the label is
 * a real button: focusing it and pressing Enter, or tapping it, reveals the same
 * string a mouse hover would.
 */
export function BuildBadge({ build, className }: { build?: BuildInfo | null; className?: string }) {
  const label = formatBuildVersion(build);
  const detail = formatBuildDetail(build);
  const [open, setOpen] = useState(false);

  if (!label) return null;

  // A source build has neither a commit nor a date, so there is nothing to
  // reveal and the label stays plain text.
  if (detail === label) {
    return (
      <span className={cn("shrink-0 truncate px-1 text-[10px] leading-4 text-muted-foreground/80", className)}>
        {label}
      </span>
    );
  }

  return (
    <span className={cn("relative inline-flex min-w-0", className)}>
      <button
        type="button"
        aria-expanded={open}
        onClick={() => setOpen((value) => !value)}
        onBlur={() => setOpen(false)}
        title={detail}
        className="shrink-0 truncate rounded px-1 text-[10px] leading-4 text-muted-foreground/80 underline-offset-2 hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none"
      >
        {label}
      </button>
      {open ? (
        <span
          role="status"
          className="absolute bottom-full left-0 z-50 mb-1 rounded-md bg-popover px-2 py-1 text-[11px] whitespace-nowrap text-popover-foreground ring-1 ring-border"
        >
          {detail}
        </span>
      ) : null}
    </span>
  );
}
