import type { ReactNode } from "react";
import { useParams } from "react-router-dom";
import { Timeline, type TimelineItem } from "@/components/domain/timeline";
import { DetailPage } from "@/components/layout/detail-page";
import { PermissionDenied } from "@/components/layout/permission-denied";
import { Card, CardContent } from "@/components/ui/card";
import { ErrorBanner } from "@/components/ui/error-banner";
import { KVList } from "@/components/ui/kv-list";
import { CopyText, TextLink } from "@/components/ui/text-link";
import { useAuditTimeline } from "@/hooks/use-audit-timeline";
import { useAuth } from "@/hooks/use-auth";
import { useCerts } from "@/hooks/use-certs";
import { certSource, certStatus, expiresIn } from "@/lib/certs";
import { formatTime } from "@/lib/format";
import type { AuditEntry, PKICert } from "@/sdk/gen/schemas";

// The changes of a certificate that no request makes, in words.
const actions: Record<string, string> = {
  "cert.create": "Made the certificate",
  "cert.switch": "Switched to the next certificate",
  "cert.rotate": "Rotated the certificate",
};

/**
 * certItems is what happened to the certificate c, from the audit log:
 * each change that a process or a command on the host wrote, by the name
 * of the certificate, and each request of a person, such as a rotation of
 * the certificate of NATS. An agent host keeps no audit log, so the
 * certificate of an agent has none.
 */
function certItems(c: PKICert, changes: TimelineItem[], asked: TimelineItem[]) {
  const ofCert = changes
    .filter((a) => {
      const e = a.details as AuditEntry;
      return (
        e.target === c.name &&
        // A change of a process names the process as its user.
        (e.actor !== "system" || e.user === c.component)
      );
    })
    .map((a) => {
      const e = a.details as AuditEntry;
      return {
        ...a,
        what: [actions[e.action ?? ""] ?? a.what, e.request_summary]
          .filter(Boolean)
          .join(": "),
      };
    });
  return [...ofCert, ...(c.component === "nats" ? asked : [])];
}

/**
 * CertificatePage is one certificate at /certificates/<host>/<name>, from
 * the list of the certificates of the fleet: its fields, its timeline and
 * the JSON of the answer.
 */
export function CertificatePage() {
  const { host = "", name = "" } = useParams();
  const { canCall } = useAuth();
  const { certs, error } = useCerts();
  const changes = useAuditTimeline("cert.");
  // A rotation of the certificate of NATS is a request to /api/pki/nats.
  const asked = useAuditTimeline("pki/nats");

  if (!canCall("ListPKICerts")) {
    return <PermissionDenied title={name} what="the certificates" />;
  }

  const c = certs.find((x) => x.hostname === host && x.name === name);
  const events = c ? certItems(c, changes.items, asked.items) : [];
  const auditError = changes.error ?? asked.error;
  const hostPage = `/agents/${encodeURIComponent(host)}`;
  const componentLink: ReactNode =
    c?.component === "agent" ? (
      <TextLink to={hostPage}>agent</TextLink>
    ) : c ? (
      <TextLink to={`/#${c.component === "nats" ? "nats" : "controller"}`}>
        {c.component}
      </TextLink>
    ) : null;

  return (
    <DetailPage
      parent={{ label: "Certificates", to: "/certificates" }}
      title={name}
      status={c ? certStatus(c) : undefined}
      subtitle={c && `${c.component} on ${c.hostname}`}
      error={
        error ??
        (certs.length > 0 && !c ? `No certificate ${name} on ${host}` : null)
      }
      loading={!c && !error && certs.length === 0}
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
                    {auditError && (
                      <ErrorBanner
                        message={auditError}
                        onRetry={() => {
                          void changes.refresh();
                          void asked.refresh();
                        }}
                        className="mb-4"
                      />
                    )}
                    <Timeline
                      items={events}
                      caption="The changes of the certificate in the audit log, and the rotations that people asked"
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
