import { useMutation, useQuery } from "@tanstack/react-query";
import { useEffect, useRef, useState } from "react";
import { api, type CollectionType, type LookupResult } from "../api";
import { describeMetadata } from "../itemInfo";
import { errMessage, typeIcon } from "../lib";

interface Props {
  type: CollectionType;
  /** Display names of the sources that will be searched, e.g. ["Open Library"]. */
  sources: string[];
  /** The user chose a result. The creator is filled in from the details when they have loaded. */
  onPick: (r: LookupResult) => void;
  onManual: () => void;
}

/**
 * Search the metadata providers. Results are a scrollable grid of covers with just the title
 * underneath; selecting one opens a sidebar with its details and an "Add this one" button.
 */
export default function LookupSearch({ type, sources, onPick, onManual }: Props) {
  const [q, setQ] = useState("");
  const [selected, setSelected] = useState<LookupResult | null>(null);
  const search = useMutation({ mutationFn: (text: string) => api.lookup(type, text) });
  const data = search.data;
  const sidebar = useRef<HTMLElement>(null);

  const details = useQuery({
    queryKey: ["lookupDetails", selected?.provider, selected?.id],
    queryFn: () => api.lookupDetails(selected!.provider, selected!.id),
    enabled: selected !== null,
    staleTime: 10 * 60_000, // provider data changes rarely; avoids refetching when flipping between results
    retry: false,
  });

  // On a phone the sidebar sits below the grid; bring it into view when something is chosen.
  useEffect(() => {
    if (selected && window.matchMedia?.("(max-width: 767px)").matches) {
      sidebar.current?.scrollIntoView?.({ block: "nearest", behavior: "smooth" });
    }
  }, [selected]);

  const info = describeMetadata(details.data?.metadata);
  const creator = details.data?.creator || selected?.creator || "";
  const description = info.description || selected?.summary || "";

  return (
    <div className="space-y-4">
      <form
        className="flex gap-2"
        onSubmit={(e) => {
          e.preventDefault();
          if (q.trim().length >= 2) {
            setSelected(null); // the old selection belongs to the old results
            search.mutate(q.trim());
          }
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
        <div className="flex flex-col gap-4 md:flex-row">
          <ul
            role="list"
            aria-label="Search results"
            className="grid max-h-[42vh] min-w-0 flex-1 grid-cols-[repeat(auto-fill,minmax(8.5rem,1fr))] content-start gap-x-3 gap-y-4 overflow-y-auto p-1 md:max-h-[55vh]"
          >
            {data.results.map((r) => (
              <li key={`${r.provider}:${r.id}`}>
                <ResultTile
                  result={r}
                  type={type}
                  selected={selected?.provider === r.provider && selected?.id === r.id}
                  onSelect={() => setSelected(r)}
                />
              </li>
            ))}
          </ul>

          {selected && (
            <aside
              ref={sidebar}
              aria-label="Details"
              className="space-y-3 rounded-xl border border-slate-200 p-4 md:max-h-[55vh] md:w-72 md:shrink-0 md:overflow-y-auto dark:border-slate-800"
            >
              {/* Phone: big centered cover. Desktop: compact, with the title beside it, to leave room for the details. */}
              <div className="flex gap-3 max-md:flex-col max-md:items-center md:items-start">
                <div className="w-32 shrink-0 md:w-20">
                  <Cover url={selected.coverUrl} type={type} alt={`Cover of ${selected.title}`} />
                </div>
                <div className="min-w-0 space-y-1 max-md:text-center">
                  <h3 className="text-base font-semibold leading-snug">{selected.title}</h3>
                  <p className="text-sm text-slate-500 dark:text-slate-400">
                    {[selected.year, creator].filter(Boolean).join(" · ") || " "}
                  </p>
                  <p className="text-xs text-slate-500 dark:text-slate-400">Source: {providerLabel(selected.provider)}</p>
                </div>
              </div>

              {info.facts.length > 0 && <p className="text-sm max-md:text-center">{info.facts.join(" · ")}</p>}
              {info.tags.length > 0 && (
                <ul className="flex flex-wrap gap-1.5 max-md:justify-center" aria-label="Genres and tags">
                  {info.tags.slice(0, 10).map((t) => (
                    <li key={t} className="rounded-full bg-slate-500/15 px-2 py-0.5 text-xs">
                      {t}
                    </li>
                  ))}
                </ul>
              )}
              {details.isPending && (
                <p role="status" className="text-xs text-slate-500 max-md:text-center dark:text-slate-400">
                  Loading details…
                </p>
              )}
              {details.isError && (
                <p className="text-xs text-slate-500 max-md:text-center dark:text-slate-400">Couldn’t load more details.</p>
              )}
              {description && (
                <p className="text-sm leading-relaxed text-slate-700 max-md:line-clamp-8 dark:text-slate-300">{description}</p>
              )}

              {/* Pinned to the bottom of the sidebar so the main action never scrolls out of reach. */}
              <div className="sticky -bottom-4 -mx-4 -mb-4 space-y-1 rounded-b-xl border-t border-slate-200 bg-white px-4 pb-4 pt-3 dark:border-slate-800 dark:bg-slate-900">
                <button
                  type="button"
                  className="btn-primary w-full"
                  onClick={() => onPick({ ...selected, creator, year: selected.year ?? details.data?.year ?? null })}
                >
                  Add this one
                </button>
                <p className="text-center text-xs text-slate-500 dark:text-slate-400">Or choose a different one from the list.</p>
              </div>
            </aside>
          )}
        </div>
      )}

      <div className="border-t border-slate-200 pt-3 dark:border-slate-800">
        <button type="button" className="btn-ghost -ml-2" onClick={onManual}>
          Can’t find it? Enter it manually
        </button>
      </div>
    </div>
  );
}

function ResultTile({
  result,
  type,
  selected,
  onSelect,
}: {
  result: LookupResult;
  type: CollectionType;
  selected: boolean;
  onSelect: () => void;
}) {
  return (
    <button
      type="button"
      onClick={onSelect}
      aria-pressed={selected}
      // The grid shows only titles; the year is still available to screen readers and on hover.
      aria-label={result.year ? `${result.title} (${result.year})` : result.title}
      title={result.year ? `${result.title} (${result.year})` : result.title}
      className="group block w-full text-left focus-visible:outline-none"
    >
      <span
        className={`block overflow-hidden rounded-lg ring-offset-2 ring-offset-white transition group-hover:ring-2 group-hover:ring-slate-400 group-focus-visible:ring-2 group-focus-visible:ring-accent-500 dark:ring-offset-slate-900 ${
          selected ? "ring-2 ring-accent-500 group-hover:ring-accent-500" : ""
        }`}
      >
        <Cover url={result.coverUrl} type={type} />
      </span>
      <span className="mt-1.5 line-clamp-2 block text-xs font-medium leading-snug">{result.title}</span>
    </button>
  );
}

/** A 2:3 cover. Falls back to the collection icon if there is no image or it fails to load. */
function Cover({ url, type, alt = "" }: { url?: string | null; type: CollectionType; alt?: string }) {
  const [failed, setFailed] = useState(false);
  return (
    <span className="flex aspect-[2/3] w-full items-center justify-center overflow-hidden rounded-lg bg-gradient-to-br from-slate-200 to-slate-300 text-3xl dark:from-slate-800 dark:to-slate-900">
      {url && !failed ? (
        // Thumbnails come straight from the provider's image host and are only used here.
        // Covers you save are downloaded by the server and served from your own volume.
        <img
          src={url}
          alt={alt}
          loading="lazy"
          referrerPolicy="no-referrer"
          onError={() => setFailed(true)}
          className="h-full w-full object-cover"
        />
      ) : (
        <span aria-hidden>{typeIcon[type]}</span>
      )}
    </span>
  );
}

const labels: Record<string, string> = {
  openlibrary: "Open Library",
  googlebooks: "Google Books",
  tmdb: "TMDB",
  igdb: "IGDB",
};
export const providerLabel = (p: string) => labels[p] ?? p;
