import { describe, expect, mock, test } from "bun:test";
import { fireEvent, render, screen } from "@testing-library/react";
import { Modal } from "@/components/ui/modal";

const show = (onClose = mock(() => {})) => {
  render(
    <>
      <button type="button">outside</button>
      <Modal open onClose={onClose} title="Delete key">
        <button type="button">first</button>
        <button type="button">last</button>
      </Modal>
    </>,
  );
  return onClose;
};

describe("Modal", () => {
  test("is a modal dialog named by its title, with focus in it", () => {
    show();
    const dialog = screen.getByRole("dialog", { name: "Delete key" });
    expect(dialog.getAttribute("aria-modal")).toBe("true");
    expect(document.activeElement).toBe(dialog);
  });

  test.each<[string, (d: HTMLElement) => void]>([
    ["Esc closes it", (d) => fireEvent.keyDown(d, { key: "Escape" })],
    [
      "the labeled close button closes it",
      () => fireEvent.click(screen.getByRole("button", { name: "Close" })),
    ],
  ])("%s", (_, act) => {
    const onClose = show();
    act(screen.getByRole("dialog"));
    expect(onClose).toHaveBeenCalledTimes(1);
  });

  test.each<[string, string, boolean, string]>([
    ["Tab from the last control goes to the first", "last", false, "Close"],
    [
      "Shift+Tab from the first control goes to the last",
      "Close",
      true,
      "last",
    ],
  ])("%s", (_, from, shiftKey, to) => {
    show();
    const start = screen.getByRole("button", { name: from });
    start.focus();
    fireEvent.keyDown(start, { key: "Tab", shiftKey });
    expect(document.activeElement).toBe(
      screen.getByRole("button", { name: to }),
    );
  });

  test("shows nothing when it is not open", () => {
    render(
      <Modal open={false} onClose={() => {}} title="Delete key">
        body
      </Modal>,
    );
    expect(screen.queryByRole("dialog")).toBeNull();
  });
});
