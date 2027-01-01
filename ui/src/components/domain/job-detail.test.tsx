import { describe, expect, test } from "bun:test";
import { render, screen, within } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { JobView } from "@/components/domain/job-detail";
import type { JobDetailResponse } from "@/sdk/gen/schemas";
import { WithCatalog } from "@/test/with-catalog";

const show = (job: JobDetailResponse) =>
  render(
    <MemoryRouter>
      <WithCatalog>
        <JobView job={job} timeline={false} />
      </WithCatalog>
    </MemoryRouter>,
  );

/** The value of the pair whose label is label, as the CLI prints Label: value. */
const pair = (label: string) =>
  screen.getByText(`${label}:`).nextElementSibling?.textContent;

describe("JobView", () => {
  // osapi client job get prints Changed: no, and a CHANGED column with no
  // for a host that changed nothing. A host with no value has -.
  test.each<[boolean | null, string]>([
    [true, "yes"],
    [false, "no"],
    [null, "-"],
  ])(
    "a job with changed %p shows Changed %s, as the CLI does",
    (changed, text) => {
      show({
        id: "j-1",
        status: "completed",
        changed,
        responses: [
          { hostname: "web-01", status: "completed", changed: false },
          { hostname: "web-02", status: "completed", changed: null },
        ],
      });
      expect(pair("Changed")).toBe(text);
      const row = (host: string) =>
        within(screen.getByText(host).closest("tr")!)
          .getAllByRole("cell")
          .map((c) => c.textContent);
      expect(
        screen.getByRole("columnheader", { name: "Changed" }),
      ).toBeTruthy();
      expect(row("web-01")[2]).toBe("no");
      expect(row("web-02")[2]).toBe("-");
    },
  );
});
