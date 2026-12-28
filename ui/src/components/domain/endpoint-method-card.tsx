import { Check, Lock } from "lucide-react";
import { Card } from "@/components/ui/card";
import { DataTable } from "@/components/ui/data-table";
import { KVList } from "@/components/ui/kv-list";
import { Text } from "@/components/ui/text";
import { useAuth } from "@/hooks/use-auth";
import { permitted } from "@/lib/permissions";
import type {
  CatalogColumn,
  CatalogEndpointMethod,
  CatalogField,
} from "@/sdk/gen/schemas";

/**
 * EndpointMethodCard is one method of an endpoint group of an extension, from
 * its spec in the catalog: its route, what it does, its operationId, its
 * permission against the role of the viewer, the fields of its input and
 * the fields of its output.
 */
export function EndpointMethodCard({
  method: m,
}: {
  method: CatalogEndpointMethod;
}) {
  const { can, role } = useAuth();
  const allowed = permitted(m.permission, can);

  return (
    <Card id={`method-${m.name}`} className="scroll-mt-24">
      <div className="flex flex-wrap items-baseline gap-x-3">
        <h3 className="font-mono text-sm font-semibold text-white">
          {m.http_method} <span className="font-normal">{m.path}</span>
        </h3>
        <span className="font-mono text-xs text-text-muted">{m.name}</span>
      </div>
      <Text as="p" size="body" className="mt-0.5">
        {m.doc}
      </Text>
      {m.long && (
        <Text variant="muted" as="p" className="mt-2 max-w-[80ch]">
          {m.long}
        </Text>
      )}

      <div className="mt-3 space-y-3">
        <KVList
          className="gap-y-1.5"
          pairs={[
            ["Operation", <span className="font-mono">{m.operation}</span>],
            [
              "Permission",
              m.permission ? (
                <span className="flex flex-wrap items-center gap-2">
                  <span className="font-mono">{m.permission}</span>
                  <span className="inline-flex items-center gap-1 text-text-muted">
                    {allowed ? (
                      <Check className="h-3 w-3" />
                    ) : (
                      <Lock className="h-3 w-3" />
                    )}
                    your role, {role.label},{" "}
                    {allowed ? "has it" : "does not have it"}
                  </span>
                </span>
              ) : (
                <span className="text-text-muted">none: it is public</span>
              ),
            ],
          ]}
        />

        <div>
          <Text variant="label" as="p" className="mb-1">
            Input
          </Text>
          <DataTable<CatalogField>
            compact
            rows={m.fields}
            getRowKey={(f) => `${f.in}.${f.name}`}
            empty="It takes no input."
            columns={[
              {
                header: "Field",
                cell: (f) => (
                  <span className="font-mono">
                    {f.name}
                    {f.required && <span title="Required">*</span>}
                  </span>
                ),
              },
              { header: "In", cell: (f) => f.in },
              { header: "Kind", cell: (f) => f.kind },
              {
                header: "Doc",
                cell: (f) =>
                  f.options?.length
                    ? `${f.doc} One of ${f.options.join(", ")}.`
                    : f.doc,
              },
            ]}
          />
        </div>

        <div>
          <Text variant="label" as="p" className="mb-1">
            Output
          </Text>
          <DataTable<CatalogColumn>
            compact
            rows={m.columns}
            getRowKey={(c) => c.name}
            empty="It answers no fields."
            columns={[
              {
                header: "Field",
                cell: (c) => <span className="font-mono">{c.name}</span>,
              },
              { header: "Label", cell: (c) => c.label },
              { header: "Kind", cell: (c) => c.kind },
              { header: "Doc", cell: (c) => c.doc },
            ]}
          />
        </div>
      </div>
    </Card>
  );
}
