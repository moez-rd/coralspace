import type { Tone } from "#/components/ui/tones";

/** Why serve sent the browser to the Sign in page: the `state` in its address. */
const OUTCOMES: Record<string, { tone: Tone; text: string }> = {
  "signed-out": { tone: "ok", text: "You are signed out." },
  cancelled: { tone: "info", text: "Sign-in was cancelled." },
  expired: { tone: "warn", text: "Sign-in took too long, or began in another browser. Try again." },
  "email-unverified": {
    tone: "fail",
    text: "Your email address is not verified. Verify it with your identity provider, or sign in with another account.",
  },
  "email-taken": {
    tone: "fail",
    text: "Another account already uses your email address here. Sign in with that account.",
  },
  failed: { tone: "fail", text: "Sign-in failed. Try again. If it fails again, tell the person who runs Coralspace." },
};

export function signInOutcome(state: string | undefined) {
  return state !== undefined && Object.hasOwn(OUTCOMES, state) ? OUTCOMES[state] : undefined;
}

export function signInUrl(next: string | undefined) {
  return next ? `/auth/login?${new URLSearchParams({ next })}` : "/auth/login";
}
