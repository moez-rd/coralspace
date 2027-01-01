import { useState } from "react";
import preview from "#.storybook/preview";
import { PageTabList, PageTabPanel, PageTabs } from "./PageTabs";

const meta = preview.meta({ component: PageTabs });

export const Run = meta.story({
  render: function Run() {
    const [tab, setTab] = useState("events");
    return (
      <PageTabs value={tab} onChange={setTab} className="flex flex-col gap-4">
        <PageTabList
          label="Run"
          tabs={[
            { value: "events", label: "Events", count: 12 },
            { value: "log", label: "Log" },
          ]}
        />
        <PageTabPanel value="events">The events.</PageTabPanel>
        <PageTabPanel value="log">The log.</PageTabPanel>
      </PageTabs>
    );
  },
});
