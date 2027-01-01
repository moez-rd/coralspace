import type { Storage } from "#/api";

export function storageName({ kind, name = "" }: Pick<Storage, "kind" | "name">) {
  return kind === "built_in" ? "Built-in" : name;
}

/** Enough of an access key's id to tell it from others. */
export function shortKey(id: string) {
  return id.length > 12 ? `${id.slice(0, 4)}…${id.slice(-4)}` : id;
}
