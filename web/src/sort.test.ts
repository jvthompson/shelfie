import { act, renderHook } from "@testing-library/react";
import { DEFAULT_SORT, defaultOrder, orderLabel, parseSort, SORT_FIELDS, useSort } from "./sort";

describe("sort rules", () => {
  it("offers exactly the four fields, in a sensible order", () => {
    expect(SORT_FIELDS.map((f) => f.label)).toEqual(["Title", "Star rating", "Date added", "Release year"]);
  });

  it("defaults to most recently added first (the previous behaviour)", () => {
    expect(DEFAULT_SORT).toEqual({ field: "added", order: "desc" });
  });

  it("starts each field in its natural direction", () => {
    expect(defaultOrder("title")).toBe("asc");
    expect(defaultOrder("rating")).toBe("desc");
    expect(defaultOrder("added")).toBe("desc");
    expect(defaultOrder("year")).toBe("desc");
  });

  it("words the direction to suit the field", () => {
    expect(orderLabel("title", "asc")).toBe("A → Z");
    expect(orderLabel("title", "desc")).toBe("Z → A");
    expect(orderLabel("rating", "desc")).toBe("Highest first");
    expect(orderLabel("rating", "asc")).toBe("Lowest first");
    expect(orderLabel("added", "desc")).toBe("Newest first");
    expect(orderLabel("year", "asc")).toBe("Oldest first");
  });

  it("ignores malformed saved values", () => {
    expect(parseSort(null)).toEqual(DEFAULT_SORT);
    expect(parseSort("")).toEqual(DEFAULT_SORT);
    expect(parseSort("not json")).toEqual(DEFAULT_SORT);
    expect(parseSort('{"field":"bogus","order":"asc"}')).toEqual(DEFAULT_SORT);
    expect(parseSort('{"field":"title","order":"sideways"}')).toEqual(DEFAULT_SORT);
    expect(parseSort("null")).toEqual(DEFAULT_SORT);
    expect(parseSort('{"field":"title","order":"asc"}')).toEqual({ field: "title", order: "asc" });
  });
});

describe("useSort", () => {
  beforeEach(() => localStorage.clear());

  it("starts at the default", () => {
    const { result } = renderHook(() => useSort("collection:1"));
    expect(result.current[0]).toEqual(DEFAULT_SORT);
  });

  it("remembers the choice for next time", () => {
    const first = renderHook(() => useSort("collection:1"));
    act(() => first.result.current[1]({ field: "rating", order: "asc" }));
    expect(first.result.current[0]).toEqual({ field: "rating", order: "asc" });
    first.unmount();

    const again = renderHook(() => useSort("collection:1"));
    expect(again.result.current[0]).toEqual({ field: "rating", order: "asc" });
  });

  it("keeps a separate choice per collection", () => {
    const a = renderHook(() => useSort("collection:1"));
    act(() => a.result.current[1]({ field: "title", order: "desc" }));
    const b = renderHook(() => useSort("collection:2"));
    expect(b.result.current[0]).toEqual(DEFAULT_SORT);
    expect(a.result.current[0]).toEqual({ field: "title", order: "desc" });
  });

  it("switches to the new collection's saved choice when the key changes", () => {
    localStorage.setItem("shelfie-sort:collection:2", JSON.stringify({ field: "year", order: "asc" }));
    const { result, rerender } = renderHook(({ k }) => useSort(k), { initialProps: { k: "collection:1" } });
    expect(result.current[0]).toEqual(DEFAULT_SORT);
    rerender({ k: "collection:2" });
    expect(result.current[0]).toEqual({ field: "year", order: "asc" });
    rerender({ k: "collection:1" });
    expect(result.current[0]).toEqual(DEFAULT_SORT);
  });

  it("recovers from corrupt saved data", () => {
    localStorage.setItem("shelfie-sort:collection:1", "{{{");
    expect(renderHook(() => useSort("collection:1")).result.current[0]).toEqual(DEFAULT_SORT);
  });

  it("still works when storage is unavailable", () => {
    const broken = vi.spyOn(Storage.prototype, "getItem").mockImplementation(() => {
      throw new Error("denied");
    });
    const failSet = vi.spyOn(Storage.prototype, "setItem").mockImplementation(() => {
      throw new Error("denied");
    });
    const { result } = renderHook(() => useSort("collection:1"));
    expect(result.current[0]).toEqual(DEFAULT_SORT);
    act(() => result.current[1]({ field: "title", order: "asc" }));
    expect(result.current[0]).toEqual({ field: "title", order: "asc" }); // applies for this visit
    broken.mockRestore();
    failSet.mockRestore();
  });
});
