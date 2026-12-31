import type { Connection, NewConnection, Postgres } from "#/api";

export type ConnectionKind = Connection["kind"];
export type SslMode = Postgres["sslmode"];

export const CONNECTION_KINDS: { kind: ConnectionKind; title: string; hint: string }[] = [
  { kind: "postgres", title: "PostgreSQL", hint: "A database that an ingestion reads from." },
  { kind: "git", title: "Git", hint: "A repository over https with a dbt project." },
];

export interface ConnectionFields {
  host: string;
  port: string;
  database: string;
  user: string;
  sslmode: SslMode;
  ca: string;
  url: string;
  username: string;
}

export interface TypedSecret {
  value: string;
  remove: boolean;
}

const NEW_FIELDS: ConnectionFields = {
  host: "",
  port: "5432",
  database: "",
  user: "",
  sslmode: "require",
  ca: "",
  url: "",
  username: "x-access-token",
};

export function fieldsOf({ postgres, git }: Connection): ConnectionFields {
  return { ...NEW_FIELDS, ...git, ...(postgres && { ...postgres, port: String(postgres.port) }) };
}

export function newFields() {
  return NEW_FIELDS;
}

export function addressOf({ postgres, git }: Pick<Connection, "postgres" | "git">) {
  return postgres ? `${postgres.host}:${postgres.port}/${postgres.database}` : (git?.url ?? "");
}

export function takesCA(sslmode: SslMode) {
  return sslmode === "verify-ca" || sslmode === "verify-full";
}

/** Whether the fields name another address or account, to which the saved secret does not go. */
export function isMoved(fields: ConnectionFields, saved: Connection) {
  const before = fieldsOf(saved);
  const address: (keyof ConnectionFields)[] = saved.kind === "git" ? ["url"] : ["host", "port", "database", "user"];
  return address.some((name) => fields[name] !== before[name]);
}

export function fieldsToSend(kind: ConnectionKind, fields: ConnectionFields): Pick<NewConnection, "postgres" | "git"> {
  const { host, port, database, user, sslmode, ca, url, username } = fields;
  if (kind === "git") return { git: { url, username } };
  return {
    postgres: { host, port: Number(port), database, user, sslmode, ...(takesCA(sslmode) && ca && { ca }) },
  };
}

/** Left out, the saved secret stays. Empty, it is removed. */
export function secretToSend(secret: TypedSecret, fields: ConnectionFields, saved?: Connection) {
  if (secret.value) return secret.value;
  if (saved?.kind === "git" && saved.hasSecret && (secret.remove || isMoved(fields, saved))) return "";
  return undefined;
}
