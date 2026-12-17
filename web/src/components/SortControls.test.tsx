import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { Sort } from "../sort";
import SortControls from "./SortControls";

function setup(value: Sort) {
  const onChange = vi.fn();
  render(<SortControls value={value} onChange={onChange} />);
  return { onChange, user: userEvent.setup() };
}

describe("<SortControls>", () => {
  it("lists the four sort fields and shows the current one", () => {
    setup({ field: "rating", order: "desc" });
    const select = screen.getByRole("combobox", { name: "Sort by" });
    expect(within(select).getAllByRole("option").map((o) => o.textContent)).toEqual([
      "Title",
      "Star rating",
      "Date added",
      "Release year",
    ]);
    expect(select).toHaveValue("rating");
  });

  it("shows the direction in words that suit the field", () => {
    const { rerender } = render(<SortControls value={{ field: "title", order: "asc" }} onChange={() => {}} />);
    expect(screen.getByRole("button", { name: /Reverse the order/ })).toHaveTextContent("↑A → Z");
    rerender(<SortControls value={{ field: "title", order: "desc" }} onChange={() => {}} />);
    expect(screen.getByRole("button", { name: /Reverse the order/ })).toHaveTextContent("↓Z → A");
    rerender(<SortControls value={{ field: "added", order: "desc" }} onChange={() => {}} />);
    expect(screen.getByRole("button", { name: /Reverse the order/ })).toHaveTextContent("↓Newest first");
    rerender(<SortControls value={{ field: "rating", order: "asc" }} onChange={() => {}} />);
    expect(screen.getByRole("button", { name: /Reverse the order/ })).toHaveTextContent("↑Lowest first");
  });

  it("describes the current order to screen readers", () => {
    setup({ field: "year", order: "desc" });
    expect(screen.getByRole("button", { name: "Order: Newest first. Reverse the order" })).toBeVisible();
  });

  it("reverses the direction without changing the field", async () => {
    const { onChange, user } = setup({ field: "rating", order: "desc" });
    await user.click(screen.getByRole("button", { name: /Reverse the order/ }));
    expect(onChange).toHaveBeenCalledWith({ field: "rating", order: "asc" });
  });

  it("reverses back the other way too", async () => {
    const { onChange, user } = setup({ field: "title", order: "asc" });
    await user.click(screen.getByRole("button", { name: /Reverse the order/ }));
    expect(onChange).toHaveBeenCalledWith({ field: "title", order: "desc" });
  });

  it("starts a newly chosen field in its natural direction", async () => {
    const { onChange, user } = setup({ field: "added", order: "asc" });
    const select = screen.getByRole("combobox", { name: "Sort by" });
    await user.selectOptions(select, "title");
    expect(onChange).toHaveBeenLastCalledWith({ field: "title", order: "asc" }); // A to Z
    await user.selectOptions(select, "rating");
    expect(onChange).toHaveBeenLastCalledWith({ field: "rating", order: "desc" }); // highest first
    await user.selectOptions(select, "year");
    expect(onChange).toHaveBeenLastCalledWith({ field: "year", order: "desc" }); // newest first
  });
});
