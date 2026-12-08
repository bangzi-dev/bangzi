import { CircleAlert, RefreshCw } from "lucide-react";
import { classifyMarketError, describeMarketFailure } from "@/lib/market-error";
import { useI18n } from "@/lib/use-i18n";
import { cn, errorMessage } from "@/lib/utils";
import { Button } from "./ui/button";

export function MarketError({
  error,
  onRetry,
  className,
}: {
  error: unknown;
  onRetry?: () => void;
  className?: string;
}) {
  const { t } = useI18n();
  const failure = classifyMarketError(error);

  // The raw message glues two candidate URLs into one sentence; it belongs in
  // the collapsed details, not in the line the operator has to act on.
  const description = describeMarketFailure(t, failure);
  const lines =
    failure.attempts.length > 0
      ? failure.attempts.map(
          (attempt) => `${attempt.reason}${attempt.status ? ` ${attempt.status}` : ""} · ${attempt.url}`,
        )
      : [errorMessage(error)];

  return (
    <div
      role="alert"
      className={cn("panel-shadow space-y-3 rounded-2xl bg-down-soft p-4 ring-1 ring-down/20", className)}
    >
      <div className="flex items-start gap-2.5">
        <CircleAlert className="mt-0.5 size-4 shrink-0 text-down" />
        <div className="min-w-0 space-y-1">
          <p className="text-sm font-medium text-down">{t("plugins.marketError.title")}</p>
          <p className="text-xs leading-relaxed text-down/90">{description}</p>
        </div>
      </div>

      <div className="flex flex-wrap items-end justify-between gap-3">
        <details className="min-w-0">
          <summary className="w-fit cursor-pointer text-[11px] text-down/70 hover:text-down">
            {failure.attempts.length > 0
              ? t(
                  failure.attempts.length === 1
                    ? "plugins.marketError.detail.one"
                    : "plugins.marketError.detail.other",
                  { count: failure.attempts.length },
                )
              : t("plugins.marketError.raw")}
          </summary>
          <ul className="mt-2 space-y-0.5">
            {lines.map((line) => (
              <li key={line} className="break-all font-mono text-[11px] text-down/70">
                {line}
              </li>
            ))}
          </ul>
        </details>

        {onRetry ? (
          <Button variant="outline" size="sm" onClick={onRetry}>
            <RefreshCw />
            {t("action.retry")}
          </Button>
        ) : null}
      </div>
    </div>
  );
}
