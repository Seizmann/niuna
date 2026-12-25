import { describe, expect, it } from "vitest";

import manifest from "@/app/manifest";
import robots from "@/app/robots";
import sitemap from "@/app/sitemap";
import { GET as llmsTxt } from "@/app/llms.txt/route";

import {
  breadcrumbJsonLd,
  docsJsonLd,
  faqJsonLd,
  homeJsonLd,
  NOINDEX_METADATA,
  pageMetadata,
  PUBLIC_ROUTES,
} from "./seo";
import { FAQ_ITEMS } from "./site";

type Node = Record<string, unknown> & { "@type": string };

function graph(data: Record<string, unknown>): Node[] {
  // Round-trip through JSON: the graph must serialize and parse cleanly.
  const parsed = JSON.parse(JSON.stringify(data)) as { "@graph": Node[] };
  return parsed["@graph"];
}

describe("pageMetadata", () => {
  it("sets canonical, OpenGraph, and Twitter cards for a public page", () => {
    const meta = pageMetadata({ title: "Docs", description: "d", path: "/docs" });
    expect(meta.alternates?.canonical).toBe("/docs");
    expect(meta.openGraph).toMatchObject({
      title: "Docs · RexiO Niuna",
      url: "https://niuna.rexio.pro/docs",
    });
    expect(meta.twitter).toMatchObject({ card: "summary_large_image" });
    expect(meta.robots).toMatchObject({ index: true, follow: true });
  });

  it("keeps private surfaces out of the index", () => {
    expect(NOINDEX_METADATA.robots).toMatchObject({ index: false, follow: false });
  });
});

describe("sitemap, robots, manifest", () => {
  it("lists exactly the public routes with absolute canonical URLs", () => {
    const urls = sitemap().map((entry) => entry.url);
    expect(urls).toEqual([
      "https://niuna.rexio.pro/",
      "https://niuna.rexio.pro/docs",
      "https://niuna.rexio.pro/privacy",
      "https://niuna.rexio.pro/terms",
      "https://niuna.rexio.pro/refund",
    ]);
    expect(PUBLIC_ROUTES.map((r) => r.path)).not.toContain("/dashboard");
  });

  it("points crawlers at the sitemap and disallows private surfaces", () => {
    const result = robots();
    expect(result.sitemap).toBe("https://niuna.rexio.pro/sitemap.xml");
    const rules = Array.isArray(result.rules) ? result.rules[0] : result.rules;
    expect(rules.disallow).toContain("/api/");
    // Dashboard stays crawlable so its noindex directive is readable.
    expect(rules.disallow).not.toContain("/dashboard");
  });

  it("describes the app with the real logo", () => {
    const result = manifest();
    expect(result.name).toContain("RexiO Niuna");
    expect(result.icons?.[0]).toMatchObject({ src: "/niuna-avatar.png", sizes: "512x512" });
  });
});

describe("home JSON-LD entity graph", () => {
  const nodes = graph(homeJsonLd());
  const byType = (type: string) => nodes.find((n) => n["@type"] === type);

  it("links SpritexAI, RexiO, Niuna, and the founder honestly", () => {
    const org = byType("Organization");
    expect(org).toMatchObject({
      name: "SpritexAI",
      sameAs: ["https://github.com/SpritexAI", "https://github.com/Seizmann/niuna"],
      founder: { "@id": "https://sijan.pro.bd/#person" },
      brand: { "@id": "https://niuna.rexio.pro/#rexio" },
    });

    const brand = byType("Brand");
    expect(brand).toMatchObject({ name: "RexiO" });

    const person = byType("Person");
    expect(person).toMatchObject({
      name: "Mohammad Sijan",
      url: "https://sijan.pro.bd",
      sameAs: ["https://github.com/Seizmann", "https://x.com/fakesijan"],
    });

    const product = byType("SoftwareApplication");
    expect(product).toMatchObject({
      name: "RexiO Niuna",
      applicationCategory: "DeveloperApplication",
      operatingSystem: "GitHub",
      brand: { "@id": "https://niuna.rexio.pro/#rexio" },
      publisher: { "@id": "https://niuna.rexio.pro/#spritexai" },
      creator: { "@id": "https://sijan.pro.bd/#person" },
      installUrl: "https://github.com/apps/rexio-niuna",
      downloadUrl: "https://github.com/apps/rexio-niuna",
      codeRepository: "https://github.com/Seizmann/niuna",
      license: "https://www.gnu.org/licenses/agpl-3.0.html",
    });

    expect(byType("WebSite")).toMatchObject({ url: "https://niuna.rexio.pro/" });
  });

  it("states the real Free and Pro offers and no invented ratings", () => {
    const product = byType("SoftwareApplication") as Node & {
      offers: Array<Record<string, unknown>>;
    };
    expect(product.offers).toHaveLength(2);
    expect(product.offers[0]).toMatchObject({ name: "Free", price: "0", priceCurrency: "USD" });
    expect(product.offers[1]).toMatchObject({ name: "Pro", price: "9", priceCurrency: "USD" });

    const serialized = JSON.stringify(nodes);
    expect(serialized).not.toContain("aggregateRating");
    expect(serialized).not.toContain('"Review"');
    expect(serialized).not.toContain("ratingValue");
  });
});

describe("FAQ and breadcrumb structured data", () => {
  it("mirrors the visible FAQ verbatim", () => {
    const faq = faqJsonLd("/") as Node & {
      mainEntity: Array<{ name: string; acceptedAnswer: { text: string } }>;
    };
    expect(faq.mainEntity.map((q) => q.name)).toEqual(FAQ_ITEMS.map((f) => f.q));
    expect(faq.mainEntity.map((q) => q.acceptedAnswer.text)).toEqual(FAQ_ITEMS.map((f) => f.a));
  });

  it("puts FAQ and breadcrumbs on the docs graph", () => {
    const types = graph(docsJsonLd()).map((n) => n["@type"]);
    expect(types).toEqual(["FAQPage", "BreadcrumbList"]);
  });

  it("builds Home → page breadcrumbs with absolute URLs", () => {
    const crumbs = breadcrumbJsonLd("Privacy Policy", "/privacy") as Node & {
      itemListElement: Array<Record<string, unknown>>;
    };
    expect(crumbs.itemListElement).toEqual([
      { "@type": "ListItem", position: 1, name: "Home", item: "https://niuna.rexio.pro/" },
      {
        "@type": "ListItem",
        position: 2,
        name: "Privacy Policy",
        item: "https://niuna.rexio.pro/privacy",
      },
    ]);
  });
});

describe("llms.txt", () => {
  it("summarizes the product, plans, docs, and support contact", async () => {
    const response = llmsTxt();
    expect(response.headers.get("Content-Type")).toContain("text/plain");
    const body = await response.text();
    expect(body).toContain("# RexiO Niuna");
    expect(body).toContain("SpritexAI");
    expect(body).toContain("https://sijan.pro.bd");
    expect(body).toContain("Free: $0");
    expect(body).toContain("Pro: $9 per month");
    expect(body).toContain("https://niuna.rexio.pro/docs");
    expect(body).toContain("support@rexio.pro");
    expect(body).toContain("open source under the AGPL-3.0");
    expect(body).toContain("https://github.com/Seizmann/niuna");
    expect(body).toContain("https://github.com/apps/rexio-niuna");
    for (const { q } of FAQ_ITEMS) expect(body).toContain(q);
  });
});
