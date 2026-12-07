import { useState, type FormEvent } from "react";
import { ErrorBlock } from "@/components/states";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Field, FieldLabel, FieldDescription } from "@/components/ui/field";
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
    <div className="flex min-h-dvh items-center justify-center p-4">
      <Card className="w-full max-w-sm">
        <CardHeader>
          <div className="flex items-center gap-2">
            <CardTitle className="text-base">{setupRequired ? t("login.setupTitle") : t("login.title")}</CardTitle>
            <span className="font-mono text-[10px] uppercase text-muted-foreground">{t("app.name")}</span>
          </div>
          <p className="text-xs text-muted-foreground">
            {setupRequired ? t("login.setupSubtitle") : t("login.subtitle")}
          </p>
        </CardHeader>
        <CardContent>
          <form className="flex flex-col gap-3" onSubmit={submit}>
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

              {(setupRequired ? t("login.passwordHint") : undefined) ? <FieldDescription>{setupRequired ? t("login.passwordHint") : undefined}</FieldDescription> : null}
            </Field>
            <Button type="submit" disabled={submitting}>
              {setupRequired ? t("login.createAdmin") : t("login.submit")}
            </Button>
          </form>
        </CardContent>
      </Card>
    </div>
  );
}
