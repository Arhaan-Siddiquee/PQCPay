import { useState } from "react";
import { Layers3, RefreshCw, Network, ArrowRight } from "lucide-react";
import { useData } from "../hooks/useData";
import { number, type Audit as Report, type Result } from "../api/client";
import { Heading, Notice, Exports, Spinner, Stat } from "../components/Common";
function status(x: Result) {
  return (
    <span className={"flag " + x.status}>
      {x.status === "NO_BENCHMARK_DATA"
        ? "No data"
        : x.status.replaceAll("_", " ")}
    </span>
  );
}
export default function Audit() {
  const { data, busy, error, load } = useData<Report>("cbom");
  const [filter, setFilter] = useState("All rails");
  const results =
    data?.results.filter((r) => filter === "All rails" || filter === r.rail) ??
    [];
  const rows =
    data?.results.map((x) => ({
      ...data.rails.find((r) => r.name === x.rail),
      ...x,
      run: data.run,
    })) ?? [];
  return (
    <>
      <Heading
        title="CBOM readiness audit"
        detail="Compare classical, hybrid and post-quantum signing against illustrative rail profiles."
      >
        <Exports
          data={data}
          rows={rows}
          name={"cbom-" + (data?.run || "inventory")}
        />
      </Heading>
      <Notice error={error} retry={load} />
      {busy ? (
        <div className="panel empty">
          <Spinner />
          Loading inventory
        </div>
      ) : (
        data && (
          <>
            <section className="panel">
              <div className="bar">
                <h2>
                  <Network />
                  Rail inventory
                </h2>
                <button className="text-btn" onClick={load}>
                  <RefreshCw />
                  Refresh
                </button>
              </div>
              <div className="stats">
                <Stat title="Payment rails">{data.rails.length}</Stat>
                <Stat title="Signing algorithms">
                  {new Set(data.results.map((x) => x.algorithm)).size}
                </Stat>
                <Stat title="Passing profiles">
                  {data.run
                    ? data.results.filter((r) => r.status === "PASS").length +
                      " / " +
                      data.results.length
                    : "—"}
                </Stat>
                <Stat title="Benchmark ID">
                  {data.run?.slice(0, 10) || "—"}
                </Stat>
              </div>
              <div className="scroll">
                <table>
                  <thead>
                    <tr>
                      <th>Rail</th>
                      <th>Profile</th>
                      <th>Current</th>
                      <th>Target TPS</th>
                      <th>Max bytes</th>
                      <th>SLA</th>
                      <th>Classical</th>
                      <th>Hybrid</th>
                      <th>PQC</th>
                    </tr>
                  </thead>
                  <tbody>
                    {data.rails.map((r) => (
                      <tr key={r.name}>
                        <td>
                          <button
                            className="link"
                            onClick={() => setFilter(r.name)}
                          >
                            {r.name}
                          </button>
                        </td>
                        <td>{r.profile}</td>
                        <td>{r.current}</td>
                        <td>{number(r.targetTps)}</td>
                        <td>{number(r.maxBytes)}</td>
                        <td>{r.sla} ms</td>
                        {data.results
                          .filter((x) => x.rail === r.name)
                          .map((x) => (
                            <td key={x.mode}>{status(x)}</td>
                          ))}
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
              <p className="help mt-4">
                Sample constraints only. These results do not indicate
                acceptance by a payment network. Hybrid uses Ed25519 +
                ML-DSA-65. PQC uses ML-DSA-65.
              </p>
            </section>
            {!data.run ? (
              <div className="panel empty mt-5">
                Run a benchmark to measure readiness.
                <a className="btn primary" href="#benchmarks">
                  Open benchmarks
                  <ArrowRight />
                </a>
              </div>
            ) : (
              <section className="panel mt-5">
                <div className="bar">
                  <h2>
                    <Layers3 />
                    Migration analysis
                  </h2>
                  <select
                    className="compact"
                    aria-label="Filter rail"
                    value={filter}
                    onChange={(e) => setFilter(e.target.value)}
                  >
                    {["All rails", ...data.rails.map((r) => r.name)].map(
                      (n) => (
                        <option key={n}>{n}</option>
                      ),
                    )}
                  </select>
                </div>
                <div className="scroll">
                  <table className="audit">
                    <thead>
                      <tr>
                        <th>Rail</th>
                        <th>Algorithm</th>
                        <th>p99 / SLA</th>
                        <th>Size / limit (B)</th>
                        <th>Observed TPS</th>
                        <th>Result</th>
                        <th>Recommendation</th>
                      </tr>
                    </thead>
                    <tbody>
                      {results.map((x) => {
                        const r = data.rails.find((r) => r.name === x.rail)!;
                        return (
                          <tr key={x.rail + x.mode}>
                            <td>{x.rail}</td>
                            <td>{x.algorithm}</td>
                            <td>
                              {number(x.p99, 3)} / {r.sla} ms
                            </td>
                            <td>
                              {number(x.bytes)} / {number(r.maxBytes)}
                            </td>
                            <td>{number(x.tps, 1)}</td>
                            <td>{status(x)}</td>
                            <td>{x.note}</td>
                          </tr>
                        );
                      })}
                    </tbody>
                  </table>
                </div>
              </section>
            )}
          </>
        )
      )}
    </>
  );
}
