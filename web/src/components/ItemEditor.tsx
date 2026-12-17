import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useRef, useState } from "react";
import { api, type Collection, type Item, type ItemVisibility, type LookupResult } from "../api";
import { errMessage, typeIcon } from "../lib";
import LookupSearch, { providerLabel } from "./LookupSearch";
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
  // The search step needs room for a grid and a sidebar; the form step does not.
  const [wide, setWide] = useState(false);
  // Re-mount the form whenever a different item (or none) is opened so state resets.
  return (
    <Modal open={open} onClose={onClose} title={item ? "Edit item" : "Add item"} wide={wide}>
      <Flow key={item?.id ?? "new"} collection={collection} item={item} onClose={onClose} onWide={setWide} />
    </Modal>
  );
}

/** New items start with a metadata search (when a source exists); editing goes straight to the form. */
function Flow({ collection, item, onClose, onWide }: Omit<Props, "open"> & { onWide: (wide: boolean) => void }) {
  const config = useQuery({ queryKey: ["lookupConfig"], queryFn: api.lookupConfig, staleTime: Infinity });
  const sources = collection.type === "custom" ? [] : (config.data?.[collection.type] ?? []);
  const hasSearch = !item && sources.length > 0;
  const [step, setStep] = useState<"search" | "form">(item ? "form" : "search");
  const [picked, setPicked] = useState<LookupResult | null>(null);
  const searching = hasSearch && step === "search";

  useEffect(() => {
    onWide(searching);
    return () => onWide(false);
  }, [searching, onWide]);

  if (!item && step === "search" && config.isLoading) return <p className="text-slate-500">Loading…</p>;
  return (
    <>
      {/* Kept mounted (just hidden) while the form shows, so "Back to search" returns to the
          same results and selection instead of starting over. */}
      {hasSearch && (
        <div hidden={step !== "search"}>
          <LookupSearch
            type={collection.type}
            sources={sources.map((s) => s.label)}
            onPick={(r) => {
              setPicked(r);
              setStep("form");
            }}
            onManual={() => {
              setPicked(null);
              setStep("form");
            }}
          />
        </div>
      )}
      {(step === "form" || !hasSearch) && (
        <Form
          collection={collection}
          item={item}
          picked={picked}
          onBack={hasSearch ? () => setStep("search") : undefined}
          onClose={onClose}
        />
      )}
    </>
  );
}

function Form({
  collection,
  item,
  picked,
  onBack,
  onClose,
}: Omit<Props, "open"> & { picked: LookupResult | null; onBack?: () => void }) {
  const qc = useQueryClient();
  const [title, setTitle] = useState(item?.title ?? picked?.title ?? "");
  const [creator, setCreator] = useState(item?.creator ?? picked?.creator ?? "");
  const [year, setYear] = useState(item?.year?.toString() ?? picked?.year?.toString() ?? "");
  const [rating, setRating] = useState<number | null>(item?.rating ?? null);
  const [visibility, setVisibility] = useState<ItemVisibility>(item?.visibility ?? "inherit");
  const [notes, setNotes] = useState(item?.notes ?? "");
  const [error, setError] = useState("");

  // Cover handling. For an existing item the cover changes immediately; for a new item a
  // chosen file is uploaded right after the item is created.
  const [coverUrl, setCoverUrl] = useState<string | null>(item?.coverUrl ?? null);
  const [pendingFile, setPendingFile] = useState<File | null>(null);
  const [pendingPreview, setPendingPreview] = useState<string | null>(null);
  const fileInput = useRef<HTMLInputElement>(null);

  useEffect(() => {
    if (!pendingFile) return setPendingPreview(null);
    const url = URL.createObjectURL(pendingFile);
    setPendingPreview(url);
    return () => URL.revokeObjectURL(url);
  }, [pendingFile]);

  const refresh = () => {
    qc.invalidateQueries({ queryKey: ["items", collection.id] });
    qc.invalidateQueries({ queryKey: ["collections"] });
    qc.invalidateQueries({ queryKey: ["collection", collection.id] });
  };

  const save = useMutation({
    mutationFn: async () => {
      const y = year.trim() === "" ? null : Number(year);
      const body = { title, creator, year: y, rating, visibility, notes };
      if (item) return api.updateItem(item.id, body);
      const created = await api.createItem(collection.id, {
        ...body,
        ...(picked ? { lookup: { provider: picked.provider, id: picked.id } } : {}),
      });
      if (pendingFile) {
        try {
          return await api.uploadCover(created.id, pendingFile);
        } catch (e) {
          // The item exists now; tell the user why the cover didn't attach rather than losing the item.
          refresh();
          throw new Error(`Item saved, but the cover wasn't added: ${errMessage(e)}`);
        }
      }
      return created;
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

  const uploadNow = useMutation({
    mutationFn: (file: File) => api.uploadCover(item!.id, file),
    onSuccess: (it) => {
      setCoverUrl(it.coverUrl);
      refresh();
    },
    onError: (e) => setError(errMessage(e)),
  });
  const removeCover = useMutation({
    mutationFn: () => api.deleteCover(item!.id),
    onSuccess: (it) => {
      setCoverUrl(it.coverUrl);
      refresh();
    },
    onError: (e) => setError(errMessage(e)),
  });

  const onFile = (file: File | undefined) => {
    if (!file) return;
    setError("");
    if (item) uploadNow.mutate(file);
    else setPendingFile(file);
  };

  const inheritedLabel = collection.visibility === "public" ? "public" : "private";
  const shownCover = pendingPreview ?? coverUrl ?? (!item ? (picked?.coverUrl ?? null) : null);
  const coverBusy = uploadNow.isPending || removeCover.isPending;

  return (
    <form
      className="space-y-4"
      onSubmit={(e) => {
        e.preventDefault();
        setError("");
        save.mutate();
      }}
    >
      {onBack && (
        <button type="button" className="btn-ghost -ml-2 -mt-1" onClick={onBack}>
          ← Back to search
        </button>
      )}

      <div className="flex gap-4">
        <div className="w-24 shrink-0 space-y-2 sm:w-28">
          <div className="flex aspect-[2/3] items-center justify-center overflow-hidden rounded-lg bg-slate-200 text-3xl dark:bg-slate-800">
            {shownCover ? (
              <img
                src={shownCover}
                alt={`Cover of ${title || "this item"}`}
                referrerPolicy="no-referrer"
                className="h-full w-full object-cover"
              />
            ) : (
              <span aria-hidden>{typeIcon[collection.type]}</span>
            )}
          </div>
          <input ref={fileInput} type="file" accept="image/jpeg,image/png,image/webp,image/gif" className="sr-only" onChange={(e) => { onFile(e.target.files?.[0]); e.target.value = ""; }} aria-label="Upload cover image" />
          <button type="button" className="btn-ghost w-full border border-slate-300 px-2 py-1 text-xs dark:border-slate-700" disabled={coverBusy} onClick={() => fileInput.current?.click()}>
            {coverBusy ? "Working…" : shownCover ? "Replace cover" : "Add cover"}
          </button>
          {(coverUrl || pendingFile) && (
            <button
              type="button"
              className="btn-ghost w-full px-2 py-1 text-xs text-red-600 dark:text-red-400"
              disabled={coverBusy}
              onClick={() => (item ? removeCover.mutate() : setPendingFile(null))}
            >
              Remove cover
            </button>
          )}
        </div>

        <div className="min-w-0 flex-1 space-y-3">
          {picked && (
            <p className="rounded-lg bg-emerald-500/10 px-3 py-2 text-xs text-emerald-800 dark:text-emerald-300">
              Details and cover will be filled in from {providerLabel(picked.provider)}. Anything you type here wins.
            </p>
          )}
          <label className="block space-y-1">
            <span className="text-sm font-medium">Title</span>
            <input className="field" value={title} onChange={(e) => setTitle(e.target.value)} required maxLength={300} autoFocus={!picked} />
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
        </div>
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
