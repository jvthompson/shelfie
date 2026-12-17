import { describeMetadata, formatRuntime } from "./itemInfo";

describe("formatRuntime", () => {
  it("formats minutes and hours", () => {
    expect(formatRuntime(45)).toBe("45 min");
    expect(formatRuntime(60)).toBe("1h");
    expect(formatRuntime(117)).toBe("1h 57m");
    expect(formatRuntime(180)).toBe("3h");
  });
});

describe("describeMetadata", () => {
  it("describes a film", () => {
    const info = describeMetadata({
      kind: "movie",
      runtime: 117,
      genres: ["Horror", "Science Fiction"],
      description: "  In space no one can hear you scream.  ",
      imdbId: "tt0078748",
    });
    expect(info.facts).toEqual(["1h 57m"]);
    expect(info.tags).toEqual(["Horror", "Science Fiction"]);
    expect(info.description).toBe("In space no one can hear you scream.");
  });

  it("describes a TV show", () => {
    const info = describeMetadata({ kind: "tv", seasons: 5, episodeRuntime: 47 });
    expect(info.facts).toEqual(["TV series", "5 seasons", "47 min per episode"]);
    expect(describeMetadata({ kind: "tv", seasons: 1 }).facts).toContain("1 season");
  });

  it("describes a book and a game", () => {
    expect(describeMetadata({ pageCount: 412, publisher: "Ace", categories: ["Fiction"] })).toMatchObject({
      facts: ["412 pages", "Ace"],
      tags: ["Fiction"],
    });
    expect(describeMetadata({ platforms: ["PC", "Switch"], genres: ["Platform", "PC"] }).tags).toEqual(["Platform", "PC", "Switch"]); // de-duplicated
  });

  it("caps subjects and ignores junk", () => {
    const subjects = Array.from({ length: 20 }, (_, i) => `s${i}`);
    expect(describeMetadata({ subjects }).tags).toHaveLength(8);
    const junk = describeMetadata({ genres: [1, null, "", "Real"], runtime: -3, pageCount: "400", description: 5, publisher: {} });
    expect(junk).toEqual({ description: "", tags: ["Real"], facts: [] });
  });

  it("handles missing metadata", () => {
    expect(describeMetadata(undefined)).toEqual({ description: "", tags: [], facts: [] });
    expect(describeMetadata(null)).toEqual({ description: "", tags: [], facts: [] });
  });
});
