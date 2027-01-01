const clock = new Intl.DateTimeFormat("en-GB", { hour: "2-digit", minute: "2-digit" });
const clockWithSeconds = new Intl.DateTimeFormat("en-GB", { hour: "2-digit", minute: "2-digit", second: "2-digit" });
const day = new Intl.DateTimeFormat("en-GB", { day: "numeric", month: "short" });
const dayOfYear = new Intl.DateTimeFormat("en-GB", { day: "numeric", month: "short", year: "numeric" });

const number = new Intl.NumberFormat("en");

/** "14:02" today, "29 Dec, 14:02" this year, "29 Dec 2025, 14:02" before. */
export function when(iso: string, now = new Date()) {
  const time = new Date(iso);
  if (time.toDateString() === now.toDateString()) return clock.format(time);
  const date = time.getFullYear() === now.getFullYear() ? day : dayOfYear;
  return `${date.format(time)}, ${clock.format(time)}`;
}

/** "14:02:31". */
export function timeOfDay(iso: string) {
  return clockWithSeconds.format(new Date(iso));
}

/** "42 s", "2 min 5 s", "1 h 3 min". */
export function duration(ms: number) {
  const seconds = Math.max(0, Math.round(ms / 1000));
  if (seconds < 60) return `${seconds} s`;
  const minutes = Math.floor(seconds / 60);
  if (minutes < 60) return `${minutes} min ${seconds % 60} s`;
  return `${Math.floor(minutes / 60)} h ${minutes % 60} min`;
}

/** "420 ms", "1.8 s", and from a minute on as `duration`. */
export function preciseDuration(ms: number) {
  if (ms < 999.5) return `${Math.round(ms)} ms`;
  return ms < 59_950 ? `${(ms / 1000).toFixed(1)} s` : duration(ms);
}

/** "5 h ago". */
export function ago(iso: string, now = new Date()) {
  const seconds = Math.max(0, Math.floor((now.getTime() - Date.parse(iso)) / 1000));
  if (seconds < 60) return "just now";
  if (seconds < 3600) return `${Math.floor(seconds / 60)} min ago`;
  if (seconds < 86_400) return `${Math.floor(seconds / 3600)} h ago`;
  return `${plural(Math.floor(seconds / 86_400), "day")} ago`;
}

/** "12,486", or "unknown" for null. */
export function count(n: number | null) {
  return n === null ? "unknown" : number.format(n);
}

/** "1 row", "12,486 rows". */
export function plural(n: number, one: string) {
  return `${count(n)} ${one}${n === 1 ? "" : "s"}`;
}

/** "98 KB", in steps of 1,024, or "unknown" for null. */
export function bytes(n: number | null) {
  if (n === null) return "unknown";
  const units = ["B", "KB", "MB", "GB", "TB", "PB"];
  let value = n;
  let unit = 0;
  // From 1,023.5 on, it would show as 1,024.
  while (value >= 1023.5 && unit < units.length - 1) {
    value /= 1024;
    unit++;
  }
  return `${count(unit > 0 && value < 9.95 ? Math.round(value * 10) / 10 : Math.round(value))} ${units[unit]}`;
}
