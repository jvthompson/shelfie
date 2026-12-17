import { useMutation } from "@tanstack/react-query";
import { useState } from "react";
import { api, type CollectionType, type LookupResult } from "../api";
import { errMessage, typeIcon } from "../lib";

interface Props {
  type: CollectionType;
  /** Display names of the sources that will be searched, e.g. ["Open Library"]. */
  sources: string[];
  onPick: (r: LookupResult) => void;
  onManual: () => void;
}

/** Search the metadata providers and pick a result to prefill a new item. */
export default function LookupSearch({ type, sources, onPick, onManual }: Props) {
  const [q, setQ] = useState("");
  const search = useMutation({ mutationFn: (text: string) => api.lookup(type, text) });
  const data = search.data;

  return (
    <div className="space-y-4">
      <form
        className="flex gap-2"
        onSubmit={(e) => {
          e.preventDefault();
          if (q.trim().length >= 2) search.mutate(q.trim());
        }}
      >
        <input
          className="field"
          type="search"
          autoFocus
          value={q}
          onChange={(e) => setQ(e.target.value)}
          placeholder={type === "book" ? "Title, author or ISBN…" : type === "game" ? "Game title…" : "Movie or show title…"}
          aria-label="Search for an item"
        />
        <button className="btn-primary" disabled={search.isPending || q.trim().length < 2}>
          {search.isPending ? "Searching…" : "Search"}
        </button>
      </form>
      <p className="text-xs text-slate-500 dark:text-slate-400">Searching {sources.join(" and ")}.</p>

      {search.error && (
        <p role="alert" className="text-sm text-red-600 dark:text-red-400">
          {errMessage(search.error)}
        </p>
      )}
      {data?.errors.map((e) => (
        <p key={e.provider} role="status" className="rounded-lg bg-amber-500/15 px-3 py-2 text-sm text-amber-800 dark:text-amber-200">
          {e.message}
        </p>
      ))}

      {data && data.results.length === 0 && !data.errors.length && (
        <p className="text-sm text-slate-500 dark:text-slate-400">No matches. Try different words, or add it manually.</p>
      )}

      {data && data.results.length > 0 && (
        <ul className="max-h-[45vh] space-y-1 overflow-y-auto pr-1" aria-label="Search results">
          {data.results.map((r) => (
            <li key={`${r.provider}:${r.id}`}>
              <button
                type="button"
                onClick={() => onPick(r)}
                className="flex w-full items-center gap-3 rounded-lg p-2 text-left hover:bg-slate-100 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-accent-500/50 dark:hover:bg-slate-800"
              >
                <Thumb url={r.coverUrl} type={type} />
                <span className="min-w-0 flex-1">
                  <span className="block truncate text-sm font-medium">{r.title}</span>
                  <span className="block truncate text-xs text-slate-500 dark:text-slate-400">
                    {[r.creator, r.year].filter(Boolean).join(" · ") || "—"}
                  </span>
                </span>
                <span className="shrink-0 rounded-full bg-slate-500/15 px-2 py-0.5 text-[10px] font-medium uppercase tracking-wide text-slate-600 dark:text-slate-300">
                  {providerLabel(r.provider)}
                </span>
              </button>
            </li>
          ))}
        </ul>
      )}

      <div className="border-t border-slate-200 pt-3 dark:border-slate-800">
        <button type="button" className="btn-ghost -ml-2" onClick={onManual}>
          Can’t find it? Enter it manually
        </button>
      </div>
    </div>
  );
}

const labels: Record<string, string> = {
  openlibrary: "Open Library",
  googlebooks: "Google",
  tmdb: "TMDB",
  igdb: "IGDB",
};
export const providerLabel = (p: string) => labels[p] ?? p;

export function Thumb({ url, type }: { url?: string | null; type: CollectionType }) {
  return (
    <span className="flex h-14 w-10 shrink-0 items-center justify-center overflow-hidden rounded bg-slate-200 text-lg dark:bg-slate-800">
      {url ? (
        // Thumbnails come straight from the provider's image host; they are only shown in
        // this search list. Chosen covers are downloaded and served from this server.
        <img src={url} alt="" loading="lazy" referrerPolicy="no-referrer" className="h-full w-full object-cover" />
      ) : (
        <span aria-hidden>{typeIcon[type]}</span>
      )}
    </span>
  );
}
