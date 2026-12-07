import type { MonitorKind } from "@/lib/types";

export function KindTag({ kind }: { kind: MonitorKind }) {
  return (
    <span className="rounded-sm border border-border px-1 py-px font-mono text-[10px] uppercase text-muted-foreground">
      {kind}
    </span>
  );
}
