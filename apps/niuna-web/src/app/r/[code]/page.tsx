import type { Metadata } from "next";

import { InviteLanding } from "@/components/invite-landing";

export const metadata: Metadata = {
  title: "You were referred to RexiO Niuna",
  description:
    "Sign in with GitHub and get an AI second reviewer on every pull request.",
  robots: { index: false, follow: false },
};

export default async function ReferralPage({
  params,
}: {
  params: Promise<{ code: string }>;
}) {
  const { code } = await params;
  return <InviteLanding kind="referral" code={decodeURIComponent(code)} />;
}
