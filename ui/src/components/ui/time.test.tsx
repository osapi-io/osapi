import { describe, expect, test } from "bun:test";
import { render } from "@testing-library/react";
import { Time } from "@/components/ui/time";
import { formatTime } from "@/lib/format";

describe("Time", () => {
  test("how long ago, with the time and the time zone in its tooltip", () => {
    const at = new Date(Date.now() - 4 * 60_000 - 5_000).toISOString();
    const { container } = render(<Time value={at} />);
    const time = container.querySelector("time")!;
    expect(time.textContent).toBe("4m ago");
    expect(time.getAttribute("dateTime")).toBe(at);
    const zone = Intl.DateTimeFormat().resolvedOptions().timeZone;
    expect(time.getAttribute("title")).toBe(`${formatTime(at)} ${zone}`);
  });

  test("absolute shows the time, with how long ago and the zone in its tooltip", () => {
    const at = new Date(Date.now() - 4 * 60_000 - 5_000).toISOString();
    const { container } = render(<Time value={at} absolute />);
    const time = container.querySelector("time")!;
    expect(time.textContent).toBe(formatTime(at));
    const zone = Intl.DateTimeFormat().resolvedOptions().timeZone;
    expect(time.getAttribute("title")).toBe(`4m ago, ${zone}`);
  });

  test.each<[string, string | undefined, string]>([
    ["no time is a gray dash", undefined, "-"],
    ["a time that does not parse shows as it is", "soon", "soon"],
  ])("%s", (_, value, want) => {
    const { container } = render(<Time value={value} />);
    expect(container.querySelector("time")).toBeNull();
    expect(container.textContent).toBe(want);
  });
});
