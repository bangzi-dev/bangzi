import { CircleCheck, CircleDashed, OctagonX, TriangleAlert, type LucideIcon } from "lucide-react";
import { cn } from "@/lib/utils";
import type { Status } from "@/lib/status";
import { useI18n } from "@/lib/use-i18n";

// Each status gets its own glyph shape so the meaning survives greyscale and colour-blind viewing.
const ICONS: Record<Status, LucideIcon> = {
  up: CircleCheck,
  down: OctagonX,
  degraded: TriangleAlert,
  pending: CircleDashed,
};

const ICON_COLORS: Record<Status, string> = {
  up: "text-up",
  down: "text-down",
  degraded: "text-degraded",
  pending: "text-pending",
};

export function StatusIcon({ status, className }: { status: Status; className?: string }) {
  const Icon = ICONS[status];
  return <Icon className={cn("size-4 shrink-0", ICON_COLORS[status], className)} aria-hidden />;
}

const DOT_RING: Record<Status, string> = {
  up: "bg-up-soft",
  down: "bg-down-soft",
  degraded: "bg-degraded-soft",
  pending: "bg-pending-soft",
};
const DOT_FILL: Record<Status, string> = {
  up: "bg-up",
  down: "bg-down",
  degraded: "bg-degraded",
  pending: "bg-pending",
};

/** The status as a dot inside a soft halo, the way monitor rows and headers show it. */
export function StatusDot({ status, paused, className }: { status: Status; paused?: boolean; className?: string }) {
  const { t } = useI18n();
  // A paused monitor keeps its last known status, so the dot has to say
  // "paused" on its own. Neutral grey keeps it distinct from degraded amber
  // in both colour and monochrome printing.
  const tone: Status = paused ? "pending" : status;
  return (
    <span className={cn("flex size-7 shrink-0 items-center justify-center rounded-full", DOT_RING[tone], className)}>
      <span className={cn("size-2.5 rounded-full", DOT_FILL[tone])} />
      <span className="sr-only">{paused ? t("monitors.paused") : t(`status.${status}`)}</span>
    </span>
  );
}

const BADGE_STYLES: Record<Status, string> = {
  up: "bg-up-soft text-up ring-up/25",
  down: "bg-down-soft text-down ring-down/25",
  degraded: "bg-degraded-soft text-degraded ring-degraded/30",
  pending: "bg-pending-soft text-pending ring-pending/20",
};

export function StatusBadge({ status, className }: { status: Status; className?: string }) {
  const { t } = useI18n();
  return (
    <span
      className={cn(
        "inline-flex items-center gap-1.5 rounded-full px-2 py-0.5 text-xs font-medium ring-1 ring-inset",
        BADGE_STYLES[status],
        className,
      )}
    >
      <StatusIcon status={status} className="size-3" />
      {t(`status.${status}`)}
    </span>
  );
}

const METER_FILL: Record<Status, string> = {
  up: "bg-up",
  down: "bg-down",
  degraded: "bg-degraded",
  pending: "bg-pending",
};

export function StatusMeter({ ratio, status }: { ratio: number; status: Status }) {
  const clamped = Math.min(1, Math.max(0, ratio));
  const width = clamped === 0 ? 0 : Math.max(2, clamped * 100);
  return (
    <div className="h-1.5 w-full overflow-hidden rounded-full bg-muted" role="presentation">
      <div
        aria-hidden
        className={cn("h-full rounded-full transition-[width] duration-500", METER_FILL[status])}
        style={{ width: `${width}%` }}
      />
      <span className="sr-only">{Math.round(clamped * 100)}%</span>
    </div>
  );
}
