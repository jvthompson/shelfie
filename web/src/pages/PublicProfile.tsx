import { useQuery } from "@tanstack/react-query";
import { Link, useParams } from "react-router-dom";
import { api, ApiError } from "../api";
import { useMe } from "../auth";
import ItemCard from "../components/ItemCard";
import Avatar from "../components/Avatar";
import NotFound from "./NotFound";
import { errMessage, nameOf, typeIcon, typeLabel } from "../lib";

export default function PublicProfile() {
  const username = useParams().username!;
  const { user } = useMe();
  const q = useQuery({ queryKey: ["profile", username], queryFn: () => api.publicProfile(username) });

  if (q.error instanceof ApiError && q.error.status === 404) return <NotFound />;
  if (q.error) return <p role="alert" className="text-red-600">{errMessage(q.error)}</p>;
  if (!q.data) return <p className="text-slate-500">Loading…</p>;

  const { collections, items } = q.data;
  const mine = user?.username === q.data.user.username;

  return (
    <div className="space-y-6">
      <div className="flex items-center gap-4">
        <Avatar name={nameOf(q.data.user)} src={q.data.user.avatarUrl} size={80} />
        <div className="min-w-0">
          <h1 className="text-2xl font-bold">{nameOf(q.data.user)}’s shelves</h1>
          {q.data.user.displayName && <p className="text-sm text-slate-500 dark:text-slate-400">@{q.data.user.username}</p>}
          {mine && (
            <p className="mt-1 text-sm text-slate-500 dark:text-slate-400">
              This is how others see your profile — plus your private collections, which only you can see.
            </p>
          )}
        </div>
      </div>

      {collections.length === 0 && items.length === 0 && (
        <div className="card p-8 text-center text-slate-500 dark:text-slate-400">Nothing public here yet.</div>
      )}

      {collections.length > 0 && (
        <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-3">
          {collections.map((c) => (
            <Link key={c.id} to={`/u/${q.data.user.username}/c/${c.slug}`} className="card block p-4 transition hover:border-accent-500/60">
              <div className="flex items-start justify-between">
                <div className="text-3xl" aria-hidden>{typeIcon[c.type]}</div>
                {mine && c.visibility === "private" && (
                  <span className="rounded-full bg-slate-500/15 px-2 py-0.5 text-[11px] font-medium">🔒 Private</span>
                )}
              </div>
              <h2 className="mt-3 truncate text-lg font-semibold">{c.name}</h2>
              <p className="text-sm text-slate-500 dark:text-slate-400">
                {typeLabel[c.type]} · {c.itemCount} {c.itemCount === 1 ? "item" : "items"}
              </p>
              {c.description && <p className="mt-2 line-clamp-2 text-sm">{c.description}</p>}
            </Link>
          ))}
        </div>
      )}

      {items.length > 0 && (
        <section className="space-y-3">
          <h2 className="text-lg font-semibold">Also shared</h2>
          <div className="grid grid-cols-2 gap-3 sm:grid-cols-3 md:grid-cols-4 lg:grid-cols-5">
            {items.map((it) => (
              <ItemCard key={it.id} item={it} type={it.collectionType} href={`/u/${q.data.user.username}/i/${it.id}`} />
            ))}
          </div>
        </section>
      )}
    </div>
  );
}
