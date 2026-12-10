import { Activity, Bell, BellRing, Cable, Earth, Globe, Palette, Puzzle, Radar, type LucideIcon } from "lucide-react";
import type { MonitorKind } from "@/lib/types";
import { cn } from "@/lib/utils";

// One glyph per check type, reused everywhere a kind is named (form select,
// list filter, detail header) so the vocabulary is consistent. Shapes differ
// per kind, which keeps them distinguishable in greyscale too.
const MONITOR_KIND_ICONS: Record<MonitorKind, LucideIcon> = {
  http: Globe,
  tcp: Cable,
  icmp: Radar,
  dns: Earth,
  push: BellRing,
  plugin: Puzzle,
};

export function KindIcon({ kind, className }: { kind: string; className?: string }) {
  const Icon = MONITOR_KIND_ICONS[kind as MonitorKind];
  if (!Icon) return null;
  return <Icon className={cn("size-3.5 shrink-0 text-muted-foreground", className)} aria-hidden />;
}

const PLUGIN_KIND_ICONS: Record<string, LucideIcon> = {
  notifier: Bell,
  check: Activity,
  theme: Palette,
};

export function PluginKindIcon({ kind, className }: { kind: string; className?: string }) {
  const Icon = PLUGIN_KIND_ICONS[kind];
  if (!Icon) return null;
  return <Icon className={cn("size-3.5 shrink-0 text-muted-foreground", className)} aria-hidden />;
}
