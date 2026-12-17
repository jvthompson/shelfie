import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { User } from "../api";
import Settings from "./Settings";

const ALICE: User = {
  id: 1, username: "alice", email: "alice@example.com", isAdmin: false, displayName: "", avatarUrl: null,
};

interface Call {
  method: string;
  path: string;
  body: unknown;
}

/** A tiny fake of the account API. `fail` makes a route answer with an error instead. */
function mockServer(fail: Record<string, { status: number; error: string }> = {}) {
  const calls: Call[] = [];
  let user = { ...ALICE };
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: string, init?: RequestInit) => {
      const path = url.replace(/^\/api/, "");
      const method = init?.method ?? "GET";
      const body = init?.body instanceof FormData ? init.body : init?.body ? JSON.parse(String(init.body)) : undefined;
      calls.push({ method, path, body });
      const json = (status: number, data: unknown) => new Response(JSON.stringify(data), { status });
      const key = `${method} ${path}`;
      if (fail[key]) return json(fail[key].status, { error: fail[key].error });
      if (key === "GET /auth/me") return json(200, user);
      if (key === "PATCH /account") {
        const b = body as { displayName?: string; email?: string };
        user = { ...user, ...(b.displayName !== undefined && { displayName: b.displayName.trim() }), ...(b.email && { email: b.email }) };
        return json(200, user);
      }
      if (key === "PUT /account/password") return new Response(null, { status: 204 });
      if (key === "POST /account/avatar") {
        user = { ...user, avatarUrl: "/api/u/alice/avatar?v=0123456789ab" };
        return json(200, user);
      }
      if (key === "DELETE /account/avatar") {
        user = { ...user, avatarUrl: null };
        return json(200, user);
      }
      return json(404, { error: "not found" });
    }),
  );
  return calls;
}

function setup() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(
    <QueryClientProvider client={client}>
      <Settings />
    </QueryClientProvider>,
  );
  return userEvent.setup();
}

// The page renders once the signed-in user has loaded, so sections must be awaited.
const section = (name: string) => screen.findByRole("region", { name });
const sent = (calls: Call[], method: string, path: string) => calls.filter((c) => c.method === method && c.path === path);

afterEach(() => vi.unstubAllGlobals());

describe("<Settings> profile", () => {
  it("saves a display name", async () => {
    const calls = mockServer();
    const user = setup();
    const profile = await section("Profile");
    const save = await within(profile).findByRole("button", { name: "Save name" });
    expect(save).toBeDisabled(); // nothing changed yet
    await user.type(within(profile).getByLabelText("Display name"), "Alice Liddell");
    await user.click(save);

    await waitFor(() => expect(sent(calls, "PATCH", "/account")).toHaveLength(1));
    expect(sent(calls, "PATCH", "/account")[0].body).toEqual({ displayName: "Alice Liddell" });
    expect(await within(profile).findByRole("status")).toHaveTextContent("Name saved.");
    expect(within(profile).getByRole("button", { name: "Save name" })).toBeDisabled(); // saved, so nothing to save
  });

  it("explains that the username can't change and that the name is public", async () => {
    mockServer();
    setup();
    const profile = await section("Profile");
    expect(await within(profile).findByText("@alice")).toBeVisible();
    expect(within(profile).getByText(/can’t be changed/)).toBeVisible();
    expect(within(profile).getByText(/Your email address never is/)).toBeVisible();
  });

  it("uploads an avatar and can remove it", async () => {
    const calls = mockServer();
    const user = setup();
    const profile = await section("Profile");
    await within(profile).findByRole("button", { name: "Upload photo" });
    expect(within(profile).queryByRole("button", { name: "Remove photo" })).toBeNull();
    expect(screen.getByRole("img", { name: "Your avatar" })).toHaveTextContent("A"); // initials until there is a photo

    await user.upload(within(profile).getByLabelText("Upload avatar image"), new File(["x"], "me.png", { type: "image/png" }));

    await waitFor(() => expect(sent(calls, "POST", "/account/avatar")).toHaveLength(1));
    const form = sent(calls, "POST", "/account/avatar")[0].body as FormData;
    expect((form.get("file") as File).name).toBe("me.png");
    expect(await within(profile).findByRole("button", { name: "Change photo" })).toBeVisible();
    expect(screen.getByRole("img", { name: "Your avatar" }).querySelector("img")).toHaveAttribute("src", "/api/u/alice/avatar?v=0123456789ab");

    await user.click(within(profile).getByRole("button", { name: "Remove photo" }));
    await waitFor(() => expect(sent(calls, "DELETE", "/account/avatar")).toHaveLength(1));
    expect(await within(profile).findByRole("button", { name: "Upload photo" })).toBeVisible();
  });

  it("refuses an oversized image without sending it", async () => {
    const calls = mockServer();
    const user = setup();
    const profile = await section("Profile");
    await within(profile).findByRole("button", { name: "Upload photo" });
    const big = new File([new ArrayBuffer(9 * 1024 * 1024)], "huge.png", { type: "image/png" });
    await user.upload(within(profile).getByLabelText("Upload avatar image"), big);

    expect(await within(profile).findByRole("alert")).toHaveTextContent(/larger than 8 MB/);
    expect(sent(calls, "POST", "/account/avatar")).toHaveLength(0);
  });

  it("shows the server's reason when an upload is rejected", async () => {
    mockServer({ "POST /account/avatar": { status: 415, error: "file is not a supported image (JPEG, PNG, WebP or GIF)" } });
    const user = setup();
    const profile = await section("Profile");
    await within(profile).findByRole("button", { name: "Upload photo" });
    await user.upload(within(profile).getByLabelText("Upload avatar image"), new File(["x"], "me.png", { type: "image/png" }));
    expect(await within(profile).findByRole("alert")).toHaveTextContent("not a supported image");
  });
});

describe("<Settings> email", () => {
  it("needs a new address and the current password before it can be changed", async () => {
    mockServer();
    const user = setup();
    const card = await section("Email address");
    const button = await within(card).findByRole("button", { name: "Change email" });
    expect(button).toBeDisabled(); // unchanged
    const email = within(card).getByLabelText("Email");
    await user.clear(email);
    await user.type(email, "new@example.com");
    expect(button).toBeDisabled(); // still needs the password
    await user.type(within(card).getByLabelText("Confirm with your password"), "password123");
    expect(button).toBeEnabled();
  });

  it("sends the new email with the password, then clears the password", async () => {
    const calls = mockServer();
    const user = setup();
    const card = await section("Email address");
    const email = await within(card).findByLabelText("Email");
    await user.clear(email);
    await user.type(email, "new@example.com");
    await user.type(within(card).getByLabelText("Confirm with your password"), "password123");
    await user.click(within(card).getByRole("button", { name: "Change email" }));

    await waitFor(() => expect(sent(calls, "PATCH", "/account")).toHaveLength(1));
    expect(sent(calls, "PATCH", "/account")[0].body).toEqual({ email: "new@example.com", currentPassword: "password123" });
    expect(await within(card).findByRole("status")).toHaveTextContent("Email address updated.");
    expect(within(card).getByLabelText("Confirm with your password")).toHaveValue("");
  });

  it("shows why a change was refused", async () => {
    mockServer({ "PATCH /account": { status: 403, error: "current password is incorrect" } });
    const user = setup();
    const card = await section("Email address");
    const email = await within(card).findByLabelText("Email");
    await user.clear(email);
    await user.type(email, "new@example.com");
    await user.type(within(card).getByLabelText("Confirm with your password"), "wrong");
    await user.click(within(card).getByRole("button", { name: "Change email" }));
    expect(await within(card).findByRole("alert")).toHaveTextContent("current password is incorrect");
  });
});

describe("<Settings> password", () => {
  async function fill(user: ReturnType<typeof userEvent.setup>, cur: string, next: string, confirm: string) {
    const card = await section("Password");
    await user.type(await within(card).findByLabelText("Current password"), cur);
    await user.type(within(card).getByLabelText(/^New password/), next);
    await user.type(within(card).getByLabelText("Confirm new password"), confirm);
    return card;
  }

  it("won't send anything when the new passwords don't match", async () => {
    const calls = mockServer();
    const user = setup();
    const card = await fill(user, "password123", "brand-new-pass", "brand-new-typo");
    await user.click(within(card).getByRole("button", { name: "Change password" }));
    expect(await within(card).findByRole("alert")).toHaveTextContent("don’t match");
    expect(sent(calls, "PUT", "/account/password")).toHaveLength(0);
  });

  it("changes the password and clears the form", async () => {
    const calls = mockServer();
    const user = setup();
    const card = await fill(user, "password123", "brand-new-pass", "brand-new-pass");
    await user.click(within(card).getByRole("button", { name: "Change password" }));

    await waitFor(() => expect(sent(calls, "PUT", "/account/password")).toHaveLength(1));
    expect(sent(calls, "PUT", "/account/password")[0].body).toEqual({ currentPassword: "password123", newPassword: "brand-new-pass" });
    expect(await within(card).findByRole("status")).toHaveTextContent(/signed out on your other devices/);
    for (const label of [/^Current password/, /^New password/, /^Confirm new password/]) {
      expect(within(card).getByLabelText(label)).toHaveValue("");
    }
  });

  it("shows the server's reason when the current password is wrong", async () => {
    mockServer({ "PUT /account/password": { status: 403, error: "current password is incorrect" } });
    const user = setup();
    const card = await fill(user, "nope", "brand-new-pass", "brand-new-pass");
    await user.click(within(card).getByRole("button", { name: "Change password" }));
    expect(await within(card).findByRole("alert")).toHaveTextContent("current password is incorrect");
    expect(within(card).getByLabelText(/^New password/)).toHaveValue("brand-new-pass"); // kept so they can retry
  });
});
