import { useCallback, useEffect, useState } from "react";

export type Theme = "dark" | "light";
const KEY = "shelfie-theme";

export function readTheme(): Theme {
  try {
    return localStorage.getItem(KEY) === "light" ? "light" : "dark"; // dark by default
  } catch {
    return "dark";
  }
}

export function applyTheme(t: Theme) {
  document.documentElement.classList.toggle("dark", t === "dark");
  document
    .querySelector('meta[name="theme-color"]')
    ?.setAttribute("content", t === "dark" ? "#0b1020" : "#f8fafc");
  try {
    localStorage.setItem(KEY, t);
  } catch {
    /* storage may be unavailable (private mode); the toggle still works for this session */
  }
}

export function useTheme() {
  const [theme, setTheme] = useState<Theme>(readTheme);
  useEffect(() => applyTheme(theme), [theme]);
  const toggle = useCallback(() => setTheme((t) => (t === "dark" ? "light" : "dark")), []);
  return { theme, toggle };
}
