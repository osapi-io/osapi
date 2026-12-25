import { describe, expect, mock, test } from "bun:test";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { ActionMenu } from "@/components/ui/action-menu";

const show = () => {
  const pause = mock(async () => {});
  const remove = mock(async () => {});
  const run = mock(() => {});
  const onRow = mock(() => {});
  render(
    <div onClick={onRow}>
      <ActionMenu
        label="Actions for web-01"
        items={[
          { label: "Pause", onSelect: pause },
          {
            label: "Run",
            onSelect: run,
            disabledReason: "Only an admin can run it",
          },
          {
            label: "Delete",
            onSelect: remove,
            danger: true,
            confirm: {
              title: "Delete web-01?",
              message: "The key is gone.",
              confirmLabel: "Delete",
            },
          },
        ]}
      />
    </div>,
  );
  const button = screen.getByRole("button", { name: "Actions for web-01" });
  return { button, pause, remove, run, onRow };
};

describe("ActionMenu", () => {
  test("a click opens the menu, and a click on the button does not reach the row", () => {
    const { button, onRow } = show();
    expect(button.getAttribute("aria-haspopup")).toBe("menu");
    expect(screen.queryByRole("menu")).toBeNull();
    fireEvent.click(button);
    expect(button.getAttribute("aria-expanded")).toBe("true");
    expect(screen.getAllByRole("menuitem").map((m) => m.textContent)).toEqual([
      "Pause",
      "Run",
      "Delete",
    ]);
    expect(onRow).not.toHaveBeenCalled();
  });

  test("an item with no confirm runs at once, and the menu closes", () => {
    const { button, pause } = show();
    fireEvent.click(button);
    fireEvent.click(screen.getByRole("menuitem", { name: "Pause" }));
    expect(pause).toHaveBeenCalledTimes(1);
    expect(screen.queryByRole("menu")).toBeNull();
  });

  test("a disabled item says why, and does nothing", () => {
    const { button, run } = show();
    fireEvent.click(button);
    const item = screen.getByRole("menuitem", { name: "Run" });
    expect(item.getAttribute("aria-disabled")).toBe("true");
    expect(item.getAttribute("title")).toBe("Only an admin can run it");
    expect(item.className).toContain("opacity-50");
    fireEvent.click(item);
    expect(run).not.toHaveBeenCalled();
  });

  test("a danger item is red, and asks before it runs", async () => {
    const { button, remove } = show();
    fireEvent.click(button);
    const item = screen.getByRole("menuitem", { name: "Delete" });
    expect(item.className).toContain("text-status-error");
    fireEvent.click(item);
    const dialog = screen.getByRole("dialog", { name: "Delete web-01?" });
    expect(dialog.textContent).toContain("The key is gone.");
    expect(remove).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole("button", { name: "Delete" }));
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    expect(remove).toHaveBeenCalledTimes(1);
  });

  test("the keyboard opens the menu, moves in it and selects", () => {
    const { button, pause } = show();
    fireEvent.keyDown(button, { key: "ArrowDown" });
    expect(screen.getByRole("menu")).toBeDefined();
    expect(button.getAttribute("aria-activedescendant")).toBe(
      screen.getByRole("menuitem", { name: "Pause" }).id,
    );
    fireEvent.keyDown(button, { key: "Enter" });
    expect(pause).toHaveBeenCalledTimes(1);
  });

  test("Esc closes the menu", () => {
    const { button } = show();
    fireEvent.click(button);
    fireEvent.keyDown(button, { key: "Escape" });
    expect(screen.queryByRole("menu")).toBeNull();
  });
});
