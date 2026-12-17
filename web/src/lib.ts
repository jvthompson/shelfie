import type { CollectionType } from "./api";

export const typeLabel: Record<CollectionType, string> = {
  book: "Books",
  movie: "Movies & TV",
  game: "Games",
  custom: "Custom",
};

export const typeIcon: Record<CollectionType, string> = {
  book: "📚",
  movie: "🎬",
  game: "🎮",
  custom: "🗂️",
};

export function errMessage(e: unknown): string {
  return e instanceof Error ? e.message : "Something went wrong";
}

/** The name to show for a person: their display name if they set one, otherwise their username. */
export function nameOf(u: { username: string; displayName?: string | null }): string {
  return u.displayName?.trim() || u.username;
}
