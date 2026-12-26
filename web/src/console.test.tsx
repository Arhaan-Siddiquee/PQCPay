import { it, expect, vi } from "vitest";
import { render, screen, fireEvent, waitFor } from "@testing-library/react";
import Lab from "./pages/Lab";
import { Runs } from "./hooks/useRuns";
import Audit from "./pages/Audit";
import Matrix from "./pages/Matrix";
import { Exports } from "./components/Common";
import { csv } from "./api/client";
const dual = "Ed25519+ML-DSA-65";
const inventory = {
  signing: [dual],
  kem: ["ML-KEM-768"],
  precision: { EUR: 2, JPY: 0 },
  keys: [],
};
const response = (data: unknown, status = 200) =>
  new Response(JSON.stringify(data), { status });
const button = (name: string) => screen.getByRole("button", { name });
it("generates, signs and verifies with the selected policy", async () => {
  const xml = "<Document>test</Document>";
  const proof = { header: { sha256: "unit-test-digest" }, signatures: [] };
  const fetch = vi
    .fn()
    .mockResolvedValueOnce(response({ xml }))
    .mockResolvedValueOnce(
      response({
        signedXml: "<SignedPayment/>",
        proof,
        signatureBytes: 3373,
        rawBytes: xml.length,
        signedBytes: 5000,
      }),
    )
    .mockResolvedValueOnce(response({ valid: true }));
  vi.stubGlobal("fetch", fetch);
  render(<Lab inventory={inventory} />);
  await screen.findByText("test");
  expect(JSON.parse(fetch.mock.calls[0][1].body).minor).toBe("250000");
  fireEvent.click(button("Sign message"));
  await screen.findByText("unit-test-digest");
  fireEvent.click(button("Verify"));
  await screen.findByText("Verified");
  expect(JSON.parse(fetch.mock.calls[2][1].body)).toEqual({
    xml,
    algorithm: dual,
    proof,
  });
  fireEvent.change(screen.getByLabelText("Debtor"), {
    target: { value: "new" },
  });
  expect(button("Verify")).toBeDisabled();
});
it("shows backend errors and blocks signing", async () => {
  vi.stubGlobal(
    "fetch",
    vi.fn().mockResolvedValue(response({ error: "invalid amount" }, 400)),
  );
  render(<Lab inventory={inventory} />);
  expect(await screen.findByRole("alert")).toHaveTextContent("invalid amount");
  expect(button("Sign message")).toBeDisabled();
});
it("submits benchmark parameters and renders only returned rows", async () => {
  const stats = { mean: 1, p50: 1, p95: 1, p99: 1, max: 1 };
  const metric = {
    algorithm: "Test algorithm",
    latency: stats,
    sign: stats,
    verify: stats,
    keygen: stats,
    tps: 1,
    sustainableTps: null,
    windowMs: 1,
    signatureBytes: 1,
    publicKeyBytes: 1,
    rawBytes: 1,
    signedBytes: 2,
    overhead: 1,
    allocations: 1,
    allocatedBytes: 1,
    success: 1,
    failed: 0,
    drops: 0,
    depth: 1,
  };
  const fetch = vi.fn().mockResolvedValueOnce(
    response({
      id: "a".repeat(32),
      format: "pacs.008.001.08",
      source: "xml",
      canonicalBytes: 100,
      started: "2026-01-01",
      config: { sla: 25, payload: 2048 },
      metrics: [metric],
    }),
  );
  vi.stubGlobal("fetch", fetch);
  render(
    <Runs>
      <Matrix />
    </Runs>,
  );
  const xml = "<Document>é</Document>";
  expect(fetch).not.toHaveBeenCalled();
  expect(button("Run benchmark")).toBeDisabled();
  fireEvent.change(screen.getByLabelText("Payment XML"), {
    target: { value: xml },
  });
  fireEvent.change(screen.getByLabelText("Workers"), {
    target: { value: "3" },
  });
  fireEvent.click(button("Run benchmark"));
  await screen.findByText("Test algorithm");
  expect(JSON.parse(fetch.mock.calls[0][1].body)).toMatchObject({
    workers: 3,
    xml,
    source: "xml",
  });
  expect(sessionStorage.getItem("pqcpay.runs.v1")).not.toContain("Document");
  expect(screen.getByRole("link", { name: "Audit this run" })).toHaveAttribute(
    "href",
    "#audit",
  );
  expect(button("CSV")).toBeEnabled();
});
it("exports CSV and JSON with stable quoting and file names", async () => {
  const files: string[] = [];
  const create = vi.fn().mockReturnValue("blob:unit");
  URL.createObjectURL = create;
  URL.revokeObjectURL = vi.fn();
  vi.spyOn(HTMLAnchorElement.prototype, "click").mockImplementation(function (
    this: HTMLAnchorElement,
  ) {
    files.push(this.download);
  });
  const rows = [{ rail: 'A"B', number: 2 }];
  render(<Exports data={rows} rows={rows} name="audit" />);
  fireEvent.click(button("CSV"));
  fireEvent.click(button("JSON"));
  await waitFor(() => expect(files).toEqual(["audit.csv", "audit.json"]));
  expect(csv(rows)).toContain('"A""B","2"');
  expect(create.mock.calls[1][0].type).toBe("application/json");
});

it("shows an empty audit without fetching global or illustrative results", () => {
  const fetch = vi.fn();
  vi.stubGlobal("fetch", fetch);
  render(
    <Runs>
      <Audit inventory={inventory} />
    </Runs>,
  );
  expect(screen.getByText("No run selected in this tab")).toBeVisible();
  expect(screen.getByText("Gateway key inventory")).toBeVisible();
  expect(fetch).not.toHaveBeenCalled();
});
it("loads the audit for the selected ID and refuses mismatched results", async () => {
  const id = "a".repeat(32),
    entry = {
      id,
      started: "2026-01-01",
      source: "file",
      format: "pain.001.001.09",
    };
  sessionStorage.setItem("pqcpay.runs.v1", JSON.stringify([entry]));
  const fetch = vi
    .fn()
    .mockResolvedValueOnce(
      response({ ...entry, config: { payload: 1100 }, metrics: [] }),
    )
    .mockResolvedValueOnce(response({ run: "b".repeat(32), checks: [] }));
  vi.stubGlobal("fetch", fetch);
  render(
    <Runs>
      <Audit inventory={inventory} />
    </Runs>,
  );
  expect(await screen.findByRole("alert")).toHaveTextContent("did not match");
  expect(fetch.mock.calls[0][0]).toContain("/benchmark/results?run=" + id);
  expect(fetch.mock.calls[1][0]).toContain("/cbom?run=" + id);
  expect(screen.queryByText("Measured checks")).toBeNull();
});
