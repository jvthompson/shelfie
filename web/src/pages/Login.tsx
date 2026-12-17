import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { Navigate, useLocation, useNavigate } from "react-router-dom";
import { api } from "../api";
import { useMe } from "../auth";
import { errMessage } from "../lib";

export default function Login() {
  const { user } = useMe();
  const cfg = useQuery({ queryKey: ["authConfig"], queryFn: api.authConfig });
  const qc = useQueryClient();
  const navigate = useNavigate();
  const loc = useLocation();
  const from = (loc.state as { from?: string } | null)?.from ?? "/";

  const [mode, setMode] = useState<"login" | "register">("login");
  const [username, setUsername] = useState("");
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  const [error, setError] = useState("");

  // The first account on a fresh server is always created through the registration form,
  // whichever tab the user is "on".
  const needsSetup = cfg.data?.needsSetup ?? false;
  const registering = mode === "register" || needsSetup;

  const submit = useMutation({
    mutationFn: () =>
      registering ? api.register(username, email, password) : api.login(username, password),
    onSuccess: (u) => {
      qc.setQueryData(["me"], u);
      navigate(from, { replace: true });
    },
    onError: (e) => setError(errMessage(e)),
  });

  if (user) return <Navigate to="/" replace />;

  const canRegister = cfg.data?.registrationOpen ?? false;

  return (
    <div className="mx-auto max-w-sm pt-6 sm:pt-12">
      <div className="mb-6 text-center">
        <div className="text-5xl" aria-hidden>📚</div>
        <h1 className="mt-2 text-2xl font-bold">{needsSetup ? "Welcome to Shelfie" : registering ? "Create your account" : "Sign in"}</h1>
        {needsSetup && (
          <p className="mt-1 text-sm text-slate-500 dark:text-slate-400">
            Create the first account. It becomes the administrator.
          </p>
        )}
      </div>

      <form
        className="card space-y-4 p-5"
        onSubmit={(e) => {
          e.preventDefault();
          setError("");
          // Switch mode only matters visually when setup is required.
          submit.mutate();
        }}
      >
        <label className="block space-y-1">
          <span className="text-sm font-medium">{registering ? "Username" : "Username or email"}</span>
          <input
            className="field"
            value={username}
            onChange={(e) => setUsername(e.target.value)}
            autoComplete="username"
            autoCapitalize="none"
            required
            autoFocus
          />
        </label>
        {registering && (
          <label className="block space-y-1">
            <span className="text-sm font-medium">Email</span>
            <input className="field" type="email" value={email} onChange={(e) => setEmail(e.target.value)} autoComplete="email" required />
          </label>
        )}
        <label className="block space-y-1">
          <span className="text-sm font-medium">Password</span>
          <input
            className="field"
            type="password"
            value={password}
            onChange={(e) => setPassword(e.target.value)}
            autoComplete={registering ? "new-password" : "current-password"}
            minLength={registering ? 8 : undefined}
            required
          />
          {registering && <span className="text-xs text-slate-500">At least 8 characters.</span>}
        </label>
        {error && (
          <p role="alert" className="text-sm text-red-600 dark:text-red-400">
            {error}
          </p>
        )}
        <button className="btn-primary w-full" disabled={submit.isPending}>
          {submit.isPending ? "Please wait…" : registering ? "Create account" : "Sign in"}
        </button>
      </form>

      {!needsSetup && (
        <p className="mt-4 text-center text-sm text-slate-500 dark:text-slate-400">
          {registering ? (
            <>
              Already have an account?{" "}
              <button className="font-medium text-accent-600 hover:underline dark:text-accent-400" onClick={() => { setMode("login"); setError(""); }}>
                Sign in
              </button>
            </>
          ) : canRegister ? (
            <>
              New here?{" "}
              <button className="font-medium text-accent-600 hover:underline dark:text-accent-400" onClick={() => { setMode("register"); setError(""); }}>
                Create an account
              </button>
            </>
          ) : (
            "Registration is closed on this server."
          )}
        </p>
      )}
    </div>
  );
}
