import { ChevronDown, Plus, X } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { defaultValues, isFieldVisible, type FieldError, type FormField, type FormValues } from "@/lib/schema-form";
import type { TranslationKey } from "@/lib/i18n";
import { useI18n } from "@/lib/use-i18n";
import { Field, FieldContent, FieldDescription, FieldError as FieldErrorMessage, FieldLabel } from "./ui/field";
import { Button } from "./ui/button";
import { Checkbox } from "./ui/checkbox";
import { Input } from "./ui/input";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "./ui/select";
import { Switch } from "./ui/switch";
import { Textarea } from "./ui/textarea";
import { DANGER_ACTION } from "@/lib/styles";
import { DurationField } from "./duration-field";
import { HeaderRowsEditor } from "./header-rows-editor";
import { Collapsible, CollapsibleContent, CollapsibleTrigger } from "@/components/ui/collapsible";
import { headerRowsFromValue, headerValueFromRows, type HeaderRow } from "@/lib/form-validation";

const ERROR_KEYS: Record<FieldError, TranslationKey> = {
  required: "form.required",
  number: "form.number",
  integer: "form.integer",
  enum: "form.enum",
  json: "form.json",
  headers: "form.headersInvalid",
  pattern: "form.patternInvalid",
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

// Header rows live locally while typing: converting to the stored object on
// every keystroke would drop a row whose key is not filled in yet.
function HeadersField({
  field,
  values,
  error,
  description,
  showRequired,
  id,
  onChange,
}: {
  field: FormField;
  values: FormValues;
  error?: string;
  description?: string;
  showRequired: boolean;
  id: string;
  onChange: (path: string, value: unknown) => void;
}) {
  const stored = values[field.path];
  const [rows, setRows] = useState<HeaderRow[]>(() => headerRowsFromValue(stored));
  const lastSeen = useRef(JSON.stringify(stored ?? null));

  useEffect(() => {
    const key = JSON.stringify(stored ?? null);
    if (key !== lastSeen.current) {
      lastSeen.current = key;
      setRows(headerRowsFromValue(stored));
    }
  }, [stored]);

  const handleRows = (next: HeaderRow[]) => {
    setRows(next);
    const record = headerValueFromRows(next);
    lastSeen.current = JSON.stringify(record);
    onChange(field.path, record);
  };

  return (
    <Field data-invalid={error || undefined}>
      <FieldLabel htmlFor={id} required={showRequired}>
        {field.title}
      </FieldLabel>
      <HeaderRowsEditor value={rows} onChange={handleRows} firstInputId={id} />
      {error ? <FieldErrorMessage>{error}</FieldErrorMessage> : null}
      {description ? <FieldDescription>{description}</FieldDescription> : null}
    </Field>
  );
}

function FieldControl({ field, values, errors, onChange, idPrefix }: ControlProps) {
  const { t } = useI18n();
  const id = `${idPrefix}-${field.path.replace(/\./g, "-")}`;
  const value = values[field.path];
  const error = errors[field.path] ? t(ERROR_KEYS[errors[field.path]]) : undefined;
  // A stored secret may be left blank to keep it, so it must not wear the
  // required marker that would claim the opposite.
  const showRequired = field.required && !(field.secret && field.configured === "set");
  const label = field.title;
  // The stored-secret note and the plugin author's own description say
  // different things; show both instead of letting one replace the other.
  const description = field.secret
    ? [t("form.secretHint"), field.description].filter(Boolean).join(" ")
    : field.description;
  // A blank secret keeps the stored one, null drops it, and a value replaces it.
  const secretKept = field.secret && field.configured === "set" && (value === undefined || value === "");
  const secretCleared = field.secret && value === null;

  if (field.type === "object") {
    return (
      <fieldset className="flex flex-col gap-3 rounded-md border border-border p-3">
        <legend className="px-1 text-xs font-medium">
          {field.title}
          {showRequired ? (
            <span aria-hidden className="text-destructive">
              *
            </span>
          ) : null}
        </legend>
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
        <FieldLabel htmlFor={id} required={showRequired}>
          {label}
        </FieldLabel>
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
                  aria-label={`${field.title} ${index + 1}`}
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
        <FieldLabel htmlFor={id} required={showRequired}>
          {label}
        </FieldLabel>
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
                {(field.enumLabels && Object.hasOwn(field.enumLabels, String(option))
                  ? field.enumLabels[String(option)]
                  : undefined) ?? String(option)}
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
      <Field orientation="horizontal">
        <FieldContent>
          <FieldLabel htmlFor={id} required={showRequired}>
            {label}
          </FieldLabel>
          {error ? (
            <FieldErrorMessage>{error}</FieldErrorMessage>
          ) : description ? (
            <FieldDescription>{description}</FieldDescription>
          ) : null}
        </FieldContent>
        <Switch
          id={id}
          aria-label={field.title}
          checked={Boolean(value)}
          onCheckedChange={(checked) => onChange(field.path, checked)}
        />
      </Field>
    );
  }

  if (field.type === "headers") {
    return (
      <HeadersField
        field={field}
        values={values}
        error={error}
        description={description}
        showRequired={showRequired}
        id={id}
        onChange={onChange}
      />
    );
  }

  if (field.type === "json") {
    return (
      <Field>
        <FieldLabel htmlFor={id} required={showRequired}>
          {label}
        </FieldLabel>
        <Textarea
          id={id}
          placeholder={field.placeholder ?? t("form.jsonPlaceholder")}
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

  if (field.duration) {
    return (
      <DurationField
        id={id}
        label={label}
        required={showRequired}
        value={value === undefined || value === null ? "" : String(value)}
        invalid={error}
        description={description}
        onChange={(seconds) => onChange(field.path, seconds)}
      />
    );
  }

  const numeric = field.type === "number" || field.type === "integer";
  const secretDescription = secretCleared
    ? t("form.secretCleared")
    : field.secret && field.configured === "unreadable"
      ? t("form.secretUnreadable")
      : description;

  return (
    <Field>
      <FieldLabel htmlFor={id} required={showRequired}>
        {label}
      </FieldLabel>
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
        {secretCleared ? (
          <Button type="button" variant="ghost" size="sm" onClick={() => onChange(field.path, undefined)}>
            {t("form.secretRestore")}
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
  columns = false,
}: Omit<ControlProps, "field"> & { fields: FormField[]; columns?: boolean }) {
  const { t } = useI18n();
  // null until the user toggles: before that, a configured advanced field
  // keeps the section expanded; after, the user's choice wins.
  const [advancedOpen, setAdvancedOpen] = useState<boolean | null>(null);
  const visibleFields = fields.filter((field) => isFieldVisible(field, values));
  if (visibleFields.length === 0) {
    return <p className="text-xs text-muted-foreground">{t("form.noFields")}</p>;
  }
  const basic = visibleFields.filter((field) => !field.advanced);
  const advanced = visibleFields.filter((field) => field.advanced);
  // Advanced fields holding a non-default value (or an error) start expanded
  // so a configured monitor never hides its own settings.
  const advancedHasError = advanced.some((field) =>
    Object.keys(errors).some((path) => path === field.path || path.startsWith(`${field.path}.`)),
  );
  const advancedActive = advanced.some((field) => fieldHasValue(field, values)) || advancedHasError;
  // A validation error inside the collapsed section must surface, not hide:
  // errors always win over the user's collapsed choice.
  const advancedShown = advancedHasError || (advancedOpen ?? advancedActive);
  const renderField = (field: FormField) => (
    <FieldControl
      key={field.path}
      field={field}
      values={values}
      errors={errors}
      onChange={onChange}
      idPrefix={idPrefix}
    />
  );
  // Wide editors (nested objects, arrays, headers, raw JSON) keep a full
  // row; short controls pair up on wide layouts so a page-width form does
  // not spend one row per scalar field.
  const wide = (field: FormField) =>
    field.type === "object" ||
    field.type === "array" ||
    field.type === "headers" ||
    field.type === "json" ||
    field.type === "boolean";
  const renderColumns = (list: FormField[]) => (
    <div className="grid gap-3 sm:grid-cols-2">
      {list.map((field) => (
        <div key={field.path} className={wide(field) ? "min-w-0 sm:col-span-2" : "min-w-0"}>
          {renderField(field)}
        </div>
      ))}
    </div>
  );
  return (
    <div className="flex flex-col gap-3">
      {columns ? renderColumns(basic) : basic.map(renderField)}
      {advanced.length > 0 ? (
        <Collapsible open={advancedShown} onOpenChange={setAdvancedOpen}>
          {/* px-0 (no negative margin) keeps the trigger text aligned with the field labels without pushing its box left of the content edge, where the dialog scroll areas (px-1) would clip its focus ring. */}
          <CollapsibleTrigger
            render={<Button type="button" variant="ghost" size="sm" className="self-start gap-1 px-0" />}
          >
            <ChevronDown className={`size-4 transition-transform ${advancedShown ? "rotate-180" : ""}`} />
            {t("form.advancedOptions")}
            {advancedActive && !advancedShown ? (
              <span className="size-1.5 rounded-full bg-primary" aria-hidden />
            ) : null}
          </CollapsibleTrigger>
          <CollapsibleContent className={columns ? "pt-2" : "flex flex-col gap-3 pt-2"}>
            {columns ? renderColumns(advanced) : advanced.map(renderField)}
          </CollapsibleContent>
        </Collapsible>
      ) : null}
    </div>
  );
}

// Whether a field (or any nested child) carries a value past its schema default.
function fieldHasValue(field: FormField, values: FormValues): boolean {
  if (field.type === "object") return (field.fields ?? []).some((child) => fieldHasValue(child, values));
  const current = values[field.path];
  if (current === undefined || current === null || current === "") return false;
  // An empty headers object (or array) is the absence of a value, not one.
  if (typeof current === "object" && Object.keys(current).length === 0) return false;
  const fallback = defaultValues([field])[field.path];
  return JSON.stringify(current) !== JSON.stringify(fallback);
}
