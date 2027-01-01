import { Meter as BaseMeter } from "@base-ui/react/meter";
import type { ReactNode } from "react";
import { cn } from "#/lib/cn";

/** How much of a whole is taken: its label, the amounts in words, and a bar. Red once more is taken than there is. */
export function Meter({
  label,
  value,
  max,
  className,
  children,
}: {
  label: string;
  value: number;
  max: number;
  className?: string;
  /** The amounts: "6 GiB of 8 GiB". */
  children: ReactNode;
}) {
  return (
    <BaseMeter.Root
      value={Math.min(value, max)}
      max={Math.max(max, 1)}
      className={cn("flex flex-col gap-1.5", className)}
    >
      <div className="flex flex-wrap items-baseline justify-between gap-x-4 text-sm">
        <BaseMeter.Label className="font-medium text-text">{label}</BaseMeter.Label>
        <span className="text-muted">{children}</span>
      </div>
      <BaseMeter.Track className="h-1.5 overflow-hidden rounded-full bg-border">
        <BaseMeter.Indicator className={cn("h-full rounded-full", value > max ? "bg-danger" : "bg-accent")} />
      </BaseMeter.Track>
    </BaseMeter.Root>
  );
}
