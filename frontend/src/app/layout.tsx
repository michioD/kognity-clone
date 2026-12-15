import type { Metadata } from "next";
import localFont from "next/font/local";
import "./globals.css";

const geist = localFont({
  src: "../../node_modules/next/dist/next-devtools/server/font/geist-latin.woff2",
  weight: "100 900",
  display: "swap",
});
import { AppProvider } from "@/lib/AppContext";
import { AppHeader } from "@/components/AppHeader";

export const metadata: Metadata = {
  title: "Cognity — Study workspace",
  description: "A quieter space to practice, build confidence, and keep learning.",
};

const THEME_INIT_SCRIPT = `
(function() {
  try {
    var t = localStorage.getItem('cognity-theme');
    var d = t === 'dark' || (!t && window.matchMedia('(prefers-color-scheme: dark)').matches);
    if (d) document.documentElement.classList.add('dark');
  } catch (e) {}
})();
`;

export default function RootLayout({ children }: { children: React.ReactNode }) {
  return (
    <html lang="en" suppressHydrationWarning>
      <head>
        <script dangerouslySetInnerHTML={{ __html: THEME_INIT_SCRIPT }} />
      </head>
      <body className={geist.className}>
        <AppProvider>
          <a className="skip" href="#content">Skip to content</a>
          <AppHeader />
          <main id="content" className="frame workspace">{children}</main>
        </AppProvider>
      </body>
    </html>
  );
}
