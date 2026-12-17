import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useState } from "react";
import { Link, Navigate, useNavigate, useParams } from "react-router-dom";
import { api, ApiError, type CollectionVisibility, type Item } from "../api";
import { useMe } from "../auth";
import ItemCard from "../components/ItemCard";
import ItemEditor from "../components/ItemEditor";
import { errMessage, typeIcon, typeLabel } from "../lib";

const SORTS = [
  { value: "added:desc", label: "Recently added" },
  { value: "title:asc", label: "Title A–Z" },
  { value: "rating:desc", label: "Highest rated" },
  { value: "year:desc", label: "Newest year" },
];

export default function CollectionPage() {
  const id = Number(useParams().id);
  const { user } = useMe();
  const qc = useQueryClient();
  const navigate = useNavigate();

  const [search, setSearch] = useState("");
  const [debounced, setDebounced] = useState("");
  const [sort, setSort] = useState(SORTS[0].value);
  const [editing, setEditing] = useState<Item | null>(null);
  const [adding, setAdding] = useState(false);

  useEffect(() => {
    const t = setTimeout(() => setDebounced(search.trim()), 250);
    return () => clearTimeout(t);
  }, [search]);

  const coll = useQuery({ queryKey: ["collection", id], queryFn: () => api.collection(id), enabled: id > 0 });
  const [sortKey, order] = sort.split(":") as [string, "asc" | "desc"];
  const items = useQuery({
    queryKey: ["items", id, debounced, sort],
    queryFn: () => api.items(id, { q: debounced, sort: sortKey, order }),
    enabled: id > 0,
    placeholderData: (prev) => prev,
  });

  const setVisibility = useMutation({
    mutationFn: (v: CollectionVisibility) => api.updateCollection(id, { visibility: v }),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ["collection", id] });
      qc.invalidateQueries({ queryKey: ["collections"] });
      qc.invalidateQueries({ queryKey: ["items", id] }); // inherited items change with it
    },
  });
  const remove = useMutation({
    mutationFn: () => api.deleteCollection(id),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ["collections"] });
      navigate("/");
    },
  });

  if (!(id > 0)) return <Navigate to="/" replace />;
  if (coll.error instanceof ApiError && coll.error.status === 404) {
    return (
      <div className="py-16 text-center">
        <p className="text-lg font-medium">Collection not found</p>
        <Link to="/" className="btn-primary mt-4">Back to my shelves</Link>
      </div>
    );
  }
  const c = coll.data;
  if (!c) return <p className="text-slate-500">Loading…</p>;

  return (
    <div className="space-y-5">
      <div>
        <Link to="/" className="text-sm text-slate-500 hover:underline dark:text-slate-400">← My shelves</Link>
        <div className="mt-1 flex flex-wrap items-start justify-between gap-3">
          <div className="min-w-0">
            <h1 className="flex items-center gap-2 text-2xl font-bold">
              <span aria-hidden>{typeIcon[c.type]}</span>
              <span className="truncate">{c.name}</span>
            </h1>
            <p className="text-sm text-slate-500 dark:text-slate-400">
              {typeLabel[c.type]} · {c.itemCount} {c.itemCount === 1 ? "item" : "items"}
            </p>
            {c.description && <p className="mt-2 max-w-2xl text-sm">{c.description}</p>}
          </div>
          <div className="flex flex-wrap items-center gap-2">
            <label className="flex items-center gap-2 text-sm">
              <span className="sr-only sm:not-sr-only">Visibility</span>
              <select
                className="field w-auto"
                value={c.visibility}
                disabled={setVisibility.isPending}
                onChange={(e) => setVisibility.mutate(e.target.value as CollectionVisibility)}
                aria-label="Collection visibility"
              >
                <option value="private">🔒 Private</option>
                <option value="public">🌐 Public</option>
              </select>
            </label>
            {c.visibility === "public" && user && (
              <Link to={`/u/${user.username}/c/${c.slug}`} className="btn-ghost">View public page</Link>
            )}
            <button
              className="btn-ghost text-red-600 dark:text-red-400"
              onClick={() =>
                window.confirm(`Delete “${c.name}” and all ${c.itemCount} of its items? This can’t be undone.`) &&
                remove.mutate()
              }
            >
              Delete
            </button>
          </div>
        </div>
        {setVisibility.error && <p role="alert" className="mt-2 text-sm text-red-600">{errMessage(setVisibility.error)}</p>}
        <p className="mt-2 text-xs text-slate-500 dark:text-slate-400">
          Items inherit this setting unless you override them individually (marked with •).
        </p>
      </div>

      <div className="flex flex-wrap items-center gap-2">
        <input
          className="field max-w-xs"
          type="search"
          placeholder="Search title or creator…"
          value={search}
          onChange={(e) => setSearch(e.target.value)}
          aria-label="Search items"
        />
        <select className="field w-auto" value={sort} onChange={(e) => setSort(e.target.value)} aria-label="Sort items">
          {SORTS.map((s) => <option key={s.value} value={s.value}>{s.label}</option>)}
        </select>
        <button className="btn-primary ml-auto" onClick={() => setAdding(true)}>+ Add item</button>
      </div>

      {items.error && <p role="alert" className="text-red-600">{errMessage(items.error)}</p>}

      {items.data && items.data.length === 0 && (
        <div className="card p-8 text-center text-slate-500 dark:text-slate-400">
          {debounced ? "No items match your search." : "This collection is empty. Add your first item!"}
        </div>
      )}

      <div className="grid grid-cols-2 gap-3 sm:grid-cols-3 md:grid-cols-4 lg:grid-cols-5">
        {items.data?.map((it) => (
          <ItemCard key={it.id} item={it} type={c.type} onOpen={() => setEditing(it)} />
        ))}
      </div>

      <ItemEditor collection={c} open={adding} onClose={() => setAdding(false)} />
      <ItemEditor collection={c} item={editing ?? undefined} open={editing !== null} onClose={() => setEditing(null)} />
    </div>
  );
}
