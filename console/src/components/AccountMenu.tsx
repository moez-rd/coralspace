import { Link } from "@tanstack/react-router";
import { useState } from "react";
import type { Me } from "#/api";
import { Avatar } from "#/components/Avatar";
import { Icon } from "#/components/Icon";
import {
  Menu,
  MenuContent,
  MenuItem,
  MenuRadioGroup,
  MenuRadioItem,
  MenuSeparator,
  MenuTrigger,
} from "#/components/ui/Menu";
import { loadTheme, saveTheme, type Theme } from "#/lib/theme.ts";

const THEMES: { theme: Theme; label: string }[] = [
  { theme: "system", label: "System" },
  { theme: "light", label: "Light" },
  { theme: "dark", label: "Dark" },
];

// A form, not fetch: the browser itself must follow serve to the identity provider's sign-out page.
function signOut() {
  const form = document.createElement("form");
  form.method = "post";
  form.action = "/auth/logout";
  document.body.append(form);
  form.submit();
}

export function AccountMenu({ me }: { me: Me }) {
  const [theme, setTheme] = useState(loadTheme);
  return (
    <Menu>
      <MenuTrigger className="flex w-full items-center gap-2.5 rounded-md px-2 py-1.5 text-left transition-colors hover:bg-hover focus-visible:outline-2 focus-visible:outline-accent focus-visible:-outline-offset-2 data-[popup-open]:bg-hover">
        <Avatar name={me.name} />
        <span className="min-w-0 flex-1 truncate font-semibold text-sm text-text">{me.name}</span>
        <Icon name="more" className="text-muted" />
      </MenuTrigger>
      <MenuContent side="top" className="min-w-60">
        <div className="flex flex-col px-3 py-1.5">
          <span className="font-semibold text-sm text-text">{me.name}</span>
          <span className="text-muted text-xs">{me.email}</span>
        </div>
        <MenuSeparator />
        <p className="m-0 px-3 py-1 font-semibold text-muted text-xs">Theme</p>
        <MenuRadioGroup
          value={theme}
          onValueChange={(next: Theme) => {
            saveTheme(next);
            setTheme(next);
          }}
        >
          {THEMES.map((option) => (
            <MenuRadioItem key={option.theme} value={option.theme}>
              <span className="flex items-center gap-2">
                <Icon name={`theme-${option.theme}`} className="text-muted" />
                {option.label}
              </span>
              {option.theme === theme && <Icon name="check" className="text-accent" />}
            </MenuRadioItem>
          ))}
        </MenuRadioGroup>
        {me.platformAdmin && (
          <>
            <MenuSeparator />
            <p className="m-0 px-3 py-1 font-semibold text-muted text-xs">Platform</p>
            <MenuItem render={<Link to="/platform/projects" />}>
              <Icon name="projects" className="text-muted" />
              Projects
            </MenuItem>
          </>
        )}
        <MenuSeparator />
        <MenuItem onClick={signOut}>
          <Icon name="logout" className="text-muted" />
          Sign out
        </MenuItem>
      </MenuContent>
    </Menu>
  );
}
