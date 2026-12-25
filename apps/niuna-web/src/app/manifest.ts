import type { MetadataRoute } from "next";

import { SITE } from "@/lib/site";

export default function manifest(): MetadataRoute.Manifest {
  return {
    name: `${SITE.name} — AI code review for GitHub pull requests`,
    short_name: "Niuna",
    description: SITE.description,
    start_url: "/",
    scope: "/",
    display: "standalone",
    background_color: "#06100c",
    theme_color: "#06100c",
    lang: "en",
    icons: [
      { src: "/niuna-avatar.png", sizes: "512x512", type: "image/png", purpose: "any" },
    ],
  };
}
