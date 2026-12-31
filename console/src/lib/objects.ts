/** Whether a grant on `object`, such as `lake.raw`, covers `other`. */
export function holds(object: string, other: string) {
  return other === object || other.startsWith(`${object}.`);
}
