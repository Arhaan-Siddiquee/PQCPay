import {
  createContext,
  useContext,
  useState,
  useEffect,
  type ReactNode,
} from "react";
import { api, type Report, type Rail } from "../api/client";
import { CopyButton } from "../components/Common";

type Message = { text: string; source: "lab" | "xml" | "file" };
type Entry = Pick<Report, "id" | "started" | "format" | "source">;
const key = "pqcpay.runs.v1";
const empty: Message = { text: "", source: "xml" };
const sources: Record<string, string> = {
  file: "XML file",
  xml: "Pasted XML",
  lab: "Payment lab",
  generated: "Generated fixture",
};
export const sourceName = (v: string) => sources[v] || "Unknown input";
export const defaultConfig: Record<string, number> = {
  requests: 150,
  workers: 2,
  concurrency: 4,
  queue: 32,
  durationMs: 2000,
  targetTps: 100,
  sla: 25,
  maxBytes: 0,
};
function history(): Entry[] {
  try {
    const stored = JSON.parse(sessionStorage.getItem(key) || "[]");
    if (!Array.isArray(stored)) return [];
    return stored
      .filter(
        (x) =>
          x && /^[a-f0-9]{32}$/.test(x.id) && typeof x.started === "string",
      )
      .slice(0, 20);
  } catch {
    return [];
  }
}
function useMeasurements() {
  const [entries, setEntries] = useState(history);
  const [data, setData] = useState<Report>();
  const [error, setError] = useState("");
  const [loading, setLoading] = useState(!!entries.length);
  const [running, setRunning] = useState(false);
  const [message, updateMessage] = useState<Message>(empty);
  const [config, update] = useState(defaultConfig);
  const [rails, setRails] = useState<Rail[]>([]);
  const [dirty, setDirty] = useState(false);
  function remember(r: Report) {
    const { id, format, source, started } = r;
    const next = [
      { id, format, source, started },
      ...entries.filter((x) => x.id !== id),
    ].slice(0, 20);
    setEntries(next);
    try {
      sessionStorage.setItem(key, JSON.stringify(next));
    } catch {}
    setData(r);
    setDirty(false);
  }
  function change(next: Message) {
    updateMessage(next);
    setError("");
    setDirty(!!next.text);
  }
  async function select(id: string) {
    if (!id || running) return;
    setLoading(true);
    setError("");
    try {
      const report = await api<Report>(
        "benchmark/results?run=" + encodeURIComponent(id),
      );
      if (report?.id !== id) throw Error("Unexpected benchmark ID");
      remember(report);
      updateMessage(empty);
      update({ ...defaultConfig, ...report.config });
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setLoading(false);
    }
  }
  useEffect(() => {
    if (entries.length) void select(entries[0].id);
  }, []);
  async function submit() {
    if (!message.text.trim() || running || loading) return;
    setDirty(true);
    setRunning(true);
    setError("");
    const { payload: _, ...settings } = config;
    try {
      const report = await api<Report>("benchmark/run", {
        ...settings,
        source: message.source,
        xml: message.text,
      });
      remember(report);
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setRunning(false);
    }
  }
  return {
    entries,
    data,
    select,
    submit,
    message,
    change,
    error,
    setError,
    loading,
    running,
    busy: loading || running,
    config,
    update,
    rails,
    setRails,
    dirty,
  };
}
const Store = createContext<ReturnType<typeof useMeasurements> | null>(null);
export function Runs({ children }: { children: ReactNode }) {
  const state = useMeasurements();
  return <Store.Provider value={state}>{children}</Store.Provider>;
}
export function useRuns() {
  const state = useContext(Store);
  if (!state) throw Error("Run context unavailable");
  return state;
}
export function RunPicker() {
  const { data, entries, busy, select, dirty } = useRuns();
  if (!entries.length) return null;
  return (
    <div className="run-picker">
      <select
        className="compact"
        value={dirty ? "" : data?.id || ""}
        aria-label="Measured run"
        disabled={busy}
        onChange={(e) => select(e.target.value)}
      >
        {(!data || dirty) && (
          <option value="" disabled>
            Select a run
          </option>
        )}
        {entries.map((x) => (
          <option key={x.id} value={x.id}>
            {x.id.slice(0, 10)} · {x.format} ·{" "}
            {new Date(x.started).toLocaleTimeString()}
          </option>
        ))}
      </select>
      {!dirty && data && <CopyButton value={data.id} />}
    </div>
  );
}
