import { ExternalLink, MoreHorizontal, Pencil, Plus, Trash2 } from "lucide-react";
import { useState, type FormEvent } from "react";
import { Panel } from "@/components/panel";
import { EmptyBlock, ErrorBlock, LoadingBlock, PageHeader, RefreshButton } from "@/components/states";
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from "@/components/ui/alert-dialog";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { Field, FieldDescription, FieldLabel } from "@/components/ui/field";
import { Input } from "@/components/ui/input";
import { api } from "@/lib/api";
import { navigate } from "@/lib/router";
import { RouteLink } from "@/components/route-link";
import { emptyStatusPageInput, monitorCount, slugFromName } from "@/lib/status-page";
import { ROW_ACTION } from "@/lib/styles";
import type { StatusPage } from "@/lib/types";
import { useQueryClient } from "@tanstack/react-query";
import { invalidateStatusPagesQueries, useStatusPagesQuery } from "@/lib/queries/status-pages";
import { useI18n } from "@/lib/use-i18n";
import { cn, errorMessage } from "@/lib/utils";
import { toast } from "sonner";

export function StatusPagesPage() {
  const { t } = useI18n();
  const queryClient = useQueryClient();
  const pages = useStatusPagesQuery();
  const [createOpen, setCreateOpen] = useState(false);
  const [deleting, setDeleting] = useState<StatusPage | undefined>(undefined);
  const [busy, setBusy] = useState(false);

  const remove = async (page: StatusPage) => {
    setBusy(true);
    try {
      await api.deleteStatusPage(page.id);
      toast(t("statusPages.deleted"));
      setDeleting(undefined);
      void invalidateStatusPagesQueries(queryClient);
    } catch (cause) {
      toast.error(errorMessage(cause));
    } finally {
      setBusy(false);
    }
  };

  return (
    <>
      <PageHeader
        title={t("statusPages.title")}
        description={t("statusPages.subtitle")}
        actions={
          <>
            <RefreshButton onRefresh={() => void pages.refetch()} busy={pages.isFetching} />
            <Button onClick={() => setCreateOpen(true)}>
              <Plus />
              {t("statusPages.new")}
            </Button>
          </>
        }
      />

      {pages.error ? <ErrorBlock error={pages.error} onRetry={() => void pages.refetch()} /> : null}
      {pages.isPending ? <LoadingBlock rows={4} /> : null}

      {pages.data ? (
        pages.data.length === 0 ? (
          <EmptyBlock message={t("statusPages.empty")} />
        ) : (
          <Panel className="divide-y divide-border/60 py-0">
            {pages.data.map((page) => (
              <div
                key={page.id}
                className="relative flex items-center gap-3 px-4 py-3 transition-colors hover:bg-muted/40"
              >
                <div className="min-w-0 flex-1">
                  <RouteLink
                    route={{ name: "status-page", id: page.id }}
                    className="block truncate font-medium after:absolute after:inset-0 hover:underline"
                  >
                    {page.title}
                  </RouteLink>
                  <p className="truncate text-xs text-muted-foreground">
                    <span className="font-mono">{page.url}</span>
                    <span className="num">
                      {" · "}
                      {t(`statusPages.monitorCount.${monitorCount(page) === 1 ? "one" : "other"}`, {
                        count: monitorCount(page),
                      })}
                    </span>
                    {page.domains.length > 0 ? <span> · {page.domains.join(", ")}</span> : null}
                  </p>
                </div>

                <Badge
                  variant={page.published ? "default" : "outline"}
                  className={cn(!page.published && "text-muted-foreground")}
                >
                  {page.published ? t("statusPages.published") : t("statusPages.draft")}
                </Badge>

                <DropdownMenu>
                  <DropdownMenuTrigger asChild>
                    <Button
                      variant="ghost"
                      size="icon-sm"
                      className={cn("relative z-10", ROW_ACTION)}
                      aria-label={t("action.details")}
                    >
                      <MoreHorizontal />
                    </Button>
                  </DropdownMenuTrigger>
                  <DropdownMenuContent align="end">
                    <DropdownMenuItem onSelect={() => navigate({ name: "status-page", id: page.id })}>
                      <Pencil />
                      {t("action.edit")}
                    </DropdownMenuItem>
                    <DropdownMenuItem asChild>
                      <a href={page.url} target="_blank" rel="noopener noreferrer">
                        <ExternalLink />
                        {t("statusPages.open")}
                      </a>
                    </DropdownMenuItem>
                    <DropdownMenuSeparator />
                    <DropdownMenuItem variant="destructive" onSelect={() => setDeleting(page)}>
                      <Trash2 />
                      {t("action.delete")}
                    </DropdownMenuItem>
                  </DropdownMenuContent>
                </DropdownMenu>
              </div>
            ))}
          </Panel>
        )
      ) : null}

      {createOpen ? (
        <CreateStatusPageDialog
          onOpenChange={setCreateOpen}
          onCreated={(page) => {
            toast(t("statusPages.created"));
            navigate({ name: "status-page", id: page.id });
          }}
        />
      ) : null}

      <AlertDialog open={deleting !== undefined} onOpenChange={(open) => !open && setDeleting(undefined)}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{t("statusPages.deleteTitle")}</AlertDialogTitle>
            <AlertDialogDescription>
              {t("statusPages.deleteConfirm", { name: deleting?.title ?? "" })}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>{t("action.cancel")}</AlertDialogCancel>
            <AlertDialogAction variant="destructive" disabled={busy} onClick={() => deleting && void remove(deleting)}>
              {t("action.delete")}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </>
  );
}

function CreateStatusPageDialog({
  onOpenChange,
  onCreated,
}: {
  onOpenChange: (open: boolean) => void;
  onCreated: (page: StatusPage) => void;
}) {
  const { t } = useI18n();
  const [name, setName] = useState("");
  const [slug, setSlug] = useState("");
  const [slugTouched, setSlugTouched] = useState(false);
  const [busy, setBusy] = useState(false);

  const create = async (event: FormEvent) => {
    event.preventDefault();
    setBusy(true);
    try {
      const input = emptyStatusPageInput();
      input.title = name.trim();
      input.slug = slug.trim();
      onCreated(await api.createStatusPage(input));
      onOpenChange(false);
    } catch (cause) {
      toast.error(errorMessage(cause));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Dialog open onOpenChange={onOpenChange}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>{t("statusPages.createTitle")}</DialogTitle>
          <DialogDescription>{t("statusPages.createDescription")}</DialogDescription>
        </DialogHeader>
        <form className="flex flex-col gap-3" onSubmit={create}>
          <Field>
            <FieldLabel htmlFor="page-name">{t("statusPages.name")}</FieldLabel>
            <Input
              id="page-name"
              value={name}
              autoFocus
              required
              onChange={(event) => {
                setName(event.target.value);
                if (!slugTouched) setSlug(slugFromName(event.target.value));
              }}
            />
          </Field>
          <Field>
            <FieldLabel htmlFor="page-slug">{t("statusPages.slug")}</FieldLabel>
            <Input
              id="page-slug"
              className="font-mono"
              value={slug}
              required
              onChange={(event) => {
                setSlugTouched(true);
                setSlug(event.target.value);
              }}
            />
            <FieldDescription>{t("statusPages.slugHint", { slug: slug || "example" })}</FieldDescription>
          </Field>
          <DialogFooter>
            <Button type="button" variant="outline" onClick={() => onOpenChange(false)}>
              {t("action.cancel")}
            </Button>
            <Button type="submit" disabled={busy}>
              {t("action.create")}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}
