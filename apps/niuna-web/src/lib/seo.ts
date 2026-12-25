import type { Metadata } from "next";

import {
  ENTITIES,
  FAQ_ITEMS,
  GITHUB_APP_URL,
  GITHUB_REPO_URL,
  LICENSE_URL,
  SITE,
  SITE_URL,
  SUPPORT_EMAIL,
} from "./site";

/**
 * SEO/AEO helpers: per-page metadata and the Schema.org JSON-LD entity
 * graph. The graph states only real relationships — SpritexAI is the
 * parent organization, RexiO is the parent product ecosystem, RexiO
 * Niuna is the product under them, and Mohammad Sijan is the creator
 * and founder. No ratings or reviews are claimed anywhere.
 */

export const OG_IMAGE = {
  url: "/opengraph-image",
  width: 1200,
  height: 630,
  alt: "RexiO Niuna — AI code review for GitHub pull requests",
} as const;

const KEYWORDS = [
  "AI code review",
  "GitHub pull request review",
  "automated code review",
  "GitHub App",
  "pull request bot",
  "RexiO Niuna",
  "SpritexAI",
];

/**
 * Metadata for an indexable public page: canonical URL, OpenGraph and
 * Twitter cards. The root layout supplies the title template, so pass
 * the bare page title here.
 */
export function pageMetadata({
  title,
  description,
  path,
  absoluteTitle = false,
}: {
  title: string;
  description: string;
  path: string;
  /** The root page shares the layout segment, so the title template
   * does not apply to it; pass the full title with this flag there. */
  absoluteTitle?: boolean;
}): Metadata {
  const url = `${SITE_URL}${path}`;
  return {
    title: absoluteTitle ? { absolute: title } : title,
    description,
    keywords: KEYWORDS,
    alternates: { canonical: path },
    openGraph: {
      title: absoluteTitle ? title : `${title} · ${SITE.name}`,
      description,
      url,
      siteName: SITE.name,
      locale: "en_US",
      type: "website",
      images: [OG_IMAGE],
    },
    twitter: {
      card: "summary_large_image",
      title: absoluteTitle ? title : `${title} · ${SITE.name}`,
      description,
      images: [OG_IMAGE.url],
    },
    robots: { index: true, follow: true },
  };
}

/** Metadata for private surfaces (dashboard, auth): never indexed. */
export const NOINDEX_METADATA: Metadata = {
  robots: { index: false, follow: false, nocache: true },
  // Do not inherit the public canonical on private pages.
  alternates: { canonical: null },
};

/** Public, indexable routes — the single source for the sitemap. */
export const PUBLIC_ROUTES = [
  { path: "/", changeFrequency: "weekly", priority: 1 },
  { path: "/docs", changeFrequency: "weekly", priority: 0.9 },
  { path: "/privacy", changeFrequency: "monthly", priority: 0.4 },
  { path: "/terms", changeFrequency: "monthly", priority: 0.4 },
  { path: "/refund", changeFrequency: "monthly", priority: 0.4 },
] as const;

const IDS = {
  organization: `${SITE_URL}/#spritexai`,
  ecosystem: `${SITE_URL}/#rexio`,
  creator: `${ENTITIES.creator.url}/#person`,
  website: `${SITE_URL}/#website`,
  product: `${SITE_URL}/#niuna`,
} as const;

type JsonLd = Record<string, unknown>;

/** FAQPage node mirroring the visible FAQ verbatim (see FAQ_ITEMS). */
export function faqJsonLd(path: string): JsonLd {
  return {
    "@type": "FAQPage",
    "@id": `${SITE_URL}${path}#faq`,
    mainEntity: FAQ_ITEMS.map(({ q, a }) => ({
      "@type": "Question",
      name: q,
      acceptedAnswer: { "@type": "Answer", text: a },
    })),
  };
}

/** BreadcrumbList for a docs/legal page: Home → page. */
export function breadcrumbJsonLd(name: string, path: string): JsonLd {
  return {
    "@type": "BreadcrumbList",
    "@id": `${SITE_URL}${path}#breadcrumb`,
    itemListElement: [
      { "@type": "ListItem", position: 1, name: "Home", item: `${SITE_URL}/` },
      { "@type": "ListItem", position: 2, name, item: `${SITE_URL}${path}` },
    ],
  };
}

/**
 * The full entity graph for the landing page: parent organization,
 * parent ecosystem brand, creator/founder, website, the product with
 * its real plans, and the FAQ.
 */
export function homeJsonLd(): JsonLd {
  return {
    "@context": "https://schema.org",
    "@graph": [
      {
        "@type": "Organization",
        "@id": IDS.organization,
        name: ENTITIES.organization.name,
        url: ENTITIES.organization.url,
        sameAs: [...ENTITIES.organization.sameAs],
        email: SUPPORT_EMAIL,
        founder: { "@id": IDS.creator },
        brand: { "@id": IDS.ecosystem },
      },
      {
        "@type": "Brand",
        "@id": IDS.ecosystem,
        name: ENTITIES.ecosystem.name,
        description:
          "RexiO is the product ecosystem by SpritexAI. RexiO Niuna is its AI code-review product for GitHub pull requests.",
      },
      {
        "@type": "Person",
        "@id": IDS.creator,
        name: ENTITIES.creator.name,
        url: ENTITIES.creator.url,
        sameAs: [...ENTITIES.creator.sameAs],
        jobTitle: "Founder, SpritexAI",
        worksFor: { "@id": IDS.organization },
      },
      {
        "@type": "WebSite",
        "@id": IDS.website,
        url: `${SITE_URL}/`,
        name: SITE.name,
        description: SITE.description,
        inLanguage: "en",
        publisher: { "@id": IDS.organization },
        author: { "@id": IDS.creator },
        about: { "@id": IDS.product },
      },
      {
        "@type": "SoftwareApplication",
        "@id": IDS.product,
        name: SITE.name,
        url: `${SITE_URL}/`,
        description: SITE.description,
        applicationCategory: "DeveloperApplication",
        applicationSubCategory: "AI code review for GitHub pull requests",
        operatingSystem: "GitHub",
        inLanguage: ["en", "bn"],
        image: `${SITE_URL}${OG_IMAGE.url}`,
        installUrl: GITHUB_APP_URL,
        downloadUrl: GITHUB_APP_URL,
        codeRepository: GITHUB_REPO_URL,
        license: LICENSE_URL,
        softwareHelp: `${SITE_URL}/docs`,
        brand: { "@id": IDS.ecosystem },
        publisher: { "@id": IDS.organization },
        provider: { "@id": IDS.organization },
        creator: { "@id": IDS.creator },
        author: { "@id": IDS.creator },
        featureList: [
          "Automatic review on every pull request",
          "Summary plus up to 10 inline comments ranked by severity",
          "Smart incremental re-review on new commits",
          "review, summary, explain, and fix commands",
          "English and Bangla review comments",
          "Comment-only by default; opt-in auto-fix on every plan, opt-in auto-approve and auto-merge on Pro",
          "Never requests changes; branch protection is never bypassed",
          "Source code and diffs are never stored",
          "Open source under AGPL-3.0",
        ],
        offers: [
          {
            "@type": "Offer",
            name: "Free",
            price: "0",
            priceCurrency: "USD",
            description:
              "2 repositories, 50 reviews per month, opt-in auto-fix.",
            url: GITHUB_APP_URL,
          },
          {
            "@type": "Offer",
            name: "Pro",
            price: "9",
            priceCurrency: "USD",
            description:
              "Unlimited repositories, 500 reviews per month, opt-in auto-approve and auto-merge, billed monthly per installation.",
            url: `${SITE_URL}/#pricing`,
            priceSpecification: {
              "@type": "UnitPriceSpecification",
              price: "9",
              priceCurrency: "USD",
              billingDuration: "P1M",
            },
          },
        ],
      },
      faqJsonLd("/"),
    ],
  };
}

/** Graph for the docs page: FAQ (visible there too) plus breadcrumbs. */
export function docsJsonLd(): JsonLd {
  return {
    "@context": "https://schema.org",
    "@graph": [faqJsonLd("/docs"), breadcrumbJsonLd("Docs", "/docs")],
  };
}

/** Graph for a legal page: breadcrumbs only. */
export function legalJsonLd(name: string, path: string): JsonLd {
  return { "@context": "https://schema.org", "@graph": [breadcrumbJsonLd(name, path)] };
}
