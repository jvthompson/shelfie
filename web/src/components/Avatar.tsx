import { useEffect, useState } from "react";

interface Props {
  /** The person's name; its first letter is the fallback when there is no picture. */
  name: string;
  src?: string | null;
  /** Diameter in pixels. */
  size?: number;
  /** Set when the avatar stands alone (not beside the person's name), so screen readers announce it. */
  label?: string;
  className?: string;
}

/** A steady color per name, so the same person always gets the same fallback. Dark enough for white text. */
function colorFor(name: string): string {
  let h = 0;
  for (const ch of name) h = (h * 31 + ch.codePointAt(0)!) % 360;
  return `hsl(${h} 45% 38%)`;
}

/**
 * A round avatar. The picture is clipped to a circle, which masks off the outer edge and corners
 * of the (square) image. Without a picture, or if it fails to load, it shows the person's initial.
 */
export default function Avatar({ name, src, size = 40, label, className = "" }: Props) {
  const [failed, setFailed] = useState(false);
  useEffect(() => setFailed(false), [src]); // a new picture gets a fresh chance to load

  const showImage = !!src && !failed;
  const initial = [...name.trim()][0]?.toUpperCase() ?? "?"; // [...] keeps emoji and other multi-unit characters whole

  return (
    <span
      role={label ? "img" : undefined}
      aria-label={label}
      aria-hidden={label ? undefined : true}
      data-avatar=""
      className={`inline-flex shrink-0 select-none items-center justify-center overflow-hidden rounded-full ring-1 ring-black/10 dark:ring-white/15 ${className}`}
      style={{
        width: size,
        height: size,
        fontSize: Math.round(size * 0.42),
        ...(showImage ? { backgroundColor: "rgb(148 163 184 / 0.25)" } : { backgroundColor: colorFor(name) }),
      }}
    >
      {showImage ? (
        <img
          src={src}
          alt=""
          draggable={false}
          onError={() => setFailed(true)}
          className="h-full w-full object-cover"
        />
      ) : (
        <span aria-hidden className="font-semibold leading-none text-white">
          {initial}
        </span>
      )}
    </span>
  );
}
