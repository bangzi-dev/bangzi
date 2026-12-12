import { useRef, useState, type KeyboardEvent } from "react";
import { X } from "lucide-react";
import { Field, FieldDescription, FieldLabel } from "@/components/ui/field";
import { useI18n } from "@/lib/use-i18n";

/**
 * Tag editor as removable chips: each committed tag is a chip, and the text
 * box only ever holds the next tag being typed. Commas commit too, so pasting
 * the old comma-separated form still works; duplicates are dropped.
 */
export function TagsField({
  id,
  label,
  value,
  onChange,
  placeholder,
  description,
}: {
  id: string;
  label: string;
  value: string[];
  onChange: (tags: string[]) => void;
  placeholder?: string;
  description?: string;
}) {
  const { t } = useI18n();
  const [draft, setDraft] = useState("");
  const inputRef = useRef<HTMLInputElement>(null);

  const commit = (text: string) => {
    const incoming = text
      .split(",")
      .map((tag) => tag.trim())
      .filter((tag) => tag.length > 0 && !value.includes(tag));
    if (incoming.length === 0) return;
    onChange([...value, ...incoming]);
  };

  const handleKeyDown = (event: KeyboardEvent<HTMLInputElement>) => {
    if (event.key === "Enter" || event.key === ",") {
      event.preventDefault();
      commit(draft);
      setDraft("");
    } else if (event.key === "Backspace" && draft === "" && value.length > 0) {
      onChange(value.slice(0, -1));
    }
  };

  return (
    <Field>
      <FieldLabel htmlFor={id}>{label}</FieldLabel>
      <div
        className="flex min-h-8 flex-wrap items-center gap-1.5 rounded-lg border border-input bg-transparent px-2 py-1.5 transition-colors focus-within:border-ring focus-within:ring-3 focus-within:ring-ring/50"
        onClick={() => inputRef.current?.focus()}
      >
        {value.map((tag) => (
          <span
            key={tag}
            className="inline-flex items-center gap-1 rounded-md bg-secondary px-1.5 py-0.5 text-xs font-medium text-secondary-foreground"
          >
            {tag}
            <button
              type="button"
              aria-label={`${t("action.remove")} ${tag}`}
              className="rounded-sm opacity-70 transition-opacity hover:opacity-100"
              onClick={(event) => {
                event.stopPropagation();
                onChange(value.filter((current) => current !== tag));
              }}
            >
              <X className="size-3" />
            </button>
          </span>
        ))}
        <input
          ref={inputRef}
          id={id}
          type="text"
          value={draft}
          placeholder={value.length === 0 ? placeholder : undefined}
          className="min-w-32 flex-1 bg-transparent text-sm outline-none placeholder:text-muted-foreground"
          onChange={(event) => setDraft(event.target.value)}
          onKeyDown={handleKeyDown}
          onBlur={() => {
            if (draft.trim() !== "") {
              commit(draft);
              setDraft("");
            }
          }}
        />
      </div>
      {description ? <FieldDescription>{description}</FieldDescription> : null}
    </Field>
  );
}
