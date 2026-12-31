import { createFileRoute } from "@tanstack/react-router";

export const Route = createFileRoute("/")({
  component: Home,
});

function Home() {
  return (
    <main className="flex min-h-screen flex-col items-center justify-center gap-4">
      <img src="/icon.svg" alt="" className="size-24" />
      <h1 className="font-semibold text-2xl">Coralspace</h1>
    </main>
  );
}
