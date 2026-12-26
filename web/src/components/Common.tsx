import { AlertCircle, Download, LoaderCircle, Copy, Check } from "lucide-react";
import { useState, type ReactNode } from "react";
import { csv, save } from "../api/client";
export function Exports({
  data,
  rows,
  name,
}: {
  data: unknown;
  rows: Record<string, unknown>[];
  name: string;
}) {
  return (
    <div className="flex gap-2">
      <button
        className="btn small"
        disabled={!data}
        onClick={() =>
          save(
            JSON.stringify(data, null, 2),
            "application/json",
            name + ".json",
          )
        }
      >
        <Download />
        JSON
      </button>
      <button
        className="btn small"
        disabled={!rows.length}
        onClick={() => save(csv(rows), "text/csv", name + ".csv")}
      >
        <Download />
        CSV
      </button>
    </div>
  );
}
export function Spinner() {
  return <LoaderCircle className="animate-spin" aria-label="Working" />;
}
export function Notice({
  error,
  retry,
}: {
  error: string;
  retry?: () => void;
}) {
  return error ? (
    <div className="error" role="alert">
      <AlertCircle />
      {error}
      {retry && (
        <button className="btn small" onClick={retry}>
          Retry
        </button>
      )}
    </div>
  ) : null;
}
export function CopyButton({ value }: { value: string }) {
  const [state, set] = useState("Copy");
  return (
    <button
      aria-label={state}
      title={state}
      className="icon"
      disabled={!value}
      onClick={async () => {
        try {
          await navigator.clipboard.writeText(value);
          set("Copied");
        } catch {
          set("Copy unavailable");
        }
        setTimeout(() => set("Copy"), 1500);
      }}
    >
      {state == "Copied" ? <Check /> : <Copy />}
    </button>
  );
}
export function Heading({
  title,
  detail,
  children,
}: {
  title: string;
  detail: string;
  children?: ReactNode;
}) {
  return (
    <div className="heading">
      <div>
        <h1>{title}</h1>
        <p>{detail}</p>
      </div>
      {children}
    </div>
  );
}
export function Stat({
  title,
  children,
}: {
  title: string;
  children: ReactNode;
}) {
  return (
    <div className="stat">
      <span>{title}</span>
      <strong>{children}</strong>
    </div>
  );
}
