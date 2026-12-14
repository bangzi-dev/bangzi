import { MonitorForm } from "@/components/monitor-form";
import { ErrorBlock, LoadingBlock } from "@/components/states";
import { MONITOR_KINDS } from "@/lib/kind-label";
import { useMonitorQuery } from "@/lib/queries/monitors";
import type { MonitorKind } from "@/lib/types";

/**
 * Full-page host for monitor create / edit / clone. The form itself is a
 * page (not a dialog): it owns the field state, so this wrapper only
 * resolves which existing monitor seeds it, if any.
 */
export function MonitorFormPage({ id, cloneId, presetKind }: { id?: number; cloneId?: number; presetKind?: string }) {
  const seedId = id ?? cloneId;
  const query = useMonitorQuery(seedId ?? 0, seedId !== undefined);
  const kind: MonitorKind | undefined =
    presetKind && (MONITOR_KINDS as readonly string[]).includes(presetKind) ? (presetKind as MonitorKind) : undefined;

  if (seedId !== undefined) {
    if (query.isPending) return <LoadingBlock rows={5} />;
    if (query.error || !query.data) {
      return <ErrorBlock error={query.error ?? undefined} onRetry={() => void query.refetch()} />;
    }
    return id !== undefined ? (
      <MonitorForm key={`edit-${id}`} monitor={query.data} />
    ) : (
      <MonitorForm key={`clone-${cloneId}`} cloneFrom={query.data} presetKind={kind} />
    );
  }
  return <MonitorForm presetKind={kind} />;
}
