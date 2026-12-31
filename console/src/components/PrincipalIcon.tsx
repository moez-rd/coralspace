import type { GrantedPrincipal } from "#/api";
import { Icon } from "#/components/Icon";

export function PrincipalIcon({ kind }: Pick<GrantedPrincipal, "kind">) {
  return <Icon name={kind === "user" ? "person" : "service-accounts"} className="text-muted" />;
}
