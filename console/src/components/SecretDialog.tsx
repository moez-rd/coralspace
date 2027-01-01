import { useState } from "react";
import type { NewSecret } from "#/api";
import { CopyBlock } from "#/components/CopyBlock";
import { Button } from "#/components/ui/Button";
import { Checkbox } from "#/components/ui/Checkbox";
import { Dialog, DialogActions, DialogContent } from "#/components/ui/Dialog";

/** Shows a new secret, which nothing shows again. So it closes only once the user says that they have it. */
export function SecretDialog({ created: { account, secret }, onClose }: { created: NewSecret; onClose: () => void }) {
  const [copied, setCopied] = useState(false);
  return (
    <Dialog open onOpenChange={(open) => !open && copied && onClose()}>
      <DialogContent
        title={`Secret of ${account.name}`}
        description="Copy it now: it is shown only this once. Coralspace keeps no more than a hash of it."
      >
        <CopyBlock label="Client id" text={account.id} />
        <CopyBlock label="Client secret" text={secret} />
        <CopyBlock label="Credential, for Iceberg clients" text={`${account.id}:${secret}`} />
        <Checkbox checked={copied} onCheckedChange={setCopied}>
          I have copied the secret
        </Checkbox>
        <DialogActions>
          <Button type="button" disabled={!copied} onClick={onClose}>
            Done
          </Button>
        </DialogActions>
      </DialogContent>
    </Dialog>
  );
}
