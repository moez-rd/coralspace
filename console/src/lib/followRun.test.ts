import { afterEach, expect, test } from "bun:test";
import type { RunUpdate } from "#/api";
import { client } from "#/api/client.gen.ts";
import { ApiError } from "#/lib/api.ts";
import { followToTheEnd } from "#/lib/followRun.ts";

const PATH = { project: "sales", run: 12 };
const { baseUrl, fetch: fetchOfClient } = client.getConfig();
afterEach(() => client.setConfig({ baseUrl, fetch: fetchOfClient }));

/** Answers each request for the stream with the next of these. The run itself reads as `found`. */
function serve(streams: (() => Response)[], found = () => Response.json({ number: 12 })) {
  const from: (string | null)[] = [];
  client.setConfig({
    baseUrl: "http://coralspace.test/api",
    fetch: (async (request: Request) => {
      if (!request.url.endsWith("/projects/sales/runs/12/follow")) return found();
      from.push(request.headers.get("Last-Event-ID"));
      return streams.shift()!();
    }) as typeof fetch,
  });
  return from;
}

const stream = (...messages: string[]) => new Response(messages.join(""));
const message = (id: string, update: object) => `id: ${id}\ndata: ${JSON.stringify(update)}\n\n`;
const running = { run: { state: "running" } };
const ended = { run: { state: "succeeded" } };

async function logOf(signal = new AbortController().signal) {
  let log = "";
  await followToTheEnd(PATH, signal, (update: RunUpdate) => (log += update.log ?? ""), 1);
  return log;
}

test("follows a run to its end, past the updates that only show the connection stands", async () => {
  const from = serve([
    () => stream(message("0.1", { ...running, log: "a" }), ":\n\n", message("0.2", { ...ended, log: "b" })),
  ]);
  expect(await logOf()).toBe("ab");
  expect(from).toEqual([null]);
});

test("goes on where it was after a stream that ends before the run does", async () => {
  const from = serve([
    () => stream(message("3.1", { ...running, log: "a" })),
    () => new Response("", { status: 502 }),
    () => stream(message("3.2", { ...ended, log: "b" })),
  ]);
  expect(await logOf()).toBe("ab");
  expect(from).toEqual([null, "3.1", "3.1"]);
});

test("reads the rest of a run that had ended when the connection broke", async () => {
  const broken = () =>
    new Response(
      new ReadableStream({
        pull(controller) {
          if (broken.sent) return controller.error(new Error("connection reset"));
          broken.sent = true;
          controller.enqueue(new TextEncoder().encode(message("0.1", { ...ended, log: "a" })));
        },
      }),
    );
  broken.sent = false;
  const from = serve([broken, () => stream(message("0.2", { ...ended, log: "b" }))]);
  expect(await logOf()).toBe("ab");
  expect(from).toEqual([null, "0.1"]);
});

test("stops with the reason once the user may not read the run", async () => {
  const refused = () => Response.json({ detail: "there is no such run" }, { status: 404 });
  serve([refused], refused);
  const error = await logOf().catch((error) => error);
  expect(error).toBeInstanceOf(ApiError);
  expect(error.status).toBe(404);
});

test("stops when the page closes", async () => {
  const leaving = new AbortController();
  const from = serve([() => stream(message("0.1", running))]);
  setTimeout(() => leaving.abort(), 0);
  await followToTheEnd(PATH, leaving.signal, () => {}, 20);
  expect(from).toHaveLength(1);
});
