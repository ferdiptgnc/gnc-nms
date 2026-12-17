import { useState, type FormEvent } from "react";
import { api } from "../api";
import { useSession } from "../session";
import { useI18n, type Key, type Locale } from "../i18n";
import { ErrorNote, Field, PageHead, useToast } from "../components/ui";

export function Profile() {
  const { t, setLocale } = useI18n();
  const toast = useToast();
  const { me, refresh } = useSession();
  const [name, setName] = useState(me?.user.name ?? "");
  const [locale, setLoc] = useState<Locale>(me?.user.locale === "en" ? "en" : "id");
  const [current, setCurrent] = useState("");
  const [next, setNext] = useState("");
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<unknown>(null);
  if (!me) return null;

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setErr(null);
    try {
      await api.patch("/me", { name: name.trim(), locale, ...(next ? { password: next, current_password: current } : {}) });
      setLocale(locale);
      setCurrent("");
      setNext("");
      await refresh();
      toast(t("pr.saved"));
    } catch (x) {
      setErr(x);
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="narrow">
      <PageHead title={t("pr.title")} sub={`${me.user.email}, ${t(`role.${me.user.role}` as Key)}`} />
      <section className="panel">
        <form className="form" onSubmit={submit}>
          <div className="form-grid">
            <Field label={t("common.name")}>{(id) => <input id={id} value={name} onChange={(e) => setName(e.target.value)} />}</Field>
            <Field label={t("pr.language")}>
              {(id) => (
                <select id={id} value={locale} onChange={(e) => setLoc(e.target.value as Locale)}>
                  <option value="id">Bahasa Indonesia</option>
                  <option value="en">English</option>
                </select>
              )}
            </Field>
          </div>
          <fieldset className="checks">
            <legend>{t("pr.password")}</legend>
            <div className="form-grid">
              <Field label={t("pr.current")}>
                {(id) => <input id={id} type="password" autoComplete="current-password" required={!!next} value={current} onChange={(e) => setCurrent(e.target.value)} />}
              </Field>
              <Field label={t("pr.new")} help={t("us.passwordHelp")}>
                {(id) => <input id={id} type="password" minLength={8} autoComplete="new-password" value={next} onChange={(e) => setNext(e.target.value)} />}
              </Field>
            </div>
          </fieldset>
          <ErrorNote error={err} />
          <div className="form-actions">
            <button className="btn btn-primary" disabled={busy}>
              {t("common.save")}
            </button>
          </div>
        </form>
      </section>
    </div>
  );
}
