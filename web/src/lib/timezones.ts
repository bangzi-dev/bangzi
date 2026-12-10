// The IANA zone list for every timezone picker (settings, maintenance
// windows). A stored zone the browser does not enumerate still has to appear
// as an option, or the select would render blank for a value it cannot name.

export function listTimeZones(extra?: string | null): string[] {
  const supported = (Intl as { supportedValuesOf?: (key: string) => string[] }).supportedValuesOf;
  const local = Intl.DateTimeFormat().resolvedOptions().timeZone;
  const zones = supported ? supported("timeZone") : [local];
  // The operator's own zone first: it is the answer nine times out of ten.
  const withLocal = [local, ...zones.filter((zone) => zone !== local)];
  if (extra && !withLocal.includes(extra)) return [extra, ...withLocal];
  return withLocal;
}
