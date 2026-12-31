import { Link } from "@tanstack/react-router";
import type { Me } from "#/api";
import { AccountMenu } from "#/components/AccountMenu.tsx";

export function Sidebar({ me }: { me: Me }) {
  return (
    <aside className="sticky top-0 flex h-dvh w-60 shrink-0 flex-col justify-between border-border border-r bg-bg">
      <div className="flex py-3 pr-3 pl-4">
        <Link to="/" className="flex items-center gap-2 rounded-sm font-semibold text-text hover:no-underline">
          <img src="/icon.svg" alt="" className="size-7" />
          Coralspace
        </Link>
      </div>
      <div className="border-border border-t px-3 py-2">
        <AccountMenu me={me} />
      </div>
    </aside>
  );
}
