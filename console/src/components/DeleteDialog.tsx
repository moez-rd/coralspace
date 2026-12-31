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
  kind,
  name,
  title,
  isPending,
  error,
  onDelete,
  onClose,
  children,
}: {
  /** What is deleted, as in the button: "project". */
  kind: string;
  /** What to type. */
  name: string;
  title: string;
  isPending: boolean;
  error: Error | null;
  onDelete: () => void;
  onClose: () => void;
  /** What goes with it. */
  children: ReactNode;
}) {
  const [typed, setTyped] = useState("");
  function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (typed === name) onDelete();
  }
  return (
    <AlertDialog open onOpenChange={(open) => !open && onClose()}>
      <AlertDialogContent>
        <form onSubmit={submit}>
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
              {isPending ? "Deleting…" : `Delete ${kind}`}
            </Button>
          </AlertDialogActions>
        </form>
      </AlertDialogContent>
    </AlertDialog>
  );
}
