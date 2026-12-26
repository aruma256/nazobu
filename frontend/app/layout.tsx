import type { Metadata } from "next";
import { Geist_Mono, Noto_Sans_JP } from "next/font/google";
import "./globals.css";
import { ServiceWorkerRegistrar } from "./_service-worker";
import { THEME_INIT_SCRIPT, THEME_SURFACE_COLORS } from "./_theme";

const notoSansJP = Noto_Sans_JP({
  variable: "--font-noto-sans-jp",
  weight: ["400", "500", "700"],
  preload: false,
});

const geistMono = Geist_Mono({
  variable: "--font-geist-mono",
  subsets: ["latin"],
});

export const metadata: Metadata = {
  title: "謎部",
  appleWebApp: {
    title: "謎部",
    capable: true,
  },
};

export default function RootLayout({
  children,
}: Readonly<{
  children: React.ReactNode;
}>) {
  return (
    <html
      lang="ja"
      className={`${notoSansJP.variable} ${geistMono.variable} h-full antialiased`}
      style={{
        "--theme-surface-light": THEME_SURFACE_COLORS.light,
        "--theme-surface-dark": THEME_SURFACE_COLORS.dark,
      } as React.CSSProperties}
      // data-theme はハイドレーション前に script が付ける
      suppressHydrationWarning
    >
      <head>
        <script dangerouslySetInnerHTML={{ __html: THEME_INIT_SCRIPT }} />
      </head>
      <body className="flex min-h-screen flex-col bg-zinc-50 text-zinc-900">
        {children}
        <ServiceWorkerRegistrar />
      </body>
    </html>
  );
}
