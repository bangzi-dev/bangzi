import { ExternalLink, LoaderCircle, Puzzle } from "lucide-react";
import { PluginIcon } from "@/components/plugin-icon";
import { Button } from "@/components/ui/button";
import { Field, FieldError as FieldErrorMessage, FieldLabel } from "@/components/ui/field";
import { Select, SelectContent, SelectItem, SelectTrigger } from "@/components/ui/select";
import { api } from "@/lib/api";
import { pickLocalized } from "@/lib/plugin-i18n";
import type { PluginInfo } from "@/lib/types";
import { useI18n } from "@/lib/use-i18n";
import { cn } from "@/lib/utils";

// The plugin dropdown shared by the channel and monitor forms. Three states
// matter: loading (a disabled trigger, not an empty-looking select), nothing
// installed (an explanation with a way to the market, instead of a select
// with no options to open), and the normal list where every option carries
// the plugin's own icon so similar ids stay tellable apart.
const NONE = "__none__";

/** Icon + readable name, with id and version right-aligned as one muted
 * meta group, the one-line rendering of a plugin option used in select
 * triggers and items (this picker and the theme select alike). The localized
 * name leads and truncates first; the id rides along as smaller muted mono
 * text so similar names stay tellable apart, and drops out when the name is
 * the id. Right-aligning the meta puts every option's id and version in one
 * column, readable down the list instead of chasing each name's length. */
export function PluginOptionLabel({ plugin, className }: { plugin: PluginInfo; className?: string }) {
  const { locale } = useI18n();
  const primary = pickLocalized(plugin.i18n, locale).name ?? plugin.name ?? plugin.id;
  const secondary = plugin.id !== primary ? plugin.id : null;
  return (
    <span className={cn("flex min-w-0 items-center gap-2", className)}>
      <PluginIcon size="xs" kind={plugin.kind} src={api.pluginIconURL(plugin.id, plugin.version)} />
      <span className="min-w-0 truncate">{primary}</span>
      <span className="ml-auto flex shrink-0 items-baseline gap-2 pl-2">
        {secondary ? <span className="font-mono text-[11px] text-muted-foreground">{secondary}</span> : null}
        <span className="num text-xs text-muted-foreground">v{plugin.version}</span>
      </span>
    </span>
  );
}

export function PluginPicker({
  id,
  label,
  value,
  onChange,
  plugins,
  loading = false,
  invalid = false,
  errorText,
  placeholder,
  emptyTitle,
}: {
  id: string;
  label: string;
  /** Selected plugin id, or "" when nothing is chosen yet. */
  value: string;
  onChange: (pluginId: string) => void;
  plugins: PluginInfo[];
  loading?: boolean;
  invalid?: boolean;
  errorText?: string;
  placeholder: string;
  emptyTitle?: string;
}) {
  const { t } = useI18n();
  const selected = plugins.find((plugin) => plugin.id === value);

  return (
    <Field data-invalid={invalid || undefined}>
      <FieldLabel htmlFor={id} required>
        {label}
      </FieldLabel>

      {loading ? (
        <Select value={NONE} disabled>
          <SelectTrigger id={id} aria-busy>
            <span className="flex items-center gap-2 text-muted-foreground">
              <LoaderCircle className="size-4 animate-spin" />
              {t("state.loading")}
            </span>
          </SelectTrigger>
        </Select>
      ) : plugins.length === 0 ? (
        <div className="flex items-start gap-3 rounded-xl border border-dashed border-border px-3.5 py-3">
          <span className="flex size-9 shrink-0 items-center justify-center rounded-[29%] bg-muted text-muted-foreground ring-1 ring-border/60">
            <Puzzle className="size-4" />
          </span>
          <div className="min-w-0 flex-1 space-y-1.5">
            <p className="text-sm font-medium">{emptyTitle ?? placeholder}</p>
            <p className="text-xs text-muted-foreground">{t("picker.installedHint")}</p>
            {/* A new tab, so installing a plugin does not discard the form
                being filled in on this tab. */}
            <Button size="sm" variant="outline" render={<a href="#/plugins" target="_blank" rel="noreferrer" />}>
              <ExternalLink />
              {t("plugins.gotoMarket")}
            </Button>
          </div>
        </div>
      ) : (
        <Select value={selected ? selected.id : NONE} onValueChange={(next) => next && next !== NONE && onChange(next)}>
          <SelectTrigger id={id} aria-invalid={invalid || undefined}>
            {selected ? (
              <PluginOptionLabel plugin={selected} />
            ) : (
              <span className="text-muted-foreground">{placeholder}</span>
            )}
          </SelectTrigger>
          <SelectContent>
            {plugins.map((plugin) => (
              <SelectItem key={plugin.id} value={plugin.id}>
                <PluginOptionLabel plugin={plugin} className="flex-1" />
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      )}

      {errorText ? <FieldErrorMessage>{errorText}</FieldErrorMessage> : null}
    </Field>
  );
}
