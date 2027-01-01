import type { SqlResult } from "#/api";

/** A value as its cell shows it. Lists, structs and maps are JSON. */
export function cellText(value: unknown) {
  return typeof value === "object" ? JSON.stringify(value) : String(value);
}

/** The rows shown as CSV, each value as in its cell. NULL is an empty field, and empty text is `""`. */
export function toCsv({ columns, rows }: Pick<SqlResult, "columns" | "rows">) {
  const field = (value: unknown) => {
    if (value === null) return "";
    const text = cellText(value);
    return text === "" || /[",\r\n]/.test(text) ? `"${text.replaceAll('"', '""')}"` : text;
  };
  const lines = [columns.map(({ name }) => name), ...rows];
  return lines.map((line) => `${line.map(field).join(",")}\r\n`).join("");
}

export function downloadCsv(result: SqlResult) {
  const url = URL.createObjectURL(new Blob([toCsv(result)], { type: "text/csv" }));
  const link = document.createElement("a");
  link.href = url;
  link.download = "query.csv";
  link.click();
  URL.revokeObjectURL(url);
}
