import { useState } from "react";
import { Icon } from "#/components/Icon";
import preview from "#.storybook/preview";
import { type RadioCard, RadioCards } from "./RadioCards";

function Cards(props: { label: string; options: RadioCard<string>[]; columns?: 2 | 3 }) {
  const [value, setValue] = useState(props.options[0]!.value);
  return <RadioCards {...props} value={value} onValueChange={setValue} />;
}

const meta = preview.meta({
  render: () => (
    <Cards
      label="Reads from"
      options={[
        { value: "connection", title: "A connection", hint: "Tables of a database or a REST API." },
        { value: "volume", title: "Files of a volume", hint: "CSV, JSON or Parquet files." },
        { value: "python", title: "Python code", hint: "A function that yields the rows." },
      ]}
    />
  ),
});

export const WithHints = meta.story();

export const TwoColumns = meta.story({
  render: () => (
    <Cards
      label="Code from"
      columns={2}
      options={[
        { value: "workspace", title: "Workspace", hint: "Runs take the version published last." },
        { value: "git", title: "Git", hint: "Each run takes the latest commit." },
      ]}
    />
  ),
});

export const WithIcons = meta.story({
  render: () => (
    <Cards
      label="Type"
      options={[
        { value: "postgres", title: "PostgreSQL", icon: <Icon name="database" /> },
        { value: "mysql", title: "MySQL / MariaDB", icon: <Icon name="database" /> },
        { value: "s3", title: "S3-compatible storage", icon: <Icon name="volume" /> },
        { value: "rest_api", title: "REST API", icon: <Icon name="globe" /> },
        { value: "custom", title: "Custom", icon: <Icon name="code" /> },
      ]}
    />
  ),
});
