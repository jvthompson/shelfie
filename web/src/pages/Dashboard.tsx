import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { Link, useNavigate } from "react-router-dom";
import { api, type CollectionType, type CollectionVisibility } from "../api";
import { useMe } from "../auth";
import Avatar from "../components/Avatar";
import Modal from "../components/Modal";
import { errMessage, nameOf, typeIcon, typeLabel } from "../lib";


export default function Dashboard() {
  const [creating, setCreating] = useState(false);
  const q = useQuery({ queryKey: ["collections"], queryFn: api.collections });
  const { user: me } = useMe();

  return (
    <div className="space-y-6">
      <div className="flex items-center justify-between gap-3">
        <div className="flex items-center gap-3">
          {me && <Avatar name={nameOf(me)} src={me.avatarUrl} size={44} />}
          <h1 className="text-2xl font-bold">My shelves</h1>
        </div>
        <button className="btn-primary" onClick={() => setCreating(true)}>
          + New collection
        </button>
      </div>

      {q.isLoading && <p className="text-slate-500">Loading…</p>}
      {q.error && <p role="alert" className="text-red-600">{errMessage(q.error)}</p>}

      {q.data && q.data.length === 0 && (
        <div className="card p-8 text-center">
          <div className="text-4xl" aria-hidden>🗄️</div>
          <p className="mt-2 font-medium">Nothing on your shelves yet</p>
          <p className="mt-1 text-sm text-slate-500 dark:text-slate-400">
            Create a collection for your books, movies, games, or anything else.
          </p>
          <button className="btn-primary mt-4" onClick={() => setCreating(true)}>
            Create your first collection
          </button>
        </div>
      )}

      <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-3">
        {q.data?.map((c) => (
          <Link key={c.id} to={`/collections/${c.id}`} className="card block p-4 transition hover:border-accent-500/60">
            <div className="flex items-start justify-between gap-2">
              <div className="text-3xl" aria-hidden>{typeIcon[c.type]}</div>
              <span
                className={`rounded-full px-2 py-0.5 text-[11px] font-medium ${
                  c.visibility === "public"
                    ? "bg-emerald-500/15 text-emerald-700 dark:text-emerald-300"
                    : "bg-slate-500/15 text-slate-600 dark:text-slate-300"
                }`}
              >
                {c.visibility === "public" ? "🌐 Public" : "🔒 Private"}
              </span>
            </div>
            <h2 className="mt-3 truncate text-lg font-semibold">{c.name}</h2>
            <p className="text-sm text-slate-500 dark:text-slate-400">
              {typeLabel[c.type]} · {c.itemCount} {c.itemCount === 1 ? "item" : "items"}
            </p>
          </Link>
        ))}
      </div>

      <NewCollection open={creating} onClose={() => setCreating(false)} />
    </div>
  );
}

function NewCollection({ open, onClose }: { open: boolean; onClose: () => void }) {
  return (
    <Modal open={open} onClose={onClose} title="New collection">
      <NewCollectionForm onClose={onClose} />
    </Modal>
  );
}

function NewCollectionForm({ onClose }: { onClose: () => void }) {
  const qc = useQueryClient();
  const navigate = useNavigate();
  const [name, setName] = useState("");
  const [type, setType] = useState<CollectionType>("book");
  const [visibility, setVisibility] = useState<CollectionVisibility>("private");
  const [description, setDescription] = useState("");
  const [error, setError] = useState("");

  const create = useMutation({
    mutationFn: () => api.createCollection({ name, type, visibility, description }),
    onSuccess: (c) => {
      qc.invalidateQueries({ queryKey: ["collections"] });
      onClose();
      navigate(`/collections/${c.id}`);
    },
    onError: (e) => setError(errMessage(e)),
  });

  return (
    <form
      className="space-y-4"
      onSubmit={(e) => {
        e.preventDefault();
        setError("");
        create.mutate();
      }}
    >
      <label className="block space-y-1">
        <span className="text-sm font-medium">Name</span>
        <input className="field" value={name} onChange={(e) => setName(e.target.value)} required maxLength={100} autoFocus placeholder="e.g. Favorite films" />
      </label>
      <label className="block space-y-1">
        <span className="text-sm font-medium">Type</span>
        <select className="field" value={type} onChange={(e) => setType(e.target.value as CollectionType)}>
          {(Object.keys(typeLabel) as CollectionType[]).map((t) => (
            <option key={t} value={t}>
              {typeIcon[t]} {typeLabel[t]}
            </option>
          ))}
        </select>
        <span className="text-xs text-slate-500">The type can’t be changed later.</span>
      </label>
      <label className="block space-y-1">
        <span className="text-sm font-medium">Who can see it?</span>
        <select className="field" value={visibility} onChange={(e) => setVisibility(e.target.value as CollectionVisibility)}>
          <option value="private">Private — only me</option>
          <option value="public">Public — anyone with the link</option>
        </select>
      </label>
      <label className="block space-y-1">
        <span className="text-sm font-medium">Description <span className="font-normal text-slate-500">(optional)</span></span>
        <textarea className="field" rows={2} value={description} onChange={(e) => setDescription(e.target.value)} maxLength={2000} />
      </label>
      {error && <p role="alert" className="text-sm text-red-600 dark:text-red-400">{error}</p>}
      <div className="flex justify-end gap-2">
        <button type="button" className="btn-ghost" onClick={onClose}>Cancel</button>
        <button className="btn-primary" disabled={create.isPending}>{create.isPending ? "Creating…" : "Create"}</button>
      </div>
    </form>
  );
}
