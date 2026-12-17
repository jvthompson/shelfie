import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter } from "react-router-dom";
import Login from "./Login";

/** Fake just enough of the API: /me says signed out, /auth/config is supplied by the test. */
function mockServer(config: { needsSetup: boolean; registrationOpen: boolean }) {
  const calls: { method: string; path: string; body: unknown }[] = [];
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: string, init?: RequestInit) => {
      const path = url.replace(/^\/api/, "");
      calls.push({ method: init?.method ?? "GET", path, body: init?.body ? JSON.parse(String(init.body)) : undefined });
      const json = (status: number, data: unknown) => new Response(JSON.stringify(data), { status });
      if (path === "/auth/me") return json(401, { error: "not signed in" });
      if (path === "/auth/config") return json(200, config);
      if (path === "/auth/register" || path === "/auth/login")
        return json(200, { id: 1, username: "alice", email: "a@example.com", isAdmin: true });
      return json(404, { error: "not found" });
    }),
  );
  return calls;
}

function renderLogin() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <QueryClientProvider client={client}>
      <MemoryRouter>
        <Login />
      </MemoryRouter>
    </QueryClientProvider>,
  );
}

afterEach(() => vi.unstubAllGlobals());

describe("<Login>", () => {
  it("creates the first account on a brand-new server (regression: it used to try to log in)", async () => {
    const calls = mockServer({ needsSetup: true, registrationOpen: true });
    const user = userEvent.setup();
    renderLogin();

    expect(await screen.findByRole("heading", { name: "Welcome to Shelfie" })).toBeVisible();
    await user.type(screen.getByLabelText("Username"), "alice");
    await user.type(screen.getByLabelText("Email"), "a@example.com");
    await user.type(screen.getByLabelText(/^Password/), "password123");
    await user.click(screen.getByRole("button", { name: "Create account" }));

    await waitFor(() => expect(calls.some((c) => c.path === "/auth/register")).toBe(true));
    expect(calls.find((c) => c.path === "/auth/register")).toMatchObject({
      method: "POST",
      body: { username: "alice", email: "a@example.com", password: "password123" },
    });
    expect(calls.some((c) => c.path === "/auth/login")).toBe(false);
  });

  it("signs in on an established server", async () => {
    const calls = mockServer({ needsSetup: false, registrationOpen: true });
    const user = userEvent.setup();
    renderLogin();

    await user.type(await screen.findByLabelText("Username or email"), "alice");
    await user.type(screen.getByLabelText(/^Password/), "password123");
    await user.click(screen.getByRole("button", { name: "Sign in" }));

    await waitFor(() => expect(calls.some((c) => c.path === "/auth/login")).toBe(true));
    expect(calls.find((c) => c.path === "/auth/login")?.body).toEqual({ username: "alice", password: "password123" });
    expect(calls.some((c) => c.path === "/auth/register")).toBe(false);
  });

  it("offers registration only when it is open", async () => {
    mockServer({ needsSetup: false, registrationOpen: false });
    renderLogin();
    expect(await screen.findByText("Registration is closed on this server.")).toBeVisible();
    expect(screen.queryByRole("button", { name: "Create an account" })).toBeNull();
  });

  it("lets a visitor switch to registration when it is open", async () => {
    const calls = mockServer({ needsSetup: false, registrationOpen: true });
    const user = userEvent.setup();
    renderLogin();
    await user.click(await screen.findByRole("button", { name: "Create an account" }));
    await user.type(screen.getByLabelText("Username"), "bob");
    await user.type(screen.getByLabelText("Email"), "b@example.com");
    await user.type(screen.getByLabelText(/^Password/), "password123");
    await user.click(screen.getByRole("button", { name: "Create account" }));
    await waitFor(() => expect(calls.some((c) => c.path === "/auth/register")).toBe(true));
  });
});
