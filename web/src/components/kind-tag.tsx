import { Chip } from "@/components/chip";
import type { MonitorKind } from "@/lib/types";

export function KindTag({ kind }: { kind: MonitorKind }) {
  return <Chip className="font-mono text-[11px]">{kind}</Chip>;
}
