import { useMutation } from "@tanstack/react-query";
import { useNavigate } from "@tanstack/react-router";
import { type ReactNode, useState } from "react";
import { type Connection, changeConnection, checkUnsavedConnection, createConnection } from "#/api";
import { FormPage, FormSection } from "#/components/FormPage";
import { SavedSecretField } from "#/components/SavedSecretField";
import { SecretField } from "#/components/SecretField";
import { Banner } from "#/components/ui/Banner";
import type { BreadcrumbItem } from "#/components/ui/Breadcrumb";
import { Button } from "#/components/ui/Button";
import { Field, FieldRow } from "#/components/ui/Field";
import { Input, Textarea } from "#/components/ui/Input";
import { Select } from "#/components/ui/Select";
import { fieldError, formError } from "#/lib/api.ts";
import {
  type ConnectionFields,
  type ConnectionKind,
  fieldsOf,
  fieldsToSend,
  isMoved,
  newFields,
  type SslMode,
  secretToSend,
  type TypedSecret,
  takesCA,
} from "#/lib/connections.ts";
import { useProject, useProjectChange } from "#/lib/project.ts";
import { toast } from "#/lib/toast";

const FIELDS: Record<ConnectionKind, string[]> = {
  postgres: ["name", "host", "port", "database", "user", "sslmode", "ca", "secret"],
  git: ["name", "url", "username", "secret"],
};

const SSL_MODES: { value: SslMode; label: string; detail: string }[] = [
  { value: "disable", label: "disable", detail: "No TLS" },
  { value: "require", label: "require", detail: "TLS, with any certificate" },
  { value: "verify-ca", label: "verify-ca", detail: "TLS, with a certificate of the CA" },
  { value: "verify-full", label: "verify-full", detail: "TLS, with a certificate of the CA for this host" },
];

export function ConnectionForm({
  kind,
  saved,
  breadcrumb,
  title,
  summary,
}: {
  kind: ConnectionKind;
  saved?: Connection;
  breadcrumb: BreadcrumbItem[];
  title: string;
  summary?: ReactNode;
}) {
  const project = useProject();
  const navigate = useNavigate();
  const [name, setName] = useState(saved?.name ?? "");
  const [fields, setFields] = useState(saved ? fieldsOf(saved) : newFields());
  const [secret, setSecret] = useState<TypedSecret>({ value: "", remove: false });
  const path = { project: project.name };
  const connection = { ...fieldsToSend(kind, fields), secret: secretToSend(secret, fields, saved) };
  const check = useMutation({
    mutationFn: () => checkUnsavedConnection({ path, body: { ...connection, connection: saved?.name } }),
  });
  const save = useProjectChange(
    () =>
      saved
        ? changeConnection({ path: { ...path, connection: saved.name }, body: { ...connection, name } })
        : createConnection({ path, body: { ...connection, name } }),
    ({ data }) => {
      toast.add({ title: `${saved ? "Saved" : "Added"} ${data.name}.` });
      void navigate({ to: "/p/$project/connections/$connection", params: { ...path, connection: data.name } });
    },
  );
  const isPending = check.isPending || save.isPending;
  const error = (field: string) => fieldError(save.error, field) ?? fieldError(check.error, field);

  // What was found out holds for the values that it was found with.
  function forget() {
    check.reset();
    save.reset();
  }
  function setField(change: Partial<ConnectionFields>) {
    setFields({ ...fields, ...change });
    forget();
  }
  function setSecretTo(value: string, remove = false) {
    setSecret({ value, remove });
    forget();
  }

  return (
    <FormPage
      breadcrumb={breadcrumb}
      title={title}
      summary={summary}
      submit={saved ? "Save" : "Add connection"}
      pending="Checking, then saving…"
      isPending={isPending}
      error={formError(save.error, FIELDS[kind])}
      cancel={
        saved
          ? { to: "/p/$project/connections/$connection", params: { ...path, connection: saved.name } }
          : { to: "/p/$project/connections", params: path }
      }
      note="A connection that fails its check is not saved."
      actions={
        <Button
          type="button"
          variant="quiet"
          disabled={isPending}
          onClick={() => {
            save.reset();
            check.mutate();
          }}
        >
          {check.isPending ? "Checking…" : "Check"}
        </Button>
      }
      onSubmit={() => {
        check.reset();
        save.mutate();
      }}
    >
      <FormSection title={kind === "postgres" ? "PostgreSQL" : "Git repository"}>
        <Field label="Name" hint="Lowercase letters, digits and _. It can change later." error={error("name")}>
          <Input
            required
            autoComplete="off"
            pattern="[a-z][a-z0-9_]*"
            title="Use lowercase letters, digits and _, starting with a letter."
            maxLength={40}
            value={name}
            onChange={(event) => setName(event.target.value)}
          />
        </Field>
        {kind === "postgres" ? (
          <PostgresFields fields={fields} onChange={setField} error={error} />
        ) : (
          <GitFields fields={fields} onChange={setField} error={error} />
        )}
        <Secret
          kind={kind}
          has={saved?.hasSecret ?? false}
          isMoved={saved !== undefined && isMoved(fields, saved)}
          secret={secret}
          onChange={setSecretTo}
          error={error("secret")}
        />
      </FormSection>
      {check.isSuccess && (
        <Banner tone="ok" role="status" className="mb-0">
          The check passed.
        </Banner>
      )}
      {check.error && (
        <Banner tone="fail" role="alert" className="mb-0" title="The check failed">
          {check.error.message}
        </Banner>
      )}
    </FormPage>
  );
}

interface FieldsProps {
  fields: ConnectionFields;
  onChange: (change: Partial<ConnectionFields>) => void;
  error: (field: string) => string | null;
}

function PostgresFields({ fields, onChange, error }: FieldsProps) {
  return (
    <>
      <FieldRow>
        <Field label="Host" error={error("host")}>
          <Input
            required
            maxLength={255}
            placeholder="db.example.com"
            value={fields.host}
            onChange={(event) => onChange({ host: event.target.value })}
          />
        </Field>
        <Field label="Port" className="max-w-32" error={error("port")}>
          <Input
            required
            type="number"
            min={1}
            max={65535}
            value={fields.port}
            onChange={(event) => onChange({ port: event.target.value })}
          />
        </Field>
      </FieldRow>
      <FieldRow>
        <Field label="Database" error={error("database")}>
          <Input
            required
            maxLength={255}
            value={fields.database}
            onChange={(event) => onChange({ database: event.target.value })}
          />
        </Field>
        <Field label="User" error={error("user")}>
          <Input
            required
            autoComplete="off"
            maxLength={255}
            value={fields.user}
            onChange={(event) => onChange({ user: event.target.value })}
          />
        </Field>
      </FieldRow>
      <Field label="TLS (sslmode)" error={error("sslmode")}>
        <Select value={fields.sslmode} onValueChange={(sslmode) => onChange({ sslmode })} options={SSL_MODES} />
      </Field>
      {takesCA(fields.sslmode) && (
        <Field
          label="CA certificate (PEM)"
          optional={fields.sslmode === "verify-full"}
          hint={
            fields.sslmode === "verify-full"
              ? "Without one, the public CAs count. A managed database often has a CA of its own."
              : "Of the CA that signed the server’s certificate."
          }
          error={error("ca")}
        >
          <Textarea
            rows={5}
            required={fields.sslmode === "verify-ca"}
            placeholder={"-----BEGIN CERTIFICATE-----\n…"}
            value={fields.ca}
            onChange={(event) => onChange({ ca: event.target.value })}
          />
        </Field>
      )}
    </>
  );
}

function GitFields({ fields, onChange, error }: FieldsProps) {
  return (
    <>
      <Field label="URL" hint="Over https only." error={error("url")}>
        <Input
          required
          pattern="https://.+"
          title="The URL starts with https://."
          maxLength={2000}
          placeholder="https://github.com/acme/models.git"
          value={fields.url}
          onChange={(event) => onChange({ url: event.target.value })}
        />
      </Field>
      <Field
        label="Username"
        hint="Most hosts take any with a token, such as x-access-token."
        error={error("username")}
      >
        <Input
          required
          autoComplete="off"
          maxLength={255}
          value={fields.username}
          onChange={(event) => onChange({ username: event.target.value })}
        />
      </Field>
    </>
  );
}

function Secret({
  kind,
  has,
  isMoved,
  secret,
  onChange,
  error,
}: {
  kind: ConnectionKind;
  has: boolean;
  isMoved: boolean;
  secret: TypedSecret;
  onChange: (value: string, remove?: boolean) => void;
  error: string | null;
}) {
  if (kind === "git") {
    return (
      <SavedSecretField
        label="Token"
        hint="None for a public repository. It is never shown again."
        has={has}
        isMoved={isMoved}
        value={secret.value}
        remove={secret.remove}
        error={error}
        onChange={onChange}
      />
    );
  }
  const isKept = has && !isMoved;
  return (
    <>
      {has && isMoved && (
        <Banner tone="warn" className="mb-0">
          The saved password goes to no other address or account: enter the one for this.
        </Banner>
      )}
      <SecretField
        label={isKept ? "New password" : "Password"}
        required={!isKept}
        value={secret.value}
        hint={isKept ? "Leave empty to keep the saved one." : "It is never shown again."}
        error={error}
        onChange={onChange}
      />
    </>
  );
}
