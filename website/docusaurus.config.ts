import type { Options as DocsOptions } from "@docusaurus/plugin-content-docs";
import type * as Preset from "@docusaurus/preset-classic";
import type { Config } from "@docusaurus/types";
import type * as OpenApiPlugin from "docusaurus-plugin-openapi-docs";
import { themes as prism } from "prism-react-renderer";

// The sidebar "docs" leaves out docs/integrations/, which has its own navbar entry and sidebar. One docs plugin holds
// both: Docusaurus breaks on plugins whose folders nest.
type Generator = NonNullable<DocsOptions["sidebarItemsGenerator"]>;
type Item = Awaited<ReturnType<Generator>>[number];

function docIds(item: Item): string[] {
  if (item.type === "doc") return [item.id];
  if (item.type !== "category") return [];
  const link = item.link?.type === "doc" ? [item.link.id] : [];
  return [...link, ...item.items.flatMap(docIds)];
}

const sidebarItemsGenerator: Generator = async ({ defaultSidebarItemsGenerator, ...args }) => {
  const items = await defaultSidebarItemsGenerator(args);
  if (args.item.dirName !== ".") return items;
  return items.filter((item) => !docIds(item).some((id) => id.startsWith("integrations/")));
};

const config: Config = {
  title: "Coralspace",
  tagline: "A self-hosted data lakehouse platform.",
  favicon: "img/favicon.ico",
  url: "https://coralspace.example",
  baseUrl: "/",
  onBrokenLinks: "throw",
  markdown: { format: "detect", hooks: { onBrokenMarkdownLinks: "throw" } },
  // All v4 flags but CSS cascade layers: their emulation raises Infima's selectors above src/css/custom.css.
  future: {
    v4: {
      removeLegacyPostBuildHeadAttribute: true,
      useCssCascadeLayers: false,
      siteStorageNamespacing: true,
      fasterByDefault: true,
      mdx1CompatDisabledByDefault: true,
    },
  },

  presets: [
    [
      "classic",
      {
        // The content is hand-written Markdown in the repository's docs/ folder.
        docs: { path: "../docs", routeBasePath: "docs", sidebarPath: "./sidebars.ts", sidebarItemsGenerator },
        blog: false,
        theme: { customCss: "./src/css/custom.css" },
      } satisfies Preset.Options,
    ],
  ],

  plugins: [
    // Generated API pages, kept out of docs/: `bun run api` writes them to api/.
    [
      "@docusaurus/plugin-content-docs",
      {
        id: "api",
        path: "api",
        routeBasePath: "api",
        sidebarPath: "./sidebars-api.ts",
        docItemComponent: "@theme/ApiItem",
      },
    ],
    [
      "docusaurus-plugin-openapi-docs",
      {
        id: "openapi",
        docsPluginId: "api",
        config: {
          coralspace: {
            specPath: "openapi.json",
            outputDir: "api",
            sidebarOptions: { groupPathsBy: "tag" },
          } satisfies OpenApiPlugin.Options,
        },
      },
    ],
  ],

  themes: ["docusaurus-theme-openapi-docs"],

  themeConfig: {
    api: { layout: "modern", sidebarMethodBadges: true },
    navbar: {
      title: "Coralspace",
      logo: { alt: "Coralspace logo", src: "img/icon.svg" },
      items: [
        { type: "docSidebar", sidebarId: "docs", label: "Docs", position: "left" },
        { type: "docSidebar", sidebarId: "integrations", label: "Integrations", position: "left" },
        { type: "docSidebar", sidebarId: "api", docsPluginId: "api", label: "REST API", position: "left" },
        { to: "/changelog", label: "Changelog", position: "left" },
        { href: "https://github.com/moez-rd/coralspace", label: "GitHub", position: "right" },
      ],
    },
    prism: { theme: prism.github, darkTheme: prism.dracula },
  } satisfies Preset.ThemeConfig,
};

export default config;
