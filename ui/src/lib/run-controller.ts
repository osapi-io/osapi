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
      return postFile(
        step.with.name as string,
        step.with._file as globalThis.File,
        {
          content_type: ((step.with.content_type as string) ||
            ContentType.raw) as ContentType,
        },
      );
    case "objectstore.delete":
      return deleteFileByName(step.with.name as string);
    default:
      return getFileStale();
  }
}
