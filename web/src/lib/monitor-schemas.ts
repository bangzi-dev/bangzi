import type { JsonSchema } from "./schema-form";
import type { MonitorKind } from "./types";
import type { TranslationKey } from "./i18n";

type Translate = (key: TranslationKey) => string;

// Per-kind check options are expressed as JSON Schema so monitors and plugin channels share one form renderer.
export function monitorConfigSchema(kind: MonitorKind, t: Translate): JsonSchema {
  switch (kind) {
    case "http":
      return {
        type: "object",
        properties: {
          method: {
            type: "string",
            enum: ["GET", "HEAD", "POST", "PUT", "PATCH", "DELETE"],
            default: "GET",
            title: t("monitors.method"),
          },
          expectedStatus: {
            type: "string",
            default: "200",
            examples: ["200"],
            title: t("monitors.expectedStatus"),
            description: t("monitors.expectedStatusHint"),
          },
          followRedirects: { type: "boolean", default: true, title: t("monitors.followRedirects") },
          insecureSkipVerify: { type: "boolean", default: false, title: t("monitors.insecureSkipVerify") },
          certExpiryDays: { type: "integer", examples: [30], title: t("monitors.certExpiryDays") },
          domainExpiryDays: { type: "integer", examples: [30], title: t("monitors.domainExpiryDays") },
          headers: { type: "object", examples: [{ Accept: "application/json" }], title: t("channels.headers") },
          body: {
            type: "string",
            examples: ['{"ping": 1}'],
            title: t("monitors.body"),
            description: t("monitors.bodyHint"),
          },
          keyword: {
            type: "string",
            examples: ["OK"],
            title: t("monitors.keyword"),
            description: t("monitors.keywordHint"),
          },
          keywordAbsent: { type: "string", examples: ["error"], title: t("monitors.keywordAbsent") },
          jsonPath: {
            type: "string",
            examples: ["$.status"],
            title: t("monitors.jsonPath"),
            description: t("monitors.jsonPathHint"),
          },
          jsonPathExpected: { type: "string", examples: ["ok"], title: t("monitors.jsonPathExpected") },
        },
      };
    case "tcp":
      return { type: "object", properties: {} };
    case "icmp":
      return {
        type: "object",
        properties: {
          packetSize: { type: "integer", default: 56, examples: [56], title: t("monitors.packetSize") },
        },
      };
    case "dns":
      return {
        type: "object",
        properties: {
          recordType: {
            type: "string",
            enum: ["A", "AAAA", "CNAME", "MX", "TXT", "NS"],
            default: "A",
            title: t("monitors.recordType"),
          },
          resolver: {
            type: "string",
            examples: ["1.1.1.1"],
            title: t("monitors.resolver"),
            description: t("monitors.resolverHint"),
          },
          expectedValue: { type: "string", examples: ["93.184.216.34"], title: t("monitors.expectedValue") },
        },
      };
    case "push":
      return {
        type: "object",
        properties: {
          graceSec: {
            type: "integer",
            format: "duration",
            default: 300,
            examples: [300],
            title: t("monitors.graceSec"),
          },
        },
      };
    case "plugin":
      return { type: "object", properties: {} };
  }
}
