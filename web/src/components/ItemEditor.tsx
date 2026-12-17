import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { api, type Collection, type Item, type ItemVisibility } from "../api";
import { errMessage } from "../lib";
import Modal from "./Modal";
import StarRating from "./StarRating";

interface Props {
  collection: Collection;
  /** Existing item to edit; omit to add a new one. */
  item?: Item;
  open: boolean;
  onClose: () => void;
}

export default function ItemEditor({ collection, item, open, onClose }: Props) {
  // Re-mount the form whenever a different item (or none) is opened so state resets.
  return (
    <Modal open={open} onClose={onClose} title={item ? "Edit item" : "Add item"}>
      <Form key={item?.id ?? "new"} collection={collection} item={item} onClose={onClose} />
    </Modal>
  );
}

function Form({ collection, item, onClose }: Omit<Props, "open">) {
  const qc = useQueryClient();
  const [title, setTitle] = useState(item?.title ?? "");
  const [creator, setCreator] = useState(item?.creator ?? "");
  const [year, setYear] = useState(item?.year?.toString() ?? "");
  const [rating, setRating] = useState<number | null>(item?.rating ?? null);
  const [visibility, setVisibility] = useState<ItemVisibility>(item?.visibility ?? "inherit");
  const [notes, setNotes] = useState(item?.notes ?? "");
  const [error, setError] = useState("");

  const refresh = () => {
    qc.invalidateQueries({ queryKey: ["items", collection.id] });
    qc.invalidateQueries({ queryKey: ["collections"] });
    qc.invalidateQueries({ queryKey: ["collection", collection.id] });
  };

  const save = useMutation({
    mutationFn: () => {
      const y = year.trim() === "" ? null : Number(year);
      const body = { title, creator, year: y, rating, visibility, notes };
      return item ? api.updateItem(item.id, body) : api.createItem(collection.id, body);
    },
    onSuccess: () => {
      refresh();
      onClose();
    },
    onError: (e) => setError(errMessage(e)),
  });

  const remove = useMutation({
    mutationFn: () => api.deleteItem(item!.id),
    onSuccess: () => {
      refresh();
      onClose();
    },
    onError: (e) => setError(errMessage(e)),
  });

  const inheritedLabel = collection.visibility === "public" ? "public" : "private";

  return (
    <form
      className="space-y-4"
      onSubmit={(e) => {
        e.preventDefault();
        setError("");
        save.mutate();
      }}
    >
      <label className="block space-y-1">
        <span className="text-sm font-medium">Title</span>
        <input className="field" value={title} onChange={(e) => setTitle(e.target.value)} required maxLength={300} autoFocus />
      </label>
      <div className="grid grid-cols-3 gap-3">
        <label className="col-span-2 block space-y-1">
          <span className="text-sm font-medium">
            {collection.type === "book" ? "Author" : collection.type === "game" ? "Developer" : collection.type === "movie" ? "Director" : "Creator"}
          </span>
          <input className="field" value={creator} onChange={(e) => setCreator(e.target.value)} maxLength={300} />
        </label>
        <label className="block space-y-1">
          <span className="text-sm font-medium">Year</span>
          <input className="field" inputMode="numeric" pattern="[0-9]{1,4}" value={year} onChange={(e) => setYear(e.target.value)} />
        </label>
      </div>

      <div className="space-y-1">
        <span className="text-sm font-medium">Rating</span>
        <div className="flex items-center gap-3">
          <StarRating value={rating} onChange={setRating} size={28} />
          <span className="text-sm text-slate-500 dark:text-slate-400">{rating === null ? "Not rated" : `${rating} / 5`}</span>
          {rating !== null && (
            <button type="button" className="btn-ghost px-2 py-1 text-xs" onClick={() => setRating(null)}>
              Clear
            </button>
          )}
        </div>
      </div>

      <label className="block space-y-1">
        <span className="text-sm font-medium">Visibility</span>
        <select className="field" value={visibility} onChange={(e) => setVisibility(e.target.value as ItemVisibility)}>
          <option value="inherit">Inherit from collection (currently {inheritedLabel})</option>
          <option value="public">Public</option>
          <option value="private">Private</option>
        </select>
      </label>

      <label className="block space-y-1">
        <span className="text-sm font-medium">
          Notes <span className="font-normal text-slate-500">(only you can see these)</span>
        </span>
        <textarea className="field min-h-24" value={notes} onChange={(e) => setNotes(e.target.value)} maxLength={10000} />
      </label>

      {error && (
        <p role="alert" className="text-sm text-red-600 dark:text-red-400">
          {error}
        </p>
      )}

      <div className="flex items-center justify-between gap-2 pt-1">
        {item ? (
          <button
            type="button"
            className="btn-ghost text-red-600 dark:text-red-400"
            disabled={remove.isPending}
            onClick={() => window.confirm(`Delete “${item.title}”?`) && remove.mutate()}
          >
            Delete
          </button>
        ) : (
          <span />
        )}
        <div className="flex gap-2">
          <button type="button" className="btn-ghost" onClick={onClose}>
            Cancel
          </button>
          <button className="btn-primary" disabled={save.isPending}>
            {save.isPending ? "Saving…" : "Save"}
          </button>
        </div>
      </div>
    </form>
  );
}
