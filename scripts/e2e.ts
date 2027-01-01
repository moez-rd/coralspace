import { mkdtemp, rm } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join, resolve } from "node:path";
import { $ } from "bun";

const root = resolve(import.meta.dir, "..");
const project = "coralspace-e2e";
const ports = { serve: 18080, rustfs: 19000, keycloak: 18180 };
const url = (port: number) => `http://127.0.0.1:${port}`;
const testTool = "coralspace-test-tool:dev";

await $`docker build --quiet --platform linux/amd64 --tag ${testTool} ${root}/tests/tool`.quiet();
const onKiri = (await $`docker version --format ${"{{.Server.Platform.Name}}"}`.text()).includes("Kiri");
const socket = "/var/run/docker.sock";
const socketGroup = (
  await $`docker run --rm --volume ${socket}:${socket} --entrypoint stat ${testTool} -c %g ${socket}`.text()
).trim();

const shipped = Bun.YAML.parse(await Bun.file(`${root}/deploy/compose/coralspace.yaml`).text()) as {
  launcher: { images: string[] };
  tools: object[];
};
const tools = [
  ...shipped.tools,
  {
    name: "probe",
    version: "1",
    description: "Shows what a run can reach.",
    image: testTool,
    kind: "ingestion",
    connection_kinds: ["postgres"],
    parameters: { type: "object", required: ["after"], properties: { after: { type: "string" } } },
    memory: "64 MiB",
    time_limit: "10m",
  },
];

const folder = await mkdtemp(join(tmpdir(), "coralspace-e2e-"));
const settings = {
  CORALSPACE_DATA_SUBNET: "10.214.1.0/24",
  CORALSPACE_DB_SUBNET: "10.214.2.0/24",
  CORALSPACE_LAUNCH_SUBNET: "10.214.3.0/24",
  CORALSPACE_RUN_SUBNETS: "10.214.16.0/20",
  CORALSPACE_DOCKER_GID: socketGroup,
  CORALSPACE_SERVE_PUBLIC_URL: url(ports.serve),
  CORALSPACE_STORAGE_BUILT_IN_PUBLISHED_ENDPOINT: url(ports.rustfs),
  CORALSPACE_LAUNCHER_IMAGES: `[${[...shipped.launcher.images, testTool.split(":")[0]].join(", ")}]`,
};
// Of two lines for one variable, the last counts.
await Bun.write(
  `${folder}/.env`,
  [
    await Bun.file(`${root}/deploy/compose/.env.example`).text(),
    ...Object.entries(settings).map(([name, value]) => `${name}=${value}`),
    "",
  ].join("\n"),
);
const realm = await Bun.file(`${root}/examples/keycloak/realm.json`).text();
await Bun.write(`${folder}/realm.json`, realm.replaceAll("http://127.0.0.1:8080", url(ports.serve)));

const files = [
  "deploy/compose/compose.yaml",
  ...["keycloak", "source-postgres", "external-s3"].map((example) => `examples/${example}/compose.yaml`),
  ...(onKiri ? ["deploy/compose/compose.kiri.yaml"] : []),
  "tests/e2e/compose.yaml",
].flatMap((file) => ["--file", `${root}/${file}`]);
const compose = ["docker", "compose", "--project-name", project, "--env-file", `${folder}/.env`, ...files, "--profile", "demo"];
const env = {
  ...process.env,
  E2E_FOLDER: folder,
  E2E_TOOLS: JSON.stringify(tools),
  E2E_KEYCLOAK_URL: url(ports.keycloak),
  E2E_SERVE_PORT: String(ports.serve),
  E2E_RUSTFS_PORT: String(ports.rustfs),
  E2E_KEYCLOAK_PORT: String(ports.keycloak),
};

let exitCode = 1;
try {
  // What a test that was killed left behind.
  await $`${compose} down --volumes`.env(env).quiet();
  await $`${compose} up --no-build --detach --wait`.env(env);
  const tests = Bun.spawn(["go", "test", "-count=1", "-timeout=30m", "-v", ...process.argv.slice(2), "./tests/e2e"], {
    cwd: root,
    env: {
      ...process.env,
      CORALSPACE_E2E_PROJECT: project,
      CORALSPACE_E2E_URL: url(ports.serve),
      CORALSPACE_E2E_TOOL_IMAGE: testTool,
      CORALSPACE_E2E_ISOLATED: String(!onKiri),
    },
    stdio: ["inherit", "inherit", "inherit"],
  });
  exitCode = await tests.exited;
} finally {
  if (exitCode !== 0) await $`${compose} logs --no-color --tail 200`.env(env).nothrow();
  if (process.env.CORALSPACE_E2E_KEEP) console.log(`The platform still runs as ${project}, at ${url(ports.serve)}.`);
  else {
    await $`${compose} down --volumes`.env(env).nothrow();
    await rm(folder, { recursive: true });
  }
}
process.exit(exitCode);
