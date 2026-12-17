import { useMe } from "../auth";
import { useTheme } from "../theme";

export default function Settings() {
  const { user } = useMe();
  const { theme, toggle } = useTheme();
  return (
    <div className="mx-auto max-w-lg space-y-5">
      <h1 className="text-2xl font-bold">Settings</h1>
      <section className="card divide-y divide-slate-200 dark:divide-slate-800">
        <div className="flex items-center justify-between p-4">
          <div>
            <div className="font-medium">Appearance</div>
            <div className="text-sm text-slate-500 dark:text-slate-400">Currently {theme} mode</div>
          </div>
          <button className="btn-ghost border border-slate-300 dark:border-slate-700" onClick={toggle}>
            Switch to {theme === "dark" ? "light" : "dark"}
          </button>
        </div>
        <div className="p-4">
          <div className="font-medium">Account</div>
          <div className="text-sm text-slate-500 dark:text-slate-400">
            {user?.username} · {user?.email}
            {user?.isAdmin && " · administrator"}
          </div>
        </div>
      </section>
    </div>
  );
}
