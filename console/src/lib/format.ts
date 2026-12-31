const clock = new Intl.DateTimeFormat("en-GB", { hour: "2-digit", minute: "2-digit" });
const day = new Intl.DateTimeFormat("en-GB", { day: "numeric", month: "short" });
const dayOfYear = new Intl.DateTimeFormat("en-GB", { day: "numeric", month: "short", year: "numeric" });

/** "14:02" today, "29 Dec, 14:02" this year, "29 Dec 2025, 14:02" before. */
export function when(iso: string, now = new Date()) {
  const time = new Date(iso);
  if (time.toDateString() === now.toDateString()) return clock.format(time);
  const date = time.getFullYear() === now.getFullYear() ? day : dayOfYear;
  return `${date.format(time)}, ${clock.format(time)}`;
}
