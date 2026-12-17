import { fireEvent, render, screen } from "@testing-library/react";
import { nameOf } from "../lib";
import Avatar from "./Avatar";

const circle = (container: HTMLElement) => container.querySelector("[data-avatar]") as HTMLElement;

describe("<Avatar>", () => {
  it("shows the picture clipped to a circle, which masks the image's outer edge", () => {
    const { container } = render(<Avatar name="Alice" src="/api/u/alice/avatar?v=abc" size={64} />);
    const c = circle(container);
    expect(c).toHaveClass("rounded-full", "overflow-hidden"); // the circular mask
    expect(c).toHaveStyle({ width: "64px", height: "64px" });
    const img = c.querySelector("img")!;
    expect(img).toHaveAttribute("src", "/api/u/alice/avatar?v=abc");
    expect(img).toHaveClass("object-cover", "h-full", "w-full"); // fills the circle, cropping instead of squashing
    expect(img).toHaveAttribute("alt", ""); // decorative: the name is shown beside it
  });

  it("shows the person's initial when there is no picture", () => {
    const { container } = render(<Avatar name="alice" />);
    expect(container.querySelector("img")).toBeNull();
    expect(circle(container)).toHaveTextContent("A");
    expect(circle(container)).toHaveClass("rounded-full");
  });

  it("falls back to the initial if the picture fails to load", () => {
    const { container } = render(<Avatar name="Bob" src="/broken.jpg" />);
    fireEvent.error(container.querySelector("img")!);
    expect(container.querySelector("img")).toBeNull();
    expect(circle(container)).toHaveTextContent("B");
  });

  it("tries again when given a new picture after a failure", () => {
    const { container, rerender } = render(<Avatar name="Bob" src="/one.jpg" />);
    fireEvent.error(container.querySelector("img")!);
    expect(container.querySelector("img")).toBeNull();
    rerender(<Avatar name="Bob" src="/two.jpg" />);
    expect(container.querySelector("img")).toHaveAttribute("src", "/two.jpg");
  });

  it("handles emoji, other scripts and empty names", () => {
    const { container, rerender } = render(<Avatar name="🦊 Fox" />);
    expect(circle(container)).toHaveTextContent("🦊"); // a whole emoji, not half a surrogate pair
    rerender(<Avatar name="アリス" />);
    expect(circle(container)).toHaveTextContent("ア");
    rerender(<Avatar name="   " />);
    expect(circle(container)).toHaveTextContent("?");
  });

  it("gives the same person the same fallback color, and different people different ones", () => {
    const color = (name: string) => {
      const { container, unmount } = render(<Avatar name={name} />);
      const c = circle(container).style.backgroundColor;
      unmount();
      return c;
    };
    expect(color("alice")).toBe(color("alice"));
    expect(new Set(["alice", "bob", "carol", "dave", "erin"].map(color)).size).toBeGreaterThan(2);
  });

  it("is hidden from screen readers beside a name, and announced when it stands alone", () => {
    const { container, rerender } = render(<Avatar name="Alice" />);
    expect(circle(container)).toHaveAttribute("aria-hidden", "true");
    rerender(<Avatar name="Alice" label="Your avatar" />);
    expect(screen.getByRole("img", { name: "Your avatar" })).toBeVisible();
  });
});

describe("nameOf", () => {
  it("prefers the display name and falls back to the username", () => {
    expect(nameOf({ username: "alice", displayName: "Alice Liddell" })).toBe("Alice Liddell");
    expect(nameOf({ username: "alice", displayName: "  Alice  " })).toBe("Alice");
    expect(nameOf({ username: "alice", displayName: "" })).toBe("alice");
    expect(nameOf({ username: "alice", displayName: "   " })).toBe("alice");
    expect(nameOf({ username: "alice", displayName: null })).toBe("alice");
    expect(nameOf({ username: "alice" })).toBe("alice");
  });
});
