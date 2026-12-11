import { CircleAlert, Inbox, RefreshCw } from "lucide-react";
import { useEffect, useState, type ReactNode } from "react";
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
  actions?: ReactNode;
}) {
  return (
    <div className="flex flex-wrap items-end justify-between gap-4">
      <div className="min-w-0 space-y-1">
        <h1 className="text-2xl font-semibold tracking-tight">{title}</h1>
        {description ? <p className="text-sm text-muted-foreground">{description}</p> : null}
      </div>
      {actions ? <div className="flex flex-wrap items-center gap-2">{actions}</div> : null}
    </div>
  );
}

export function RefreshButton({ onRefresh, busy }: { onRefresh: () => void; busy?: boolean }) {
  const { t } = useI18n();
  return (
    <Button variant="outline" size="sm" onClick={onRefresh} disabled={busy} aria-busy={busy}>
      <RefreshCw className={cn(busy && "animate-spin")} />
      {busy ? t("action.refreshing") : t("action.refresh")}
    </Button>
  );
}

// A load that finishes within this window never paints the skeleton at
// all: on a fast connection the content simply appears, instead of the
// whole panel flashing skeleton bars for a frame or two.
const SKELETON_DELAY_MS = 200;

export function LoadingBlock({
  rows = 3,
  variant = "list",
  className,
}: {
  rows?: number;
  variant?: "list" | "table" | "cards";
  className?: string;
}) {
  const [show, setShow] = useState(false);
  useEffect(() => {
    const timer = window.setTimeout(() => setShow(true), SKELETON_DELAY_MS);
    return () => window.clearTimeout(timer);
  }, []);
  if (!show) return null;
  if (variant === "cards") {
    return (
      <div className={cn("grid gap-3 sm:grid-cols-3", className)} aria-busy>
        {Array.from({ length: rows }, (_, index) => (
          <Skeleton key={index} className="h-24 w-full rounded-2xl" />
        ))}
      </div>
    );
  }
  if (variant === "table") {
    return (
      <div className={cn("panel-shadow space-y-3 rounded-2xl bg-card p-5 ring-1 ring-border/60", className)} aria-busy>
        <Skeleton className="h-4 w-1/3 rounded-md" />
        {Array.from({ length: rows }, (_, index) => (
          <div key={index} className="flex gap-3">
            <Skeleton className="h-9 flex-1 rounded-lg" />
            <Skeleton className="h-9 w-24 rounded-lg" />
            <Skeleton className="h-9 w-16 rounded-lg" />
          </div>
        ))}
      </div>
    );
  }
  return (
    <div className={cn("panel-shadow space-y-3 rounded-2xl bg-card p-5 ring-1 ring-border/60", className)} aria-busy>
      {Array.from({ length: rows }, (_, index) => (
        <Skeleton key={index} className="h-9 w-full rounded-lg" />
      ))}
    </div>
  );
}

export function ErrorBlock({
  error,
  onRetry,
  className,
}: {
  error: unknown;
  onRetry?: () => void;
  className?: string;
}) {
  const { t } = useI18n();
  return (
    <div
      className={cn(
        "flex flex-wrap items-center justify-between gap-3 rounded-xl bg-down-soft px-3.5 py-2.5 text-xs text-down ring-1 ring-down/20",
        className,
      )}
    >
      <span className="flex items-center gap-2">
        <CircleAlert className="size-4 shrink-0" />
        {errorMessage(error, () => t("state.networkError"))}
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

export function EmptyBlock({
  message,
  action,
  className,
}: {
  message: string;
  action?: ReactNode;
  className?: string;
}) {
  return (
    <div
      className={cn(
        "flex flex-col items-center justify-center gap-3 rounded-2xl bg-muted/40 px-4 py-12 text-center text-sm text-muted-foreground",
        className,
      )}
    >
      <span className="flex size-10 items-center justify-center rounded-full bg-card ring-1 ring-border/60">
        <Inbox className="size-4" />
      </span>
      {message}
      {action}
    </div>
  );
}
