// GNC staff pick the customer every page shows; everyone else reads the name
// of their own.
import { useSession } from "../../session";
import { useI18n } from "../../i18n";
import { Select } from "../ui";
import { IconBuilding } from "../icons";

export function CustomerSelect() {
  const { t } = useI18n();
  const { isStaff, tenants, tenant, setTenant } = useSession();
  if (!tenants.length) return null;
  if (!isStaff) {
    return (
      <span className="customer customer-fixed">
        <IconBuilding />
        <span>{tenants[0].name}</span>
      </span>
    );
  }
  const icon = <IconBuilding />;
  return (
    <div className="customer">
      <Select
        aria-label={t("tenant.label")}
        value={tenant}
        onChange={setTenant}
        searchable={tenants.length > 8}
        options={[{ value: 0, label: t("tenant.all"), icon }, ...tenants.map((x) => ({ value: x.id, label: x.name, icon }))]}
      />
    </div>
  );
}
