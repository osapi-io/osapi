import { lazy, Suspense } from "react";
import { BrowserRouter, Routes, Route } from "react-router-dom";
import { PageLayout } from "./components/layout/page-layout";
import { AuthProvider } from "./lib/auth";
import { SessionProvider } from "./lib/session";
import { CatalogProvider } from "./lib/catalog-provider";
import { useSession } from "@/hooks/use-session";
import { CommandRegistryProvider } from "./lib/command-registry";
import { Dashboard } from "./pages/dashboard";
import { AgentPage } from "./pages/agent";
import { Agents } from "./pages/agents";
import { Certificates } from "./pages/certificates";
import { CertificatePage } from "./pages/certificate";
import { Crypto } from "./pages/crypto";
import { Spinner } from "./components/ui/spinner";
import { PlanProvider } from "./lib/plan-provider";
import { Roles } from "./pages/roles";
import { RolePage } from "./pages/role";
import { Audit } from "./pages/audit";
import { AuditEntryPage } from "./pages/audit-entry";
import { Traces } from "./pages/traces";
import { TracePage } from "./pages/trace";
import { Jobs } from "./pages/jobs";
import { JobPage } from "./pages/job";
import { DeadLetterPage } from "./pages/dead-letter";
import { Admission } from "./pages/admission";
import { MachinePage } from "./pages/machine";
import { ProcessPage } from "./pages/process";
import { Secrets } from "./pages/secrets";
import { SecretPage } from "./pages/secret";
import { Reconcilers } from "./pages/reconcilers";
import { Extensions } from "./pages/extensions";
import { RolloutPage } from "./pages/rollout";
import { EndpointPage } from "./pages/endpoint";
import { ReconcilerPage } from "./pages/reconciler";
import { SignIn } from "./pages/sign-in";

// The pages of the behaviors and the plans load their code on the first
// visit; the dashboard does not need it.
const Behaviors = lazy(() =>
  import("./pages/behaviors").then((m) => ({ default: m.Behaviors })),
);
const BehaviorPage = lazy(() =>
  import("./pages/behavior").then((m) => ({ default: m.BehaviorPage })),
);
const Plan = lazy(() =>
  import("./pages/plan").then((m) => ({ default: m.Plan })),
);

function AuthenticatedApp() {
  const { isAuthenticated } = useSession();

  // The sign-in page needs no catalog. After sign-in, CatalogProvider loads
  // it once, and each page under it reads it.
  if (!isAuthenticated) {
    return <SignIn />;
  }

  return (
    <CatalogProvider>
      <AuthProvider>
        <AuthenticatedPages />
      </AuthProvider>
    </CatalogProvider>
  );
}

function AuthenticatedPages() {
  return (
    <PlanProvider>
      <PageLayout>
        <Suspense fallback={<Spinner />}>
          <Routes>
            <Route path="/" element={<Dashboard />} />
            <Route path="/agents" element={<Agents />} />
            <Route path="/agents/:hostname" element={<AgentPage />} />
            <Route path="/extensions" element={<Extensions />} />
            <Route path="/rollout" element={<RolloutPage />} />
            <Route path="/endpoints/:name" element={<EndpointPage />} />
            <Route path="/certificates" element={<Certificates />} />
            <Route
              path="/certificates/:host/:name"
              element={<CertificatePage />}
            />
            <Route path="/crypto" element={<Crypto />} />
            <Route path="/behaviors" element={<Behaviors />} />
            <Route path="/behaviors/:name" element={<BehaviorPage />} />
            <Route path="/plans" element={<Plan />} />
            <Route path="/audit" element={<Audit />} />
            <Route path="/audit/:id" element={<AuditEntryPage />} />
            <Route path="/jobs" element={<Jobs />} />
            <Route path="/jobs/:id" element={<JobPage />} />
            <Route path="/deadletters/:seq" element={<DeadLetterPage />} />
            <Route path="/traces" element={<Traces />} />
            <Route path="/traces/:id" element={<TracePage />} />
            <Route path="/roles" element={<Roles />} />
            <Route path="/roles/:name" element={<RolePage />} />
            <Route path="/admission" element={<Admission />} />
            <Route path="/admission/:machineId" element={<MachinePage />} />
            <Route
              path="/controller/:host"
              element={<ProcessPage kind="controller" />}
            />
            <Route path="/nats/:host" element={<ProcessPage kind="nats" />} />
            <Route path="/secrets" element={<Secrets />} />
            <Route path="/secrets/:vault/:key" element={<SecretPage />} />
            <Route path="/reconcilers" element={<Reconcilers />} />
            <Route path="/reconcilers/:name" element={<ReconcilerPage />} />
          </Routes>
        </Suspense>
      </PageLayout>
    </PlanProvider>
  );
}

export default function App() {
  return (
    <SessionProvider>
      <BrowserRouter>
        <CommandRegistryProvider>
          <AuthenticatedApp />
        </CommandRegistryProvider>
      </BrowserRouter>
    </SessionProvider>
  );
}
