import { useState } from "react";
import { Icon } from "#/components/Icon";
import { Button } from "#/components/ui/Button";
import { toast } from "#/lib/toast";

export function CopyBlock({ label, text }: { label: string; text: string }) {
  const [copied, setCopied] = useState(false);
  async function copy() {
    try {
      await navigator.clipboard.writeText(text);
      setCopied(true);
      setTimeout(() => setCopied(false), 1500);
    } catch {
      // Browsers have no clipboard for a page on plain HTTP, unless it is on this computer.
      toast.add({ type: "error", title: "The browser does not let this page copy. Select the text and copy it." });
    }
  }
  return (
    <div className="flex min-w-0 flex-col gap-1">
      <span className="font-semibold">{label}</span>
      <div className="flex min-w-0 items-center gap-2 rounded-md border border-border bg-code-bg py-1.5 pr-1.5 pl-3">
        <span className="min-w-0 flex-1 select-all [overflow-wrap:anywhere]">{text}</span>
        <Button type="button" variant="quiet" size="sm" aria-label={`Copy ${label}`} onClick={copy}>
          <Icon name={copied ? "check" : "copy"} />
          {copied ? "Copied" : "Copy"}
        </Button>
      </div>
    </div>
  );
}
