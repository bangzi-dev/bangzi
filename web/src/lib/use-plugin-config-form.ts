import { useEffect, useMemo, useState } from "react";
import {
  buildConfig,
  clearHiddenFields,
  fieldsFromSchema,
  validateFields,
  valuesFromConfig,
  type FieldError,
  type FormValues,
  type JsonSchema,
  type SecretStates,
} from "./schema-form";

// The schema-driven section shared by the monitor and channel forms:
// derive fields from a (already localized) JSON Schema, seed values from
// the stored config, and track edits against that seed. One implementation
// so validation/reset behaviour cannot drift between the two forms.
export function usePluginConfigForm(
  schema: JsonSchema | undefined,
  config: Record<string, unknown> | undefined,
  secrets?: SecretStates,
) {
  const fields = useMemo(() => fieldsFromSchema(schema, secrets), [schema, secrets]);
  const [values, setValues] = useState<FormValues>({});
  const [errors, setErrors] = useState<Record<string, FieldError>>({});
  const [configBaseline, setConfigBaseline] = useState<string | null>(null);

  useEffect(() => {
    const seeded = valuesFromConfig(fields, config);
    setValues(seeded);
    setConfigBaseline(JSON.stringify(seeded));
    setErrors({});
  }, [fields, config]);

  const onChange = (path: string, value: unknown) =>
    setValues((current) => clearHiddenFields(fields, { ...current, [path]: value }, path));

  const validate = () => {
    const next = validateFields(fields, values);
    setErrors(next);
    return Object.keys(next).length === 0;
  };

  const build = () => buildConfig(fields, values);

  const configDirty = configBaseline !== null && JSON.stringify(values) !== configBaseline;

  return { fields, values, errors, onChange, validate, build, configDirty };
}
