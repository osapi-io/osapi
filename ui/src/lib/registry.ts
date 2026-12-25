import type { ComponentEntry, StatusResponse } from "@/sdk/gen/schemas";

// SubRow is one row under a component card: a sub-component of the
// component, or a check that the controller made, such as its connection
// to NATS.
export type SubRow = {
  name: string;
  status: string;
  address?: string;
  url?: string;
  error?: string;
  // The page that shows more, such as the Reconcilers page.
  to?: string;
};

// subRows are the sub-components of entry, as the API sorts them.
export function subRows(entry?: ComponentEntry): SubRow[] {
  return (entry?.components ?? []).map((c) => ({
    name: c.type ?? "",
    status: c.status ?? "",
    address: c.address,
    url: c.url,
    error: c.error,
  }));
}

/**
 * controllerRows are the rows of the controller: its sub-components, then
 * each check that it made. The reconcilers are not a connection: their row
 * links to their page, for a role that lists them.
 */
export function controllerRows(
  health: StatusResponse | null | undefined,
  entry: ComponentEntry | undefined,
  seesReconcilers: boolean,
): SubRow[] {
  return [
    ...subRows(entry),
    ...(health?.checks ?? []).map((c): SubRow => {
      const loops = c.name === "reconcilers";
      return {
        name: loops ? c.name : `${c.name} (connectivity)`,
        status: c.status,
        error: c.error,
        to: loops && seesReconcilers ? "/reconcilers" : undefined,
      };
    }),
  ];
}
