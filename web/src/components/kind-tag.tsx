import type { MonitorKind } from "@/lib/types";

export function KindTag({ kind }: { kind: MonitorKind }) {
  return (
    <span className="rounded-full bg-muted px-2 py-0.5 font-mono text-[11px] text-muted-foreground">
      {kind}
    </span>
  );
}
