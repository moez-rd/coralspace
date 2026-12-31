import { useQuery, useSuspenseQuery } from "@tanstack/react-query";
import { useState } from "react";
import { type Grant, giveGrant } from "#/api";
import { AddMember } from "#/components/AddMember";
import { CreateServiceAccount } from "#/components/CreateServiceAccount";
import { DialogForm } from "#/components/DialogForm";
import { PickerField } from "#/components/PickerField";
import { Autocomplete } from "#/components/ui/Autocomplete";
import { Badge } from "#/components/ui/Badge";
import { Dialog, DialogContent } from "#/components/ui/Dialog";
import { Field, Fieldset } from "#/components/ui/Field";
import { RadioGroup, RadioItem } from "#/components/ui/RadioGroup";
import { Select } from "#/components/ui/Select";
import {
  catalogsQuery,
  fieldError,
  formError,
  membersQuery,
  namespacesQuery,
  serviceAccountsQuery,
  tablesQuery,
} from "#/lib/api.ts";
import { useProject, useProjectChange } from "#/lib/project.ts";
import { toast } from "#/lib/toast";

const OBJECT_NAME = "[a-z][a-z0-9_]*(\\.[a-z0-9_]+){0,2}";

export function Waiting() {
  return <Badge tone="warn">nothing has this name yet</Badge>;
}

export function GiveGrant({ on = "", onClose }: { on?: string; onClose: () => void }) {
  const project = useProject();
  const { data: members } = useSuspenseQuery(membersQuery(project.name));
  const { data: accounts } = useSuspenseQuery(serviceAccountsQuery(project.name));
  const { data: catalogs } = useSuspenseQuery(catalogsQuery(project.name));
  const principals = [
    ...members
      .filter((member) => member.role === "member")
      .map(({ id, name, email }) => ({ value: id, label: name, detail: email })),
    ...accounts.map(({ id, name }) => ({ value: id, label: name, detail: "service account" })),
  ];
  const [to, setTo] = useState(principals[0]?.value ?? "");
  const [level, setLevel] = useState<Grant["level"]>("read");
  const [object, setObject] = useState(on);
  const [addingMember, setAddingMember] = useState(false);
  const [creatingAccount, setCreatingAccount] = useState(false);
  const kind = accounts.some(({ id }) => id === to) ? "service_account" : "user";
  const [catalog = "", namespace = ""] = object.split(".");
  const { data: namespaces, isLoading: readsNamespaces } = useQuery({
    ...namespacesQuery(project.name, catalog),
    enabled: catalogs.some(({ name }) => name === catalog),
  });
  const { data: tables, isLoading: readsTables } = useQuery({
    ...tablesQuery(project.name, catalog, namespace),
    enabled: namespaces?.some(({ name }) => name === namespace) ?? false,
  });
  const names = [
    ...catalogs.map(({ name }) => name),
    ...(namespaces ?? []).map(({ name }) => `${catalog}.${name}`),
    ...(tables ?? []).map(({ name }) => `${catalog}.${namespace}.${name}`),
  ];
  const isReading = readsNamespaces || readsTables;
  const give = useProjectChange(
    () => giveGrant({ path: { project: project.name }, body: { principal: { kind, id: to }, level, object } }),
    ({ data }) => {
      toast.add({ title: `${data.principal.name} now has ${data.level} on ${data.object}.` });
      onClose();
    },
  );
  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent title="Give grant" description="By name: the object need not exist yet.">
        <DialogForm
          submit="Give grant"
          pending="Giving…"
          isPending={give.isPending}
          error={formError(give.error, ["principal", "object"])}
          disabled={!to}
          onSubmit={give.mutate}
        >
          <PickerField
            label="To"
            hint="Owners need no grant: they are not in this list."
            error={fieldError(give.error, "principal")}
            create={[
              { label: "Add member", onClick: () => setAddingMember(true) },
              { label: "Create service account", onClick: () => setCreatingAccount(true) },
            ]}
          >
            <Select value={to} onValueChange={setTo} options={principals} placeholder="Nobody yet" />
          </PickerField>
          <Fieldset legend="Level" className="gap-2">
            <RadioGroup value={level} onValueChange={setLevel} className="flex-row gap-5">
              <RadioItem value="read">read</RadioItem>
              <RadioItem value="write">write (and read)</RadioItem>
            </RadioGroup>
          </Fieldset>
          <Field
            label="On"
            hint="catalog, catalog.namespace or catalog.namespace.table"
            error={fieldError(give.error, "object")}
          >
            <Autocomplete
              required
              pattern={OBJECT_NAME}
              title="Name a catalog, catalog.namespace or catalog.namespace.table, in lowercase letters, digits and _."
              items={names}
              value={object}
              onValueChange={setObject}
            />
          </Field>
          {new RegExp(`^${OBJECT_NAME}$`).test(object) && !isReading && !names.includes(object) && (
            <p className="flex flex-wrap items-center gap-2 text-muted text-sm">
              <Waiting />
              The grant waits; whatever gets this name is covered.
            </p>
          )}
        </DialogForm>
        {addingMember && (
          <AddMember
            onAdded={(added) => added.role === "member" && setTo(added.id)}
            onClose={() => setAddingMember(false)}
          />
        )}
        {creatingAccount && (
          <CreateServiceAccount onCreated={({ id }) => setTo(id)} onClose={() => setCreatingAccount(false)} />
        )}
      </DialogContent>
    </Dialog>
  );
}
