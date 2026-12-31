import { useState } from "react";
import { createServiceAccount, type NewSecret, type ServiceAccount } from "#/api";
import { DialogForm } from "#/components/DialogForm";
import { SecretDialog } from "#/components/SecretDialog";
import { Dialog, DialogContent } from "#/components/ui/Dialog";
import { Field } from "#/components/ui/Field";
import { Input } from "#/components/ui/Input";
import { fieldError, formError } from "#/lib/api.ts";
import { useProject, useProjectChange } from "#/lib/project.ts";

export function CreateServiceAccount({
  onCreated,
  onClose,
}: {
  onCreated?: (account: ServiceAccount) => void;
  onClose: () => void;
}) {
  const project = useProject();
  const [name, setName] = useState("");
  const [created, setCreated] = useState<NewSecret>();
  const create = useProjectChange(
    () => createServiceAccount({ path: { project: project.name }, body: { name } }),
    ({ data }) => {
      setCreated(data);
      onCreated?.(data.account);
    },
  );
  if (created) return <SecretDialog created={created} onClose={onClose} />;
  return (
    <Dialog open onOpenChange={(open) => !open && !create.isPending && onClose()}>
      <DialogContent title="Create service account" description="It gets a client id and a first secret, shown once.">
        <DialogForm
          submit="Create"
          pending="Creating…"
          isPending={create.isPending}
          error={formError(create.error, ["name"])}
          onSubmit={create.mutate}
        >
          <Field
            label="Name"
            hint="Lowercase letters, digits and _, such as loader or spark. It cannot change later."
            error={fieldError(create.error, "name")}
          >
            <Input
              required
              maxLength={40}
              pattern="[a-z][a-z0-9_]*"
              title="Lowercase letters, digits and _, starting with a letter."
              autoComplete="off"
              value={name}
              onChange={(event) => setName(event.target.value)}
            />
          </Field>
        </DialogForm>
      </DialogContent>
    </Dialog>
  );
}
