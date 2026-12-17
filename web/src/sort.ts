import { useCallback, useState } from "react";

export type SortField = "title" | "rating" | "added" | "year";
export type SortOrder = "asc" | "desc";
export interface Sort {
  field: SortField;
  order: SortOrder;
}

export const SORT_FIELDS: { value: SortField; label: string }[] = [
  { value: "title", label: "Title" },
  { value: "rating", label: "Star rating" },
  { value: "added", label: "Date added" },
  { value: "year", label: "Release year" },
];

/** What a collection shows until you choose otherwise: most recently added first. */
export const DEFAULT_SORT: Sort = { field: "added", order: "desc" };

/** The natural first direction for a field: A to Z for titles, newest or highest first otherwise. */
export function defaultOrder(field: SortField): SortOrder {
  return field === "title" ? "asc" : "desc";
}

const ORDER_LABELS: Record<SortField, { asc: string; desc: string }> = {
  title: { asc: "A → Z", desc: "Z → A" },
  rating: { asc: "Lowest first", desc: "Highest first" },
  added: { asc: "Oldest first", desc: "Newest first" },
  year: { asc: "Oldest first", desc: "Newest first" },
};

/** Words for the direction toggle, which depend on what is being sorted. */
export function orderLabel(field: SortField, order: SortOrder): string {
  return ORDER_LABELS[field][order];
}

const isField = (v: unknown): v is SortField => SORT_FIELDS.some((f) => f.value === v);
const isOrder = (v: unknown): v is SortOrder => v === "asc" || v === "desc";

/** Reads a saved sort, ignoring anything malformed or from an older version. */
export function parseSort(raw: string | null): Sort {
  if (!raw) return DEFAULT_SORT;
  try {
    const v = JSON.parse(raw) as Partial<Sort> | null;
    if (v && isField(v.field) && isOrder(v.order)) return { field: v.field, order: v.order };
  } catch {
    /* fall through to the default */
  }
  return DEFAULT_SORT;
}

const storageKey = (key: string) => `shelfie-sort:${key}`;

function load(key: string): Sort {
  try {
    return parseSort(localStorage.getItem(storageKey(key)));
  } catch {
    return DEFAULT_SORT; // storage can be unavailable (private mode)
  }
}

/**
 * The sort order for one collection, remembered in this browser. `key` identifies the
 * collection; when it changes (navigating to another collection) the saved choice is reloaded.
 */
export function useSort(key: string): [Sort, (next: Sort) => void] {
  const [state, setState] = useState(() => ({ key, sort: load(key) }));
  let current = state;
  if (state.key !== key) {
    current = { key, sort: load(key) };
    setState(current); // derive state from the new key during render, before anything uses the old one
  }
  const set = useCallback(
    (next: Sort) => {
      setState({ key, sort: next });
      try {
        localStorage.setItem(storageKey(key), JSON.stringify(next));
      } catch {
        /* the choice still applies for this visit */
      }
    },
    [key],
  );
  return [current.sort, set];
}
