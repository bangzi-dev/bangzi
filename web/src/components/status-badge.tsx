import { CircleCheck, CircleDashed, OctagonX, TriangleAlert, type LucideIcon } from "lucide-react";
import { cn } from "@/lib/utils";
import type { Status } from "@/lib/status";
import { useI18n } from "@/lib/use-i18n";
import { Badge } from "./ui/badge";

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

const BADGE_STYLES: Record<Status, string> = {
  up: "border-up/40 bg-up-soft text-up",
  down: "border-down/40 bg-down-soft text-down",
  degraded: "border-degraded/40 bg-degraded-soft text-degraded",
  pending: "border-pending/40 bg-pending-soft text-pending",
};

export function StatusBadge({ status, className }: { status: Status; className?: string }) {
  const { t } = useI18n();
  return (
    <Badge variant="outline" className={cn(BADGE_STYLES[status], className)}>
      <StatusIcon status={status} className="size-3" />
      {t(`status.${status}`)}
    </Badge>
  );
}

export function StatusMeter({ ratio, status }: { ratio: number; status: Status }) {
  const clamped = Math.min(1, Math.max(0, ratio));
  const width = clamped === 0 ? 0 : Math.max(2, clamped * 100);
  return (
    <div className="h-1.5 w-full overflow-hidden rounded-xs bg-muted" role="presentation">
      <div
        className={cn("h-full rounded-xs", {
          "bg-up": status === "up",
          "bg-down": status === "down",
          "bg-degraded": status === "degraded",
          "bg-pending": status === "pending",
        })}
        style={{ width: `${width}%` }}
      />
    </div>
  );
}
