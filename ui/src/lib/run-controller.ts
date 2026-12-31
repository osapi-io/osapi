import {
  deleteFileByName,
  getFileStale,
  getFiles,
  postFile,
} from "@/sdk/gen/file-management-api-file-operations/file-management-api-file-operations";
import { type PlanStep } from "@/lib/plan";
import { ContentType } from "@/sdk/gen/schemas";

/** Runs a call of the controller: a step of the object store. */
export async function runController(
  step: PlanStep,
): Promise<{ data: unknown }> {
  switch (step.run) {
    case "objectstore.list":
      return getFiles();
    case "objectstore.upload":
      // The file is the body, which the browser streams from disk. It
      // sends no sha256: the controller hashes the body as it stores it.
      // The name is a path segment, so a /, ? or # in it is escaped.
      return postFile(
        encodeURIComponent(step.with.name as string),
        step.with._file as globalThis.File,
        {
          content_type: ((step.with.content_type as string) ||
            ContentType.raw) as ContentType,
        },
      );
    case "objectstore.delete":
      return deleteFileByName(encodeURIComponent(step.with.name as string));
    default:
      return getFileStale();
  }
}

/** Runs the action of a result card: the delete of a stored file. */
export async function runCardAction(action: string, name: string) {
  if (action !== "objectstore.delete") return;
  try {
    // The name is a path segment, so a /, ? or # in it is escaped.
    await deleteFileByName(encodeURIComponent(name));
  } catch {
    // The list does not change, which shows that it failed.
  }
}
