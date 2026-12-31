import type { ComponentProps } from "react";
import { Icon } from "#/components/Icon";
import { Button } from "#/components/ui/Button";
import { Field } from "#/components/ui/Field";

export function PickerField({
  create,
  ...field
}: ComponentProps<typeof Field> & { create: { label: string; onClick: () => void } }) {
  return (
    <div className="relative min-w-0">
      <Field {...field} />
      {/* Drawn over the label's row, not inside the label, which would pass its own clicks on to the button. */}
      <Button
        type="button"
        variant="link"
        className="absolute top-0 right-0 gap-1 text-sm no-underline hover:underline"
        onClick={create.onClick}
      >
        <Icon name="plus" />
        {create.label}
      </Button>
    </div>
  );
}
