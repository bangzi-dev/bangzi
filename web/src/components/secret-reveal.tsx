import { Check, Copy, X } from "lucide-react";
import { Button } from "@/components/ui/button";
import { useCopyText } from "@/lib/use-copy-text";
import { useI18n } from "@/lib/use-i18n";

// A newly minted secret (probe token, API token) shown once, in full, with
// copy and dismiss actions. Shared by the probes page and the settings API
// token section so the reveal behaviour — full text, copy feedback,
// dismissal — cannot drift.
export function SecretReveal({
  title,
  hint,
  value,
  onDismiss,
}: {
  title: string;
  hint: string;
  value: string;
  onDismiss: () => void;
}) {
  const { t } = useI18n();
  const { copied, copy } = useCopyText();
  return (
    <div className="flex flex-wrap items-center justify-between gap-3 rounded-xl bg-degraded-soft px-3.5 py-2.5 ring-1 ring-degraded/25">
      <div className="min-w-0">
        <p className="text-xs font-medium text-degraded">{title}</p>
        <p className="font-mono text-xs break-all">{value}</p>
        <p className="text-xs text-muted-foreground">{hint}</p>
      </div>
      <div className="flex gap-2">
        <Button variant="outline" size="sm" onClick={() => void copy(value)}>
          {copied ? <Check /> : <Copy />}
          {t("action.copy")}
        </Button>
        <Button variant="ghost" size="sm" onClick={onDismiss} aria-label={t("settings.tokenDismiss")}>
          <X />
        </Button>
      </div>
    </div>
  );
}
