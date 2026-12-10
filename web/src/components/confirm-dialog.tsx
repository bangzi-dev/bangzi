import { LoaderCircle } from "lucide-react";
import type { ReactNode } from "react";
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
import { useI18n } from "@/lib/use-i18n";

// The one confirmation dialog shape used across the console (delete a
// monitor/channel/page, revoke a token, install a plugin…). Callers supply
// only the words and the action; busy-disable, the cancel button and the
// in-flight spinner label live here so they cannot drift between dialogs.
export function ConfirmActionDialog({
  open,
  onCancel,
  title,
  description,
  confirmLabel,
  destructive = false,
  busy = false,
  busyLabel,
  children,
  onConfirm,
}: {
  open: boolean;
  onCancel: () => void;
  title: string;
  description?: ReactNode;
  confirmLabel: string;
  destructive?: boolean;
  busy?: boolean;
  busyLabel?: string;
  children?: ReactNode;
  onConfirm: () => void;
}) {
  const { t } = useI18n();
  return (
    <AlertDialog open={open} onOpenChange={(next) => !next && onCancel()}>
      <AlertDialogContent>
        <AlertDialogHeader>
          <AlertDialogTitle>{title}</AlertDialogTitle>
          {description ? <AlertDialogDescription>{description}</AlertDialogDescription> : null}
        </AlertDialogHeader>
        {children}
        <AlertDialogFooter>
          <AlertDialogCancel disabled={busy}>{t("action.cancel")}</AlertDialogCancel>
          <AlertDialogAction variant={destructive ? "destructive" : undefined} disabled={busy} onClick={onConfirm}>
            {busy && busyLabel ? (
              <>
                <LoaderCircle className="animate-spin" />
                {busyLabel}
              </>
            ) : (
              confirmLabel
            )}
          </AlertDialogAction>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  );
}
