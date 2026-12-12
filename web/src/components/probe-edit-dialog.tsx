import { useEffect, useState, type FormEvent } from "react";
import { toast } from "sonner";
import { ErrorBlock, LoadingBlock } from "@/components/states";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Field, FieldLabel } from "@/components/ui/field";
import { Input } from "@/components/ui/input";
import { Switch } from "@/components/ui/switch";
import { useProbeDetailQuery } from "@/lib/queries/probes";
import type { ProbeUpdateInput } from "@/lib/types";
import { useI18n } from "@/lib/use-i18n";
import { errorMessage } from "@/lib/utils";

// Editing a probe is a rare, one-off action, so this dialog is lazy-loaded
// by the probes page and fetches the probe's current values only when it
// opens: the initial list render carries neither this code nor per-probe
// detail payloads, and a form opened from a stale list row cannot silently
// overwrite someone else's rename.
export function ProbeEditDialog({
  probeID,
  fallbackName,
  onClose,
  onSave,
}: {
  probeID: string;
  fallbackName?: string;
  onClose: () => void;
  onSave: (id: string, input: ProbeUpdateInput) => Promise<void>;
}) {
  const { t } = useI18n();
  const detail = useProbeDetailQuery(probeID);

  const [name, setName] = useState("");
  const [location, setLocation] = useState("");
  const [enabled, setEnabled] = useState(true);
  const [busy, setBusy] = useState(false);
  // The probe id the form was initialized from. Refetches of the same probe
  // must not reset fields the operator is already editing.
  const [initializedFor, setInitializedFor] = useState<string | null>(null);

  useEffect(() => {
    if (detail.data && initializedFor !== detail.data.id) {
      setName(detail.data.name);
      setLocation(detail.data.location);
      setEnabled(detail.data.enabled);
      setInitializedFor(detail.data.id);
    }
  }, [detail.data, initializedFor]);

  const submit = async (event: FormEvent) => {
    event.preventDefault();
    if (!detail.data) return;
    setBusy(true);
    try {
      await onSave(probeID, { name: name.trim(), location: location.trim(), enabled });
      onClose();
    } catch (cause) {
      toast.error(errorMessage(cause, () => t("state.networkError")));
    } finally {
      setBusy(false);
    }
  };

  const title = detail.data?.name ?? fallbackName;
  return (
    <Dialog open onOpenChange={(open) => !open && !busy && onClose()}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>
            {t("probes.edit")}
            {title ? ` — ${title}` : ""}
          </DialogTitle>
          <DialogDescription>{t("probes.editHint")}</DialogDescription>
        </DialogHeader>
        {detail.isPending ? <LoadingBlock rows={3} /> : null}
        {detail.error ? <ErrorBlock error={detail.error} onRetry={() => void detail.refetch()} /> : null}
        {detail.data ? (
          <form className="space-y-4" onSubmit={submit}>
            <Field>
              <FieldLabel htmlFor="edit-probe-name" required>
                {t("probes.name")}
              </FieldLabel>
              <Input
                id="edit-probe-name"
                placeholder={t("probes.namePlaceholder")}
                value={name}
                onChange={(event) => setName(event.target.value)}
                required
              />
            </Field>
            <Field>
              <FieldLabel htmlFor="edit-probe-location" required>
                {t("probes.location")}
              </FieldLabel>
              <Input
                id="edit-probe-location"
                placeholder={t("probes.locationPlaceholder")}
                value={location}
                onChange={(event) => setLocation(event.target.value)}
                required
              />
            </Field>
            <div className="flex items-center justify-between gap-3">
              <div>
                <p className="text-sm font-medium">{t("probes.enabled")}</p>
                <p className="text-xs text-muted-foreground">{t("probes.enabledHint")}</p>
              </div>
              <Switch aria-label={t("probes.enabled")} checked={enabled} onCheckedChange={setEnabled} />
            </div>
            <div className="flex justify-end gap-2">
              <Button type="button" variant="ghost" disabled={busy} onClick={onClose}>
                {t("action.cancel")}
              </Button>
              <Button type="submit" disabled={busy}>
                {t("action.save")}
              </Button>
            </div>
          </form>
        ) : null}
      </DialogContent>
    </Dialog>
  );
}
