import { expect, test } from "bun:test";
import { detectLanguage, translate } from "@/lib/i18n";

test("looks a key up in the requested language", () => {
  expect(translate("en", "nav.monitors")).toBe("Monitors");
  expect(translate("zh", "nav.monitors")).toBe("监控项");
});

test("substitutes named parameters and leaves unknown ones alone", () => {
  expect(translate("en", "monitors.deleteConfirm", { name: "api" })).toBe(
    "Delete “api” and all of its check history? This cannot be undone.",
  );
  expect(translate("zh", "plugins.installConfirm", { name: "钉钉", version: "1.2.0" })).toBe(
    "安装“钉钉” 1.2.0？它只能获得自己声明的网络访问权限。",
  );
  expect(translate("en", "monitors.deleteConfirm", {})).toContain("{name}");
});

test("every key resolves to a non-empty string in both languages", () => {
  const keys = [
    "app.name",
    "action.save",
    "status.degraded",
    "login.setupTitle",
    "overview.uptime24h",
    "monitors.probes",
    "monitors.groups",
    "monitors.sendTestAlert",
    "monitors.phase.tls",
    "monitors.period.365d",
    "monitors.checkedEvery",
    "channels.typeWebhook",
    "plugins.permissions",
    "plugins.tcpEndpointFromConfig",
    "settings.probeToken",
    "form.secretHint",
    "form.secretConfigured",
    "form.secretClear",
    "form.secretCleared",
    "form.secretUnreadable",
  ] as const;
  for (const key of keys) {
    expect(translate("en", key).length).toBeGreaterThan(0);
    expect(translate("zh", key).length).toBeGreaterThan(0);
  }
});

test("detects Chinese from a language list", () => {
  expect(detectLanguage(["zh-CN", "en-US"])).toBe("zh");
  expect(detectLanguage(["zh-TW"])).toBe("zh");
  expect(detectLanguage(["en-GB", "de-DE"])).toBe("en");
  expect(detectLanguage([])).toBe("en");
});
