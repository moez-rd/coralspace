import { Field } from "@base-ui/react/field";
import type { ComponentProps, ReactNode } from "react";
import { Input } from "#/components/ui/Input";
import { Select } from "#/components/ui/Select";
import { cn } from "#/lib/cn";

/** For a control in an `InputGroup`, which draws the edge, the focus ring and the error. */
export const GROUP_PART = "h-[30px] border-0 bg-transparent focus-visible:outline-none data-[popup-open]:outline-none";

/** Controls that make one value, in one frame, such as an amount and its unit. */
export function InputGroup({ className, children }: { className?: string; children: ReactNode }) {
  return (
    <div
      className={cn(
        "flex h-8 items-center rounded-md border border-border-field bg-bg focus-within:outline-3 focus-within:-outline-offset-1 focus-within:outline-accent has-[[aria-invalid=true]]:border-danger",
        // An open list takes the focus out of the frame.
        "has-[[data-popup-open]]:outline-3 has-[[data-popup-open]]:-outline-offset-1 has-[[data-popup-open]]:outline-accent",
        className,
      )}
    >
      {children}
    </div>
  );
}

/** The control that the label, hint and error of the `Field` around the group belong to. */
export function InputGroupInput({ className, ...props }: ComponentProps<typeof Input>) {
  return <Input className={cn(GROUP_PART, "min-w-0 flex-1", className as string)} {...props} />;
}

export function InputGroupSelect<T extends string>({
  className,
  ...props
}: ComponentProps<typeof Select<T>> & { "aria-label": string }) {
  return (
    // A field of its own, or the label of the group would name this in place of the input.
    <Field.Root className="contents">
      <Select
        // The frame has one ring for all its controls: the fill tells that the focus is here.
        className={cn(GROUP_PART, "min-w-0 shrink-0 rounded-[5px] text-muted focus-visible:bg-hover", className)}
        {...props}
      />
    </Field.Root>
  );
}
