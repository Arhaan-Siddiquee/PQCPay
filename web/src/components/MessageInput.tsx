import { useRef, useState } from "react";
import { FileUp, FileCode2, Trash2, FlaskConical } from "lucide-react";
import { bytes, number } from "../api/client";
import { sourceName, useRuns } from "../hooks/useRuns";
export async function readInput(file: File) {
  if (file.size > 65536 || file.size === 0)
    throw Error("Choose a nonempty file up to 64 KiB.");
  const text = new TextDecoder("utf-8", {
    fatal: true,
    ignoreBOM: true,
  }).decode(await file.arrayBuffer());
  if (!text.trim()) throw Error("The file is empty.");
  return text;
}
export default function MessageInput() {
  const { message, change, setError, busy } = useRuns();
  const file = useRef<HTMLInputElement>(null);
  const [reading, setReading] = useState(false);
  const size = bytes(message.text);
  async function load(item?: File) {
    if (!item || busy || reading) return;
    setReading(true);
    change({ text: "", source: "xml" });
    try {
      const text = await readInput(item);
      change({ text, source: "file" });
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setReading(false);
    }
  }
  return (
    <section className="panel workload">
      <div className="bar">
        <h2>
          <FileCode2 />
          Payment message
        </h2>
        <div className="flex items-center gap-2">
          {size > 0 && (
            <button
              className="icon"
              type="button"
              title="Clear XML"
              aria-label="Clear XML"
              disabled={busy || reading}
              onClick={() => change({ text: "", source: "xml" })}
            >
              <Trash2 />
            </button>
          )}
          <button
            className="btn small"
            type="button"
            disabled={busy || reading}
            onClick={() => file.current?.click()}
          >
            <FileUp />
            Upload XML
          </button>
          <input
            ref={file}
            hidden
            aria-label="Choose XML file"
            type="file"
            accept=".xml,text/xml,application/xml"
            onChange={(e) => {
              void load(e.target.files?.[0]);
              e.target.value = "";
            }}
          />
        </div>
      </div>
      <div
        className="input-body"
        onDragOver={(e) => e.preventDefault()}
        onDrop={(e) => {
          e.preventDefault();
          void load(e.dataTransfer.files[0]);
        }}
      >
        <textarea
          className="message-input"
          spellCheck={false}
          aria-label="Payment XML"
          placeholder="Drop a file here or paste a pacs.008.001.08 or pain.001.001.09 document"
          value={message.text}
          disabled={busy || reading}
          onChange={(e) => change({ text: e.target.value, source: "xml" })}
        />
        <div className="input-foot">
          <span className={size > 65536 ? "invalid" : ""}>
            {size
              ? sourceName(message.source) + " · " + number(size) + " B"
              : "UTF-8 · 64 KiB maximum"}
          </span>
          <a className="link" href="#lab">
            <FlaskConical />
            Use the payment lab
          </a>
        </div>
        <p className="help">
          Remove personal and account details before submitting. The gateway
          validates your XML and keeps only measurements and run metadata.
        </p>
      </div>
    </section>
  );
}
