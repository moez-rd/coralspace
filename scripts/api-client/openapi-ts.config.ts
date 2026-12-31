import { defineConfig } from "@hey-api/openapi-ts";

// A package of its own: the generator does not run on the TypeScript 7 of the console.
export default defineConfig({
  input: "../../website/openapi.json",
  output: "../../console/src/api",
  plugins: [{ name: "@hey-api/client-fetch", throwOnError: true }, "@hey-api/typescript", "@hey-api/sdk"],
});
