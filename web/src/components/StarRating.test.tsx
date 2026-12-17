import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import StarRating, { ratingFromKey, ratingFromPointer, ratingFromPosition, starFill } from "./StarRating";

describe("rating helpers", () => {
  it("maps pointer halves to half-star values", () => {
    expect(ratingFromPointer(0, true)).toBe(0.5);
    expect(ratingFromPointer(0, false)).toBe(1);
    expect(ratingFromPointer(2, true)).toBe(2.5);
    expect(ratingFromPointer(4, false)).toBe(5);
  });

  it("maps a touch position across the stars to half-star steps", () => {
    const w = 100; // five stars, 20px each, 10px per half
    expect(ratingFromPosition(0, w)).toBe(0.5);
    expect(ratingFromPosition(9, w)).toBe(0.5);
    expect(ratingFromPosition(11, w)).toBe(1);
    expect(ratingFromPosition(35, w)).toBe(2); // right half of star 2
    expect(ratingFromPosition(31, w)).toBe(2);
    expect(ratingFromPosition(29, w)).toBe(1.5);
    expect(ratingFromPosition(70, w)).toBe(3.5);
    expect(ratingFromPosition(100, w)).toBe(5);
    // dragging past either end clamps instead of overshooting
    expect(ratingFromPosition(-40, w)).toBe(0.5);
    expect(ratingFromPosition(400, w)).toBe(5);
    expect(ratingFromPosition(10, 0)).toBe(0.5);
  });

  it("fills stars in half steps", () => {
    expect([0, 1, 2, 3, 4].map((i) => starFill(3.5, i))).toEqual([1, 1, 1, 0.5, 0]);
    expect([0, 1, 2, 3, 4].map((i) => starFill(0, i))).toEqual([0, 0, 0, 0, 0]);
    expect([0, 1, 2, 3, 4].map((i) => starFill(5, i))).toEqual([1, 1, 1, 1, 1]);
  });

  it("steps by half a star with the keyboard and clamps", () => {
    expect(ratingFromKey(null, "ArrowRight")).toBe(0.5);
    expect(ratingFromKey(3, "ArrowRight")).toBe(3.5);
    expect(ratingFromKey(5, "ArrowRight")).toBe(5);
    expect(ratingFromKey(3.5, "ArrowLeft")).toBe(3);
    expect(ratingFromKey(0.5, "ArrowLeft")).toBeNull();
    expect(ratingFromKey(4, "Home")).toBeNull();
    expect(ratingFromKey(1, "End")).toBe(5);
    expect(ratingFromKey(1, "a")).toBeUndefined();
  });
});

describe("<StarRating>", () => {
  it("is read-only without onChange", () => {
    render(<StarRating value={3.5} />);
    expect(screen.getByRole("img")).toHaveAccessibleName("3.5 out of 5 stars");
    expect(screen.queryByRole("slider")).toBeNull();
    expect(screen.queryAllByRole("button")).toHaveLength(0);
  });

  it("reports unrated", () => {
    render(<StarRating value={null} />);
    expect(screen.getByRole("img")).toHaveAccessibleName("Not rated");
  });

  it("selects half and whole stars by clicking, and clears on re-click", async () => {
    const user = userEvent.setup();
    const onChange = vi.fn();
    const { rerender } = render(<StarRating value={null} onChange={onChange} />);
    await user.click(screen.getByRole("button", { name: "2.5 stars" }));
    expect(onChange).toHaveBeenLastCalledWith(2.5);
    await user.click(screen.getByRole("button", { name: "4 stars" }));
    expect(onChange).toHaveBeenLastCalledWith(4);

    rerender(<StarRating value={4} onChange={onChange} />);
    await user.click(screen.getByRole("button", { name: "4 stars" }));
    expect(onChange).toHaveBeenLastCalledWith(null);
  });

  it("is operable with the keyboard as a slider", async () => {
    const user = userEvent.setup();
    const onChange = vi.fn();
    render(<StarRating value={3} onChange={onChange} />);
    const slider = screen.getByRole("slider");
    expect(slider).toHaveAttribute("aria-valuenow", "3");
    slider.focus();
    await user.keyboard("{ArrowRight}");
    expect(onChange).toHaveBeenLastCalledWith(3.5);
    await user.keyboard("{ArrowLeft}");
    expect(onChange).toHaveBeenLastCalledWith(2.5);
    await user.keyboard("{End}");
    expect(onChange).toHaveBeenLastCalledWith(5);
  });
});
