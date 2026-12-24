// TODO(step-8b): replace this mock data layer with the authenticated
// backend API (GitHub sign-in + installation data). Shapes mirror the
// planned API responses so pages only change their data source.
export type Plan = "free" | "pro";
export type ReviewLanguage = "en" | "bn";

export interface RepositorySettings {
  fullName: string;
  visibility: "Public" | "Private";
  active: boolean;
  reviewsEnabled: boolean;
  language: ReviewLanguage;
  ignorePaths: string;
  customInstructions: string;
}

export interface RecentReview {
  repo: string;
  detail: string;
  status: string;
  warning: boolean;
  time: string;
}

export const dashboardData = {
  account: { name: "Mohammad Sijan", login: "Seizmann", email: "contact@sijan.pro.bd" },
  installation: { owner: "Seizmann", kind: "Personal", plan: "free" as Plan },
  usage: { used: 32, limit: 50, resets: "24 Jan 2027" },
  repositories: [
    {
      fullName: "Seizmann/niuna",
      visibility: "Public",
      active: true,
      reviewsEnabled: true,
      language: "en",
      ignorePaths: "dist/**\n*.snap\nfixtures/**",
      customInstructions:
        "Focus on security and data-loss risks. We use strict TypeScript; flag any any types.",
    },
    {
      fullName: "Seizmann/vabobd",
      visibility: "Public",
      active: true,
      reviewsEnabled: true,
      language: "bn",
      ignorePaths: "dist/**",
      customInstructions: "",
    },
    {
      fullName: "Seizmann/piprapay-rs",
      visibility: "Public",
      active: false,
      reviewsEnabled: true,
      language: "en",
      ignorePaths: "",
      customInstructions: "",
    },
    {
      fullName: "Seizmann/hello-coder",
      visibility: "Public",
      active: false,
      reviewsEnabled: true,
      language: "en",
      ignorePaths: "",
      customInstructions: "",
    },
  ] satisfies RepositorySettings[],
  recentReviews: [
    { repo: "Seizmann/niuna", detail: "PR #14 · plan limits", status: "COMPLETED", warning: false, time: "2h ago" },
    { repo: "Seizmann/niuna", detail: "PR #13 · command fixture", status: "COMPLETED", warning: false, time: "3h ago" },
    { repo: "Seizmann/vabobd", detail: "PR #33 · notification fix", status: "1 WARNING", warning: true, time: "Yesterday" },
    { repo: "Seizmann/niuna", detail: "PR #12 · comment commands", status: "COMPLETED", warning: false, time: "Yesterday" },
    { repo: "Seizmann/vabobd", detail: "PR #31 · wallet payouts", status: "3 WARNINGS", warning: true, time: "2 days ago" },
    { repo: "Seizmann/niuna", detail: "PR #11 · public footer", status: "COMPLETED", warning: false, time: "2 days ago" },
  ] satisfies RecentReview[],
  invoices: [
    { id: "INV-2027-001", date: "24 Dec 2026 · Pro monthly", amount: "$9.00" },
    { id: "INV-2026-014", date: "24 Nov 2026 · Pro monthly", amount: "$9.00" },
    { id: "INV-2026-009", date: "24 Oct 2026 · Pro monthly", amount: "$9.00" },
  ],
};

export const GITHUB_APP_URL = "https://github.com/apps/rexio-niuna";
