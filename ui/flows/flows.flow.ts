import { expect, test, type Page } from "@playwright/test";

// The flows of the UI against a real controller. just react-flows starts the
// controller of the integration suite, and gives its URL in FLOWS_URL, a
// token of the role admin in FLOWS_ADMIN_TOKEN, one of the role read in
// FLOWS_READ_TOKEN, and the host of its agent in FLOWS_HOST.
function env(name: string): string {
  const value = process.env[name];
  if (!value) {
    throw new Error(`${name} is not set: run the flows with just react-flows`);
  }
  return value;
}

const host = env("FLOWS_HOST");

/** signIn signs in with token and waits until the form is gone. */
async function signIn(page: Page, token: string) {
  await page.goto("/");
  await page.getByLabel("Bearer Token").fill(token);
  await page.getByRole("button", { name: "Sign In" }).click();
  await expect(page.getByLabel("Bearer Token")).toBeHidden();
}

/** findMethods finds the methods of the hostname behavior on the Plans page. */
async function findMethods(page: Page) {
  await page.goto("/plans");
  await page.getByPlaceholder("Find a behavior or a method").fill("hostname");
}

test("a token of the suite signs in and gets its role", async ({ page }) => {
  await signIn(page, env("FLOWS_ADMIN_TOKEN"));
  await expect(page.getByRole("heading", { name: "Dashboard" })).toBeVisible();
  await expect(
    page.getByRole("button", { name: "admin", exact: true }),
  ).toBeVisible();
});

test("the node list has the agent, and its link opens its page", async ({
  page,
}) => {
  await signIn(page, env("FLOWS_ADMIN_TOKEN"));
  await page.goto("/agents");
  await page.getByRole("link", { name: host, exact: true }).click();
  await expect(page).toHaveURL(`/agents/${host}`);
  await expect(
    page.getByRole("heading", { name: host, exact: true, level: 1 }),
  ).toBeVisible();
  await expect(page.getByText("Machine ID:")).toBeVisible();
});

/** runRead runs hostname.get on the host from the Plans page. */
async function runRead(page: Page) {
  await findMethods(page);
  await page.getByTitle(/^Add hostname\.get:/).click();
  await page.getByRole("button", { name: "Select a target" }).click();
  await page.getByRole("button", { name: host, exact: true }).click();
  await page.getByRole("button", { name: /^Run/ }).click();
  // The job goes through NATS to the agent: a slow runner needs more than 5s.
  await expect(page.locator("main")).toContainText("1 host: 1 ok", {
    timeout: 30_000,
  });
}

test("a read on the Plans page runs on the agent and shows its result", async ({
  page,
}) => {
  await signIn(page, env("FLOWS_ADMIN_TOKEN"));
  await runRead(page);
  await expect(page.locator("main")).toContainText(
    new RegExp(`name:\\s*${host}`),
  );
});

test("the Jobs page has the job of a read, and its link opens the job", async ({
  page,
}) => {
  await signIn(page, env("FLOWS_ADMIN_TOKEN"));
  await runRead(page);
  await page.goto("/jobs");
  await page.getByRole("link", { name: "hostname · get" }).first().click();
  await expect(page).toHaveURL(/\/jobs\/[^/]+$/);
  await expect(
    page.getByRole("heading", { name: "hostname · get", level: 1 }),
  ).toBeVisible();
  await expect(page.locator("main")).toContainText(host);
});

test("the Reconcilers page has the reconcilers of the controller, and a row opens its page", async ({
  page,
}) => {
  await signIn(page, env("FLOWS_ADMIN_TOKEN"));
  await page.goto("/reconcilers");
  await page.getByRole("link", { name: /^revocation\b/ }).click();
  await expect(page).toHaveURL("/reconcilers/revocation");
  await expect(page.locator("main")).toContainText("Runs on");
});

test("a write is refused for a token of the role read, with the permission that it needs", async ({
  page,
}) => {
  await signIn(page, env("FLOWS_READ_TOKEN"));
  await findMethods(page);
  const write = page.getByRole("button", { name: /^Write update/ });
  await expect(write).toBeDisabled();
  await expect(write).toHaveAttribute("title", "Needs hostname:write");
  await expect(page.getByTitle(/^Add hostname\.get:/)).toBeEnabled();
});

test("the timeline of the agent has its admission", async ({ page }) => {
  await signIn(page, env("FLOWS_ADMIN_TOKEN"));
  await page.goto(`/agents/${host}`);
  await page.getByRole("tab", { name: "Timeline" }).click();
  await expect(page.getByText("Admitted", { exact: true })).toBeVisible();
  await expect(page.getByText("by system auto_admit")).toBeVisible();
});
