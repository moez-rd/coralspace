import { Field } from "@base-ui/react/field";
import { Children, type ReactNode } from "react";
import { InputGroup } from "#/components/ui/InputGroup";
import { cn } from "#/lib/cn";

/** A place written as a path, such as catalog / namespace: controls in one frame, a slash
 * between them. Give each control `GROUP_PART`. The last one takes the label and the error of the
 * `Field` around it; give the others an `aria-label`. */
export function PathControl({ invalid, children }: { invalid?: boolean; children: ReactNode }) {
  const parts = Children.toArray(children);
  return (
    <InputGroup className={cn(invalid && "border-danger")}>
      {parts.map((part, index) => (
        <div key={index} className={cn("flex min-w-0 items-center", index > 0 && "flex-1")}>
          {index > 0 && (
            <span aria-hidden="true" className="text-border-field">
              /
            </span>
          )}
          {index < parts.length - 1 ? <Field.Root className="contents">{part}</Field.Root> : part}
        </div>
      ))}
    </InputGroup>
  );
}
