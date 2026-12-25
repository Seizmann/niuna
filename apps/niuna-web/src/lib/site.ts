/** Central site chrome data: nav links, legal links, support contact. */

export const SUPPORT_EMAIL = "support@rexio.pro";

/** Operator (company) shown in footer and legal pages. */
export const OPERATOR = "SpritexAI";

export const PRODUCT_VISION =
  "An autonomous GitHub agent that understands your codebase, reviews your changes, verifies your fixes, and takes action within the boundaries you define.";

export const GITHUB_APP_URL = "https://github.com/apps/rexio-niuna";

/** Product identity used in root metadata and legal page copy. */
export const SITE = {
  name: "RexiO Niuna",
  description:
    "A second reviewer on every pull request. Niuna posts a summary with inline findings ranked by severity, in English or Bangla. It only comments — it never approves, requests changes, or pushes code.",
  status: "in beta",
} as const;

export const NAV_LINKS = [
  { href: "/docs", label: "Docs" },
  { href: "/#product", label: "Features" },
  { href: "/#pricing", label: "Pricing" },
  { href: "/dashboard", label: "Dashboard" },
] as const;

export const LEGAL_LINKS = [
  { href: "/privacy", label: "Privacy Policy" },
  { href: "/terms", label: "Terms of Service" },
  { href: "/refund", label: "Refund Policy" },
] as const;
