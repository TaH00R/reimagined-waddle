"use client";

export default function ErrorPage({ reset }: { error: Error; reset: () => void }) {
  return (
    <div className="wide" role="alert">
      <h1>The atlas is not responding</h1>
      <p>The species database could not be reached.</p>
      <button onClick={reset}>Try again</button>
    </div>
  );
}
