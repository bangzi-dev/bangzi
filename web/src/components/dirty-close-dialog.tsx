import { useCallback, useState } from "react";
import { ConfirmActionDialog } from "@/components/confirm-dialog";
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
    <ConfirmActionDialog
      open={open}
      onCancel={onCancel}
      title={t("form.discardTitle")}
      description={t("form.discardDescription")}
      confirmLabel={t("form.discardAction")}
      destructive
      onConfirm={onConfirm}
    />
  );
}

/**
 * Dirty tracking for form dialogs, in one place.
 *
 * `main` is snapshotted on first render (pass the whole field set as one
 * object); `configDirty` lets a sub-form with its own baseline (the plugin
 * schema section) contribute. Returns the close-request handler for every
 * close affordance plus the discard-confirmation state. Single-object
 * forms (maintenance, announcements) just pass their form object and omit
 * `configDirty`.
 */
export function useDirtyForm(main: unknown, submitting: boolean, onClose: () => void, configDirty = false) {
  const [mainBaseline] = useState(() => JSON.stringify(main));
  const dirty = JSON.stringify(main) !== mainBaseline || configDirty;
  const close = useDirtyClose(dirty, onClose);
  const requestClose = useCallback(() => {
    if (!submitting) close.requestClose();
  }, [close.requestClose, submitting]);
  return {
    dirty,
    requestClose,
    confirmOpen: close.confirmOpen,
    confirmDiscard: close.confirmDiscard,
    cancelDiscard: close.cancelDiscard,
  };
}
