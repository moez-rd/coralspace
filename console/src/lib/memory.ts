export type MemoryUnit = "MiB" | "GiB";

/** The amount and unit of "2 GiB" or "512 MiB", as the API writes memory. */
export function splitMemory(memory: string): { amount: string; unit: MemoryUnit } {
  const [amount = "", unit] = memory.split(" ");
  return { amount, unit: unit === "MiB" ? "MiB" : "GiB" };
}

export function mib(memory: string) {
  const { amount, unit } = splitMemory(memory);
  return Number(amount) * (unit === "GiB" ? 1024 : 1);
}

/** The number for it in another unit; empty if that is not a whole one. */
export function inUnit(memory: string, unit: MemoryUnit) {
  const amount = mib(memory) / mib(`1 ${unit}`);
  return Number.isInteger(amount) ? String(amount) : "";
}
