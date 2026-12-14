import { Check, Eye, EyeOff } from "lucide-react";
import { useState, type FormEvent } from "react";
import { BrandMark } from "@/components/brand";
import { LanguageMenu } from "@/components/language-menu";
import { REPO_URL } from "@/components/project-links";
import { ErrorBlock } from "@/components/states";
import { Button } from "@/components/ui/button";
import { Field, FieldLabel, FieldDescription, FieldError } from "@/components/ui/field";
import { Input } from "@/components/ui/input";
import { api } from "@/lib/api";
import { useI18n } from "@/lib/use-i18n";
import { errorMessage } from "@/lib/utils";

export function LoginPage({ setupRequired, onAuthenticated }: { setupRequired: boolean; onAuthenticated: () => void }) {
  const { t } = useI18n();
  const [username, setUsername] = useState("");
  const [password, setPassword] = useState("");
  const [error, setError] = useState<unknown>(null);
  const [submitting, setSubmitting] = useState(false);
  const [showPassword, setShowPassword] = useState(false);
  const passwordLongEnough = password.length >= 8;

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
      <div className="absolute top-4 right-4">
        <LanguageMenu />
      </div>
      <div
        aria-hidden
        className="pointer-events-none absolute -top-48 left-1/2 size-[38rem] -translate-x-1/2 rounded-full bg-brand-soft/70 blur-3xl"
      />
      <div className="relative w-full max-w-sm">
        <div className="panel-shadow w-full rounded-2xl bg-card p-7 ring-1 ring-border/60">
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
            {error ? <ErrorBlock error={errorMessage(error, () => t("state.networkError"))} /> : null}
            <Field>
              <FieldLabel htmlFor="username" required>
                {t("login.username")}
              </FieldLabel>
              <Input
                id="username"
                name="username"
                autoComplete="username"
                placeholder={t("login.usernamePlaceholder")}
                value={username}
                onChange={(event) => setUsername(event.target.value)}
                required
              />
            </Field>
            <Field>
              <FieldLabel htmlFor="password" required>
                {t("login.password")}
              </FieldLabel>
              <div className="relative">
                <Input
                  id="password"
                  name="password"
                  className="pr-10"
                  type={showPassword ? "text" : "password"}
                  autoComplete={setupRequired ? "new-password" : "current-password"}
                  minLength={setupRequired ? 8 : undefined}
                  aria-invalid={setupRequired && password !== "" && !passwordLongEnough}
                  value={password}
                  onChange={(event) => setPassword(event.target.value)}
                  required
                />
                <Button
                  type="button"
                  variant="ghost"
                  size="icon-sm"
                  className="absolute top-1/2 right-1 -translate-y-1/2"
                  aria-label={showPassword ? t("login.hidePassword") : t("login.showPassword")}
                  onClick={() => setShowPassword((current) => !current)}
                >
                  {showPassword ? <EyeOff /> : <Eye />}
                </Button>
              </div>

              {setupRequired ? (
                <>
                  <FieldDescription>
                    <span className={passwordLongEnough ? "text-up" : undefined}>
                      {passwordLongEnough ? <Check className="mr-1 inline size-3.5" /> : null}
                      {t("login.passwordRuleLength")}
                    </span>
                  </FieldDescription>
                  {password !== "" && !passwordLongEnough ? (
                    <FieldError>{t("login.passwordRuleLength")}</FieldError>
                  ) : null}
                </>
              ) : null}
            </Field>
            <Button type="submit" size="lg" className="mt-1 w-full" disabled={submitting}>
              {setupRequired ? t("login.createAdmin") : t("login.submit")}
            </Button>
          </form>
        </div>

        {/* One quiet line under the card, in English in both languages: the
            name links to the project home but keeps the surrounding muted
            colour, so it never reads as a call to action. No version or
            project links on this page. */}
        <p className="mt-4 text-center text-xs text-muted-foreground">
          © {new Date().getFullYear()}{" "}
          <a
            href={REPO_URL}
            target="_blank"
            rel="noreferrer"
            className="rounded-sm underline-offset-2 hover:underline focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none"
          >
            {t("app.name")}
          </a>
          {t("login.copyrightSuffix")}
        </p>
      </div>
    </div>
  );
}
