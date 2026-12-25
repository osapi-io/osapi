import { useState } from "react";
import { useNavigate } from "react-router-dom";
import { GitBranch, Search } from "lucide-react";
import { ListPage } from "@/components/layout/list-page";
import { PermissionDenied } from "@/components/layout/permission-denied";
import { Button } from "@/components/ui/button";
import { EmptyState } from "@/components/ui/empty-state";
import { Input } from "@/components/ui/input";
import { useAuth } from "@/hooks/use-auth";

/**
 * Traces finds one trace by its ID. The API has no list of the traces, so
 * the page tells what a trace is and where its ID comes from; the search
 * opens /traces/<id>.
 */
export function Traces() {
  const { canCall } = useAuth();
  const navigate = useNavigate();
  const [input, setInput] = useState("");

  if (!canCall("GetTrace")) {
    return <PermissionDenied title="Traces" what="traces" />;
  }

  return (
    <ListPage
      title="Traces"
      description="The span tree of one request, read through the controller."
      notice={
        <form
          role="search"
          className="mb-4 flex items-center gap-2"
          onSubmit={(e) => {
            e.preventDefault();
            const id = input.trim().toLowerCase();
            if (id) void navigate(`/traces/${id}`);
          }}
        >
          <div className="w-full max-w-md">
            <Input
              icon={Search}
              aria-label="Trace ID"
              value={input}
              onChange={(e) => setInput(e.target.value)}
              placeholder="Trace ID, such as 26e448c9dbe1c4a8d216a98c675079c9"
              className="font-mono"
            />
          </div>
          <Button
            type="submit"
            variant="ghost"
            size="sm"
            className="border border-border"
          >
            Open
          </Button>
        </form>
      }
      body={
        <EmptyState
          icon={<GitBranch className="h-8 w-8 text-text-muted" />}
          message="A trace shows each process and each call of one request, with its time. The API keeps no list of them, so open one by its ID: a command prints it at the end of its summary line, after the job ID; the API sends it back in the traceresponse header; and each entry of the Audit Log links to its trace."
        />
      }
      rows={[]}
      getRowKey={() => ""}
      status={() => ""}
      name={() => null}
      columns={[]}
    />
  );
}
