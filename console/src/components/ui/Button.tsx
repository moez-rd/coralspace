import type { ButtonHTMLAttributes, Ref } from "react";
import { type ButtonShape, type ButtonVariant, buttonStyles } from "#/lib/styles";

export function Button({
  ref,
  variant = "primary",
  size,
  iconOnly,
  className,
  ...props
}: ButtonHTMLAttributes<HTMLButtonElement> &
  ButtonShape & {
    ref?: Ref<HTMLButtonElement>;
    variant?: ButtonVariant;
  }) {
  return <button ref={ref} className={buttonStyles(variant, className, { size, iconOnly })} {...props} />;
}
