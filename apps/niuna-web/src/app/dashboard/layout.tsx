import type { Metadata } from "next";
import type { ReactNode } from "react";

import { DashboardShellLayout } from "@/components/dashboard-shell";
import { NOINDEX_METADATA } from "@/lib/seo";

/** The signed-in dashboard is private: never index it or follow its links. */
export const metadata: Metadata = NOINDEX_METADATA;

export default function DashboardLayout({ children }: { children: ReactNode }) {
  return <DashboardShellLayout>{children}</DashboardShellLayout>;
}
