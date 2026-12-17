import type { Item } from "../api";

/** Shows whether an item is publicly visible, and whether that is an explicit override. */
export default function VisibilityBadge({ item, compact = false }: { item: Item; compact?: boolean }) {
  const isPublic = item.effectiveVisibility === "public";
  const override = item.visibility !== "inherit";
  const text = isPublic ? "Public" : "Private";
  return (
    <span
      title={`${text}${override ? " (set on this item)" : " (inherited from collection)"}`}
      className={`inline-flex items-center gap-1 rounded-full px-2 py-0.5 text-[11px] font-medium ${
        isPublic
          ? "bg-emerald-500/15 text-emerald-700 dark:text-emerald-300"
          : "bg-slate-500/15 text-slate-600 dark:text-slate-300"
      }`}
    >
      <span aria-hidden>{isPublic ? "🌐" : "🔒"}</span>
      {!compact && text}
      {compact && <span className="sr-only">{text}</span>}
      {override && <span aria-hidden>•</span>}
    </span>
  );
}
