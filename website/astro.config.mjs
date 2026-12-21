import { defineConfig } from "astro/config";
import starlight from "@astrojs/starlight";

export default defineConfig({
  site: "https://nikitaberezhnyj.github.io",
  base: "/orbit",
  integrations: [
    starlight({
      title: "Orbit",
      logo: { src: "./src/assets/logo.svg" },
      favicon: "/favicon.svg",
      social: [
        { icon: "github", label: "GitHub", href: "https://github.com/NikitaBerezhnyj/orbit" },
      ],
      sidebar: [
        { label: "Start", autogenerate: { directory: "start" } },
        { label: "Guides", autogenerate: { directory: "guides" } },
        { label: "Login providers", autogenerate: { directory: "providers" } },
        { label: "Reference", autogenerate: { directory: "reference" } },
      ],
    }),
  ],
});
