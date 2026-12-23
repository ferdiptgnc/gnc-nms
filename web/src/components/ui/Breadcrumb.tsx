import { Link } from "react-router-dom";
import { useI18n } from "../../i18n";
import { IconChevronRight } from "../icons";

/** Breadcrumb shows the path to this page; the last item is the current one. */
export function Breadcrumb({ items }: { items: { label: string; to?: string }[] }) {
  const { t } = useI18n();
  return (
    <nav className="crumbs" aria-label={t("common.breadcrumb")}>
      <ol>
        {items.map((it, i) => (
          <li key={i}>
            {i > 0 && <IconChevronRight size={14} />}
            {it.to ? <Link to={it.to}>{it.label}</Link> : <span aria-current={i === items.length - 1 ? "page" : undefined}>{it.label}</span>}
          </li>
        ))}
      </ol>
    </nav>
  );
}
