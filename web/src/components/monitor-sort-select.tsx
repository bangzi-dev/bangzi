import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import type { MonitorSort } from "@/lib/status";
import { useI18n } from "@/lib/use-i18n";

// The sort dropdown shared by the overview and monitors pages. The option
// set and labels live here so a new ordering is added in exactly one place.
export function MonitorSortSelect({ value, onChange }: { value: MonitorSort; onChange: (value: MonitorSort) => void }) {
  const { t } = useI18n();
  return (
    <div className="flex items-center gap-2">
      <label htmlFor="monitor-sort" className="text-xs text-muted-foreground">
        {t("overview.sortBy")}
      </label>
      <Select value={value} onValueChange={(next) => next && onChange(next as MonitorSort)}>
        <SelectTrigger id="monitor-sort" size="sm" className="w-36" aria-label={t("overview.sortBy")}>
          <SelectValue />
        </SelectTrigger>
        <SelectContent>
          <SelectItem value="status">{t("monitors.filterStatus")}</SelectItem>
          <SelectItem value="uptime">{t("monitors.uptime")}</SelectItem>
          <SelectItem value="latency">{t("monitors.latency")}</SelectItem>
          <SelectItem value="name">{t("monitors.name")}</SelectItem>
        </SelectContent>
      </Select>
    </div>
  );
}
