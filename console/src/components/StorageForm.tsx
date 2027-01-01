import { useState } from "react";
import { type NewStorage, registerStorage, type Storage } from "#/api";
import { SecretField } from "#/components/SecretField";
import { Checkbox } from "#/components/ui/Checkbox";
import { Field, FieldRow } from "#/components/ui/Field";
import { Input } from "#/components/ui/Input";
import { fieldError, formError } from "#/lib/api.ts";
import { useProject, useProjectChange } from "#/lib/project.ts";
import { toast } from "#/lib/toast";

const FIELDS = ["name", "endpoint", "region", "accessKeyId", "secretAccessKey", "roleArn"];

/** The fields of a new storage, for its page and for the dialog that another form opens. */
export function useStorageForm(onRegistered: (storage: Storage) => void) {
  const project = useProject();
  const [storage, setStorage] = useState<Required<NewStorage>>({
    name: "",
    endpoint: "",
    region: "",
    pathStyle: false,
    accessKeyId: "",
    secretAccessKey: "",
    roleArn: "",
  });
  const register = useProjectChange(
    () => registerStorage({ path: { project: project.name }, body: storage }),
    ({ data }) => {
      toast.add({ title: `Added ${data.name}.` });
      onRegistered(data);
    },
  );
  const set = (change: Partial<NewStorage>) => setStorage({ ...storage, ...change });
  return {
    submit: () => register.mutate(),
    isPending: register.isPending,
    error: formError(register.error, FIELDS),
    place: (
      <>
        <Field
          label="Name"
          hint="Lowercase letters, digits and _. It cannot change later."
          error={fieldError(register.error, "name")}
        >
          <Input
            required
            autoComplete="off"
            pattern="[a-z][a-z0-9_]*"
            title="Use lowercase letters, digits and _, starting with a letter."
            maxLength={40}
            value={storage.name}
            onChange={(event) => set({ name: event.target.value })}
          />
        </Field>
        <Field label="Endpoint" hint="It cannot change later." error={fieldError(register.error, "endpoint")}>
          <Input
            required
            pattern="https?://.+"
            title="The endpoint starts with https:// or http://."
            maxLength={2000}
            placeholder="https://s3.eu-west-1.amazonaws.com"
            value={storage.endpoint}
            onChange={(event) => set({ endpoint: event.target.value })}
          />
        </Field>
        <FieldRow>
          <Field
            label="Region"
            optional
            hint="us-east-1 when empty. AWS needs it."
            error={fieldError(register.error, "region")}
          >
            <Input maxLength={63} value={storage.region} onChange={(event) => set({ region: event.target.value })} />
          </Field>
          <Field label="Addressing" hint="Most S3 outside AWS takes path style.">
            <Checkbox className="h-8" checked={storage.pathStyle} onCheckedChange={(pathStyle) => set({ pathStyle })}>
              Path-style addresses
            </Checkbox>
          </Field>
        </FieldRow>
      </>
    ),
    key: (
      <>
        <KeyFields
          accessKeyId={storage.accessKeyId}
          secretAccessKey={storage.secretAccessKey}
          onChange={set}
          error={(field) => fieldError(register.error, field)}
        />
        <Field
          label="Role ARN"
          optional
          hint="The role that the key assumes. AWS needs it."
          error={fieldError(register.error, "roleArn")}
        >
          <Input
            autoComplete="off"
            maxLength={2048}
            placeholder="arn:aws:iam::123456789012:role/coralspace"
            value={storage.roleArn}
            onChange={(event) => set({ roleArn: event.target.value })}
          />
        </Field>
      </>
    ),
  };
}

export function KeyFields({
  accessKeyId,
  secretAccessKey,
  onChange,
  error,
}: {
  accessKeyId: string;
  secretAccessKey: string;
  onChange: (change: { accessKeyId?: string; secretAccessKey?: string }) => void;
  error?: (field: string) => string | null;
}) {
  return (
    <>
      <Field label="Access key id" hint="Of an IAM user with few rights, never of root." error={error?.("accessKeyId")}>
        <Input
          required
          autoComplete="off"
          maxLength={255}
          value={accessKeyId}
          onChange={(event) => onChange({ accessKeyId: event.target.value })}
        />
      </Field>
      <SecretField
        label="Secret access key"
        required
        value={secretAccessKey}
        hint="It is never shown again."
        error={error?.("secretAccessKey")}
        onChange={(value) => onChange({ secretAccessKey: value })}
      />
    </>
  );
}
