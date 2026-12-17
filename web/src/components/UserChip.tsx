import { Link } from "react-router-dom";
import { nameOf } from "../lib";
import Avatar from "./Avatar";

interface Props {
  user: { username: string; displayName?: string | null; avatarUrl?: string | null };
  size?: number;
  /** Text after the name, e.g. "’s shelves". */
  suffix?: string;
  /** A leading arrow, for "back to ..." links. */
  back?: boolean;
  className?: string;
}

/** A person's avatar and name, linking to their public profile. */
export default function UserChip({ user, size = 28, suffix = "", back = false, className = "" }: Props) {
  const name = nameOf(user);
  return (
    <Link
      to={`/u/${user.username}`}
      className={`inline-flex items-center gap-2 text-sm text-slate-600 hover:underline dark:text-slate-300 ${className}`}
    >
      {back && <span aria-hidden>←</span>}
      <Avatar name={name} src={user.avatarUrl} size={size} />
      <span>
        {name}
        {suffix}
      </span>
    </Link>
  );
}
