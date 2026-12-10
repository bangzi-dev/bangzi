import type { TranslationKey } from "./i18n";

type Translate = (key: TranslationKey) => string;

const PLUGIN_KINDS = ["notifier", "check", "theme"] as const;
const MONITOR_KINDS = ["http", "tcp", "icmp", "dns", "push", "plugin"] as const;

/** Plugin categories have their own keys; anything else is shown as-is. */
export function pluginKindLabel(t: Translate, kind: string): string {
  return (PLUGIN_KINDS as readonly string[]).includes(kind) ? t(`plugins.kind.${kind}` as TranslationKey) : kind;
}

/** Monitor check types likewise, so selects never leak raw enum values. */
export function monitorKindLabel(t: Translate, kind: string): string {
  return (MONITOR_KINDS as readonly string[]).includes(kind) ? t(`monitors.kind.${kind}` as TranslationKey) : kind;
}
