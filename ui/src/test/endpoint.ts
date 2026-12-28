// An endpoint group of an extension for the tests, as the catalog
// describes it: a read with a query field, and a write with a path field
// and a body field.

import type {
  CatalogEndpoint,
  OperationID,
  Permission,
} from "@/sdk/gen/schemas";

export const greetGroup: CatalogEndpoint = {
  name: "acme.greet",
  title: "Greet API",
  doc: "The greetings.",
  area: "node",
  source: "acme github.com/acme/osapi-greet@v0.4.0",
  methods: [
    {
      name: "list",
      doc: "List the greetings",
      long: "Each greeting that the host keeps.",
      http_method: "GET",
      path: "/api/acme.greet",
      // An operation of an extension is not in the enum of the built-in spec.
      operation: "GetAcmeGreetList" as OperationID,
      permission: "acme.greet:read" as Permission,
      fields: [
        {
          name: "limit",
          in: "query",
          kind: "number",
          required: false,
          doc: "The most rows.",
        },
      ],
      columns: [
        {
          name: "greeting",
          label: "Greeting",
          doc: "The greeting.",
          kind: "value",
        },
      ],
    },
    {
      name: "send",
      doc: "Send a greeting",
      http_method: "POST",
      path: "/api/acme.greet/{name}",
      // An operation of an extension is not in the enum of the built-in spec.
      operation: "PostAcmeGreetSend" as OperationID,
      permission: "acme.greet:write" as Permission,
      fields: [
        {
          name: "name",
          in: "path",
          kind: "string",
          required: true,
          doc: "Who to greet.",
        },
        {
          name: "tone",
          in: "body",
          kind: "string",
          required: false,
          doc: "How it sounds.",
          options: ["warm", "plain"],
        },
      ],
      columns: [],
    },
  ],
};
