import { $ } from "bun";

const root = `${import.meta.dir}/..`;
const compose = ["docker", "compose", "--file", `${root}/tests/compose.yaml`];
const tool = "coralspace-test-tool:dev";
const dlt = "coralspace-dlt:test";
const dbt = "coralspace-dbt:test";
const args = process.argv.slice(2);

let exitCode = 1;
try {
  await Promise.all([
    $`${compose} up --detach --wait`,
    $`docker build --quiet --tag ${tool} ${root}/tests/tool`,
    $`docker build --quiet --platform linux/amd64 --tag ${dlt} --file ${root}/runners/dlt/Dockerfile ${root}/runners`,
    $`docker build --quiet --platform linux/amd64 --tag ${dbt} --file ${root}/runners/dbt/Dockerfile ${root}/runners`,
  ]);
  const postgres = (await $`${compose} port postgres 5432`.text()).trim();
  const rustfs = (await $`${compose} port rustfs 9000`.text()).trim();
  const docker = (await $`docker context inspect --format ${"{{.Endpoints.docker.Host}}"}`.text()).trim();
  const tests = Bun.spawn(["go", "test", "-timeout=20m", ...(args.length > 0 ? args : ["./..."])], {
    cwd: root,
    env: {
      ...process.env,
      CORALSPACE_TEST_DATABASE_URL: `postgres://coralspace:coralspace@${postgres}/coralspace`,
      CORALSPACE_TEST_S3_ENDPOINT: `http://${rustfs}`,
      CORALSPACE_TEST_S3_ACCESS_KEY: "coralspace",
      CORALSPACE_TEST_S3_SECRET_KEY: "coralspace-test",
      CORALSPACE_TEST_DOCKER_HOST: docker,
      CORALSPACE_TEST_TOOL_IMAGE: tool,
      CORALSPACE_TEST_DLT_IMAGE: dlt,
      CORALSPACE_TEST_DBT_IMAGE: dbt,
    },
    stdio: ["inherit", "inherit", "inherit"],
  });
  exitCode = await tests.exited;
} finally {
  await $`${compose} down --volumes`.nothrow();
}
process.exit(exitCode);
