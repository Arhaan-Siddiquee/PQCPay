import { createRoot } from "react-dom/client";
import { lazy, Suspense, useEffect, useState } from "react";
import {
  Activity,
  ArrowUpRight,
  ChartNoAxesColumn,
  FlaskConical,
  Layers3,
  X,
  Radio,
  RefreshCw,
} from "lucide-react";
import "@fontsource-variable/inter";
import "@fontsource-variable/jetbrains-mono";
import "./styles/app.css";
import { useData } from "./hooks/useData";
import { type Inventory } from "./api/client";
import { Notice, Spinner } from "./components/Common";
import { Runs, useRuns } from "./hooks/useRuns";
import Lab from "./pages/Lab";
const Matrix = lazy(() => import("./pages/Matrix"));
const Audit = lazy(() => import("./pages/Audit"));
const pages = [
  { name: "Payment lab", id: "lab", Icon: FlaskConical },
  { name: "Benchmarks", id: "benchmarks", Icon: ChartNoAxesColumn },
  { name: "CBOM audit", id: "audit", Icon: Layers3 },
];
function Diagnostics({
  close,
  inventory,
}: {
  close: () => void;
  inventory?: Inventory;
}) {
  const m = useData<Record<string, unknown>>("metrics");
  useEffect(() => {
    const key = (e: KeyboardEvent) => {
      if (e.key == "Escape") close();
    };
    window.addEventListener("keydown", key);
    return () => window.removeEventListener("keydown", key);
  }, [close]);
  return (
    <div className="overlay" onClick={close}>
      <aside
        role="dialog"
        aria-label="Gateway diagnostics"
        className="panel"
        onClick={(e) => e.stopPropagation()}
      >
        <div className="bar">
          <h2>
            <Activity />
            Gateway diagnostics
          </h2>
          <button aria-label="Close" className="icon" onClick={close}>
            <X />
          </button>
        </div>
        <div className="p-5">
          <Notice error={m.error} />
          <button className="btn small mb-3" onClick={m.load}>
            {m.busy ? <Spinner /> : <RefreshCw />}Refresh
          </button>
          {Object.entries(m.data || {}).map(([k, v]) => (
            <div key={k} className="diag">
              <span>{k}</span>
              <code>{String(v)}</code>
            </div>
          ))}
          <h2 className="mt-6 mb-3">Key registry</h2>
          {inventory?.keys.map((k) => (
            <div key={k.id} className="key">
              <b>
                {k.algorithm} · v{k.version}
              </b>
              <span>
                {k.revoked ? "Revoked" : k.retired ? "Retired" : "Active"}
              </span>
              <code>{k.id}</code>
            </div>
          ))}
        </div>
      </aside>
    </div>
  );
}
export default function App() {
  const runs = useRuns();
  const [page, setPage] = useState(location.hash.slice(1) || "lab"),
    [diag, setDiag] = useState(false);
  const health = useData<{ status: string; database: string }>("health"),
    inv = useData<Inventory>("algorithms");
  useEffect(() => {
    const go = () => setPage(location.hash.slice(1) || "lab");
    window.addEventListener("hashchange", go);
    const t = setInterval(health.load, 60000);
    return () => {
      clearInterval(t);
      window.removeEventListener("hashchange", go);
    };
  }, [health.load]);
  const online = health.data?.status === "ok" && !health.error;
  return (
    <>
      <header>
        <div className="shell top">
          <a className="brand" href="#lab">
            <img src="/mark.svg" alt="" />
            PQCPay
          </a>
          <nav>
            {pages.map(({ name, id, Icon }) => (
              <a
                key={id}
                href={"#" + id}
                aria-current={page === id ? "page" : undefined}
              >
                <Icon />
                {name}
              </a>
            ))}
          </nav>
          <div className="actions">
            <button
              className={"health " + (online ? "online" : "")}
              onClick={() => {
                health.load();
                inv.load();
              }}
              title="Check gateway and database"
            >
              <i />
              {online
                ? "Connected"
                : health.busy
                  ? "Connecting"
                  : "Retry connection"}
            </button>
            <button
              className="icon"
              onClick={() => setDiag(true)}
              aria-label="Gateway diagnostics"
              title="Gateway diagnostics"
            >
              <Activity />
            </button>
          </div>
        </div>
      </header>
      <main className="shell">
        <Notice
          error={inv.error || health.error}
          retry={() => {
            inv.load();
            health.load();
          }}
        />
        <Suspense
          fallback={
            <div className="empty">
              <Spinner />
              Loading console
            </div>
          }
        >
          {page === "benchmarks" ? (
            <Matrix />
          ) : page === "audit" ? (
            <Audit inventory={inv.data} />
          ) : (
            <Lab
              inventory={inv.data}
              onBenchmark={
                runs.busy
                  ? undefined
                  : (xml) => {
                      runs.change({ text: xml, source: "lab" });
                      location.hash = "benchmarks";
                    }
              }
            />
          )}
        </Suspense>
      </main>
      <footer className="shell">
        <span>
          <Radio />
          Public test gateway · De-identified data only
        </span>
        <a
          href="https://github.com/Arhaan-Siddiquee/PQCPay"
          target="_blank"
          rel="noreferrer"
        >
          View source <ArrowUpRight />
        </a>
      </footer>
      {diag && (
        <Diagnostics close={() => setDiag(false)} inventory={inv.data} />
      )}
    </>
  );
}
createRoot(document.getElementById("root")!).render(
  <Runs>
    <App />
  </Runs>,
);
