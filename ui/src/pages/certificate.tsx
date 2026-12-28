import type { ReactNode } from "react";
import { useParams } from "react-router-dom";
import { Timeline } from "@/components/domain/timeline";
import { DetailPage } from "@/components/layout/detail-page";
import { PermissionDenied } from "@/components/layout/permission-denied";
import { Card, CardContent } from "@/components/ui/card";
import { ErrorBanner } from "@/components/ui/error-banner";
import { KVList } from "@/components/ui/kv-list";
import { CopyText, TextLink } from "@/components/ui/text-link";
import { useAuth } from "@/hooks/use-auth";
import { unwrap, usePolling } from "@/hooks/use-polling";
import { useTimeline } from "@/hooks/use-timeline";
import { certSource, expiresIn } from "@/lib/certs";
import { formatTime } from "@/lib/format";
import { processPage } from "@/lib/reconciler";
import { getPKICert } from "@/sdk/gen/pki-api-pki-operations/pki-api-pki-operations";
import type { PKICert } from "@/sdk/gen/schemas";

/**
 * CertificatePage is one certificate at /certificates/<host>/<name>, from
 * GET /api/pki/cert/<name>?hostname=<host>, which osapi client pki cert get
 * prints: its fields, its timeline from GET /api/timeline, and the JSON of
 * the answer. An agent host keeps no audit log, so the certificate of an
 * agent has no event.
 */
export function CertificatePage() {
  const { host = "", name = "" } = useParams();
  const { canCall } = useAuth();
  const { data: c, error } = usePolling(
    async () =>
      unwrap<PKICert>(
        await getPKICert(name, { hostname: host }),
        `No certificate ${name} on ${host}`,
      ),
    [name, host],
    { enabled: canCall("GetPKICert"), intervalMs: 60000 },
  );
  const timeline = useTimeline({ certificate: name });

  if (!canCall("GetPKICert")) {
    return <PermissionDenied title={name} what="the certificate" />;
  }

  const events = timeline.items;
  const hostPage = `/agents/${encodeURIComponent(host)}`;
  // The process that holds the certificate links to its own page.
  const processTo = c && processPage(c.component, c.hostname);
  const componentLink: ReactNode = processTo ? (
    <TextLink to={processTo}>{c.component}</TextLink>
  ) : (
    c?.component
  );

  return (
    <DetailPage
      parent={{ label: "Certificates", to: "/certificates" }}
      title={name}
      status={c?.expiry}
      subtitle={c && `${c.component} on ${c.hostname}`}
      error={error}
      loading={!c && !error}
      raw={c}
      tabs={
        c
          ? [
              {
                id: "overview",
                label: "Overview",
                content: (
                  <Card>
                    <CardContent>
                      <KVList
                        pairs={[
                          ["Subject", c.subject],
                          ["Issuer", c.issuer],
                          ["Names", c.names?.join(", ")],
                          [
                            "Not before",
                            c.not_before && formatTime(c.not_before),
                          ],
                          [
                            "Not after",
                            c.expires &&
                              `${formatTime(c.expires)}${c.days_left === undefined ? "" : `, ${expiresIn(c.days_left)}`}`,
                          ],
                          [
                            "Fingerprint",
                            c.fingerprint && <CopyText value={c.fingerprint} />,
                          ],
                          ["Key", c.key],
                          ["Signature", c.signature],
                          [
                            "FIPS",
                            c.fips_approved === undefined
                              ? undefined
                              : c.fips_approved
                                ? "approved algorithms"
                                : "not approved",
                          ],
                          ["Source", certSource(c.source)],
                          ["File", c.file && <CopyText value={c.file} />],
                          [
                            "Host",
                            <TextLink to={hostPage}>{c.hostname}</TextLink>,
                          ],
                          ["Component", componentLink],
                          ["State", c.state !== "ok" ? c.state : undefined],
                        ]}
                      />
                    </CardContent>
                  </Card>
                ),
              },
              {
                id: "timeline",
                label: "Timeline",
                count: events.length,
                content: (
                  <>
                    {timeline.error && (
                      <ErrorBanner
                        message={timeline.error}
                        onRetry={() => void timeline.refresh()}
                        className="mb-4"
                      />
                    )}
                    <Timeline
                      items={events}
                      caption="The changes of the certificate in the audit log, and for NATS the rotations that people asked"
                      empty={
                        c.component === "agent"
                          ? "An agent host keeps no audit log, so its certificates have no events."
                          : "No events yet"
                      }
                    />
                  </>
                ),
              },
            ]
          : []
      }
    />
  );
}
