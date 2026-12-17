import { useQuery } from "@tanstack/react-query";
import { Link, useParams } from "react-router-dom";
import { api, ApiError } from "../api";
import StarRating from "../components/StarRating";
import { errMessage } from "../lib";
import NotFound from "./NotFound";

export default function PublicItem() {
  const { username, id } = useParams() as { username: string; id: string };
  const q = useQuery({ queryKey: ["publicItem", username, id], queryFn: () => api.publicItem(username, Number(id)) });

  if (q.error instanceof ApiError && q.error.status === 404) return <NotFound />;
  if (q.error) return <p role="alert" className="text-red-600">{errMessage(q.error)}</p>;
  if (!q.data) return <p className="text-slate-500">Loading…</p>;

  const { item, user } = q.data;
  return (
    <div className="mx-auto max-w-2xl space-y-4">
      <Link to={`/u/${user.username}`} className="text-sm text-slate-500 hover:underline dark:text-slate-400">
        ← {user.username}’s shelves
      </Link>
      <div className="card space-y-3 p-5">
        <h1 className="text-2xl font-bold">{item.title}</h1>
        <p className="text-slate-500 dark:text-slate-400">
          {[item.creator, item.year].filter(Boolean).join(" · ")}
        </p>
        <div className="flex items-center gap-2">
          <StarRating value={item.rating} size={24} />
          <span className="text-sm text-slate-500">{item.rating === null ? "Not rated" : `${item.rating} / 5`}</span>
        </div>
      </div>
    </div>
  );
}
