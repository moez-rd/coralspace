import type { Grant } from "#/api";
import { Badge } from "#/components/ui/Badge";

export function LevelBadge({ level }: Pick<Grant, "level">) {
  return <Badge tone={level === "write" ? "info" : "neutral"}>{level}</Badge>;
}
