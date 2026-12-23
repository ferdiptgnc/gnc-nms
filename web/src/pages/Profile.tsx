import { useState, type FormEvent } from "react";
import { api } from "../api";
import { useSession } from "../session";
import { useI18n, type Key, type Locale } from "../i18n";
import { FormFoot, FormSection } from "../components/DeviceForm";
import { ErrorNote, Field, PageHead, Select, useToast } from "../components/ui";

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
    <div>
      <PageHead title={t("pr.title")} sub={`${me.user.email}, ${t(`role.${me.user.role}` as Key)}`} />
      <form className="pnl dform" onSubmit={submit}>
        <FormSection title={t("pr.account")} help={t("pr.accountHelp")}>
          <Field label={t("common.name")}>{(id) => <input id={id} value={name} onChange={(e) => setName(e.target.value)} />}</Field>
          <Field label={t("pr.language")}>
            {(id) => (
              <Select<Locale>
                id={id}
                value={locale}
                options={[
                  { value: "id", label: "Bahasa Indonesia" },
                  { value: "en", label: "English" },
                ]}
                onChange={setLoc}
              />
            )}
          </Field>
        </FormSection>
        <FormSection title={t("pr.password")} help={t("pr.passwordSectionHelp")}>
          <Field label={t("pr.current")} required={!!next}>
            {(id) => <input id={id} type="password" autoComplete="current-password" required={!!next} value={current} onChange={(e) => setCurrent(e.target.value)} />}
          </Field>
          <Field label={t("pr.new")} help={t("us.passwordHelp")}>
            {(id) => <input id={id} type="password" minLength={8} autoComplete="new-password" value={next} onChange={(e) => setNext(e.target.value)} />}
          </Field>
        </FormSection>
        {!!err && (
          <div className="dform-error">
            <ErrorNote error={err} />
          </div>
        )}
        <FormFoot reason={null} reasonId="">
          <button className="btn btn-primary" disabled={busy}>
            {t("common.save")}
          </button>
        </FormFoot>
      </form>
    </div>
  );
}
