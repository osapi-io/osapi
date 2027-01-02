import type { CatalogIndex } from "@/lib/catalog-index";
import { ExtensionKind, type FleetExtension } from "@/sdk/gen/schemas";

/**
 * partOf is the page of the part of an extension in the catalog: the page of
 * its behavior, of its endpoint group or of its reconciler, the Audit page,
 * which lists the sinks, for a sink type, or the Secrets page, which lists the
 * vaults, for a vault type. A behavior or a group that the catalog of this
 * controller does not have, a migration and a gohai collector have none.
 */
export function partOf(
  e: FleetExtension,
  catalog: CatalogIndex,
): string | undefined {
  const name = encodeURIComponent(e.name);
  switch (e.kind) {
    case ExtensionKind.behavior:
      return catalog.behavior(e.name) ? `/behaviors/${name}` : undefined;
    case ExtensionKind.endpoint:
      return catalog.endpoint(e.name) ? `/endpoints/${name}` : undefined;
    case ExtensionKind.reconciler:
      return `/reconcilers/${name}`;
    case ExtensionKind.sink:
      return "/audit";
    case ExtensionKind.vault:
      return "/secrets";
    default:
      return undefined;
  }
}
