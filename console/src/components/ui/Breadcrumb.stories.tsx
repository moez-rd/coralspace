import preview from "#.storybook/preview";
import { page, withRouter } from "#.storybook/router";
import { Breadcrumb } from "./Breadcrumb";

const PARAMS = { project: "sales-analytics" };

const meta = preview.meta({
  component: Breadcrumb,
  decorators: [withRouter("/p/sales-analytics/ingestions/shop_orders")],
  args: {
    items: [
      { label: "sales-analytics", to: page("/p/$project"), params: PARAMS },
      { label: "Ingestions", to: page("/p/$project/ingestions"), params: PARAMS },
      { label: "shop_orders" },
    ],
  },
});

/** The last item is the current page, not a link. */
export const Page = meta.story();

/** A file's or catalog object's path, in the code font, under its own name. */
export const Path = meta.story({
  args: {
    label: "File path",
    items: [
      { label: "Shared", to: page("/p/$project/workspace"), params: PARAMS },
      { label: "etl", to: page("/p/$project/workspace"), params: PARAMS },
      { label: "daily_orders.sql" },
    ],
  },
});
