import { useState } from "react";
import { InputGroup, InputGroupInput, InputGroupSelect } from "#/components/ui/InputGroup";
import { inUnit, type MemoryUnit, splitMemory } from "#/lib/memory.ts";

const UNITS = [
  { value: "MiB", label: "MiB" },
  { value: "GiB", label: "GiB" },
] as const;

/** An amount of memory and its unit, in a `Field`. Its value is as the API writes it, "2 GiB", or empty. */
export function MemoryInput({
  value,
  onValueChange,
  fallback = "",
  required,
}: {
  value: string;
  onValueChange: (value: string) => void;
  /** What counts while it is empty, shown as its placeholder. */
  fallback?: string;
  required?: boolean;
}) {
  const { amount } = splitMemory(value);
  // Kept here, since an empty value has no unit.
  const [unit, setUnit] = useState<MemoryUnit>(splitMemory(value || fallback).unit);
  const change = (amount: string, unit: MemoryUnit) => onValueChange(amount && `${amount} ${unit}`);
  return (
    <InputGroup>
      <InputGroupInput
        required={required}
        autoComplete="off"
        inputMode="numeric"
        pattern="[0-9]+"
        title="Enter a whole number."
        placeholder={fallback && inUnit(fallback, unit)}
        value={amount}
        onChange={(event) => change(event.target.value.trim(), unit)}
      />
      <InputGroupSelect
        aria-label="Unit of memory"
        options={UNITS}
        value={unit}
        onValueChange={(next) => {
          setUnit(next);
          change(amount, next);
        }}
      />
    </InputGroup>
  );
}
