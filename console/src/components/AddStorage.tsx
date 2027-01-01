import type { Storage } from "#/api";
import { DialogForm } from "#/components/DialogForm";
import { useStorageForm } from "#/components/StorageForm";
import { Dialog, DialogContent } from "#/components/ui/Dialog";

export function AddStorage({ onAdded, onClose }: { onAdded: (storage: Storage) => void; onClose: () => void }) {
  const form = useStorageForm((storage) => {
    onAdded(storage);
    onClose();
  });
  return (
    <Dialog open onOpenChange={(open) => !open && !form.isPending && onClose()}>
      <DialogContent title="Add storage" description="Added only if AssumeRole works with this key.">
        <DialogForm
          submit="Add storage"
          pending="Testing…"
          isPending={form.isPending}
          error={form.error}
          onSubmit={form.submit}
        >
          {form.place}
          {form.key}
        </DialogForm>
      </DialogContent>
    </Dialog>
  );
}
