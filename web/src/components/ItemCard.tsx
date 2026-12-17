import { useState } from "react";
import { Link } from "react-router-dom";
import type { CollectionType, Item } from "../api";
import { typeIcon } from "../lib";
import StarRating from "./StarRating";
import VisibilityBadge from "./VisibilityBadge";

interface Props {
  item: Item;
  type: CollectionType;
  /** Owner view: shows visibility and opens the editor. */
  onOpen?: () => void;
  /** Public view: link target. */
  href?: string;
}

export default function ItemCard({ item, type, onOpen, href }: Props) {
  // If the image file is missing (e.g. after a partial restore), show the placeholder
  // instead of a broken-image icon.
  const [coverFailed, setCoverFailed] = useState(false);
  const body = (
    <>
      <div className="flex aspect-[2/3] items-center justify-center overflow-hidden rounded-t-xl bg-gradient-to-br from-slate-200 to-slate-300 text-4xl dark:from-slate-800 dark:to-slate-900">
        {item.coverUrl && !coverFailed ? (
          <img
            src={item.coverUrl}
            alt=""
            loading="lazy"
            onError={() => setCoverFailed(true)}
            className="h-full w-full object-cover"
          />
        ) : (
          <span aria-hidden>{typeIcon[type]}</span>
        )}
      </div>
      <div className="space-y-1 p-3">
        <div className="line-clamp-2 text-sm font-semibold leading-snug">{item.title}</div>
        <div className="truncate text-xs text-slate-500 dark:text-slate-400">
          {[item.creator, item.year].filter(Boolean).join(" · ") || " "}
        </div>
        <div className="flex items-center justify-between pt-1">
          <StarRating value={item.rating} size={14} />
          {onOpen && <VisibilityBadge item={item} compact />}
        </div>
      </div>
    </>
  );
  const cls =
    "card block w-full overflow-hidden text-left transition hover:border-accent-500/60 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-accent-500/50";
  if (href) {
    return (
      <Link to={href} className={cls}>
        {body}
      </Link>
    );
  }
  return (
    <button type="button" onClick={onOpen} className={cls}>
      {body}
    </button>
  );
}
