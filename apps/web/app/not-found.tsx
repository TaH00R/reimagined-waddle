import Link from "next/link";

export default function NotFound() {
  return <div className="wide"><h1>Not in the atlas</h1><p>There is no page here. <Link href="/species">Browse species</Link></p></div>;
}
