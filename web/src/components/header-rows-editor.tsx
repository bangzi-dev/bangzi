import { Plus, X } from "lucide-react";
import { Button } from "@/components/ui/button";
import { FieldError as FieldErrorMessage } from "@/components/ui/field";
import { Input } from "@/components/ui/input";
import { validateHeaderRows, type HeaderRow } from "@/lib/form-validation";
import { DANGER_ACTION } from "@/lib/styles";
import { useI18n } from "@/lib/use-i18n";

/**
 * Key-value rows for header editing, with incomplete/duplicate rows flagged
 * inline. Shared by the webhook channel form and schema fields declared
 * with `format: "headers"` so both validate and look the same. The parent
 * owns the rows; this only renders and reports edits.
 */
export function HeaderRowsEditor({
  value,
  onChange,
  firstInputId,
}: {
  value: HeaderRow[];
  onChange: (rows: HeaderRow[]) => void;
  /** Id for the first row's name input, so a FieldLabel can point at it. */
  firstInputId?: string;
}) {
  const { t } = useI18n();
  const validation = validateHeaderRows(value);

  const update = (index: number, patch: Partial<HeaderRow>) =>
    onChange(value.map((row, position) => (position === index ? { ...row, ...patch } : row)));

  return (
    <div className="flex flex-col gap-1.5">
      {value.map((row, index) => (
        <div key={index} className="flex flex-col gap-1">
          <div className="flex items-center gap-1.5">
            <Input
              className="min-w-0 flex-1"
              id={index === 0 ? firstInputId : undefined}
              placeholder={t("channels.headerName")}
              aria-label={t("channels.headerNameLabel")}
              aria-invalid={validation.errors[index] !== undefined || undefined}
              value={row.key}
              onChange={(event) => update(index, { key: event.target.value })}
            />
            <Input
              className="min-w-0 flex-1"
              placeholder={t("channels.headerValue")}
              aria-label={t("channels.headerValueLabel")}
              aria-invalid={validation.errors[index] !== undefined || undefined}
              value={row.value}
              onChange={(event) => update(index, { value: event.target.value })}
            />
            <Button
              type="button"
              variant="ghost"
              size="icon-sm"
              className={DANGER_ACTION}
              aria-label={t("form.removeItem")}
              onClick={() => onChange(value.filter((_, position) => position !== index))}
            >
              <X />
            </Button>
          </div>
          {validation.errors[index] ? (
            <FieldErrorMessage>
              {validation.errors[index] === "duplicate"
                ? t("channels.headerDuplicate")
                : t("channels.headerIncomplete")}
            </FieldErrorMessage>
          ) : null}
        </div>
      ))}
      <Button
        type="button"
        variant="outline"
        size="sm"
        className="self-start"
        onClick={() => onChange([...value, { key: "", value: "" }])}
      >
        <Plus />
        {t("action.add")}
      </Button>
    </div>
  );
}
