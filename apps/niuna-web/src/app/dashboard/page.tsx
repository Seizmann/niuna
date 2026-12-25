import type { Metadata } from "next";

import { OverviewClient } from "./overview-client";

export const metadata: Metadata = { title: "Dashboard" };

export default function DashboardOverviewPage() {
  return <OverviewClient />;
}
