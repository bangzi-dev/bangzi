import { Plus, X } from "lucide-react";
import type { FieldError, FormField, FormValues } from "@/lib/schema-form";
import type { TranslationKey } from "@/lib/i18n";
import { useI18n } from "@/lib/use-i18n";
import { Field, FieldDescription, FieldError as FieldErrorMessage, FieldLabel } from "./ui/field";
import { Button } from "./ui/button";
import { Checkbox } from "./ui/checkbox";
import { Input } from "./ui/input";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "./ui/select";
import { Switch } from "./ui/switch";
import { Textarea } from "./ui/textarea";
import { DANGER_ACTION } from "@/lib/styles";

const ERROR_KEYS: Record<FieldError, TranslationKey> = {
  required: "form.required",
  number: "form.number",
  integer: "form.integer",
  enum: "form.enum",
  json: "form.json",
};

type ControlProps = {
  field: FormField;
  values: FormValues;
  errors: Record<string, FieldError>;
  onChange: (path: string, value: unknown) => void;
  idPrefix: string;
};

function arrayItems(value: unknown): unknown[] {
  return Array.isArray(value) ? value : [];
}

function blankItem(field: FormField): unknown {
  if (field.itemType === "boolean") return false;
  if (field.itemType === "number" || field.itemType === "integer") return 0;
  return "";
}

function FieldControl({ field, values, errors, onChange, idPrefix }: ControlProps) {
  const { t } = useI18n();
  const id = `${idPrefix}-${field.path.replace(/\./g, "-")}`;
  const value = values[field.path];
  const error = errors[field.path] ? t(ERROR_KEYS[errors[field.path]]) : undefined;
  const label = field.required ? `${field.title} *` : field.title;
  const description = field.secret ? t("form.secretHint") : field.description;

  if (field.type === "object") {
    return (
      <fieldset className="flex flex-col gap-3 rounded-md border border-border p-3">
        <legend className="px-1 text-xs font-medium">{field.title}</legend>
        {(field.fields ?? []).map((child) => (
          <FieldControl
            key={child.path}
            field={child}
            values={values}
            errors={errors}
            onChange={onChange}
            idPrefix={idPrefix}
          />
        ))}
      </fieldset>
    );
  }

  if (field.type === "array") {
    const items = arrayItems(value);
    return (
      <Field>
        <FieldLabel htmlFor={id}>{label}</FieldLabel>
        <div className="flex flex-col gap-1.5">
          {items.map((item, index) => (
            <div key={index} className="flex items-center gap-1.5">
              {field.itemType === "boolean" ? (
                <Checkbox
                  checked={Boolean(item)}
                  onCheckedChange={(checked) =>
                    onChange(
                      field.path,
                      items.map((current, position) => (position === index ? checked : current)),
                    )
                  }
                />
              ) : (
                <Input
                  id={index === 0 ? id : undefined}
                  type={field.itemType === "number" || field.itemType === "integer" ? "number" : "text"}
                  placeholder={field.itemPlaceholder}
                  value={item === undefined || item === null ? "" : String(item)}
                  aria-invalid={Boolean(error)}
                  onChange={(event) =>
                    onChange(
                      field.path,
                      items.map((current, position) => (position === index ? event.target.value : current)),
                    )
                  }
                />
              )}
              <Button
                type="button"
                variant="ghost"
                size="icon-sm"
                className={DANGER_ACTION}
                aria-label={t("form.removeItem")}
                onClick={() =>
                  onChange(
                    field.path,
                    items.filter((_, position) => position !== index),
                  )
                }
              >
                <X />
              </Button>
            </div>
          ))}
          <Button
            type="button"
            variant="outline"
            size="sm"
            className="self-start"
            onClick={() => onChange(field.path, [...items, blankItem(field)])}
          >
            <Plus />
            {t("form.addItem")}
          </Button>
        </div>

        {error ? (
          <FieldErrorMessage>{error}</FieldErrorMessage>
        ) : description ? (
          <FieldDescription>{description}</FieldDescription>
        ) : null}
      </Field>
    );
  }

  if (field.enum && field.enum.length > 0) {
    const selected = field.enum.find((option) => String(option) === String(value ?? ""));
    return (
      <Field>
        <FieldLabel htmlFor={id}>{label}</FieldLabel>
        <Select
          value={selected === undefined ? "" : String(selected)}
          onValueChange={(raw) => onChange(field.path, field.enum?.find((option) => String(option) === raw) ?? raw)}
        >
          <SelectTrigger id={id} aria-invalid={Boolean(error)}>
            <SelectValue placeholder={t("form.selectPlaceholder")} />
          </SelectTrigger>
          <SelectContent>
            {field.enum.map((option) => (
              <SelectItem key={String(option)} value={String(option)}>
                {String(option)}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>

        {error ? (
          <FieldErrorMessage>{error}</FieldErrorMessage>
        ) : description ? (
          <FieldDescription>{description}</FieldDescription>
        ) : null}
      </Field>
    );
  }

  if (field.type === "boolean") {
    return (
      <div className="flex items-center justify-between gap-3">
        <div className="flex flex-col gap-1">
          <span className="text-xs font-medium">{label}</span>
          {description ? <span className="text-xs text-muted-foreground">{description}</span> : null}
          {error ? <span className="text-xs text-down">{error}</span> : null}
        </div>
        <Switch id={id} checked={Boolean(value)} onCheckedChange={(checked) => onChange(field.path, checked)} />
      </div>
    );
  }

  if (field.type === "json") {
    return (
      <Field>
        <FieldLabel htmlFor={id}>{label}</FieldLabel>
        <Textarea
          id={id}
          value={typeof value === "string" ? value : value === undefined ? "" : JSON.stringify(value, null, 2)}
          aria-invalid={Boolean(error)}
          spellCheck={false}
          onChange={(event) => onChange(field.path, event.target.value)}
        />

        {error ? (
          <FieldErrorMessage>{error}</FieldErrorMessage>
        ) : (description ?? t("form.jsonHint")) ? (
          <FieldDescription>{description ?? t("form.jsonHint")}</FieldDescription>
        ) : null}
      </Field>
    );
  }

  const numeric = field.type === "number" || field.type === "integer";
  // A blank secret keeps the stored one, null drops it, and a value replaces it.
  const secretKept = field.secret && field.configured === "set" && (value === undefined || value === "");
  const secretCleared = field.secret && value === null;
  const secretDescription = secretCleared
    ? t("form.secretCleared")
    : field.secret && field.configured === "unreadable"
      ? t("form.secretUnreadable")
      : description;

  return (
    <Field>
      <FieldLabel htmlFor={id}>{label}</FieldLabel>
      <div className="flex items-center gap-1.5">
        <Input
          id={id}
          type={field.secret ? "password" : numeric ? "number" : "text"}
          value={value === undefined || value === null ? "" : String(value)}
          placeholder={secretKept ? t("form.secretConfigured") : field.placeholder}
          aria-invalid={Boolean(error)}
          autoComplete={field.secret ? "new-password" : undefined}
          onChange={(event) => onChange(field.path, event.target.value)}
        />
        {secretKept ? (
          <Button type="button" variant="ghost" size="sm" onClick={() => onChange(field.path, null)}>
            {t("form.secretClear")}
          </Button>
        ) : null}
      </div>

      {error ? <FieldErrorMessage>{error}</FieldErrorMessage> : null}
      {secretDescription ? <FieldDescription>{secretDescription}</FieldDescription> : null}
    </Field>
  );
}

export function SchemaForm({
  fields,
  values,
  errors,
  onChange,
  idPrefix,
}: Omit<ControlProps, "field"> & { fields: FormField[] }) {
  const { t } = useI18n();
  if (fields.length === 0) {
    return <p className="text-xs text-muted-foreground">{t("form.noFields")}</p>;
  }
  return (
    <div className="flex flex-col gap-3">
      {fields.map((field) => (
        <FieldControl
          key={field.path}
          field={field}
          values={values}
          errors={errors}
          onChange={onChange}
          idPrefix={idPrefix}
        />
      ))}
    </div>
  );
}
