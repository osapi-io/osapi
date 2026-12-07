import { describe, expect, mock, test } from "bun:test";
import { fireEvent, render, screen } from "@testing-library/react";
import { RunBar } from "@/components/domain/run-bar";

describe("RunBar", () => {
  test("Run again clears the results, then runs the plan", () => {
    const calls: string[] = [];
    render(
      <RunBar
        summary="1 ran"
        ready
        running={false}
        hasRun
        onRun={() => calls.push("run")}
        onReset={() => calls.push("reset")}
        onClear={() => calls.push("clear")}
      />,
    );
    fireEvent.click(screen.getByText("Run again"));
    expect(calls).toEqual(["reset", "run"]);
  });

  test("Run again waits while the plan runs", () => {
    const onRun = mock(() => {});
    render(
      <RunBar
        summary="1 ran"
        ready
        running
        hasRun
        onRun={onRun}
        onReset={() => {}}
        onClear={() => {}}
      />,
    );
    fireEvent.click(screen.getByText("Run again"));
    expect(onRun).not.toHaveBeenCalled();
  });

  test("Clear clears the plan, and runs nothing", () => {
    const onRun = mock(() => {});
    const onClear = mock(() => {});
    render(
      <RunBar
        summary="1 ran"
        ready
        running={false}
        hasRun
        onRun={onRun}
        onReset={() => {}}
        onClear={onClear}
      />,
    );
    fireEvent.click(screen.getByText("Clear"));
    expect(onClear).toHaveBeenCalled();
    expect(onRun).not.toHaveBeenCalled();
  });
});
