import { beforeEach, describe, expect, mock, test } from "bun:test";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import type { ReactNode } from "react";
import { MemoryRouter } from "react-router-dom";
import { AuthContext, type AuthState } from "@/lib/auth-context";
import { CatalogContext } from "@/lib/catalog-context";
import { buildIndex, type CatalogIndex } from "@/lib/catalog-index";
import { testCatalog, testIndex } from "@/test/catalog";
import type { CatalogEndpoint } from "@/sdk/gen/schemas";

const admissionPath =
  "@/sdk/gen/admission-api-admission/admission-api-admission";
const realAdmission = await import(admissionPath);
// The count is the API's state count, not the length of the list.
let pending = 0;
void mock.module(admissionPath, () => ({
  ...realAdmission,
  getAdmissions: async () => ({
    status: 200,
    data: { items: [], state_counts: pending ? { pending } : {} },
  }),
}));

const healthPath = "@/sdk/gen/health-check-api-health/health-check-api-health";
const realHealth = await import(healthPath);
let failed = 0;
void mock.module(healthPath, () => ({
  ...realHealth,
  getHealthStatus: async () => ({
    status: 200,
    data: { status: "ok", jobs: { failed } },
  }),
}));

const { Sidebar } = await import("@/components/layout/sidebar");

// An endpoint group of an extension, as the catalog describes it.
const greet: CatalogEndpoint = {
  name: "acme.greet",
  title: "Greet API",
  doc: "The greetings.",
  area: "node",
  methods: [],
};

let allowed: string[] = [];
let permissions: string[] = [];
const auth = () =>
  ({
    role: { name: "r", label: "r", permissions: new Set(permissions) },
    canCall: (operation: string) => allowed.includes(operation),
  }) as unknown as AuthState;

function renderAt(path: string, catalog: CatalogIndex = testIndex) {
  const a = auth();
  return render(<Sidebar />, {
    wrapper: ({ children }: { children: ReactNode }) => (
      <MemoryRouter initialEntries={[path]}>
        <AuthContext.Provider value={a}>
          <CatalogContext.Provider value={catalog}>
            {children}
          </CatalogContext.Provider>
        </AuthContext.Provider>
      </MemoryRouter>
    ),
  });
}

const links = () =>
  screen.getAllByRole("link").map((l) => l.textContent?.replace(/\d+$/, ""));

describe("Sidebar", () => {
  beforeEach(() => {
    localStorage.clear();
    pending = 0;
    failed = 0;
  });

  test("a link shows when the role may call the operation of its page", () => {
    allowed = ["GetJobs", "GetAuditLogs"];
    permissions = ["job:read", "job:write"];
    renderAt("/");
    expect(links()).toEqual([
      "Dashboard",
      "Jobs",
      "Plans",
      "Behaviors",
      "Audit Log",
      "Roles",
    ]);
    // A group with no page goes, with its heading.
    expect(screen.queryByText("Fleet")).toBeNull();
    expect(screen.queryByText("Diagnostics")).toBeNull();
  });

  test("each endpoint group of an extension in the catalog has a link under Catalog", () => {
    allowed = [];
    permissions = [];
    renderAt("/", buildIndex({ ...testCatalog, endpoints: [greet] }));
    expect(links()).toEqual(["Dashboard", "Behaviors", "Greet API", "Roles"]);
    expect(
      screen.getByRole("link", { name: "Greet API" }).getAttribute("href"),
    ).toBe("/endpoints/acme.greet");
  });

  test("Crypto shows with the pki read of its page, not with health", () => {
    allowed = ["GetHealthStatus"];
    permissions = ["health:read"];
    const { unmount } = renderAt("/");
    expect(links()).not.toContain("Crypto");
    unmount();
    allowed = ["ListPKITLS"];
    permissions = ["pki:read"];
    renderAt("/");
    expect(links()).toContain("Crypto");
  });

  test("a read-only role does not see Plans", () => {
    allowed = ["GetJobs"];
    permissions = ["job:read"];
    renderAt("/");
    expect(links()).not.toContain("Plans");
  });

  test("the current page is marked, also under its path", () => {
    allowed = ["GetJobs"];
    permissions = ["job:read"];
    renderAt("/jobs/42");
    expect(
      screen.getByRole("link", { name: "Jobs" }).getAttribute("aria-current"),
    ).toBe("page");
    expect(
      screen
        .getByRole("link", { name: "Dashboard" })
        .getAttribute("aria-current"),
    ).toBeNull();
  });

  test("Admission and Jobs count what needs a person, and nothing at zero", async () => {
    allowed = ["GetJobs", "GetAdmissions", "GetHealthStatus"];
    permissions = ["job:read"];
    pending = 2;
    failed = 3;
    renderAt("/");
    const text = (name: RegExp) =>
      screen.getByRole("link", { name }).textContent;
    await waitFor(() => expect(text(/Admission/)).toBe("Admission2"));
    await waitFor(() => expect(text(/Jobs/)).toBe("Jobs3"));
  });

  test("no count at zero", async () => {
    allowed = ["GetJobs", "GetAdmissions", "GetHealthStatus"];
    permissions = ["job:read"];
    renderAt("/");
    await new Promise((r) => setTimeout(r, 20));
    expect(screen.getByRole("link", { name: /Admission/ }).textContent).toBe(
      "Admission",
    );
    expect(screen.getByRole("link", { name: /Jobs/ }).textContent).toBe("Jobs");
  });

  test("Collapse folds the side bar to icons, and keeps it", () => {
    allowed = [];
    permissions = [];
    const { unmount } = renderAt("/");
    expect(screen.getByText("Overview")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: /Collapse/ }));
    expect(screen.queryByText("Overview")).toBeNull();
    expect(screen.getByText("Dashboard").className).toContain("sr-only");
    unmount();
    renderAt("/");
    expect(screen.queryByText("Overview")).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: /Expand/ }));
    expect(screen.getByText("Overview")).toBeTruthy();
  });
});
