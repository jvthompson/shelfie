import { useQuery } from "@tanstack/react-query";
import { Link, useParams } from "react-router-dom";
import { api, ApiError } from "../api";
import StarRating from "../components/StarRating";
import { describeMetadata } from "../itemInfo";
import { errMessage } from "../lib";
import NotFound from "./NotFound";

export default function PublicItem() {
  const { username, id } = useParams() as { username: string; id: string };
  const q = useQuery({ queryKey: ["publicItem", username, id], queryFn: () => api.publicItem(username, Number(id)) });

  if (q.error instanceof ApiError && q.error.status === 404) return <NotFound />;
  if (q.error) return <p role="alert" className="text-red-600">{errMessage(q.error)}</p>;
  if (!q.data) return <p className="text-slate-500">Loading…</p>;

  const { item, user } = q.data;
  const { description, tags, facts } = describeMetadata(item.metadata);
  return (
    <div className="mx-auto max-w-2xl space-y-4">
      <Link to={`/u/${user.username}`} className="text-sm text-slate-500 hover:underline dark:text-slate-400">
        ← {user.username}’s shelves
      </Link>
      <div className="card flex gap-5 p-5">
        {item.coverUrl && (
          <img src={item.coverUrl} alt={`Cover of ${item.title}`} className="hidden h-56 w-auto shrink-0 rounded-lg object-cover sm:block" />
        )}
        <div className="min-w-0 space-y-3">
          <h1 className="text-2xl font-bold">{item.title}</h1>
          <p className="text-slate-500 dark:text-slate-400">
            {[item.creator, item.year].filter(Boolean).join(" · ")}
          </p>
          <div className="flex items-center gap-2">
            <StarRating value={item.rating} size={24} />
            <span className="text-sm text-slate-500">{item.rating === null ? "Not rated" : `${item.rating} / 5`}</span>
          </div>
          {facts.length > 0 && <p className="text-sm text-slate-500 dark:text-slate-400">{facts.join(" · ")}</p>}
          {item.coverUrl && (
            <img src={item.coverUrl} alt="" className="h-48 w-auto rounded-lg object-cover sm:hidden" />
          )}
          {tags.length > 0 && (
            <ul className="flex flex-wrap gap-1.5" aria-label="Genres and subjects">
              {tags.map((t) => (
                <li key={t} className="rounded-full bg-slate-500/15 px-2.5 py-0.5 text-xs">{t}</li>
              ))}
            </ul>
          )}
          {description && <p className="whitespace-pre-line text-sm leading-relaxed">{description}</p>}
        </div>
      </div>
    </div>
  );
}
