export const base = import.meta.env.VITE_API_BASE_URL?.replace(/\/$/, "") || "";
export async function api<T>(
  path: string,
  body?: unknown,
  signal?: AbortSignal,
): Promise<T> {
  const r = await fetch(base + "/api/v1/" + path, {
    method: body === undefined ? "GET" : "POST",
    signal: signal ?? AbortSignal.timeout(95000),
    headers:
      body === undefined
        ? {}
        : {
            "Content-Type": "application/json",
            "Idempotency-Key": crypto.randomUUID(),
          },
    body: JSON.stringify(body),
  });
  const data = await r.json().catch(() => {
    throw Error("Gateway did not return JSON. Retry after the service starts.");
  });
  if (!r.ok)
    throw Error(
      (data.error || "Gateway request failed") +
        (data.requestId ? " · " + data.requestId.slice(0, 8) : ""),
    );
  return data;
}
export function save(data: string, type: string, name: string) {
  const a = document.createElement("a");
  a.href = URL.createObjectURL(new Blob([data], { type }));
  a.download = name;
  a.click();
  setTimeout(() => URL.revokeObjectURL(a.href), 1000);
}
export function csv(rows: Record<string, unknown>[]) {
  if (!rows.length) return "";
  const cols = Object.keys(rows[0]);
  return [cols, ...rows.map((r) => cols.map((k) => r[k]))]
    .map((row) =>
      row
        .map((s) => '"' + String(s ?? "").replaceAll('"', '""') + '"')
        .join(","),
    )
    .join("\r\n");
}
export const number = (n: number, d = 0) =>
  n.toLocaleString("en-US", { maximumFractionDigits: d });
export const bytes = (v: string) => new TextEncoder().encode(v).length;
export type Inventory = {
  signing: string[];
  kem: string[];
  precision: Record<string, number>;
  keys: {
    id: string;
    algorithm: string;
    version: number;
    created: string;
    publicKey: string;
    retired?: string;
    revoked?: string;
  }[];
};
export type Stats = {
  mean: number;
  p50: number;
  p95: number;
  p99: number;
  max: number;
};
export type Metric = {
  algorithm: string;
  keygen: Stats;
  sign: Stats;
  verify: Stats;
  latency: Stats;
  success: number;
  failed: number;
  drops: number;
  depth: number;
  tps: number;
  sustainableTps: number | null;
  windowMs: number;
  signatureBytes: number;
  publicKeyBytes: number;
  rawBytes: number;
  signedBytes: number;
  overhead: number;
  expansion: number;
  allocations: number;
  allocatedBytes: number;
};
export type Report = {
  source: string;
  format: string;
  canonicalBytes: number;
  id: string;
  started: string;
  os: string;
  go: string;
  cpu: string;
  cores: number;
  procs: number;
  config: Record<string, number>;
  metrics: Metric[];
};
export type Rail = {
  name: string;
  profile: string;
  current: string;
  targetTps: number;
  sla: number;
  maxBytes: number;
  illustrative: boolean;
};
export type Result = {
  success: number;
  failed: number;
  drops: number;
  windowMs: number;
  rail: string;
  mode: string;
  algorithm: string;
  status: string;
  note: string;
  p99: number;
  bytes: number;
  tps: number;
};
export type Audit = {
  run: string;
  source: string;
  format: string;
  config: Record<string, number>;
  checks: Result[];
  rails: Rail[];
  results: Result[];
};
