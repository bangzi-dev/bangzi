import { cn } from "@/lib/utils";
import type { StatusPageAnalyticsType } from "@/lib/types";

// Third-party analytics providers on the status page editor. There are no
// bundled brand logos (and Lucide no longer ships brand icons), so each
// provider gets a monogram tile in a familiar hue instead: recognisable at a
// glance, without pretending to be the official mark.
export const PROVIDER_META: Record<
  Exclude<StatusPageAnalyticsType, "">,
  { label: string; initials: string; color: string }
> = {
  google: { label: "Google Analytics", initials: "GA", color: "#4285f4" },
  umami: { label: "Umami", initials: "U", color: "#4c9a6c" },
  plausible: { label: "Plausible", initials: "P", color: "#4f6df5" },
  matomo: { label: "Matomo", initials: "M", color: "#315a8c" },
  rybbit: { label: "Rybbit", initials: "R", color: "#8b5cf6" },
};

export function providerLabel(type: string): string {
  return (PROVIDER_META as Record<string, { label: string } | undefined>)[type]?.label ?? type;
}

export function ProviderIcon({ type, className }: { type: StatusPageAnalyticsType; className?: string }) {
  const meta = PROVIDER_META[type as Exclude<StatusPageAnalyticsType, "">];
  if (!meta) return null;
  return (
    <span
      aria-hidden
      className={cn(
        "flex size-5 shrink-0 items-center justify-center rounded-md text-[9px] font-bold text-white",
        className,
      )}
      style={{ backgroundColor: meta.color }}
    >
      {meta.initials}
    </span>
  );
}
