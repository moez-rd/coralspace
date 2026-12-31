import { createFileRoute } from "@tanstack/react-router";
import { Banner } from "#/components/ui/Banner";
import { signInOutcome, signInUrl } from "#/lib/signIn.ts";
import { buttonStyles } from "#/lib/styles";

const text = (value: unknown) => (typeof value === "string" ? value : undefined);

export const Route = createFileRoute("/sign-in")({
  validateSearch: (search: Record<string, unknown>): { next?: string; state?: string } => ({
    next: text(search.next),
    state: text(search.state),
  }),
  component: SignIn,
});

function SignIn() {
  const { next, state } = Route.useSearch();
  const outcome = signInOutcome(state);
  return (
    <main className="grid min-h-dvh place-items-center bg-bg px-4">
      <div className="flex w-full max-w-sm flex-col items-center gap-6 rounded-lg border border-border bg-surface px-8 py-10 text-center">
        <img src="/icon.svg" alt="" className="size-14" />
        <div>
          <h1 className="m-0 justify-center">Sign in to Coralspace</h1>
          <p className="m-0 mt-1 text-muted">{window.location.host}</p>
        </div>
        {outcome && (
          <Banner tone={outcome.tone} role="status" className="mb-0 w-full text-left">
            {outcome.text}
          </Banner>
        )}
        <a href={signInUrl(next)} className={buttonStyles("primary", "w-full")}>
          Sign in
        </a>
        <p className="m-0 text-muted text-sm">
          You sign in with your company account. Coralspace keeps no password of its own.
        </p>
      </div>
    </main>
  );
}
