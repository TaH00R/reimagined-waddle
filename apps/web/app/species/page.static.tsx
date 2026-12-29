import type { Metadata } from "next";
import { Suspense } from "react";
import { StaticBrowse } from "@/components/StaticBrowse";

export const metadata: Metadata = { title: "Species" };

export default function Page() {
  return <div className="wide browse"><h1>Species</h1><Suspense><StaticBrowse /></Suspense></div>;
}
