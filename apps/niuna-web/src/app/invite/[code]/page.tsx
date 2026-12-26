import type { Metadata } from "next";

import { InviteLanding } from "@/components/invite-landing";

export const metadata: Metadata = {
  title: "You've been invited: 30 days of Pro",
  description:
    "Claim 30 days of RexiO Niuna Pro — AI code review on every pull request.",
  robots: { index: false, follow: false },
};

export default async function InvitePage({
  params,
}: {
  params: Promise<{ code: string }>;
}) {
  const { code } = await params;
  return <InviteLanding kind="invite" code={decodeURIComponent(code)} />;
}
