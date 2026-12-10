import { Search } from "lucide-react";
import { useMemo, useState } from "react";
import { Checkbox } from "@/components/ui/checkbox";
import { Input } from "@/components/ui/input";
import { useI18n } from "@/lib/use-i18n";

export interface CheckOption {
  value: string;
  label: string;
  /** Shown instead of nothing when this option is locked by another choice. */
  disabledHint?: string;
}

// A scrollable checkbox list with a search box once the list gets long enough
// to hunt through. Shared by the monitor form (probes, channels) and the
// maintenance window picker so both behave and look the same.
export function CheckList({
  options,
  selected,
  onToggle,
  emptyMessage,
  disabledValues,
}: {
  options: CheckOption[];
  selected: readonly string[];
  onToggle: (value: string) => void;
  emptyMessage: string;
  disabledValues?: ReadonlySet<string>;
}) {
  const { t } = useI18n();
  const [query, setQuery] = useState("");
  const visible = useMemo(() => {
    const needle = query.trim().toLowerCase();
    if (needle === "") return options;
    return options.filter((option) => option.label.toLowerCase().includes(needle));
  }, [options, query]);

  if (options.length === 0) {
    return <p className="rounded-md border border-border px-2.5 py-2 text-xs text-muted-foreground">{emptyMessage}</p>;
  }

  return (
    <div className="space-y-2">
      {options.length > 8 ? (
        <div className="relative">
          <Search className="pointer-events-none absolute top-1/2 left-2.5 size-4 -translate-y-1/2 text-muted-foreground" />
          <Input
            className="h-8 pl-8"
            value={query}
            placeholder={t("monitors.searchPlaceholder")}
            aria-label={t("action.search")}
            onChange={(event) => setQuery(event.target.value)}
          />
        </div>
      ) : null}
      <div className="flex max-h-40 flex-col gap-1 overflow-y-auto rounded-md border border-border p-2">
        {visible.map((option) => {
          const disabled = disabledValues?.has(option.value) ?? false;
          return (
            <label
              key={option.value}
              className={
                disabled
                  ? "flex items-center gap-2 rounded px-1 py-1 text-xs text-muted-foreground"
                  : "flex items-center gap-2 rounded px-1 py-1 text-xs hover:bg-muted/60"
              }
            >
              <Checkbox
                checked={selected.includes(option.value)}
                disabled={disabled}
                onCheckedChange={() => onToggle(option.value)}
              />
              <span className="min-w-0 flex-1 truncate">{option.label}</span>
              {disabled && option.disabledHint ? (
                <span className="shrink-0 text-[11px]">{option.disabledHint}</span>
              ) : null}
            </label>
          );
        })}
        {visible.length === 0 ? <p className="px-1 py-2 text-xs text-muted-foreground">{t("state.empty")}</p> : null}
      </div>
    </div>
  );
}
