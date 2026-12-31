import {
  createMemoryHistory,
  createRootRoute,
  createRouter,
  type LinkProps,
  RouterProvider,
} from "@tanstack/react-router";
import { type ComponentType, useState } from "react";

/**
 * A link target for a page the console has no route for yet. The router's types know only the
 * routes that exist; stories show links to pages to come.
 */
export function page(path: string) {
  return path as NonNullable<LinkProps["to"]>;
}

/**
 * A decorator for stories with router links: a router that knows only the address the story
 * starts on, so links render and the current page is marked, without the console's routes.
 */
export function withRouter(path: string) {
  // biome-ignore lint/correctness/noComponentHookFactories: a Storybook decorator, made once per story at module load.
  return function RouterDecorator(Story: ComponentType) {
    const [router] = useState(() =>
      createRouter({
        routeTree: createRootRoute({ component: () => <Story /> }),
        history: createMemoryHistory({ initialEntries: [path] }),
      }),
    );
    return <RouterProvider router={router} />;
  };
}
