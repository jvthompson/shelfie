import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { LookupResult } from "../api";
import LookupSearch from "./LookupSearch";

const RESULTS: LookupResult[] = [
  { provider: "tmdb", id: "movie:348", type: "movie", title: "Alien", year: 1979, creator: "", summary: "A short blurb about Alien.", coverUrl: "https://img.example/alien.jpg" },
  { provider: "tmdb", id: "movie:679", type: "movie", title: "Aliens", year: 1986, creator: "", summary: "Blurb about Aliens." },
];

const DETAILS: Record<string, unknown> = {
  "movie:348": {
    provider: "tmdb", id: "movie:348", type: "movie", title: "Alien", year: 1979, creator: "Ridley Scott",
    metadata: { runtime: 117, genres: ["Horror", "Science Fiction"], description: "The full description of Alien." },
  },
  "movie:679": {
    provider: "tmdb", id: "movie:679", type: "movie", title: "Aliens", year: 1986, creator: "James Cameron",
    metadata: { runtime: 137, genres: ["Action"], description: "The full description of Aliens." },
  },
};

/** Fakes /lookup and /lookup/details. Set failDetails to make the details call fail. */
function mockApi(opts: { failDetails?: boolean } = {}) {
  const calls: string[] = [];
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: string) => {
      calls.push(url.replace(/^\/api/, ""));
      const json = (status: number, data: unknown) => new Response(JSON.stringify(data), { status });
      if (url.startsWith("/api/lookup/details")) {
        if (opts.failDetails) return json(502, { error: "TMDB didn't respond." });
        const id = new URL(url, "http://x").searchParams.get("id")!;
        return json(200, DETAILS[id]);
      }
      if (url.startsWith("/api/lookup?")) return json(200, { results: RESULTS, errors: [] });
      return json(404, { error: "not found" });
    }),
  );
  return calls;
}

function setup(onPick = vi.fn(), onManual = vi.fn()) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(
    <QueryClientProvider client={client}>
      <LookupSearch type="movie" sources={["TMDB"]} onPick={onPick} onManual={onManual} />
    </QueryClientProvider>,
  );
  return { onPick, onManual, user: userEvent.setup() };
}

async function search(user: ReturnType<typeof userEvent.setup>, text = "alien") {
  await user.type(screen.getByLabelText("Search for an item"), text);
  await user.click(screen.getByRole("button", { name: "Search" }));
  return await screen.findByRole("list", { name: "Search results" });
}

afterEach(() => vi.unstubAllGlobals());

describe("<LookupSearch>", () => {
  it("shows results as a grid of covers with just the title, and no sidebar yet", async () => {
    mockApi();
    const { user } = setup();
    const list = await search(user);

    const tiles = within(list).getAllByRole("button");
    expect(tiles).toHaveLength(2);
    // The visible text is the title only (year and source live in the sidebar)...
    expect(within(tiles[0]).getByText("Alien")).toBeVisible();
    expect(within(tiles[1]).getByText("Aliens")).toBeVisible();
    expect(tiles[0]).not.toHaveTextContent("1979"); // no year or source badge on the tile
    expect(tiles[0]).not.toHaveTextContent("TMDB");
    // A result without artwork falls back to the placeholder icon instead of a broken image.
    expect(tiles[1].querySelector("img")).toBeNull();
    // ...but the year is still in the accessible name to tell remakes apart.
    expect(tiles[0]).toHaveAccessibleName("Alien (1979)");
    expect(tiles[0].querySelector("img")).toHaveAttribute("src", "https://img.example/alien.jpg"); // decorative image: alt=""
    expect(screen.queryByRole("complementary", { name: "Details" })).toBeNull();
    expect(tiles.every((t) => t.getAttribute("aria-pressed") === "false")).toBe(true);
  });

  it("opens a details sidebar when a title is selected", async () => {
    const calls = mockApi();
    const { user } = setup();
    const list = await search(user);
    await user.click(within(list).getByRole("button", { name: "Alien (1979)" }));

    const side = await screen.findByRole("complementary", { name: "Details" });
    expect(within(side).getByRole("heading", { name: "Alien" })).toBeVisible();
    expect(within(side).getByText(/Source: TMDB/)).toBeVisible();
    expect(within(side).getByText(/1979/)).toBeVisible();
    // Details from the second request fill in the director, runtime, genres and full description.
    expect(await within(side).findByText(/Ridley Scott/)).toBeVisible();
    expect(within(side).getByText("1h 57m")).toBeVisible();
    expect(within(side).getByRole("list", { name: "Genres and tags" })).toHaveTextContent("HorrorScience Fiction");
    expect(within(side).getByText("The full description of Alien.")).toBeVisible();
    expect(within(side).getByRole("button", { name: "Add this one" })).toBeVisible();
    expect(screen.getByRole("button", { name: "Alien (1979)" })).toHaveAttribute("aria-pressed", "true");
    expect(calls).toContain("/lookup/details?provider=tmdb&id=movie%3A348");
  });

  it("switches the sidebar when a different title is chosen", async () => {
    mockApi();
    const { user } = setup();
    const list = await search(user);
    await user.click(within(list).getByRole("button", { name: "Alien (1979)" }));
    await screen.findByText(/Ridley Scott/);

    await user.click(within(list).getByRole("button", { name: "Aliens (1986)" }));
    const side = screen.getByRole("complementary", { name: "Details" });
    expect(await within(side).findByText(/James Cameron/)).toBeVisible();
    expect(within(side).getByRole("heading", { name: "Aliens" })).toBeVisible();
    expect(within(side).queryByText(/Ridley Scott/)).toBeNull();
    expect(screen.getByRole("button", { name: "Aliens (1986)" })).toHaveAttribute("aria-pressed", "true");
    expect(screen.getByRole("button", { name: "Alien (1979)" })).toHaveAttribute("aria-pressed", "false");
  });

  it("adds the selected title, passing the director found in the details", async () => {
    mockApi();
    const { user, onPick } = setup();
    const list = await search(user);
    await user.click(within(list).getByRole("button", { name: "Alien (1979)" }));
    await screen.findByText(/Ridley Scott/);
    await user.click(screen.getByRole("button", { name: "Add this one" }));

    expect(onPick).toHaveBeenCalledTimes(1);
    expect(onPick.mock.calls[0][0]).toMatchObject({ provider: "tmdb", id: "movie:348", title: "Alien", year: 1979, creator: "Ridley Scott" });
  });

  it("still lets you add when the details can't be loaded, using the search blurb", async () => {
    mockApi({ failDetails: true });
    const { user, onPick } = setup();
    const list = await search(user);
    await user.click(within(list).getByRole("button", { name: "Alien (1979)" }));

    const side = screen.getByRole("complementary", { name: "Details" });
    expect(await within(side).findByText("Couldn’t load more details.")).toBeVisible();
    expect(within(side).getByText("A short blurb about Alien.")).toBeVisible();
    await user.click(within(side).getByRole("button", { name: "Add this one" }));
    expect(onPick.mock.calls[0][0]).toMatchObject({ id: "movie:348", title: "Alien", creator: "" });
  });

  it("clears the selection when you search again", async () => {
    mockApi();
    const { user } = setup();
    const list = await search(user);
    await user.click(within(list).getByRole("button", { name: "Alien (1979)" }));
    await screen.findByRole("complementary", { name: "Details" });

    await user.clear(screen.getByLabelText("Search for an item"));
    await user.type(screen.getByLabelText("Search for an item"), "predator");
    await user.click(screen.getByRole("button", { name: "Search" }));
    await waitFor(() => expect(screen.queryByRole("complementary", { name: "Details" })).toBeNull());
  });

  it("offers manual entry at any time", async () => {
    mockApi();
    const { user, onManual } = setup();
    await user.click(screen.getByRole("button", { name: /Enter it manually/ }));
    expect(onManual).toHaveBeenCalled();
  });
});
