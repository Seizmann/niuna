import type { Metadata } from "next";
import { Geist, Geist_Mono } from "next/font/google";
import type { ReactNode } from "react";

import { SITE as site } from "@/lib/site";
import "./globals.css";

const geist = Geist({ subsets: ["latin"], variable: "--font-geist" });
const geistMono = Geist_Mono({ subsets: ["latin"], variable: "--font-geist-mono" });

export const metadata: Metadata = {
  metadataBase: new URL("https://niuna.rexio.pro"),
  title: { default: "RexiO Niuna — AI code review for GitHub pull requests", template: "%s · RexiO Niuna" },
  description: site.description,
  openGraph: {
    title: "RexiO Niuna — AI code review for GitHub pull requests",
    description: site.description,
    url: "https://niuna.rexio.pro",
    siteName: site.name,
    images: [{ url: "/niuna-avatar.png", width: 512, height: 512 }],
    type: "website",
  },
  twitter: { card: "summary", title: site.name, description: site.description },
  icons: { icon: "/niuna-avatar.png" },
};

export default function RootLayout({ children }: { children: ReactNode }) {
  return (
    <html lang="en" className={`${geist.variable} ${geistMono.variable}`}>
      <body>{children}</body>
    </html>
  );
}
