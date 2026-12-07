import { CircleAlert, Inbox, RefreshCw } from "lucide-react";
import type * as React from "react";
import { cn } from "@/lib/utils";
import { errorMessage } from "@/lib/utils";
import { useI18n } from "@/lib/use-i18n";
import { Button } from "./ui/button";
import { Skeleton } from "./ui/skeleton";

export function PageHeader({
  title,
  description,
  actions,
}: {
  title: string;
  description?: string;
  actions?: React.ReactNode;
}) {
  return (
    <div className="flex flex-wrap items-start justify-between gap-3">
      <div className="min-w-0">
        <h1 className="text-lg font-semibold tracking-tight">{title}</h1>
        {description ? <p className="text-xs text-muted-foreground">{description}</p> : null}
      </div>
      {actions ? <div className="flex flex-wrap items-center gap-2">{actions}</div> : null}
    </div>
  );
}

export function LoadingBlock({ rows = 3, className }: { rows?: number; className?: string }) {
  return (
    <div className={cn("space-y-2", className)} aria-busy>
      {Array.from({ length: rows }, (_, index) => (
        <Skeleton key={index} className="h-10 w-full" />
      ))}
    </div>
  );
}

export function ErrorBlock({ error, onRetry, className }: { error: unknown; onRetry?: () => void; className?: string }) {
  const { t } = useI18n();
  return (
    <div
      className={cn(
        "flex flex-wrap items-center justify-between gap-3 rounded-md border border-down/30 bg-down-soft px-3 py-2 text-xs text-down",
        className,
      )}
    >
      <span className="flex items-center gap-2">
        <CircleAlert className="size-4 shrink-0" />
        {errorMessage(error)}
      </span>
      {onRetry ? (
        <Button variant="outline" size="sm" onClick={onRetry}>
          <RefreshCw />
          {t("action.retry")}
        </Button>
      ) : null}
    </div>
  );
}

export function EmptyBlock({ message, className }: { message: string; className?: string }) {
  return (
    <div
      className={cn(
        "flex flex-col items-center justify-center gap-2 rounded-md border border-dashed border-border px-4 py-10 text-xs text-muted-foreground",
        className,
      )}
    >
      <Inbox className="size-5" />
      {message}
    </div>
  );
}
