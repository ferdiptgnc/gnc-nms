import { useState, type FormEvent } from "react";
import { useSession } from "../session";
import { useI18n } from "../i18n";
import { ErrorNote, Field } from "../components/ui";
import { logoMark, productName } from "../theme";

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
        <span className="brand-mark big" aria-hidden="true">
          {logoMark}
        </span>
        <p className="login-product">{productName}</p>
        <p className="login-pitch">{t("app.pitch")}</p>
        <div className="login-ribbon" aria-hidden="true">
          <span style={{ flex: 46, background: "var(--led-up)" }} />
          <span style={{ flex: 3, background: "var(--led-warning)" }} />
          <span style={{ flex: 1, background: "var(--led-down)" }} />
        </div>
      </section>
      <section className="login-main">
        <form className="login-form" onSubmit={submit}>
          <h1>{t("login.title", { product: productName })}</h1>
          {expired && <p className="note">{t("err.session")}</p>}
          <Field label={t("login.email")}>
            {(id) => <input id={id} type="email" autoComplete="username" required value={email} onChange={(e) => setEmail(e.target.value)} />}
          </Field>
          <Field label={t("login.password")}>
            {(id) => <input id={id} type="password" autoComplete="current-password" required value={password} onChange={(e) => setPassword(e.target.value)} />}
          </Field>
          <ErrorNote error={err} />
          <button className="btn btn-primary btn-block" disabled={busy}>
            {busy ? t("login.working") : t("login.submit")}
          </button>
          <div className="lang-switch">
            <button type="button" className={locale === "id" ? "on" : ""} onClick={() => setLocale("id")}>
              Bahasa Indonesia
            </button>
            <button type="button" className={locale === "en" ? "on" : ""} onClick={() => setLocale("en")}>
              English
            </button>
          </div>
        </form>
      </section>
    </div>
  );
}
