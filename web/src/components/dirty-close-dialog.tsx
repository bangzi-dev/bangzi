import { useCallback, useState } from "react";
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

// Closing a form dialog that holds unsaved edits asks first, instead of the
// edits vanishing because the user tapped the backdrop by accident. Wire it
// through useDirtyClose: pass `requestClose` to every close affordance
// (cancel button, Dialog onOpenChange) and render DiscardChangesDialog once.
export function useDirtyClose(dirty: boolean, onClose: () => void) {
  const [confirmOpen, setConfirmOpen] = useState(false);
  const requestClose = useCallback(() => {
    if (dirty) {
      setConfirmOpen(true);
    } else {
      onClose();
    }
  }, [dirty, onClose]);
  const confirmDiscard = useCallback(() => {
    setConfirmOpen(false);
    onClose();
  }, [onClose]);
  const cancelDiscard = useCallback(() => setConfirmOpen(false), []);
  return { confirmOpen, requestClose, confirmDiscard, cancelDiscard };
}

export function DiscardChangesDialog({
  open,
  onConfirm,
  onCancel,
}: {
  open: boolean;
  onConfirm: () => void;
  onCancel: () => void;
}) {
  const { t } = useI18n();
  return (
    <AlertDialog open={open} onOpenChange={(next) => !next && onCancel()}>
      <AlertDialogContent>
        <AlertDialogHeader>
          <AlertDialogTitle>{t("form.discardTitle")}</AlertDialogTitle>
          <AlertDialogDescription>{t("form.discardDescription")}</AlertDialogDescription>
        </AlertDialogHeader>
        <AlertDialogFooter>
          <AlertDialogCancel>{t("action.cancel")}</AlertDialogCancel>
          <AlertDialogAction variant="destructive" onClick={onConfirm}>
            {t("form.discardAction")}
          </AlertDialogAction>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  );
}
