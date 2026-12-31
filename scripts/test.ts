import { $ } from "bun";

const root = `${import.meta.dir}/..`;
const compose = ["docker", "compose", "--file", `${root}/tests/compose.yaml`];
const args = process.argv.slice(2);

let exitCode = 1;
try {
  await $`${compose} up --detach --wait`;
  const postgres = (await $`${compose} port postgres 5432`.text()).trim();
  const rustfs = (await $`${compose} port rustfs 9000`.text()).trim();
  const tests = Bun.spawn(["go", "test", ...(args.length > 0 ? args : ["./..."])], {
    cwd: root,
    env: {
      ...process.env,
      CORALSPACE_TEST_DATABASE_URL: `postgres://coralspace:coralspace@${postgres}/coralspace`,
      CORALSPACE_TEST_S3_ENDPOINT: `http://${rustfs}`,
      CORALSPACE_TEST_S3_ACCESS_KEY: "coralspace",
      CORALSPACE_TEST_S3_SECRET_KEY: "coralspace-test",
    },
    stdio: ["inherit", "inherit", "inherit"],
  });
  exitCode = await tests.exited;
} finally {
  await $`${compose} down --volumes`.nothrow();
}
process.exit(exitCode);
