import { useQuery } from "@tanstack/react-query";
import { useEffect, useState } from "react";
import { Link, useParams } from "react-router-dom";
import { api, ApiError } from "../api";
import ItemCard from "../components/ItemCard";
import { errMessage, typeIcon, typeLabel } from "../lib";
import NotFound from "./NotFound";

export default function PublicCollection() {
  const { username, slug } = useParams() as { username: string; slug: string };
  const [search, setSearch] = useState("");
  const [q, setQ] = useState("");
  const [sort, setSort] = useState("added:desc");
  useEffect(() => {
    const t = setTimeout(() => setQ(search.trim()), 250);
    return () => clearTimeout(t);
  }, [search]);

  const [sortKey, order] = sort.split(":") as [string, "asc" | "desc"];
  const res = useQuery({
    queryKey: ["publicCollection", username, slug, q, sort],
    queryFn: () => api.publicCollection(username, slug, { q, sort: sortKey, order }),
    placeholderData: (prev) => prev,
  });

  if (res.error instanceof ApiError && res.error.status === 404) return <NotFound />;
  if (res.error) return <p role="alert" className="text-red-600">{errMessage(res.error)}</p>;
  if (!res.data) return <p className="text-slate-500">Loading…</p>;

  const { collection: c, items, user } = res.data;
  return (
    <div className="space-y-5">
      <div>
        <Link to={`/u/${user.username}`} className="text-sm text-slate-500 hover:underline dark:text-slate-400">
          ← {user.username}’s shelves
        </Link>
        <h1 className="mt-1 flex items-center gap-2 text-2xl font-bold">
          <span aria-hidden>{typeIcon[c.type]}</span> {c.name}
        </h1>
        <p className="text-sm text-slate-500 dark:text-slate-400">
          {typeLabel[c.type]} · {c.itemCount} {c.itemCount === 1 ? "item" : "items"}
        </p>
        {c.description && <p className="mt-2 max-w-2xl text-sm">{c.description}</p>}
      </div>

      <div className="flex flex-wrap gap-2">
        <input className="field max-w-xs" type="search" placeholder="Search…" value={search} onChange={(e) => setSearch(e.target.value)} aria-label="Search items" />
        <select className="field w-auto" value={sort} onChange={(e) => setSort(e.target.value)} aria-label="Sort items">
          <option value="added:desc">Recently added</option>
          <option value="title:asc">Title A–Z</option>
          <option value="rating:desc">Highest rated</option>
          <option value="year:desc">Newest year</option>
        </select>
      </div>

      {items.length === 0 && (
        <div className="card p-8 text-center text-slate-500 dark:text-slate-400">
          {q ? "No items match your search." : "Nothing to show."}
        </div>
      )}
      <div className="grid grid-cols-2 gap-3 sm:grid-cols-3 md:grid-cols-4 lg:grid-cols-5">
        {items.map((it) => (
          <ItemCard key={it.id} item={it} type={c.type} href={`/u/${user.username}/i/${it.id}`} />
        ))}
      </div>
    </div>
  );
}
