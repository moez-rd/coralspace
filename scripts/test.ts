import { $ } from "bun";

const root = `${import.meta.dir}/..`;
const compose = ["docker", "compose", "--file", `${root}/tests/compose.yaml`];
const args = process.argv.slice(2);

let exitCode = 1;
try {
  await $`${compose} up --detach --wait`;
  const address = (await $`${compose} port postgres 5432`.text()).trim();
  const tests = Bun.spawn(["go", "test", ...(args.length > 0 ? args : ["./..."])], {
    cwd: root,
    env: { ...process.env, CORALSPACE_TEST_DATABASE_URL: `postgres://coralspace:coralspace@${address}/coralspace` },
    stdio: ["inherit", "inherit", "inherit"],
  });
  exitCode = await tests.exited;
} finally {
  await $`${compose} down --volumes`.nothrow();
}
process.exit(exitCode);
