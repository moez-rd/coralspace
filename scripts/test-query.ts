import { $ } from "bun";

const root = `${import.meta.dir}/..`;
// Not the services of `just test`, which may run at the same time.
const project = "coralspace-test-query";
const compose = ["docker", "compose", "--project-name", project, "--file", `${root}/tests/compose.yaml`];
const image = "coralspace-query:tests";

// The image holds a compiled test, whose flags are those of `go test` with a prefix.
const args = process.argv.slice(2).map((arg) => arg.replace(/^-/, "-test."));

let exitCode = 1;
try {
  await Promise.all([
    $`${compose} up --detach --wait`,
    $`docker build --platform linux/amd64 --target query-tests --tag ${image} ${root}`,
  ]);
  const env = {
    CORALSPACE_TEST_DATABASE_URL: "postgres://coralspace:coralspace@postgres:5432/coralspace",
    CORALSPACE_TEST_S3_ENDPOINT: "http://rustfs:9000",
    CORALSPACE_TEST_S3_ACCESS_KEY: "coralspace",
    CORALSPACE_TEST_S3_SECRET_KEY: "coralspace-test",
  };
  const tests = Bun.spawn(
    [
      ...["docker", "run", "--rm", "--network", `${project}_default`],
      ...Object.entries(env).flatMap(([name, value]) => ["--env", `${name}=${value}`]),
      ...[image, ...args],
    ],
    { stdio: ["inherit", "inherit", "inherit"] },
  );
  exitCode = await tests.exited;
} finally {
  await $`${compose} down --volumes`.nothrow();
}
process.exit(exitCode);
