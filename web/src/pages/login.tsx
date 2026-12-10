import { useState, type FormEvent } from "react";
import { BrandMark } from "@/components/brand";
import { ErrorBlock } from "@/components/states";
import { Button } from "@/components/ui/button";
import { Field, FieldLabel, FieldDescription } from "@/components/ui/field";
import { Input } from "@/components/ui/input";
import { api } from "@/lib/api";
import { formatBuildDetail, formatBuildVersion } from "@/lib/format";
import type { BuildInfo } from "@/lib/types";
import { useI18n } from "@/lib/use-i18n";
import { errorMessage } from "@/lib/utils";

export function LoginPage({
  setupRequired,
  build,
  onAuthenticated,
}: {
  setupRequired: boolean;
  build?: BuildInfo | null;
  onAuthenticated: () => void;
}) {
  const { t } = useI18n();
  const buildLabel = formatBuildVersion(build);
  const buildDetail = formatBuildDetail(build);
  const [username, setUsername] = useState("");
  const [password, setPassword] = useState("");
  const [error, setError] = useState<unknown>(null);
  const [submitting, setSubmitting] = useState(false);

  const submit = async (event: FormEvent) => {
    event.preventDefault();
    setSubmitting(true);
    setError(null);
    try {
      if (setupRequired) await api.setup(username, password);
      else await api.login(username, password);
      onAuthenticated();
    } catch (cause) {
      setError(cause);
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <div className="relative flex min-h-dvh items-center justify-center overflow-hidden px-4 py-12">
      <div
        aria-hidden
        className="pointer-events-none absolute -top-48 left-1/2 size-[38rem] -translate-x-1/2 rounded-full bg-brand-soft/70 blur-3xl"
      />
      <div className="panel-shadow relative w-full max-w-sm rounded-2xl bg-card p-7 ring-1 ring-border/60">
        <div className="flex items-center gap-2.5">
          <BrandMark className="size-8" />
          <span className="text-sm font-semibold tracking-tight">{t("app.name")}</span>
        </div>

        <h1 className="mt-6 text-xl font-semibold tracking-tight">
          {setupRequired ? t("login.setupTitle") : t("login.title")}
        </h1>
        <p className="mt-1 text-sm text-muted-foreground">
          {setupRequired ? t("login.setupSubtitle") : t("login.subtitle")}
        </p>

        <form className="mt-6 flex flex-col gap-4" onSubmit={submit}>
          {error ? <ErrorBlock error={errorMessage(error)} /> : null}
          <Field>
            <FieldLabel htmlFor="username">{t("login.username")}</FieldLabel>
            <Input
              id="username"
              name="username"
              autoComplete="username"
              value={username}
              onChange={(event) => setUsername(event.target.value)}
              required
            />
          </Field>
          <Field>
            <FieldLabel htmlFor="password">{t("login.password")}</FieldLabel>
            <Input
              id="password"
              name="password"
              type="password"
              autoComplete={setupRequired ? "new-password" : "current-password"}
              minLength={setupRequired ? 8 : undefined}
              value={password}
              onChange={(event) => setPassword(event.target.value)}
              required
            />

            {setupRequired ? <FieldDescription>{t("login.passwordHint")}</FieldDescription> : null}
          </Field>
          <Button type="submit" size="lg" className="mt-1 w-full" disabled={submitting}>
            {setupRequired ? t("login.createAdmin") : t("login.submit")}
          </Button>
        </form>

        {/* Before signing in is exactly when someone asks which version this is. */}
        {buildLabel ? (
          <p className="mt-5 text-center text-[11px] text-muted-foreground/80" title={buildDetail}>
            {buildLabel}
          </p>
        ) : null}
      </div>
    </div>
  );
}
