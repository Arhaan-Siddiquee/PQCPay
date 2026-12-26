import { useState } from "react";
import {
  BarChart,
  Bar,
  CartesianGrid,
  Tooltip,
  XAxis,
  YAxis,
  ResponsiveContainer,
} from "recharts";
import {
  ChartColumn,
  Play,
  SlidersHorizontal,
  Timer,
  Server,
  RefreshCw,
} from "lucide-react";
import { api, number, type Report, type Metric } from "../api/client";
import { useData } from "../hooks/useData";
import { Heading, Notice, Exports, Spinner } from "../components/Common";
const defaults: Record<string, number> = {
  requests: 150,
  workers: 2,
  concurrency: 4,
  queue: 32,
  durationMs: 2000,
  payload: 2048,
  targetTps: 100,
  sla: 25,
};
const controls: [string, string, number, number][] = [
  ["requests", "Requests", 1, 500],
  ["workers", "Workers", 1, 4],
  ["concurrency", "Concurrency", 1, 64],
  ["queue", "Queue", 1, 128],
  ["durationMs", "Limit (ms)", 1, 2500],
  ["payload", "Payload (B)", 1200, 16384],
  ["targetTps", "Target TPS", 0, 100000],
];
const graphs = [
  ["p99", "P99 latency", "ms"],
  ["tps", "Throughput", "TPS"],
  ["signatureBytes", "Signature", "B"],
  ["allocatedBytes", "Allocation", "B"],
];
const short = (a: string) =>
  a
    .replace("Ed25519+ML-DSA-65", "Dual")
    .replace("ML-DSA-", "DSA-")
    .replace("RSA-2048/PSS", "PSS")
    .replace("ECDSA-P256", "P-256")
    .replace("ML-KEM-768", "KEM-768")
    .replace("X25519MLKEM768", "X+KEM");
function plot(m: Metric) {
  return {
    name: short(m.algorithm),
    p99: +m.latency.p99.toFixed(4),
    tps: +m.tps.toFixed(2),
    signatureBytes: m.signatureBytes,
    allocatedBytes: m.allocatedBytes,
  };
}
function rows(report?: Report | null) {
  if (!report) return [];
  const { metrics, config, ...host } = report;
  return metrics.map((m) => {
    const { latency, sign, verify, keygen, ...values } = m;
    const row: Record<string, unknown> = { ...host, ...config, ...values };
    for (const [stage, stats] of Object.entries({
      latency,
      sign,
      verify,
      keygen,
    }))
      for (const [field, v] of Object.entries(stats))
        row[stage + "_" + field + "_ms"] = v;
    return row;
  });
}
export default function Matrix() {
  const { data, setData, error, setError, busy, load } = useData<Report | null>(
    "benchmark/results",
  );
  const [config, update] = useState(defaults),
    [running, run] = useState(false),
    [graph, setGraph] = useState(0);
  async function submit() {
    run(true);
    setError("");
    try {
      setData(await api<Report>("benchmark/run", config));
    } catch (e) {
      setError((e as Error).message);
    } finally {
      run(false);
    }
  }
  return (
    <>
      <Heading
        title="Benchmark matrix"
        detail="Measure nine cryptographic configurations on the gateway."
      >
        <Exports data={data} rows={rows(data)} name={"benchmark-" + data?.id} />
      </Heading>
      <Notice error={error} retry={load} />
      <form
        className="panel"
        onSubmit={(e) => {
          e.preventDefault();
          void submit();
        }}
      >
        <div className="bar">
          <h2>
            <SlidersHorizontal />
            Run parameters
          </h2>
          <button
            type="submit"
            className="btn primary small"
            disabled={running || busy}
          >
            {running ? <Spinner /> : <Play />}
            {running ? "Measuring…" : "Run benchmark"}
          </button>
        </div>
        <fieldset className="controls" disabled={running}>
          {controls.map(([id, name, min, max]) => (
            <label key={id}>
              {name}
              <input
                value={String(config[id])}
                type="number"
                required
                min={min}
                max={max}
                onChange={(e) =>
                  update({ ...config, [id]: Number(e.target.value) })
                }
              />
            </label>
          ))}
          <label>
            SLA (ms)
            <select
              value={config.sla}
              onChange={(e) =>
                update({ ...config, sla: Number(e.target.value) })
              }
            >
              {[10, 25, 50, 200].map((v) => (
                <option key={v}>{v}</option>
              ))}
            </select>
          </label>
        </fieldset>
        <p className="help">
          Limits apply per algorithm. Set target TPS to 0 for unpaced requests.
          Results are shared across this public lab.
        </p>
      </form>
      {running && (
        <div className="working">
          <Spinner />
          Running the matrix. This can take up to 45 seconds.
        </div>
      )}
      {!data ? (
        <div className="panel empty mt-5">
          {busy ? <Spinner /> : <ChartColumn />}
          {busy
            ? "Checking for measurements"
            : error
              ? "Results unavailable"
              : "No completed run yet. Run a benchmark to populate the charts."}
        </div>
      ) : (
        <>
          <section className="panel mt-5">
            <div className="bar">
              <h2>
                <ChartColumn />
                {graphs[graph][1]} · {graphs[graph][2]}
              </h2>
              <button
                className="text-btn"
                disabled={busy || running}
                onClick={load}
              >
                <RefreshCw />
                Latest
              </button>
            </div>
            <div className="tabs">
              {graphs.map((g, i) => (
                <button
                  key={g[0]}
                  aria-pressed={i === graph}
                  onClick={() => setGraph(i)}
                >
                  {g[1]}
                </button>
              ))}
            </div>
            <div className="scroll">
              <div className="chart">
                <ResponsiveContainer width="100%" height={245}>
                  <BarChart
                    data={data.metrics.map(plot)}
                    margin={{ top: 14, right: 24, bottom: 6, left: 10 }}
                  >
                    <CartesianGrid
                      vertical={false}
                      stroke="#272b33"
                      strokeDasharray="3 4"
                    />
                    <XAxis
                      axisLine={false}
                      tickLine={false}
                      dataKey="name"
                      tickMargin={12}
                      tick={{ fill: "#a3acbb", fontSize: 11 }}
                    />
                    <YAxis
                      width={80}
                      axisLine={false}
                      tickLine={false}
                      tick={{ fill: "#99a5b8", fontSize: 11 }}
                    />
                    <Tooltip
                      cursor={{ fill: "#262b36" }}
                      contentStyle={{
                        background: "#171b21",
                        border: "1px solid #343a46",
                        borderRadius: 8,
                        color: "#f7f8fa",
                      }}
                    />
                    <Bar
                      name={graphs[graph][1]}
                      unit={" " + graphs[graph][2]}
                      dataKey={graphs[graph][0]}
                      fill="#5793fb"
                      radius={[4, 4, 0, 0]}
                      maxBarSize={58}
                      animationDuration={350}
                    />
                  </BarChart>
                </ResponsiveContainer>
              </div>
            </div>
            <div className="meta">
              <Server />
              {data.cpu} · {data.os} · {data.cores} CPUs · {data.go} ·{" "}
              {number(data.config.payload)} B · {data.config.workers} workers ·{" "}
              {data.config.requests} attempts max ·{" "}
              {data.config.targetTps
                ? data.config.targetTps + " target TPS"
                : "unpaced"}{" "}
              · {new Date(data.started).toLocaleString()}
            </div>
          </section>
          <section className="panel mt-5">
            <div className="bar">
              <h2>
                <Timer />
                Run measurements
              </h2>
              <code>{data.id.slice(0, 12)}</code>
            </div>
            <div className="scroll">
              <table>
                <thead>
                  <tr>
                    {[
                      "Algorithm",
                      "p50 ms",
                      "p95 ms",
                      "p99 ms",
                      "TPS",
                      "Sust. TPS",
                      "Sig B",
                      "Signed B",
                      "Δ B",
                      "Keygen ms",
                      "Sign / seal ms",
                      "Verify / open ms",
                      "Avg ms",
                      "Max ms",
                      "OK",
                      "Failed",
                      "Drops",
                      "Depth",
                      "Allocations",
                      "Alloc B",
                      "Public key B",
                      "Window ms",
                    ].map((l) => (
                      <th key={l}>{l}</th>
                    ))}
                  </tr>
                </thead>
                <tbody>
                  {data.metrics.map((m) => (
                    <tr key={m.algorithm}>
                      <td>{m.algorithm}</td>
                      {[
                        m.latency.p50,
                        m.latency.p95,
                        m.latency.p99,
                        m.tps,
                        m.sustainableTps,
                        m.signatureBytes,
                        m.signedBytes,
                        m.overhead,
                        m.keygen.mean,
                        m.sign.mean,
                        m.verify.mean,
                        m.latency.mean,
                        m.latency.max,
                        m.success,
                        m.failed,
                        m.drops,
                        m.depth,
                        m.allocations,
                        m.allocatedBytes,
                        m.publicKeyBytes,
                        m.windowMs,
                      ].map((v, i) => (
                        <td
                          key={i}
                          className={
                            i === 2 && v !== null && v > data.config.sla
                              ? "invalid"
                              : ""
                          }
                        >
                          {v === null ? "—" : number(v, 3)}
                        </td>
                      ))}
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
            <p className="help mt-4">
              Sustainable TPS requires ≥1 second, ≥30 successes, p99 ≤{" "}
              {data.config.sla} ms and ≤0.1% errors including drops. Allocation
              totals cover the Go process. KEM rows include signing and
              authenticated encryption.
            </p>
          </section>
        </>
      )}
    </>
  );
}
