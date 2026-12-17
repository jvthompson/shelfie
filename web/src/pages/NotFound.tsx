import { Link } from "react-router-dom";

export default function NotFound() {
  return (
    <div className="py-16 text-center">
      <div className="text-5xl" aria-hidden>🔍</div>
      <h1 className="mt-3 text-xl font-semibold">Not found</h1>
      <p className="mt-1 text-slate-500 dark:text-slate-400">
        This page doesn’t exist, or it isn’t shared publicly.
      </p>
      <Link to="/" className="btn-primary mt-5">Go home</Link>
    </div>
  );
}
