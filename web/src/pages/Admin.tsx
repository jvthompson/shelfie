import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { api } from "../api";
import { useMe } from "../auth";
import { errMessage } from "../lib";

export default function Admin() {
  const { user: me } = useMe();
  const qc = useQueryClient();
  const settings = useQuery({ queryKey: ["adminSettings"], queryFn: api.adminSettings });
  const users = useQuery({ queryKey: ["adminUsers"], queryFn: api.adminUsers });

  const toggle = useMutation({
    mutationFn: (open: boolean) => api.setRegistrationOpen(open),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ["adminSettings"] });
      qc.invalidateQueries({ queryKey: ["authConfig"] });
    },
  });
  const remove = useMutation({
    mutationFn: (id: number) => api.deleteUser(id),
    onSuccess: () => qc.invalidateQueries({ queryKey: ["adminUsers"] }),
  });

  return (
    <div className="mx-auto max-w-2xl space-y-6">
      <h1 className="text-2xl font-bold">Administration</h1>

      <section className="card flex items-center justify-between gap-4 p-4">
        <div>
          <div className="font-medium">Open registration</div>
          <div className="text-sm text-slate-500 dark:text-slate-400">
            When off, nobody new can create an account.
          </div>
        </div>
        <label className="relative inline-flex cursor-pointer items-center">
          <input
            type="checkbox"
            role="switch"
            className="peer sr-only"
            checked={settings.data?.registrationOpen ?? false}
            disabled={!settings.data || toggle.isPending}
            onChange={(e) => toggle.mutate(e.target.checked)}
            aria-label="Open registration"
          />
          <span className="h-6 w-11 rounded-full bg-slate-300 transition peer-checked:bg-accent-500 peer-focus-visible:ring-2 peer-focus-visible:ring-accent-500/50 dark:bg-slate-700" />
          <span className="absolute left-0.5 top-0.5 h-5 w-5 rounded-full bg-white transition peer-checked:translate-x-5" />
        </label>
      </section>

      <section className="space-y-2">
        <h2 className="text-lg font-semibold">Users</h2>
        {users.error && <p role="alert" className="text-red-600">{errMessage(users.error)}</p>}
        {remove.error && <p role="alert" className="text-red-600">{errMessage(remove.error)}</p>}
        <ul className="card divide-y divide-slate-200 dark:divide-slate-800">
          {users.data?.map((u) => (
            <li key={u.id} className="flex items-center justify-between gap-3 p-3">
              <div className="min-w-0">
                <div className="truncate font-medium">
                  {u.username} {u.isAdmin && <span className="ml-1 rounded-full bg-accent-500/20 px-2 py-0.5 text-[11px]">admin</span>}
                </div>
                <div className="truncate text-sm text-slate-500 dark:text-slate-400">{u.email}</div>
              </div>
              {u.id !== me?.id && (
                <button
                  className="btn-ghost text-red-600 dark:text-red-400"
                  disabled={remove.isPending}
                  onClick={() =>
                    window.confirm(`Delete ${u.username} and ALL of their collections? This can’t be undone.`) &&
                    remove.mutate(u.id)
                  }
                >
                  Delete
                </button>
              )}
            </li>
          ))}
        </ul>
      </section>
    </div>
  );
}
