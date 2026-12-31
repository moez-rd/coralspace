import { type ReactNode, useState } from "react";
import { addMember, type Member } from "#/api";
import { DialogForm } from "#/components/DialogForm";
import { Dialog, DialogContent } from "#/components/ui/Dialog";
import { Field, Fieldset } from "#/components/ui/Field";
import { Input } from "#/components/ui/Input";
import { RadioGroup, RadioItem } from "#/components/ui/RadioGroup";
import { fieldError, formError } from "#/lib/api.ts";
import { useProject, useProjectChange } from "#/lib/project.ts";
import { toast } from "#/lib/toast";

type Role = Member["role"];

export const WITH_ARTICLE: Record<Role, string> = { owner: "an owner", member: "a member" };

export function AddMember({ onAdded, onClose }: { onAdded?: (member: Member) => void; onClose: () => void }) {
  const project = useProject();
  const [email, setEmail] = useState("");
  const [role, setRole] = useState<Role>("member");
  const add = useProjectChange(
    () => addMember({ path: { project: project.name }, body: { email, role } }),
    ({ data }) => {
      toast.add({ title: `${data.name} is now ${WITH_ARTICLE[data.role]}.` });
      onAdded?.(data);
      onClose();
    },
  );
  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent title="Add member">
        <DialogForm
          submit="Add member"
          pending="Adding…"
          isPending={add.isPending}
          error={formError(add.error, ["email"])}
          onSubmit={add.mutate}
        >
          <Field label="Email" hint="The user must have signed in once." error={fieldError(add.error, "email")}>
            <Input
              required
              type="email"
              autoComplete="off"
              value={email}
              onChange={(event) => setEmail(event.target.value)}
            />
          </Field>
          <Fieldset legend="Role" className="gap-2">
            <RadioGroup value={role} onValueChange={setRole}>
              <RoleItem value="member" name="Member">
                Sees only the data they are given access to.
              </RoleItem>
              <RoleItem value="owner" name="Owner">
                Sees all data. Can change anything in the project, including its members.
              </RoleItem>
            </RadioGroup>
          </Fieldset>
        </DialogForm>
      </DialogContent>
    </Dialog>
  );
}

function RoleItem({ value, name, children }: { value: Role; name: string; children: ReactNode }) {
  return (
    <RadioItem value={value} className="items-start [&>[role=radio]]:mt-[3px]">
      <span className="block">{name}</span>
      <span className="block font-normal text-muted text-sm">{children}</span>
    </RadioItem>
  );
}
