import {
  Activity,
  BookOpen,
  Briefcase,
  FileText,
  GitBranch,
  KeyRound,
  ListChecks,
  Lock,
  Puzzle,
  Repeat,
  Server,
  ShieldAlert,
  Users,
} from "lucide-react";
import { readOnly } from "@/lib/permissions";
import { useAuth } from "@/hooks/use-auth";
import type { OperationID } from "@/sdk/gen/schemas";

export interface NavPage {
  to: string;
  label: string;
  icon: typeof FileText;
  /**
   * The operation that the page reads: the link shows to a user who may
   * call it, the same check that the page makes. A page without one calls
   * no API to show, such as Roles, which shows the generated role table.
   */
  operation?: OperationID;
  /** The page changes the fleet: a read-only role does not see it. */
  changes?: boolean;
}

/** The pages, in groups by task. A new page goes in its group. */
const navGroups: { label: string; pages: NavPage[] }[] = [
  {
    label: "Overview",
    pages: [{ to: "/", label: "Dashboard", icon: Activity }],
  },
  {
    label: "Fleet",
    pages: [
      { to: "/agents", label: "Agents", icon: Server, operation: "GetAgents" },
      {
        to: "/extensions",
        label: "Extensions",
        icon: Puzzle,
        operation: "GetExtensions",
      },
      {
        to: "/admission",
        label: "Admission",
        icon: ShieldAlert,
        operation: "GetAdmissions",
      },
    ],
  },
  {
    label: "Work",
    pages: [
      {
        to: "/jobs",
        label: "Jobs",
        icon: Briefcase,
        operation: "GetJobs",
      },
      { to: "/plans", label: "Plans", icon: ListChecks, changes: true },
      {
        to: "/reconcilers",
        label: "Reconcilers",
        icon: Repeat,
        operation: "GetReconcilers",
      },
    ],
  },
  {
    label: "Catalog",
    pages: [{ to: "/behaviors", label: "Behaviors", icon: BookOpen }],
  },
  {
    label: "Security",
    pages: [
      {
        to: "/audit",
        label: "Audit Log",
        icon: FileText,
        operation: "GetAuditLogs",
      },
      { to: "/roles", label: "Roles", icon: Users },
      {
        to: "/crypto",
        label: "Crypto",
        icon: Lock,
        operation: "ListPKITLS",
      },
      {
        to: "/secrets",
        label: "Secrets",
        icon: KeyRound,
        operation: "GetSecretVaults",
      },
    ],
  },
  {
    label: "Diagnostics",
    pages: [
      {
        to: "/traces",
        label: "Traces",
        icon: GitBranch,
        operation: "GetTrace",
      },
    ],
  },
];

/** The groups of the pages that the role may open; a group with none goes. */
export function useNavGroups() {
  const { role, canCall } = useAuth();
  const ro = readOnly(role);
  return navGroups
    .map((g) => ({
      ...g,
      pages: g.pages.filter(
        (p) => (!p.operation || canCall(p.operation)) && !(p.changes && ro),
      ),
    }))
    .filter((g) => g.pages.length > 0);
}
