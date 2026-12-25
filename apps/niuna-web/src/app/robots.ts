import type { MetadataRoute } from "next";

import { SITE_URL } from "@/lib/site";

export default function robots(): MetadataRoute.Robots {
  return {
    rules: {
      userAgent: "*",
      allow: "/",
      // API routes only. The dashboard is deliberately crawlable so
      // crawlers can read its noindex metadata; disallowing it here
      // would hide that directive and could leave bare dashboard URLs
      // in search results.
      disallow: ["/api/"],
    },
    sitemap: `${SITE_URL}/sitemap.xml`,
    host: SITE_URL,
  };
}
