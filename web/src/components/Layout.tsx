import { useMutation, useQueryClient } from "@tanstack/react-query";
import { Link, NavLink, Outlet, useNavigate } from "react-router-dom";
import { api } from "../api";
import Avatar from "./Avatar";
import { useMe } from "../auth";
import { useOnline } from "../pwa";
import { useTheme } from "../theme";
import { nameOf } from "../lib";

function ThemeToggle() {
  const { theme, toggle } = useTheme();
  return (
    <button
      className="btn-ghost px-2.5"
      onClick={toggle}
      aria-label={theme === "dark" ? "Switch to light mode" : "Switch to dark mode"}
      title={theme === "dark" ? "Light mode" : "Dark mode"}
    >
      {theme === "dark" ? "☀️" : "🌙"}
    </button>
  );
}

const navClass = ({ isActive }: { isActive: boolean }) =>
  `rounded-lg px-3 py-2 text-sm font-medium ${
    isActive
      ? "bg-slate-200 dark:bg-slate-800"
      : "text-slate-600 hover:bg-slate-200/60 dark:text-slate-300 dark:hover:bg-slate-800/70"
  }`;

export default function Layout() {
  const { user } = useMe();
  const online = useOnline();
  const qc = useQueryClient();
  const navigate = useNavigate();
  const logout = useMutation({
    mutationFn: api.logout,
    onSuccess: () => {
      qc.clear();
      navigate("/login");
    },
  });

  return (
    <div className="flex min-h-dvh flex-col">
      <header className="safe-top sticky top-0 z-20 border-b border-slate-200 bg-white/85 backdrop-blur dark:border-slate-800 dark:bg-slate-950/85">
        <div className="mx-auto flex h-14 max-w-6xl items-center gap-2 px-4">
          <Link to="/" className="mr-2 flex items-center gap-2 text-lg font-bold">
            <span aria-hidden>📚</span> Shelfie
          </Link>
          {user && (
            <nav className="hidden items-center gap-1 sm:flex" aria-label="Main">
              <NavLink to="/" end className={navClass}>
                My shelves
              </NavLink>
              <NavLink to={`/u/${user.username}`} className={navClass}>
                My public profile
              </NavLink>
              {user.isAdmin && (
                <NavLink to="/admin" className={navClass}>
                  Admin
                </NavLink>
              )}
            </nav>
          )}
          <div className="ml-auto flex items-center gap-1">
            <ThemeToggle />
            {user ? (
              <>
                <Link to="/settings" className="rounded-full p-1" aria-label="Account settings" title="Account settings">
                  <Avatar name={nameOf(user)} src={user.avatarUrl} size={32} />
                </Link>
                <button className="btn-ghost hidden sm:inline-flex" onClick={() => logout.mutate()}>
                  Sign out
                </button>
              </>
            ) : (
              <Link to="/login" className="btn-primary">
                Sign in
              </Link>
            )}
          </div>
        </div>
      </header>

      {!online && (
        <div role="status" className="bg-amber-500/20 px-4 py-2 text-center text-sm text-amber-900 dark:text-amber-200">
          You’re offline. Shelves load when you’re back online.
        </div>
      )}

      <main className="mx-auto w-full max-w-6xl flex-1 px-4 py-6 pb-24 sm:pb-8">
        <Outlet />
      </main>

      {user && (
        <nav
          aria-label="Main"
          className="safe-bottom fixed inset-x-0 bottom-0 z-20 grid grid-cols-4 border-t border-slate-200 bg-white/95 text-xs backdrop-blur sm:hidden dark:border-slate-800 dark:bg-slate-950/95"
        >
          <MobileTab to="/" end icon="📚" label="Shelves" />
          <MobileTab to={`/u/${user.username}`} icon="🌐" label="Profile" />
          <MobileTab to="/settings" icon="⚙️" label="Settings" />
          {user.isAdmin ? (
            <MobileTab to="/admin" icon="🛡️" label="Admin" />
          ) : (
            <button className="flex flex-col items-center gap-0.5 py-2.5 text-slate-500" onClick={() => logout.mutate()}>
              <span aria-hidden className="text-lg">🚪</span>
              Sign out
            </button>
          )}
        </nav>
      )}
    </div>
  );
}

function MobileTab({ to, icon, label, end }: { to: string; icon: string; label: string; end?: boolean }) {
  return (
    <NavLink
      to={to}
      end={end}
      className={({ isActive }) =>
        `flex flex-col items-center gap-0.5 py-2.5 ${isActive ? "text-accent-500" : "text-slate-500"}`
      }
    >
      <span aria-hidden className="text-lg">{icon}</span>
      {label}
    </NavLink>
  );
}
