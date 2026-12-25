import { type ClassValue, clsx } from "clsx";
import { extendTailwindMerge } from "tailwind-merge";

// The sizes of the type scale in index.css. Without them tailwind-merge
// reads text-body as a color, and drops it beside a color such as
// text-text-muted.
const twMerge = extendTailwindMerge({
  extend: {
    theme: {
      text: ["title", "section", "card-title", "body", "code", "small"],
    },
  },
});

export function cn(...inputs: ClassValue[]) {
  return twMerge(clsx(inputs));
}
