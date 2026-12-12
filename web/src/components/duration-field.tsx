import { useEffect, useMemo, useRef, useState } from "react";
import { Field, FieldDescription, FieldError as FieldErrorMessage, FieldLabel } from "@/components/ui/field";
import { Input } from "@/components/ui/input";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Button } from "@/components/ui/button";
import { formatDuration } from "@/lib/format";
import {
  composeDuration,
  DURATION_UNIT_KEYS,
  DURATION_UNIT_SECONDS,
  decomposeDuration,
  formatDurationAmount,
  parseDurationString,
  parseTotalSeconds,
  type DurationUnitKey,
} from "@/lib/duration";
import { useI18n } from "@/lib/use-i18n";

export type DurationPreset = {
  /** Total seconds the preset fills in. */
  seconds: number;
  /** Optional label; defaults to the localized duration ("5 min" style). */
  label?: string;
};

// Short localized unit names ("sec", "min", "hr") keep the select narrow
// enough for one-row layouts on phones in every language.
function unitLabel(locale: string, unit: DurationUnitKey): string {
  return new Intl.NumberFormat(locale, { style: "unit", unit, unitDisplay: "short" }).format(1);
}

/**
 * A duration edited as amount+unit instead of raw seconds, so "5 hours"
 * never needs mental arithmetic. The value handed to the parent stays the
 * canonical total-seconds string the API expects ("" when cleared), which
 * keeps dirty-checking and schema-form values unchanged. Presets are
 * one-click fills; the echo line shows the human reading of the total.
 */
export function DurationField({
  id,
  label,
  value,
  onChange,
  units = DURATION_UNIT_KEYS,
  presets,
  required = true,
  disabled = false,
  invalid,
  warning,
  description,
  className,
}: {
  id: string;
  label: string;
  /** Canonical total seconds as text; "" is the empty/invalid state. */
  value: string;
  onChange: (seconds: string) => void;
  /** Allowed units in ascending order; defaults to second..day. */
  units?: ReadonlyArray<DurationUnitKey>;
  presets?: ReadonlyArray<DurationPreset>;
  required?: boolean;
  disabled?: boolean;
  /** Error text shown in place of the description (submit-time validation). */
  invalid?: string;
  /** Non-blocking warning text shown above the description. */
  warning?: string;
  description?: string;
  className?: string;
}) {
  const { t, locale } = useI18n();
  const unitsKey = units.join(",");
  const allowed = useMemo(() => unitsKey.split(",") as DurationUnitKey[], [unitsKey]);

  const initial = useMemo(() => {
    const total = parseTotalSeconds(value);
    return total === null
      ? { amountText: "", unit: (allowed[0] ?? "second") as DurationUnitKey }
      : (() => {
          const split = decomposeDuration(total, allowed);
          return { amountText: formatDurationAmount(split.amount), unit: split.unit };
        })();
    // Only the mount-time value seeds the editors; later external changes
    // are adopted by the effect below, not by re-deriving while typing.
  }, []);

  const [text, setText] = useState(initial.amountText);
  const [unit, setUnit] = useState<DurationUnitKey>(initial.unit);
  // The last canonical value this field emitted. A parent value equal to it
  // is our own echo; anything else is an external change (preset, schema
  // default, reset) the editors must adopt.
  const lastEmitted = useRef(value);

  useEffect(() => {
    if (value === lastEmitted.current) return;
    lastEmitted.current = value;
    const total = parseTotalSeconds(value);
    if (total === null) {
      setText("");
      return;
    }
    const split = decomposeDuration(total, allowed);
    setText(formatDurationAmount(split.amount));
    setUnit(split.unit);
  }, [value, allowed]);

  const emit = (seconds: string) => {
    lastEmitted.current = seconds;
    onChange(seconds);
  };

  const handleText = (next: string) => {
    setText(next);
    if (next.trim() === "") {
      emit("");
      return;
    }
    // Compact duration strings ("1h30m") are the expert shortcut: while
    // letters are present they win over the amount+unit reading. Blur
    // normalizes a parsed string back into amount+unit form.
    if (/[a-zA-Z]/.test(next)) {
      const parsed = parseDurationString(next);
      emit(parsed === null ? "" : String(parsed));
      return;
    }
    const amount = Number(next);
    if (!Number.isFinite(amount)) {
      emit("");
      return;
    }
    const total = composeDuration(amount, unit);
    emit(total === null ? "" : String(total));
  };

  const handleBlur = () => {
    if (!/[a-zA-Z]/.test(text)) return;
    const parsed = parseDurationString(text);
    if (parsed === null) return;
    const split = decomposeDuration(parsed, allowed);
    setText(formatDurationAmount(split.amount));
    setUnit(split.unit);
  };

  const handleUnit = (next: DurationUnitKey) => {
    setUnit(next);
    const total = parseTotalSeconds(lastEmitted.current);
    if (total === null) return;
    setText(formatDurationAmount(total / DURATION_UNIT_SECONDS[next]));
  };

  const handlePreset = (seconds: number) => {
    const split = decomposeDuration(seconds, allowed);
    setText(formatDurationAmount(split.amount));
    setUnit(split.unit);
    emit(String(seconds));
  };

  const total = parseTotalSeconds(value);

  return (
    <Field data-invalid={invalid || undefined} className={className}>
      <FieldLabel htmlFor={id} required={required}>
        {label}
      </FieldLabel>
      <div className="flex items-center gap-1.5">
        <Input
          className="min-w-0 flex-1"
          id={id}
          type="text"
          inputMode="decimal"
          placeholder={t("monitors.durationPlaceholder")}
          value={text}
          disabled={disabled}
          aria-invalid={invalid ? true : undefined}
          onChange={(event) => handleText(event.target.value)}
          onBlur={handleBlur}
          required={required}
        />
        <Select value={unit} disabled={disabled} onValueChange={(next) => next && handleUnit(next as DurationUnitKey)}>
          <SelectTrigger
            aria-label={`${label} — ${t("monitors.durationUnit")}`}
            className="w-[5.75rem] shrink-0 sm:w-[6.75rem]"
            disabled={disabled}
          >
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            {allowed.map((key) => (
              <SelectItem key={key} value={key}>
                {unitLabel(locale, key)}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      </div>
      {presets && presets.length > 0 ? (
        <div className="flex flex-wrap gap-1">
          {presets.map((preset) => (
            <Button
              key={preset.seconds}
              type="button"
              size="xs"
              variant={total === preset.seconds ? "default" : "outline"}
              disabled={disabled}
              aria-pressed={total === preset.seconds}
              onClick={() => handlePreset(preset.seconds)}
            >
              {preset.label ?? formatDuration(preset.seconds, locale)}
            </Button>
          ))}
        </div>
      ) : null}
      {invalid ? (
        <FieldErrorMessage>{invalid}</FieldErrorMessage>
      ) : warning ? (
        <p className="text-xs leading-normal text-amber-700 dark:text-amber-400">{warning}</p>
      ) : null}
      {description ? <FieldDescription>{description}</FieldDescription> : null}
      {total !== null && total > 0 && !invalid ? (
        <FieldDescription>{t("monitors.durationEquals", { duration: formatDuration(total, locale) })}</FieldDescription>
      ) : null}
    </Field>
  );
}
