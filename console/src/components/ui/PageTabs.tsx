import { Tabs as BaseTabs } from "@base-ui/react/tabs";
import type { ReactNode } from "react";
import { TAB_STYLES, TabCount } from "#/components/ui/Tabs";
import { cn } from "#/lib/cn";

/**
 * Tabs within one route, looking as `Tabs`. For a page whose tabs come while it is open, such as the result of a run.
 * It goes around the page, with a `PageTabList` in the header and a `PageTabPanel` for each tab.
 */
export function PageTabs({
  value,
  onChange,
  className,
  children,
}: {
  value: string;
  onChange: (value: string) => void;
  className?: string;
  children: ReactNode;
}) {
  return (
    <BaseTabs.Root value={value} onValueChange={onChange} className={className}>
      {children}
    </BaseTabs.Root>
  );
}

export function PageTabList({
  label,
  tabs,
}: {
  label: string;
  tabs: { value: string; label: string; count?: number }[];
}) {
  return (
    <BaseTabs.List aria-label={label} className="relative flex gap-6 overflow-x-auto">
      {tabs.map(({ value, label: text, count }) => (
        <BaseTabs.Tab
          key={value}
          value={value}
          className={cn("cursor-pointer border-x-0 border-t-0 bg-transparent px-0", TAB_STYLES)}
        >
          {text}
          {count !== undefined && <TabCount count={count} />}
        </BaseTabs.Tab>
      ))}
    </BaseTabs.List>
  );
}

export function PageTabPanel({
  value,
  className,
  children,
}: {
  value: string;
  className?: string;
  children: ReactNode;
}) {
  return (
    <BaseTabs.Panel
      value={value}
      className={cn("focus-visible:outline-2 focus-visible:outline-accent focus-visible:outline-offset-4", className)}
    >
      {children}
    </BaseTabs.Panel>
  );
}
