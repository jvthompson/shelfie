import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useRef, useState } from "react";
import { api, type User } from "../api";
import { useMe } from "../auth";
import Avatar from "../components/Avatar";
import { errMessage, nameOf } from "../lib";
import { isIOS, useInstallPrompt } from "../pwa";
import { useTheme } from "../theme";

const MAX_AVATAR_BYTES = 8 * 1024 * 1024; // the server's limit; checked here to fail fast

/** After the account changes: update "me" and drop cached public pages that show the old name or picture. */
function useAccountUpdated() {
  const qc = useQueryClient();
  return (u: User) => {
    qc.setQueryData(["me"], u);
    for (const key of ["profile", "publicCollection", "publicItem"]) qc.invalidateQueries({ queryKey: [key] });
  };
}

function FormMessages({ error, notice }: { error?: string; notice?: string }) {
  return (
    <>
      {error && (
        <p role="alert" className="text-sm text-red-600 dark:text-red-400">
          {error}
        </p>
      )}
      {notice && (
        <p role="status" className="text-sm text-emerald-700 dark:text-emerald-400">
          {notice}
        </p>
      )}
    </>
  );
}

export default function Settings() {
  const { user } = useMe();
  if (!user) return null; // the route requires sign-in; this only covers the instant before redirecting
  return (
    <div className="mx-auto max-w-2xl space-y-5">
      <h1 className="text-2xl font-bold">Settings</h1>
      <ProfileCard user={user} />
      <EmailCard user={user} />
      <PasswordCard />
      <AppCard user={user} />
    </div>
  );
}

function ProfileCard({ user }: { user: User }) {
  const updated = useAccountUpdated();
  const fileInput = useRef<HTMLInputElement>(null);
  const [name, setName] = useState(user.displayName);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");

  const saveName = useMutation({
    mutationFn: () => api.updateAccount({ displayName: name }),
    onSuccess: (u) => {
      updated(u);
      setName(u.displayName);
      setNotice("Name saved.");
    },
    onError: (e) => setError(errMessage(e)),
  });
  const upload = useMutation({
    mutationFn: (file: File) => api.uploadAvatar(file),
    onSuccess: (u) => {
      updated(u);
      setNotice("Photo updated.");
    },
    onError: (e) => setError(errMessage(e)),
  });
  const remove = useMutation({
    mutationFn: () => api.deleteAvatar(),
    onSuccess: (u) => {
      updated(u);
      setNotice("Photo removed.");
    },
    onError: (e) => setError(errMessage(e)),
  });

  const pickFile = (file: File | undefined) => {
    setError("");
    setNotice("");
    if (!file) return;
    if (file.size > MAX_AVATAR_BYTES) {
      setError("That image is larger than 8 MB. Please choose a smaller one.");
      return;
    }
    upload.mutate(file);
  };
  const busy = upload.isPending || remove.isPending;

  return (
    <section className="card space-y-5 p-5" aria-labelledby="profile-heading">
      <h2 id="profile-heading" className="text-lg font-semibold">
        Profile
      </h2>

      <div className="flex items-center gap-4">
        <Avatar name={nameOf(user)} src={user.avatarUrl} size={96} label="Your avatar" />
        <div className="space-y-2">
          <input
            ref={fileInput}
            type="file"
            accept="image/jpeg,image/png,image/webp,image/gif"
            className="sr-only"
            aria-label="Upload avatar image"
            onChange={(e) => {
              pickFile(e.target.files?.[0]);
              e.target.value = ""; // allow choosing the same file again
            }}
          />
          <div className="flex flex-wrap gap-2">
            <button
              type="button"
              className="btn-ghost border border-slate-300 dark:border-slate-700"
              disabled={busy}
              onClick={() => fileInput.current?.click()}
            >
              {upload.isPending ? "Uploading…" : user.avatarUrl ? "Change photo" : "Upload photo"}
            </button>
            {user.avatarUrl && (
              <button
                type="button"
                className="btn-ghost text-red-600 dark:text-red-400"
                disabled={busy}
                onClick={() => {
                  setError("");
                  setNotice("");
                  remove.mutate();
                }}
              >
                Remove photo
              </button>
            )}
          </div>
          <p className="text-xs text-slate-500 dark:text-slate-400">
            JPEG, PNG, WebP or GIF, up to 8 MB. It’s cropped to a square and shown as a circle.
          </p>
        </div>
      </div>

      <form
        className="space-y-2"
        onSubmit={(e) => {
          e.preventDefault();
          setError("");
          setNotice("");
          saveName.mutate();
        }}
      >
        <label className="block space-y-1">
          <span className="text-sm font-medium">Display name</span>
          <input
            className="field"
            value={name}
            maxLength={60}
            placeholder={user.username}
            autoComplete="name"
            onChange={(e) => setName(e.target.value)}
          />
        </label>
        <p className="text-xs text-slate-500 dark:text-slate-400">
          Shown instead of your username. Your username, <strong>@{user.username}</strong>, is part of your public
          address and can’t be changed.
        </p>
        <button className="btn-primary" disabled={saveName.isPending || name.trim() === user.displayName}>
          {saveName.isPending ? "Saving…" : "Save name"}
        </button>
      </form>

      <FormMessages error={error} notice={notice} />
      <p className="text-xs text-slate-500 dark:text-slate-400">
        Your name and photo are visible to anyone who can see your public collections. Your email address never is.
      </p>
    </section>
  );
}

function EmailCard({ user }: { user: User }) {
  const updated = useAccountUpdated();
  const [email, setEmail] = useState(user.email);
  const [password, setPassword] = useState("");
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");

  const change = useMutation({
    mutationFn: () => api.updateAccount({ email, currentPassword: password }),
    onSuccess: (u) => {
      updated(u);
      setEmail(u.email);
      setPassword("");
      setNotice("Email address updated.");
    },
    onError: (e) => setError(errMessage(e)),
  });
  const unchanged = email.trim().toLowerCase() === user.email;

  return (
    <section className="card p-5" aria-labelledby="email-heading">
      <form
        className="space-y-3"
        onSubmit={(e) => {
          e.preventDefault();
          setError("");
          setNotice("");
          change.mutate();
        }}
      >
        <h2 id="email-heading" className="text-lg font-semibold">
          Email address
        </h2>
        <label className="block space-y-1">
          <span className="text-sm font-medium">Email</span>
          <input
            className="field"
            type="email"
            value={email}
            autoComplete="email"
            required
            onChange={(e) => setEmail(e.target.value)}
          />
        </label>
        <label className="block space-y-1">
          <span className="text-sm font-medium">Confirm with your password</span>
          <input
            className="field"
            type="password"
            value={password}
            autoComplete="current-password"
            onChange={(e) => setPassword(e.target.value)}
          />
        </label>
        <FormMessages error={error} notice={notice} />
        <button className="btn-primary" disabled={change.isPending || unchanged || password === ""}>
          {change.isPending ? "Saving…" : "Change email"}
        </button>
      </form>
    </section>
  );
}

function PasswordCard() {
  const [current, setCurrent] = useState("");
  const [next, setNext] = useState("");
  const [confirm, setConfirm] = useState("");
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");

  const change = useMutation({
    mutationFn: () => api.changePassword(current, next),
    onSuccess: () => {
      setCurrent("");
      setNext("");
      setConfirm("");
      setNotice("Password changed. You’ve been signed out on your other devices.");
    },
    onError: (e) => setError(errMessage(e)),
  });

  return (
    <section className="card p-5" aria-labelledby="password-heading">
      <form
        className="space-y-3"
        onSubmit={(e) => {
          e.preventDefault();
          setError("");
          setNotice("");
          if (next !== confirm) {
            setError("The new passwords don’t match.");
            return;
          }
          change.mutate();
        }}
      >
        <h2 id="password-heading" className="text-lg font-semibold">
          Password
        </h2>
        <label className="block space-y-1">
          <span className="text-sm font-medium">Current password</span>
          <input
            className="field"
            type="password"
            value={current}
            autoComplete="current-password"
            required
            onChange={(e) => setCurrent(e.target.value)}
          />
        </label>
        <label className="block space-y-1">
          <span className="text-sm font-medium">New password</span>
          <input
            className="field"
            type="password"
            value={next}
            autoComplete="new-password"
            minLength={8}
            maxLength={128}
            required
            onChange={(e) => setNext(e.target.value)}
          />
          <span className="text-xs text-slate-500 dark:text-slate-400">At least 8 characters.</span>
        </label>
        <label className="block space-y-1">
          <span className="text-sm font-medium">Confirm new password</span>
          <input
            className="field"
            type="password"
            value={confirm}
            autoComplete="new-password"
            required
            onChange={(e) => setConfirm(e.target.value)}
          />
        </label>
        <FormMessages error={error} notice={notice} />
        <button className="btn-primary" disabled={change.isPending}>
          {change.isPending ? "Changing…" : "Change password"}
        </button>
      </form>
    </section>
  );
}

function AppCard({ user }: { user: User }) {
  const { theme, toggle } = useTheme();
  const { canInstall, installed, install } = useInstallPrompt();
  return (
    <section className="card divide-y divide-slate-200 dark:divide-slate-800" aria-labelledby="app-heading">
      <h2 id="app-heading" className="sr-only">
        App
      </h2>
      <div className="flex items-center justify-between p-4">
        <div>
          <div className="font-medium">Appearance</div>
          <div className="text-sm text-slate-500 dark:text-slate-400">Currently {theme} mode</div>
        </div>
        <button className="btn-ghost border border-slate-300 dark:border-slate-700" onClick={toggle}>
          Switch to {theme === "dark" ? "light" : "dark"}
        </button>
      </div>
      <div className="flex items-center justify-between gap-4 p-4">
        <div>
          <div className="font-medium">Install Shelfie</div>
          <div className="text-sm text-slate-500 dark:text-slate-400">
            {installed
              ? "Shelfie is installed on this device."
              : canInstall
                ? "Add Shelfie to your home screen or desktop for a full-screen app."
                : isIOS()
                  ? "Tap the Share button, then “Add to Home Screen”."
                  : "Use your browser’s menu to “Install app” or “Add to Home screen”."}
          </div>
        </div>
        {canInstall && !installed && (
          <button className="btn-primary shrink-0" onClick={install}>
            Install
          </button>
        )}
      </div>
      <div className="p-4 text-sm text-slate-500 dark:text-slate-400">
        Signed in as <strong className="text-slate-700 dark:text-slate-200">@{user.username}</strong>
        {user.isAdmin && " · administrator"}
      </div>
    </section>
  );
}
