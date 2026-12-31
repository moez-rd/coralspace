import { queryOptions } from "@tanstack/react-query";
import { getMe } from "#/api";
import { client } from "#/api/client.gen.ts";

export class ApiError extends Error {
  readonly status: number;

  constructor(status: number, message: string) {
    super(message);
    this.name = "ApiError";
    this.status = status;
  }
}

// The generated client throws the body of an error answer, which holds no status when a proxy in between wrote it.
client.interceptors.error.use((error, response) => {
  if (!response || response.ok) return error;
  const detail = (error as { detail?: unknown }).detail;
  return new ApiError(
    response.status,
    typeof detail === "string" ? detail : `${response.status} ${response.statusText}`.trim(),
  );
});

export const meQuery = queryOptions({
  queryKey: ["me"],
  queryFn: async () => (await getMe()).data,
});
