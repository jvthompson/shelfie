import { useId, useState } from "react";

/** Rating for a pointer position: the left half of star `index` (0-based) is x.5, the right half is x+1. */
export function ratingFromPointer(index: number, leftHalf: boolean): number {
  return index + (leftHalf ? 0.5 : 1);
}

/** Next rating for a keyboard key, in 0.5 steps within 0.5-5. Returns null if the key is not handled. */
export function ratingFromKey(current: number | null, key: string): number | null | undefined {
  const v = current ?? 0;
  switch (key) {
    case "ArrowRight":
    case "ArrowUp":
      return Math.min(5, v + 0.5);
    case "ArrowLeft":
    case "ArrowDown":
      return v - 0.5 < 0.5 ? null : v - 0.5; // stepping below half a star clears the rating
    case "Home":
      return null;
    case "End":
      return 5;
    default:
      return undefined;
  }
}

/** How much of star `index` is filled (0, 0.5 or 1) for a given rating. */
export function starFill(rating: number, index: number): 0 | 0.5 | 1 {
  if (rating >= index + 1) return 1;
  if (rating >= index + 0.5) return 0.5;
  return 0;
}

const STAR = "M12 2.5l2.94 6.1 6.56.9-4.8 4.6 1.2 6.6L12 17.6l-5.9 3.1 1.2-6.6-4.8-4.6 6.56-.9L12 2.5z";

function Star({ fill, size, id }: { fill: 0 | 0.5 | 1; size: number; id: string }) {
  const clip = `${id}-clip`;
  return (
    <svg width={size} height={size} viewBox="0 0 24 24" aria-hidden="true" className="block">
      <defs>
        <clipPath id={clip}>
          <rect x="0" y="0" width={fill * 24} height="24" />
        </clipPath>
      </defs>
      <path d={STAR} className="fill-slate-300 dark:fill-slate-700" />
      {fill > 0 && <path d={STAR} clipPath={`url(#${clip})`} className="fill-accent-500" />}
    </svg>
  );
}

interface Props {
  value: number | null;
  onChange?: (value: number | null) => void;
  size?: number;
  label?: string;
}

/**
 * Five-star rating with half-star precision. Read-only unless `onChange` is given.
 * Click the left half of a star for .5, the right half for a whole star; clicking the
 * current value again clears it. Keyboard: arrows adjust by 0.5, Home clears, End sets 5.
 */
export default function StarRating({ value, onChange, size = 20, label = "Rating" }: Props) {
  const uid = useId().replace(/:/g, "");
  const [hover, setHover] = useState<number | null>(null);
  const interactive = !!onChange;
  const shown = hover ?? value ?? 0;

  const stars = [0, 1, 2, 3, 4].map((i) => (
    <span key={i} className="relative inline-block" style={{ width: size, height: size }}>
      <Star fill={starFill(shown, i)} size={size} id={`${uid}-${i}`} />
      {interactive &&
        [true, false].map((left) => {
          const v = ratingFromPointer(i, left);
          return (
            <button
              key={String(left)}
              type="button"
              tabIndex={-1}
              aria-label={`${v} star${v === 1 ? "" : "s"}`}
              className={`absolute top-0 h-full w-1/2 cursor-pointer ${left ? "left-0" : "right-0"}`}
              onMouseEnter={() => setHover(v)}
              onMouseLeave={() => setHover(null)}
              onClick={() => onChange(v === value ? null : v)}
            />
          );
        })}
    </span>
  ));

  if (!interactive) {
    return (
      <span
        role="img"
        aria-label={value === null ? "Not rated" : `${value} out of 5 stars`}
        className="inline-flex items-center"
      >
        {stars}
      </span>
    );
  }

  return (
    <div
      role="slider"
      tabIndex={0}
      aria-label={label}
      aria-valuemin={0}
      aria-valuemax={5}
      aria-valuenow={value ?? 0}
      aria-valuetext={value === null ? "Not rated" : `${value} out of 5 stars`}
      className="inline-flex items-center rounded outline-none focus-visible:ring-2 focus-visible:ring-accent-500/60"
      onKeyDown={(e) => {
        const next = ratingFromKey(value, e.key);
        if (next === undefined) return;
        e.preventDefault();
        onChange(next);
      }}
    >
      {stars}
    </div>
  );
}
