import { AppWindow, ExternalLink, MoreHorizontal, Pencil, Plus, Trash2 } from "lucide-react";
import { useState } from "react";
import { Panel } from "@/components/panel";
import { ConfirmActionDialog } from "@/components/confirm-dialog";
import { EmptyBlock, ErrorBlock, LoadingBlock, PageHeader, RefreshButton } from "@/components/states";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { api } from "@/lib/api";
import { completedRequiredCount } from "@/lib/app-listing";
import { navigate } from "@/lib/router";
import { RouteLink } from "@/components/route-link";
import { ROW_ACTION } from "@/lib/styles";
import type { AppListing, AppStatus } from "@/lib/types";
import { useQueryClient } from "@tanstack/react-query";
import { invalidateAppsQueries, useAppsQuery } from "@/lib/queries/apps";
import { useI18n } from "@/lib/use-i18n";
import { cn, errorMessage } from "@/lib/utils";
import { toast } from "sonner";

const STATUS_LABEL: Record<AppStatus, string> = {
  draft: "Draft",
  pending: "In review",
  published: "Published",
  rejected: "Rejected",
  archived: "Archived",
};

export function statusLabel(status: AppStatus): string {
  return STATUS_LABEL[status];
}

export function AppsPage() {
  const { t } = useI18n();
  const queryClient = useQueryClient();
  const apps = useAppsQuery();
  const [deleting, setDeleting] = useState<AppListing | undefined>(undefined);
  const [busy, setBusy] = useState(false);

  const remove = async (app: AppListing) => {
    setBusy(true);
    try {
      await api.deleteApp(app.id);
      toast(t("state.deleted"));
      setDeleting(undefined);
      void invalidateAppsQueries(queryClient);
    } catch (cause) {
      toast.error(errorMessage(cause, () => t("state.networkError")));
    } finally {
      setBusy(false);
    }
  };

  const submit = () => navigate({ name: "app", id: 0 });

  return (
    <>
      <PageHeader
        title="App listings"
        description="Mac apps submitted through the listing form. Drafts autosave; publishing is gated on the required sections."
        actions={
          <>
            <RefreshButton onRefresh={() => void apps.refetch()} busy={apps.isFetching} />
            <Button onClick={submit}>
              <Plus />
              Submit an app
            </Button>
          </>
        }
      />

      {apps.error ? <ErrorBlock error={apps.error} onRetry={() => void apps.refetch()} /> : null}
      {apps.isPending ? <LoadingBlock rows={4} /> : null}

      {apps.data ? (
        apps.data.length === 0 ? (
          <EmptyBlock
            message="No app listings yet. Submit your first app to get started."
            action={
              <Button size="sm" onClick={submit}>
                <Plus />
                Submit an app
              </Button>
            }
          />
        ) : (
          <Panel className="divide-y divide-border/60 gap-0 py-0">
            {apps.data.map((app) => (
              <div
                key={app.id}
                className="relative flex items-center gap-3 px-4 py-3 transition-colors hover:bg-muted/40"
              >
                {app.hasIcon ? (
                  <img
                    src={api.appIconURL(app.id, app.updatedAt)}
                    alt=""
                    className="size-10 shrink-0 rounded-[22%] object-cover"
                  />
                ) : (
                  <span className="flex size-10 shrink-0 items-center justify-center rounded-[22%] bg-muted text-muted-foreground">
                    <AppWindow className="size-5" />
                  </span>
                )}
                <div className="min-w-0 flex-1">
                  <RouteLink
                    route={{ name: "app", id: app.id }}
                    className="block truncate font-medium after:absolute after:inset-0 hover:underline"
                  >
                    {app.name || "Untitled app"}
                  </RouteLink>
                  <p className="truncate text-xs text-muted-foreground">
                    <span className="font-mono">{app.slug}</span>
                    {app.categories.find((category) => category.isMain) ? (
                      <span> · {app.categories.find((category) => category.isMain)?.name}</span>
                    ) : null}
                    <span className="num">
                      {" · "}
                      {completedRequiredCount(app.sections)}/6 sections
                    </span>
                  </p>
                </div>

                <Badge
                  variant={app.status === "published" ? "default" : "outline"}
                  className={cn(app.status !== "published" && "text-muted-foreground")}
                >
                  {STATUS_LABEL[app.status]}
                </Badge>

                <DropdownMenu>
                  <DropdownMenuTrigger
                    render={
                      <Button
                        variant="ghost"
                        size="icon-sm"
                        className={cn("relative z-10", ROW_ACTION)}
                        aria-label="Listing actions"
                      />
                    }
                  >
                    <MoreHorizontal />
                  </DropdownMenuTrigger>
                  <DropdownMenuContent align="end">
                    <DropdownMenuItem onClick={() => navigate({ name: "app", id: app.id })}>
                      <Pencil />
                      Edit listing
                    </DropdownMenuItem>
                    {app.status === "published" ? (
                      <DropdownMenuItem
                        render={<a href={api.appIconURL(app.id)} target="_blank" rel="noopener noreferrer" />}
                      >
                        <ExternalLink />
                        Open icon
                      </DropdownMenuItem>
                    ) : null}
                    <DropdownMenuSeparator />
                    <DropdownMenuItem variant="destructive" onClick={() => setDeleting(app)}>
                      <Trash2 />
                      Delete listing
                    </DropdownMenuItem>
                  </DropdownMenuContent>
                </DropdownMenu>
              </div>
            ))}
          </Panel>
        )
      ) : null}

      <ConfirmActionDialog
        open={deleting !== undefined}
        onCancel={() => setDeleting(undefined)}
        title="Delete listing"
        description={`Delete "${deleting?.name || deleting?.slug}" and all of its media? This cannot be undone.`}
        confirmLabel="Delete"
        destructive
        busy={busy}
        onConfirm={() => deleting && void remove(deleting)}
      />
    </>
  );
}
