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
