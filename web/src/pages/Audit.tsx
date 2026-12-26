import { useEffect, useState, useRef } from "react";
import {
  ArrowRight,
  FileUp,
  Network,
  KeyRound,
  Plus,
  Trash2,
  ScanLine,
  Download,
  Pencil,
  ShieldCheck,
} from "lucide-react";
import {
  api,
  number,
  save,
  type Audit as Report,
  type Rail,
  type Result,
  type Inventory,
  type Report as Run,
} from "../api/client";
import { Heading, Exports, Notice, Spinner, Stat } from "../components/Common";
import { readInput } from "../components/MessageInput";
import { useRuns, RunPicker, sourceName } from "../hooks/useRuns";

function Registry({
  inventory,
  expanded,
}: {
  inventory?: Inventory;
  expanded: boolean;
}) {
  if (!inventory) return null;
  const keys = inventory.keys;
  return (
    <details open={expanded} className="panel registry mt-5">
      <summary className="bar">
        <h2>
          <KeyRound />
          Gateway key inventory
        </h2>
        <span>
          {keys.filter((k) => !k.retired && !k.revoked).length} active keys
        </span>
      </summary>
      <div className="scroll">
        <table>
          <thead>
            <tr>
              {[
                "Algorithm",
                "Version",
                "State",
                "Public bytes",
                "Created (UTC)",
                "Key ID",
              ].map((l) => (
                <th key={l}>{l}</th>
              ))}
            </tr>
          </thead>
          <tbody>
            {keys.map((k) => (
              <tr key={k.id}>
                <td>{k.algorithm}</td>
                <td>{k.version}</td>
                <td>
                  {k.revoked ? "Revoked" : k.retired ? "Retired" : "Active"}
                </td>
                <td>{number(atob(k.publicKey).length)}</td>
                <td>{k.created.slice(0, 10)}</td>
                <td>{k.id}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      <p className="help mt-4">
        Public key metadata from this gateway. Benchmarks generate isolated keys
        for each run.
      </p>
    </details>
  );
}
function tableRows(a: Report) {
  const build = (x: Result) => {
    const rail = a.rails.find((r) => r.name === x.rail);
    return {
      run: a.run,
      source: a.source,
      format: a.format,
      rawBytes: a.config.payload,
      scope: rail ? "rail" : "run",
      profile: rail?.profile || "",
      illustrative: rail?.illustrative ?? false,
      current: rail?.current || "",
      targetTps: rail?.targetTps ?? a.config.targetTps,
      maxBytes: rail?.maxBytes ?? a.config.maxBytes ?? 0,
      sla: rail?.sla ?? a.config.sla,
      ...x,
    };
  };
  return [...a.checks, ...a.results].map(build);
}
function Checks({
  report,
  custom = false,
}: {
  report: Report;
  custom?: boolean;
}) {
  const rows = custom ? report.results : report.checks;
  return (
    <div className="scroll">
      <table className="audit checks">
        <thead>
          <tr>
            {[
              ...(custom ? ["Rail"] : []),
              "Algorithm",
              "Result",
              "P99 / SLA (ms)",
              "Output / limit (B)",
              "TPS / target",
              "OK / failed / drops",
              "Finding",
            ].map((h) => (
              <th key={h}>{h}</th>
            ))}
          </tr>
        </thead>
        <tbody>
          {rows.map((x) => {
            const limits =
              report.rails.find((r) => r.name === x.rail) ?? report.config;
            return (
              <tr key={x.rail + x.algorithm}>
                {custom && <td>{x.rail}</td>}
                <td>{x.algorithm}</td>
                <td>
                  <span className={"flag " + x.status}>
                    {x.status.replaceAll("_", " ")}
                  </span>
                </td>
                <td>
                  {x.success ? number(x.p99, 3) : "—"} / {limits.sla}
                </td>
                <td>
                  {x.success ? number(x.bytes) : "—"} /{" "}
                  {limits.maxBytes ? number(limits.maxBytes) : "—"}
                </td>
                <td>
                  {number(x.tps, 2)} /{" "}
                  {limits.targetTps ? number(limits.targetTps) : "—"}
                </td>
                <td>
                  {x.success} / {x.failed} / {x.drops}
                </td>
                <td>{x.note}</td>
              </tr>
            );
          })}
        </tbody>
      </table>
    </div>
  );
}

function Assessment({ run }: { run: Run }) {
  const { rails, setRails } = useRuns();
  const [report, setReport] = useState<Report>(),
    [error, setError] = useState(""),
    [busy, setBusy] = useState(true);
  const [editing, edit] = useState<number | null>(null);
  const input = useRef<HTMLInputElement>(null);
  const serial = useRef(0);
  const p = run.config;
  const blank: Rail = {
    name: "",
    profile: "",
    current: "",
    targetTps: p.targetTps,
    maxBytes: p.maxBytes || 0,
    sla: p.sla,
    illustrative: false,
  };
  const [form, setForm] = useState<Rail>(blank);
  async function assess(selected: Rail[] = rails, inventory?: string) {
    const request = ++serial.current;
    setError("");
    setBusy(true);
    try {
      const a =
        inventory !== undefined || selected.length
          ? await api<Report>(
              "cbom",
              inventory !== undefined
                ? { run: run.id, inventory }
                : { run: run.id, rails: selected },
            )
          : await api<Report>("cbom?run=" + run.id);
      if (request !== serial.current) return;
      if (a.run !== run.id || a.checks?.length !== run.metrics.length)
        throw Error("Audit did not match the selected run.");
      setReport(a);
      setRails(a.rails);
      edit(null);
      setForm(blank);
    } catch (e) {
      if (request === serial.current) setError((e as Error).message);
    } finally {
      if (request === serial.current) setBusy(false);
    }
  }
  useEffect(() => {
    void assess();
    return () => {
      serial.current++;
    };
  }, [run.id]);
  async function imported(file?: File) {
    if (!file) return;
    setBusy(true);
    try {
      const text = await readInput(file);
      await assess([], text);
    } catch (e) {
      setError((e as Error).message);
      setBusy(false);
    }
  }
  function change(k: keyof Rail, v: string | number) {
    setForm({ ...form, [k]: v });
  }
  return (
    <>
      <div className="run-summary">
        <div>
          <b>
            {sourceName(run.source)} · {run.format} · {number(p.payload)} B
          </b>
          <p>
            Run {run.id.slice(0, 10)} · {new Date(run.started).toLocaleString()}
          </p>
        </div>
        {report && (
          <Exports
            data={report}
            rows={tableRows(report)}
            name={"audit-" + run.id}
          />
        )}
      </div>
      <Notice error={error} retry={!report ? () => assess() : undefined} />
      {busy && (
        <div className="working">
          <Spinner />
          Checking the selected run
        </div>
      )}
      {report && (
        <>
          <section className="panel">
            <div className="bar">
              <h2>
                <ShieldCheck />
                Measured checks
              </h2>
              <code>
                {report.checks.filter((x) => x.status === "PASS").length} /{" "}
                {report.checks.length} passed
              </code>
            </div>
            <div className="stats">
              <Stat title="Successful operations">
                {number(report.checks.reduce((n, x) => n + x.success, 0))}
              </Stat>
              <Stat title="P99 budget">{p.sla} ms</Stat>
              <Stat title="Output limit">
                {p.maxBytes ? number(p.maxBytes) + " B" : "Unset"}
              </Stat>
              <Stat title="Target rate">
                {p.targetTps ? number(p.targetTps) + " TPS" : "Unpaced"}
              </Stat>
            </div>
            <Checks report={report} />
            <p className="help mt-4">
              Checks use this run’s measurements. Blank limits are skipped.
              Short windows, failures and queue drops trigger warnings. The
              gateway measures cryptographic work, excluding the bank network.
            </p>
          </section>
          <section className="panel mt-5">
            <div className="bar rail-head">
              <h2>
                <Network />
                Your rail requirements
              </h2>
              <div className="run-tools">
                {rails.length > 0 && (
                  <button
                    className="btn small"
                    disabled={busy}
                    onClick={() =>
                      save(
                        JSON.stringify(rails, null, 2),
                        "application/json",
                        "rails.json",
                      )
                    }
                  >
                    <Download />
                    Save profiles
                  </button>
                )}
                <button
                  className="btn small"
                  disabled={busy}
                  onClick={() => input.current?.click()}
                >
                  <FileUp />
                  Import JSON / YAML
                </button>
                <input
                  hidden
                  type="file"
                  ref={input}
                  aria-label="Import rail inventory"
                  accept=".json,.yaml,.yml"
                  onChange={(e) => {
                    void imported(e.target.files?.[0]);
                    e.target.value = "";
                  }}
                />
                <button
                  className="btn primary small"
                  disabled={busy}
                  onClick={() => {
                    setForm(blank);
                    edit(-1);
                  }}
                >
                  <Plus />
                  Add rail
                </button>
              </div>
            </div>
            {editing !== null && (
              <form
                className="rail-form"
                onSubmit={(e) => {
                  e.preventDefault();
                  const r = {
                    ...form,
                    profile: form.profile.trim(),
                    name: form.name.trim(),
                  };
                  void assess(
                    editing < 0
                      ? [...rails, r]
                      : rails.map((x, i) => (i === editing ? r : x)),
                  );
                }}
              >
                <fieldset disabled={busy}>
                  <label>
                    Rail name
                    <input
                      value={form.name}
                      required
                      maxLength={100}
                      onChange={(e) => change("name", e.target.value)}
                    />
                  </label>
                  <label>
                    Operating profile
                    <input
                      value={form.profile}
                      required
                      maxLength={300}
                      onChange={(e) => change("profile", e.target.value)}
                    />
                  </label>
                  <label>
                    Current algorithm
                    <select
                      aria-label="Current algorithm"
                      value={form.current}
                      required
                      onChange={(e) => change("current", e.target.value)}
                    >
                      <option value="">Choose baseline</option>
                      {["Ed25519", "ECDSA-P256", "RSA-2048/PSS"].map((v) => (
                        <option key={v}>{v}</option>
                      ))}
                    </select>
                  </label>
                  {(
                    [
                      ["targetTps", "Required TPS"],
                      ["maxBytes", "Maximum bytes"],
                      ["sla", "P99 budget (ms)"],
                    ] as const
                  ).map(([k, label]) => (
                    <label key={k}>
                      {label}
                      <input
                        type="number"
                        min={1}
                        required
                        value={form[k] || ""}
                        onChange={(e) => change(k, Number(e.target.value))}
                      />
                    </label>
                  ))}
                </fieldset>
                <div className="run-tools">
                  <button
                    className="btn small"
                    type="button"
                    onClick={() => edit(null)}
                  >
                    Cancel
                  </button>
                  <button
                    className="btn small primary"
                    disabled={busy}
                    type="submit"
                  >
                    <ScanLine />
                    Evaluate rail
                  </button>
                </div>
              </form>
            )}
            {rails.length > 0 && (
              <div className="scroll">
                <table>
                  <thead>
                    <tr>
                      <th>Name</th>
                      <th>Profile</th>
                      <th>Current</th>
                      <th>Target TPS</th>
                      <th>Max bytes</th>
                      <th>SLA</th>
                      <th>Manage</th>
                    </tr>
                  </thead>
                  <tbody>
                    {rails.map((r, i) => (
                      <tr key={r.name}>
                        <td>
                          {r.name}
                          {r.illustrative && " (illustrative)"}
                        </td>
                        <td>{r.profile}</td>
                        <td>{r.current}</td>
                        <td>{r.targetTps}</td>
                        <td>{r.maxBytes}</td>
                        <td>{r.sla} ms</td>
                        <td className="flex justify-end">
                          <button
                            className="icon"
                            aria-label={"Edit " + r.name}
                            disabled={busy}
                            onClick={() => {
                              setForm(r);
                              edit(i);
                            }}
                          >
                            <Pencil />
                          </button>
                          <button
                            className="icon"
                            aria-label={"Remove " + r.name}
                            disabled={busy}
                            onClick={() =>
                              assess(rails.filter((_, j) => i !== j))
                            }
                          >
                            <Trash2 />
                          </button>
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            )}
            <p className="help mt-4">
              Compare your current algorithm with dual signing and ML-DSA-65.
              Profiles stay in memory until you reload. Import replaces the list
              after validation.{" "}
              <a
                className="link"
                target="_blank"
                rel="noreferrer"
                href="https://github.com/Arhaan-Siddiquee/PQCPay#rail-inventory"
              >
                File format ↗
              </a>
            </p>
          </section>
          {report.results.length > 0 && (
            <section className="panel mt-5">
              <div className="bar">
                <h2>
                  <ScanLine />
                  Migration results
                </h2>
                <code>{report.results.length} comparisons</code>
              </div>
              <Checks report={report} custom />
            </section>
          )}
        </>
      )}
    </>
  );
}

export default function Audit({ inventory }: { inventory?: Inventory }) {
  const { data, busy, running, error, dirty } = useRuns();
  const canAudit = !!data && !busy && !dirty;
  return (
    <>
      <Heading
        title="CBOM readiness audit"
        detail="Inspect gateway keys and evaluate a completed run against your limits."
      >
        <RunPicker />
      </Heading>
      {!canAudit && (
        <>
          <Notice error={error} />
          <div className="panel empty">
            {busy ? (
              <>
                <Spinner />
                {running ? "Running benchmarks" : "Loading measurements"}
              </>
            ) : (
              <>
                <ScanLine />
                <h2>
                  {dirty
                    ? "This XML has no measurements yet"
                    : "No run selected in this tab"}
                </h2>
                <p>
                  Benchmark a message to see algorithm checks and compare your
                  rail requirements.
                </p>
                <a className="btn primary" href="#benchmarks">
                  Open benchmarks
                  <ArrowRight />
                </a>
              </>
            )}
          </div>
        </>
      )}
      {canAudit && <Assessment key={data.id} run={data} />}
      <Registry inventory={inventory} expanded={!canAudit} />
    </>
  );
}
