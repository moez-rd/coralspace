import type { ComponentProps } from "react";
import { Icon } from "#/components/Icon";
import { Button } from "#/components/ui/Button";
import { Field } from "#/components/ui/Field";

export function PickerField({
  create,
  ...field
}: ComponentProps<typeof Field> & { create: { label: string; onClick: () => void }[] }) {
  return (
    <div className="relative min-w-0">
      <Field {...field} />
      {/* Drawn over the label's row, not inside the label, which would pass its own clicks on to the button. */}
      <div className="absolute top-0 right-0 flex gap-4">
        {create.map(({ label, onClick }) => (
          <Button
            key={label}
            type="button"
            variant="link"
            className="gap-1 text-sm no-underline hover:underline"
            onClick={onClick}
          >
            <Icon name="plus" />
            {label}
          </Button>
        ))}
      </div>
    </div>
  );
}
