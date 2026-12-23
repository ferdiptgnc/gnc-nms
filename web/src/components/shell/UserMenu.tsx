// The avatar menu: profile, language and sign out.
import { useNavigate } from "react-router-dom";
import { api } from "../../api";
import { useSession } from "../../session";
import { useI18n, type Key, type Locale } from "../../i18n";
import { errText, Menu, useToast } from "../ui";
import { IconCheck, IconChevronDown, IconLanguage, IconLogout, IconUser } from "../icons";

/** The first letters of the first two words, or the first two of one word. */
function initials(name: string): string {
  const [a = "", b] = name.trim().split(/\s+/);
  return (b ? a[0] + b[0] : a.slice(0, 2)).toUpperCase();
}

export function UserMenu() {
  const { t, locale, setLocale } = useI18n();
  const toast = useToast();
  const navigate = useNavigate();
  const { me, refresh, logout } = useSession();
  if (!me) return null;
  const name = me.user.name || me.user.email;

  // Saved on the account, or the next sign-in would undo the choice.
  const language = async (next: Locale) => {
    if (next === locale) return;
    try {
      await api.patch("/me", { locale: next });
      setLocale(next);
      await refresh();
    } catch (e) {
      toast(errText(e, t), "err");
    }
  };
  const languageItem = (id: Locale, label: string) => ({
    label: `${t("pr.language")}: ${label}`,
    icon: locale === id ? <IconCheck /> : <IconLanguage />,
    onSelect: () => void language(id),
  });

  return (
    <Menu
      className="user-btn"
      trigger={
        <>
          <span className="avatar" aria-hidden="true">
            {initials(name)}
          </span>
          <span className="user-text">
            <span className="user-name">{name}</span>
            <span className="user-role">{t(`role.${me.user.role}` as Key)}</span>
          </span>
          <IconChevronDown />
        </>
      }
      items={[
        { label: t("nav.profile"), icon: <IconUser />, onSelect: () => navigate("/profile") },
        languageItem("id", "Indonesia"),
        languageItem("en", "English"),
        { label: t("nav.logout"), icon: <IconLogout />, onSelect: () => void logout() },
      ]}
    />
  );
}
