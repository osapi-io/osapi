import { useParams } from "react-router-dom";
import { ContentArea } from "@/components/layout/content-area";
import { DetailPage } from "@/components/layout/detail-page";
import { EndpointMethodCard } from "@/components/domain/endpoint-method-card";
import { SourceTag } from "@/components/domain/source-tag";
import { EmptyState } from "@/components/ui/empty-state";
import { useCatalog } from "@/hooks/use-catalog";

/**
 * EndpointPage is the one page of each endpoint group of an extension, built
 * from its spec in the catalog: its title, what it is, where it comes from,
 * its area, and each method as a card. Raw has the spec.
 */
export function EndpointPage() {
  const { name = "" } = useParams();
  const { endpoint, areas } = useCatalog();
  const g = endpoint(name);

  if (!g) {
    return (
      <ContentArea>
        <EmptyState
          message={`The catalog has no endpoint group named "${name}".`}
        />
      </ContentArea>
    );
  }
  const area = areas.find((a) => a.name === g.area)?.label ?? g.area;

  return (
    <DetailPage
      parent={{ label: "Extensions", to: "/extensions" }}
      title={g.title}
      subtitle={
        <>
          <p className="text-text">{g.doc}</p>
          <p className="mt-1 flex flex-wrap items-center gap-x-3">
            <span className="font-mono">{g.name}</span>
            <span>Area {area}</span>
            <SourceTag source={g.source} />
          </p>
        </>
      }
      raw={g}
      tabs={[
        {
          id: "methods",
          label: "Methods",
          count: g.methods.length,
          content: (
            <div className="space-y-4">
              {g.methods.length === 0 && (
                <EmptyState message="The group has no method." />
              )}
              {g.methods.map((m) => (
                <EndpointMethodCard key={m.name} method={m} />
              ))}
            </div>
          ),
        },
      ]}
    />
  );
}
