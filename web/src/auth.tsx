import { useQuery } from "@tanstack/react-query";
import { Navigate, useLocation } from "react-router-dom";
import { api, ApiError, type User } from "./api";

/** The signed-in user, `null` when signed out, `undefined` while loading. */
export function useMe(): { user: User | null | undefined; isLoading: boolean } {
  const q = useQuery({
    queryKey: ["me"],
    queryFn: async () => {
      try {
        return await api.me();
      } catch (e) {
        if (e instanceof ApiError && e.status === 401) return null;
        throw e;
      }
    },
    staleTime: 60_000,
    retry: false,
  });
  return { user: q.data, isLoading: q.isLoading };
}

/** Renders children only for signed-in users; otherwise redirects to /login. */
export function RequireAuth({ children, admin = false }: { children: React.ReactNode; admin?: boolean }) {
  const { user, isLoading } = useMe();
  const loc = useLocation();
  if (isLoading) return <p className="p-8 text-center text-slate-500">Loading…</p>;
  if (!user) return <Navigate to="/login" replace state={{ from: loc.pathname }} />;
  if (admin && !user.isAdmin) return <Navigate to="/" replace />;
  return <>{children}</>;
}
