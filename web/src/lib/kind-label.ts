import type { TranslationKey } from "./i18n";

type Translate = (key: TranslationKey) => string;

export const PLUGIN_KINDS = ["notifier", "check", "theme"] as const;
export const MONITOR_KINDS = ["http", "tcp", "icmp", "dns", "push", "plugin"] as const;

/** Sentinel for "no plugin chosen" in selects. Distinctive enough that no
 * real plugin id can collide with it. */
export const NO_PLUGIN = "__none__";

/** Plugin categories have their own keys; anything else is shown as-is. */
export function pluginKindLabel(t: Translate, kind: string): string {
  return (PLUGIN_KINDS as readonly string[]).includes(kind) ? t(`plugins.kind.${kind}` as TranslationKey) : kind;
}

/** Monitor check types likewise, so selects never leak raw enum values. */
export function monitorKindLabel(t: Translate, kind: string): string {
  return (MONITOR_KINDS as readonly string[]).includes(kind) ? t(`monitors.kind.${kind}` as TranslationKey) : kind;
}
