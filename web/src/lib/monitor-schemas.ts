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
          method: { type: "string", enum: ["GET", "HEAD", "POST", "PUT", "PATCH", "DELETE"], default: "GET", title: t("monitors.method") },
          expectedStatus: {
            type: "string",
            default: "200",
            title: t("monitors.expectedStatus"),
            description: t("monitors.expectedStatusHint"),
          },
          followRedirects: { type: "boolean", default: true, title: t("monitors.followRedirects") },
          headers: { type: "object", title: t("channels.headers") },
        },
      };
    case "tcp":
      return { type: "object", properties: {} };
    case "icmp":
      return {
        type: "object",
        properties: {
          packetSize: { type: "integer", default: 56, title: t("monitors.packetSize") },
        },
      };
    case "dns":
      return {
        type: "object",
        properties: {
          recordType: { type: "string", enum: ["A", "AAAA", "CNAME", "MX", "TXT", "NS"], default: "A", title: t("monitors.recordType") },
          resolver: { type: "string", title: t("monitors.resolver"), description: t("monitors.resolverHint") },
          expectedValue: { type: "string", title: t("monitors.expectedValue") },
        },
      };
    case "push":
      return {
        type: "object",
        properties: {
          graceSec: { type: "integer", default: 300, title: t("monitors.graceSec") },
        },
      };
    case "plugin":
      return { type: "object", properties: {} };
  }
}
