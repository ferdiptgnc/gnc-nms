import { useState, type FormEvent } from "react";
import { useSession } from "../session";
import { useI18n } from "../i18n";
import { ErrorNote, Field, Segmented } from "../components/ui";
import { IconNetwork } from "../components/icons";
import { productName } from "../theme";

export function Login() {
  const { t, locale, setLocale } = useI18n();
  const { login, expired } = useSession();
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<unknown>(null);

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setErr(null);
    try {
      await login(email.trim(), password);
    } catch (x) {
      setErr(x);
      setBusy(false);
    }
  };

  return (
    <div className="login">
      <section className="login-side">
        <p className="login-brand">
          <span className="rail-logo">
            <IconNetwork size={26} />
          </span>
          {productName}
        </p>
        <p className="login-pitch">{t("app.pitch")}</p>
      </section>
      <main className="login-main">
        <form className="pnl login-form" onSubmit={submit}>
          <h1>{t("login.title", { product: productName })}</h1>
          {expired && <p className="note">{t("err.session")}</p>}
          <Field label={t("login.email")}>
            {(id) => <input id={id} type="email" autoComplete="username" required value={email} onChange={(e) => setEmail(e.target.value)} />}
          </Field>
          <Field label={t("login.password")}>
            {(id) => <input id={id} type="password" autoComplete="current-password" required value={password} onChange={(e) => setPassword(e.target.value)} />}
          </Field>
          <ErrorNote error={err} />
          <button className="btn btn-primary" disabled={busy}>
            {busy ? t("login.working") : t("login.submit")}
          </button>
          <Segmented
            label={t("pr.language")}
            value={locale}
            onChange={setLocale}
            items={[
              { id: "id", label: "Bahasa Indonesia" },
              { id: "en", label: "English" },
            ]}
          />
        </form>
      </main>
    </div>
  );
}
