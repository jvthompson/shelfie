// Turns the loosely-typed `metadata` blob from a metadata provider into text for display.
// Shared by the add-item dialog sidebar and the public item page.

export interface ItemInfo {
  description: string;
  /** Genres, platforms, subjects... as short labels. */
  tags: string[];
  /** One-line facts such as "1h 57m" or "412 pages". */
  facts: string[];
}

const str = (v: unknown): string => (typeof v === "string" ? v.trim() : "");
const strs = (v: unknown): string[] =>
  Array.isArray(v) ? v.filter((x): x is string => typeof x === "string" && x.trim() !== "") : [];
const pos = (v: unknown): number | null => (typeof v === "number" && Number.isFinite(v) && v > 0 ? v : null);

export function formatRuntime(minutes: number): string {
  if (minutes < 60) return `${minutes} min`;
  const h = Math.floor(minutes / 60);
  const m = minutes % 60;
  return m === 0 ? `${h}h` : `${h}h ${m}m`;
}

export function describeMetadata(meta: Record<string, unknown> | null | undefined): ItemInfo {
  const m = meta ?? {};
  const tags = [...new Set([...strs(m.genres), ...strs(m.categories), ...strs(m.platforms), ...strs(m.subjects).slice(0, 8)])];

  const facts: string[] = [];
  if (m.kind === "tv") facts.push("TV series");
  const seasons = pos(m.seasons);
  if (seasons) facts.push(`${seasons} ${seasons === 1 ? "season" : "seasons"}`);
  const runtime = pos(m.runtime);
  if (runtime) facts.push(formatRuntime(runtime));
  const episode = pos(m.episodeRuntime);
  if (episode) facts.push(`${formatRuntime(episode)} per episode`);
  const pages = pos(m.pageCount);
  if (pages) facts.push(`${pages} pages`);
  const publisher = str(m.publisher);
  if (publisher) facts.push(publisher);

  return { description: str(m.description), tags, facts };
}
