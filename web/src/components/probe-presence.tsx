import type { ProbeSummary } from "@/lib/types";
import { useI18n } from "@/lib/use-i18n";
import { cn } from "@/lib/utils";

// A probe holding its event stream writes a heartbeat on every keepalive
// tick (20s); one that lost the stream polls its assignment every 30s, and
// either path touches last-seen through authentication. Three missed cycles
// of grace absorbs a proxy blip without masking a dead probe for long.
const ONLINE_WINDOW_MS = 90_000;

export type ProbePresence = "online" | "offline" | "disabled";

export function presenceOf(probe: ProbeSummary, now: number): ProbePresence {
  if (!probe.enabled) return "disabled";
  if (probe.lastSeenAt && now - Date.parse(probe.lastSeenAt) <= ONLINE_WINDOW_MS) return "online";
  return "offline";
}

const PRESENCE_STYLES: Record<ProbePresence, string> = {
  online: "bg-up-soft text-up ring-up/25",
  offline: "bg-pending-soft text-pending ring-pending/20",
  disabled: "bg-muted text-muted-foreground ring-border",
};

const PRESENCE_DOT: Record<ProbePresence, string> = {
  online: "bg-up",
  offline: "bg-pending",
  disabled: "bg-muted-foreground",
};

export function PresenceBadge({ presence }: { presence: ProbePresence }) {
  const { t } = useI18n();
  return (
    <span
      className={cn(
        "inline-flex items-center gap-1.5 rounded-full px-2 py-0.5 text-xs font-medium ring-1 ring-inset",
        PRESENCE_STYLES[presence],
      )}
    >
      <span className={cn("size-1.5 rounded-full", PRESENCE_DOT[presence])} />
      {t(`probes.${presence}`)}
    </span>
  );
}

export function OutdatedChip() {
  const { t } = useI18n();
  return (
    <span className="inline-flex items-center gap-1 rounded-full bg-degraded-soft px-1.5 py-px text-[10px] font-medium text-degraded ring-1 ring-degraded/25 ring-inset">
      {t("probes.outdated")}
    </span>
  );
}
