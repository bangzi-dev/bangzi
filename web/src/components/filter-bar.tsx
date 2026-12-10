import { X } from "lucide-react";
import { useI18n } from "@/lib/use-i18n";

// The conditions currently narrowing a list, shown above the list itself so a
// filter is never set-and-forgotten inside a popover. Each chip removes just
// its own condition; the trailing button clears everything at once.
export interface ActiveFilter {
  key: string;
  label: string;
  onRemove: () => void;
}

export function ActiveFilterBar({ filters, onClearAll }: { filters: ActiveFilter[]; onClearAll: () => void }) {
  const { t } = useI18n();
  if (filters.length === 0) return null;
  return (
    <div className="flex flex-wrap items-center gap-2" role="group" aria-label={t("filter.active")}>
      {filters.map((filter) => (
        <span
          key={filter.key}
          className="inline-flex items-center gap-1.5 rounded-full bg-brand-soft py-1 pr-1.5 pl-2.5 text-xs font-medium text-brand-ink ring-1 ring-brand/25 ring-inset"
        >
          {filter.label}
          <button
            type="button"
            onClick={filter.onRemove}
            aria-label={`${t("action.remove")}: ${filter.label}`}
            className="flex size-4 items-center justify-center rounded-full hover:bg-brand/15"
          >
            <X className="size-3" />
          </button>
        </span>
      ))}
      <button
        type="button"
        onClick={onClearAll}
        className="text-xs font-medium text-muted-foreground underline-offset-2 hover:text-foreground hover:underline"
      >
        {t("filter.clearAll")}
      </button>
    </div>
  );
}
