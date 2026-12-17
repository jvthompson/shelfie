// Typed client for the Shelfie JSON API.

export type CollectionType = "book" | "movie" | "game" | "custom";
export type CollectionVisibility = "public" | "private";
export type ItemVisibility = "inherit" | "public" | "private";

export interface User {
  id: number;
  username: string;
  email: string;
  isAdmin: boolean;
  /** Shown instead of the username when set. */
  displayName: string;
  avatarUrl: string | null;
}

export interface Collection {
  id: number;
  name: string;
  slug: string;
  description: string;
  type: CollectionType;
  visibility: CollectionVisibility;
  fieldDefs: unknown[];
  itemCount: number;
  createdAt: string;
}

export interface Item {
  id: number;
  collectionId: number;
  title: string;
  year: number | null;
  creator: string;
  externalIds: Record<string, unknown>;
  metadata: Record<string, unknown>;
  notes?: string;
  rating: number | null;
  visibility: ItemVisibility;
  effectiveVisibility: CollectionVisibility;
  addedAt: string;
  coverUrl: string | null;
}

export interface LookupResult {
  provider: string;
  id: string;
  type: CollectionType;
  title: string;
  year: number | null;
  creator: string;
  summary?: string;
  coverUrl?: string; // small thumbnail, for the result list only
}

/** Full details for one search result, fetched when it is selected in the add-item dialog. */
export interface LookupDetails {
  provider: string;
  id: string;
  type: CollectionType;
  title: string;
  year: number | null;
  creator: string;
  summary?: string;
  metadata: Record<string, unknown>;
}

export type LookupConfig = Record<"book" | "movie" | "game", { name: string; label: string }[]>;

export interface PublicUser {
  id: number;
  username: string;
  displayName: string;
  avatarUrl: string | null;
}

export class ApiError extends Error {
  status: number;
  constructor(status: number, message: string) {
    super(message);
    this.status = status;
  }
}

/** fetch() rejects with an unhelpful TypeError when offline or the server is unreachable. */
function networkError(): never {
  throw new ApiError(0, "Can’t reach the server. Check your connection and try again.");
}

async function request<T>(method: string, path: string, body?: unknown): Promise<T> {
  const res = await fetch(`/api${path}`, {
    method,
    headers: body === undefined ? undefined : { "Content-Type": "application/json" },
    body: body === undefined ? undefined : JSON.stringify(body),
    credentials: "same-origin",
  }).catch(networkError);
  if (res.status === 204) return undefined as T;
  let data: unknown = null;
  try {
    data = await res.json();
  } catch {
    /* empty or non-JSON body */
  }
  if (!res.ok) {
    const msg = (data as { error?: string } | null)?.error ?? `Request failed (${res.status})`;
    throw new ApiError(res.status, msg);
  }
  return data as T;
}

const get = <T>(p: string) => request<T>("GET", p);
const post = <T>(p: string, b?: unknown) => request<T>("POST", p, b ?? {});
const patch = <T>(p: string, b: unknown) => request<T>("PATCH", p, b);
const put = <T>(p: string, b: unknown) => request<T>("PUT", p, b);
const del = (p: string) => request<void>("DELETE", p);

async function upload<T>(path: string, file: File): Promise<T> {
  const form = new FormData();
  form.append("file", file);
  const res = await fetch(`/api${path}`, { method: "POST", body: form, credentials: "same-origin" }).catch(networkError);
  const data = await res.json().catch(() => null);
  if (!res.ok) throw new ApiError(res.status, (data as { error?: string } | null)?.error ?? `Upload failed (${res.status})`);
  return data as T;
}

export interface ItemInput {
  title?: string;
  year?: number | null;
  creator?: string;
  notes?: string;
  rating?: number | null;
  visibility?: ItemVisibility;
  externalIds?: Record<string, unknown>;
  metadata?: Record<string, unknown>;
  /** Create only: enrich from a provider record; the server fetches details and the cover. */
  lookup?: { provider: string; id: string };
}

export interface ListParams {
  q?: string;
  sort?: string;
  order?: "asc" | "desc";
}

const qs = (p: ListParams) => {
  const s = new URLSearchParams();
  if (p.q) s.set("q", p.q);
  if (p.sort) s.set("sort", p.sort);
  if (p.order) s.set("order", p.order);
  const str = s.toString();
  return str ? `?${str}` : "";
};

export const api = {
  authConfig: () => get<{ registrationOpen: boolean; needsSetup: boolean }>("/auth/config"),
  me: () => get<User>("/auth/me"),
  login: (username: string, password: string) => post<User>("/auth/login", { username, password }),
  register: (username: string, email: string, password: string) =>
    post<User>("/auth/register", { username, email, password }),
  logout: () => post<void>("/auth/logout"),

  updateAccount: (b: { displayName?: string; email?: string; currentPassword?: string }) =>
    patch<User>("/account", b),
  changePassword: (currentPassword: string, newPassword: string) =>
    put<void>("/account/password", { currentPassword, newPassword }),
  uploadAvatar: (file: File) => upload<User>("/account/avatar", file),
  deleteAvatar: () => request<User>("DELETE", "/account/avatar"),

  collections: () => get<Collection[]>("/collections"),
  collection: (id: number) => get<Collection>(`/collections/${id}`),
  createCollection: (c: {
    name: string;
    type: CollectionType;
    visibility: CollectionVisibility;
    description?: string;
  }) => post<Collection>("/collections", c),
  updateCollection: (
    id: number,
    c: Partial<Pick<Collection, "name" | "description" | "visibility">>,
  ) => patch<Collection>(`/collections/${id}`, c),
  deleteCollection: (id: number) => del(`/collections/${id}`),

  items: (collectionId: number, p: ListParams = {}) =>
    get<Item[]>(`/collections/${collectionId}/items${qs(p)}`),
  createItem: (collectionId: number, i: ItemInput) =>
    post<Item>(`/collections/${collectionId}/items`, i),
  updateItem: (id: number, i: ItemInput) => patch<Item>(`/items/${id}`, i),
  deleteItem: (id: number) => del(`/items/${id}`),
  uploadCover: (id: number, file: File) => upload<Item>(`/items/${id}/cover`, file),
  deleteCover: (id: number) => request<Item>("DELETE", `/items/${id}/cover`),

  lookupConfig: () => get<LookupConfig>("/lookup/config"),
  lookupDetails: (provider: string, id: string) =>
    get<LookupDetails>(`/lookup/details?${new URLSearchParams({ provider, id })}`),
  lookup: (type: CollectionType, q: string) =>
    get<{ results: LookupResult[]; errors: { provider: string; message: string }[] }>(
      `/lookup?${new URLSearchParams({ type, q })}`,
    ),

  publicProfile: (username: string) =>
    get<{
      user: PublicUser;
      collections: Collection[];
      items: (Item & { collectionType: CollectionType })[];
    }>(`/u/${encodeURIComponent(username)}`),
  publicCollection: (username: string, slug: string, p: ListParams = {}) =>
    get<{ user: PublicUser; collection: Collection; items: Item[] }>(
      `/u/${encodeURIComponent(username)}/collections/${encodeURIComponent(slug)}${qs(p)}`,
    ),
  publicItem: (username: string, id: number) =>
    get<{ user: PublicUser; item: Item }>(`/u/${encodeURIComponent(username)}/items/${id}`),

  adminSettings: () => get<{ registrationOpen: boolean }>("/admin/settings"),
  setRegistrationOpen: (registrationOpen: boolean) =>
    put<{ registrationOpen: boolean }>("/admin/settings", { registrationOpen }),
  adminUsers: () => get<User[]>("/admin/users"),
  deleteUser: (id: number) => del(`/admin/users/${id}`),
};
