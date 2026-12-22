// Pure helpers of the Kredensial page: no React, so node --test can run them.
import type { APICredential, Credential } from "../api";
import type { Key } from "../i18n/id";

type T = (k: Key, vars?: Record<string, string | number>) => string;

/** The commands that prepare a router for GNC, shown verbatim on the page. */
export const ROUTEROS_SETUP = [
  "/certificate add name=gnc-api common-name=gnc-api days-valid=3650 key-size=2048",
  "/certificate sign gnc-api",
  "/ip service set api-ssl certificate=gnc-api address=<IP-server-GNC>/32 disabled=no",
  "/user group add name=gnc-ro policy=read,api",
  "/user add name=gnc-nms group=gnc-ro address=<IP-server-GNC>/32 password=<sandi-kuat>",
].join("\n");

/** What a credential logs in to, for the Jenis column. */
export function credentialKind(c: Credential | APICredential, t: T): string {
  if (!("kind" in c)) return t("cr.kindSnmpVersion", { version: c.version });
  return t(c.tls_mode === "plain" ? "cr.kindPlain" : "cr.kindTls", { port: c.port });
}

/** The first 8 bytes of a certificate pin (hex SHA-256), e.g. "3F:A2:…:B4…". */
export function pinText(sha: string): string {
  if (!sha) return "";
  return `${sha.slice(0, 16).toUpperCase().match(/../g)!.join(":")}…`;
}

/** What a device's pin line says for the credential chosen in the form: plain mode has no certificate to pin. */
export function pinState(creds: Pick<APICredential, "id" | "tls_mode">[] | undefined, chosen: number | null, pin: string): "plain" | "pinned" | "unpinned" {
  if (creds?.find((c) => c.id === chosen)?.tls_mode === "plain") return "plain";
  return pin ? "pinned" : "unpinned";
}
