import type { Metadata, Viewport } from "next";
import Link from "next/link";
import "@fontsource-variable/newsreader";
import "@fontsource-variable/newsreader/wght-italic.css";
import "@fontsource-variable/figtree";
import "./globals.css";
import { csp } from "@/lib/csp";
import { STATIC } from "@/lib/paths";

export const metadata: Metadata = {
  title: { default: "Reimagined Waddle", template: "%s · Reimagined Waddle" },
  description: "An atlas of aquatic animals, built from open scientific records.",
};
export const viewport: Viewport = { themeColor: "#04121f", colorScheme: "dark" };

export default function Layout({ children }: { children: React.ReactNode }) {
  return (
    <html lang="en">
      {STATIC ? <head><meta httpEquiv="Content-Security-Policy" content={csp.join("; ")} /></head> : null}
      <body>
        <a className="skip" href="#main">Skip to content</a>
        <header className="top">
          <Link href="/" className="brand">Reimagined Waddle</Link>
          <nav aria-label="Main">
            <Link href="/species">Species</Link>
            <Link href="/about">Sources and limits</Link>
          </nav>
        </header>
        <main id="main" tabIndex={-1}>{children}</main>
        <footer className="foot">
          <p>
            Taxonomy from the <a href="https://www.marinespecies.org">World Register of Marine Species</a>. Every photo,
            fact and model names its source. <Link href="/about">How the atlas is made</Link>
          </p>
        </footer>
      </body>
    </html>
  );
}
