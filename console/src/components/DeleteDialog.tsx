import { type FormEvent, type ReactNode, useState } from "react";
import { ErrorMessage } from "#/components/ErrorMessage";
import {
  AlertDialog,
  AlertDialogActions,
  AlertDialogClose,
  AlertDialogContent,
  AlertDialogTitle,
} from "#/components/ui/AlertDialog";
import { Button } from "#/components/ui/Button";
import { Field } from "#/components/ui/Field";
import { Input } from "#/components/ui/Input";

/** Asks before a delete that nothing brings back: what goes, then the object's name, typed. Render it to open it. */
export function DeleteDialog({
  name,
  title,
  submit,
  pending = "Deleting…",
  isPending,
  error,
  onDelete,
  onClose,
  children,
}: {
  /** What to type. */
  name: string;
  title: string;
  /** The button's label, and what it says while it works. */
  submit: string;
  pending?: string;
  isPending: boolean;
  error: Error | null;
  onDelete: () => void;
  onClose: () => void;
  /** What goes with it. */
  children: ReactNode;
}) {
  const [typed, setTyped] = useState("");
  function confirm(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (typed === name) onDelete();
  }
  return (
    <AlertDialog open onOpenChange={(open) => !open && onClose()}>
      <AlertDialogContent>
        <form onSubmit={confirm}>
          <AlertDialogTitle>{title}</AlertDialogTitle>
          <div className="mb-4 text-muted">{children}</div>
          <Field
            label={
              <>
                Type <strong>{name}</strong> to confirm
              </>
            }
          >
            <Input autoComplete="off" value={typed} onChange={(event) => setTyped(event.target.value)} />
          </Field>
          <div className="mt-4 empty:hidden">
            <ErrorMessage error={error} />
          </div>
          <AlertDialogActions>
            <AlertDialogClose render={<Button type="button" variant="quiet" />}>Cancel</AlertDialogClose>
            <Button type="submit" variant="danger" disabled={typed !== name || isPending}>
              {isPending ? pending : submit}
            </Button>
          </AlertDialogActions>
        </form>
      </AlertDialogContent>
    </AlertDialog>
  );
}
