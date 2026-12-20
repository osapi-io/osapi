/** A refusal of a request, by the field of the form that each message is for. */
export interface Refusal {
  /** The message of each field that the form has. */
  fields: Record<string, string>;
  /** What is left of the error: the messages of the target and the rest. */
  rest?: string;
}

// One message of a 400: the field of the input, what is wrong, and the rule,
// such as "Body.name: has more than 253 characters (rule max)".
const message =
  /(?:^|; )(?:Body\.)?(\w+)(?:\[[^\]]*\])*: (.*?) \(rule [^)]+\)/gs;

/**
 * splitRefusal gives the error of a step to the fields that it names, so the
 * form shows each message at its field. An error that names no field of the
 * form stays whole.
 */
export function splitRefusal(
  error: string | undefined,
  names: string[],
): Refusal {
  const fields: Record<string, string> = {};
  if (!error) return { fields };
  const rest = error
    .replace(message, (whole, name: string, text: string) => {
      if (!names.includes(name)) return whole;
      fields[name] = fields[name] ? `${fields[name]}; ${text}` : text;
      return "";
    })
    .replace(/^; /, "");
  // The reason alone says nothing that the fields do not.
  return { fields, rest: /^( \(\w+\))?$/.test(rest) ? undefined : rest };
}
