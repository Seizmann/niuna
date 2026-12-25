import type { Metadata, Viewport } from "next";
import { Fraunces, Geist, Geist_Mono } from "next/font/google";
import type { ReactNode } from "react";

import { OG_IMAGE } from "@/lib/seo";
import { ENTITIES, SITE, SITE_URL } from "@/lib/site";
import "./globals.css";

const geist = Geist({ subsets: ["latin"], variable: "--font-geist" });
const geistMono = Geist_Mono({ subsets: ["latin"], variable: "--font-geist-mono" });
const fraunces = Fraunces({ subsets: ["latin"], weight: ["600"], variable: "--font-fraunces" });

export const viewport: Viewport = {
  themeColor: "#06100c",
  colorScheme: "light dark",
};

export const metadata: Metadata = {
  metadataBase: new URL(SITE_URL),
  title: {
    default: "RexiO Niuna — AI code review for GitHub pull requests",
    template: "%s · RexiO Niuna",
  },
  description: SITE.description,
  applicationName: SITE.name,
  category: "Developer Tools",
  keywords: [
    "AI code review",
    "GitHub pull request review",
    "automated code review",
    "GitHub App",
    "pull request bot",
    "RexiO Niuna",
    "SpritexAI",
  ],
  authors: [{ name: ENTITIES.creator.name, url: ENTITIES.creator.url }],
  creator: ENTITIES.creator.name,
  publisher: ENTITIES.organization.name,
  alternates: { canonical: "/" },
  robots: {
    index: true,
    follow: true,
    googleBot: { index: true, follow: true, "max-image-preview": "large", "max-snippet": -1 },
  },
  openGraph: {
    title: "RexiO Niuna — AI code review for GitHub pull requests",
    description: SITE.description,
    url: `${SITE_URL}/`,
    siteName: SITE.name,
    locale: "en_US",
    images: [OG_IMAGE],
    type: "website",
  },
  twitter: {
    card: "summary_large_image",
    title: "RexiO Niuna — AI code review for GitHub pull requests",
    description: SITE.description,
    images: [OG_IMAGE.url],
  },
  icons: {
    icon: [{ url: "/niuna-avatar.png", sizes: "512x512", type: "image/png" }],
    apple: [{ url: "/niuna-avatar.png", sizes: "512x512", type: "image/png" }],
  },
};

export default function RootLayout({ children }: { children: ReactNode }) {
  return (
    <html lang="en" className={`${geist.variable} ${geistMono.variable} ${fraunces.variable}`}>
      <body>{children}</body>
    </html>
  );
}
