import type { NextConfig } from "next";
import { csp } from "./lib/csp";

const base = { poweredByHeader: false } satisfies NextConfig;

// Files named *.live.* need the API at run time; *.static.* replace them in the
// read-only export.
const live: NextConfig = {
  ...base,
  pageExtensions: ["live.tsx", "live.ts", "tsx", "ts"],
  headers: async () => [
    {
      source: "/:path*",
      headers: [
        { key: "Content-Security-Policy", value: [...csp, "frame-ancestors 'none'"].join("; ") },
        { key: "X-Content-Type-Options", value: "nosniff" },
        { key: "Referrer-Policy", value: "strict-origin-when-cross-origin" },
      ],
    },
  ],
};

const exported: NextConfig = {
  ...base,
  output: "export",
  trailingSlash: true,
  basePath: process.env.NEXT_PUBLIC_BASE_PATH,
  pageExtensions: ["static.tsx", "tsx", "ts"],
};

export default process.env.NEXT_PUBLIC_STATIC === "1" ? exported : live;
