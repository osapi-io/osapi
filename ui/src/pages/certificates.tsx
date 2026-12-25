import { useSearchParams } from "react-router-dom";
import { ListPage } from "@/components/layout/list-page";
import { PermissionDenied } from "@/components/layout/permission-denied";
import { useAuth } from "@/hooks/use-auth";
import { useCerts } from "@/hooks/use-certs";
import { certPath, certSource, expiresIn } from "@/lib/certs";
import { formatTime } from "@/lib/format";
import { Expiry, type PKICert } from "@/sdk/gen/schemas";

/**
 * Certificates is each certificate of the fleet, from GET /api/pki/cert,
 * the first to expire first. A chip for each expiry of the API, with its
 * count, sets ?status=. A row opens the page of the certificate. The Certificates row
 * of the Dashboard opens the list.
 */
export function Certificates() {
  const { canCall } = useAuth();
  const { certs, error } = useCerts();
  const [params] = useSearchParams();

  if (!canCall("ListPKICerts")) {
    return <PermissionDenied title="Certificates" what="the certificates" />;
  }

  const status = params.get("status");
  const expiry = (c: PKICert) => c.expiry ?? Expiry.unknown;
  const count = (s: string) => certs.filter((c) => expiry(c) === s).length;
  const rows = certs
    .filter((c) => !status || expiry(c) === status)
    .sort((a, b) => (a.days_left ?? Infinity) - (b.days_left ?? Infinity));

  return (
    <ListPage
      title="Certificates"
      description="The certificates of the controller, NATS and each agent, the first to expire first."
      filter={{
        options: Object.values(Expiry)
          .map((s) => ({ value: s, count: count(s) }))
          .filter((o) => o.count > 0),
        total: certs.length,
      }}
      error={error}
      rows={rows}
      getRowKey={(c) => `${c.hostname}/${c.component}/${c.name}`}
      status={expiry}
      statusTitle={(c) => (c.state !== "ok" ? c.state : undefined)}
      name={(c) => c.name}
      to={certPath}
      columns={[
        { header: "Host", cell: (c) => c.hostname },
        { header: "Component", cell: (c) => c.component },
        {
          header: "Expires",
          cell: (c) =>
            c.days_left === undefined ? (
              <span className="text-text-muted">-</span>
            ) : (
              <span title={c.expires && formatTime(c.expires)}>
                {expiresIn(c.days_left)}
              </span>
            ),
        },
        {
          header: "Source",
          cell: (c) => certSource(c.source),
        },
      ]}
    />
  );
}
