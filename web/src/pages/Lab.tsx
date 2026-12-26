import { useEffect, useState } from "react";
import {
  ChartColumn,
  ArrowRight,
  Braces,
  Check,
  ChevronDown,
  CodeXml,
  FileCode2,
  Fingerprint,
  LockKeyhole,
  PenLine,
  ShieldCheck,
  Shield,
  SlidersHorizontal,
  Download,
  Undo2,
  ChevronRight,
} from "lucide-react";
import { api, bytes, number, save, type Inventory } from "../api/client";
import {
  Heading,
  CopyButton,
  Notice,
  Spinner,
  Stat,
} from "../components/Common";
const initial = {
  format: "pacs.008.001.08",
  minor: "250000",
  currency: "EUR",
  debtor: "Northwind Labs",
  creditor: "Meridian Tools",
  reference: "LAB-2026-001",
  remittance: "Equipment invoice 1042",
  debtorAccount: "TEST-DE-001",
  creditorAccount: "TEST-FR-002",
  debtorAgent: "TESTDEFFXXX",
  creditorAgent: "TESTFRPPXXX",
};
type Payment = typeof initial;
type Signed = {
  proof: {
    header: {
      sha256: string;
      keyIds: string[];
      timestamp: string;
      oids: string[];
    };
    signatures: string[];
  };
  signedXml: string;
  signatureBytes: number;
  rawBytes: number;
  signedBytes: number;
  overhead: number;
};
type Encrypted = {
  envelope: { signature: string };
  envelopeBytes: number;
  overhead: number;
};
const dual = "Ed25519+ML-DSA-65";
function money(v: string, places: number) {
  if (!/^\d+$/.test(v) || v.length > 19) return "—";
  let s = String(BigInt(v)).padStart(places + 1, "0");
  const i = s.length - places;
  return (
    BigInt(s.slice(0, i)).toLocaleString("en-US") +
    (places ? "." + s.slice(i) : "")
  );
}
function XML({ value }: { value: string }) {
  let depth = 0;
  const lines = value.startsWith("{")
    ? value.split("\n")
    : value.replace(/></g, ">\n<").split("\n");
  return (
    <pre className="codebox" aria-label="Message source">
      {lines.map((line, i) => {
        if (line.startsWith("</")) depth = Math.max(0, depth - 1);
        const indent = depth;
        if (/^<[^/!?][^>]*>$/.test(line) && !line.endsWith("/>")) depth++;
        return (
          <div className="code-row" key={i}>
            <span>{i + 1}</span>
            <code style={{ paddingLeft: indent * 17 }}>
              {line
                .split(/(<\/?[^>]+>)/g)
                .map((x, j) => (x.startsWith("<") ? <b key={j}>{x}</b> : x))}
            </code>
          </div>
        );
      })}
    </pre>
  );
}
export default function Lab({
  inventory,
  onBenchmark,
}: {
  inventory?: Inventory;
  onBenchmark?: (xml: string) => void;
}) {
  const [form, setForm] = useState(initial),
    [xml, setXml] = useState(""),
    [algo, setAlgo] = useState(dual);
  const [signed, sign] = useState<Signed>(),
    [sealed, seal] = useState<Encrypted>(),
    [verified, verify] = useState(false),
    [busy, setBusy] = useState(""),
    [error, setError] = useState(""),
    [view, setView] = useState("XML"),
    [edit, toggleEdit] = useState(false);
  const kem = inventory?.kem.includes(algo) ?? false;
  const output =
    signed?.signedXml || (sealed && JSON.stringify(sealed.envelope)) || "";
  const source =
    view === "XML"
      ? xml
      : view === "Proof"
        ? JSON.stringify(signed?.proof, null, 2)
        : output;
  const active = Boolean(busy);
  const clear = () => {
    sign(undefined);
    seal(undefined);
    verify(false);
    setView("XML");
    setError("");
    toggleEdit(false);
  };
  const change = (k: keyof Payment, v: string) => {
    setForm({ ...form, [k]: v });
    clear();
    setXml("");
  };
  async function action(op: string) {
    setError("");
    setBusy(op);
    try {
      if (op === "generate") {
        clear();
        setXml("");
        const data = await api<{ xml: string }>("payment/generate", form);
        setXml(data.xml);
      } else if (op === "sign") {
        clear();
        const res = await api<Signed>("payment/sign", { xml, algorithm: algo });
        sign(res);
        setView("Signed");
      } else if (op === "verify") {
        verify(false);
        const r = await api<{ valid: boolean }>("payment/verify", {
          xml,
          algorithm: algo,
          proof: signed?.proof,
        });
        if (!r.valid) throw Error("Signature rejected");
        verify(true);
      } else if (op === "encrypt") {
        clear();
        seal(await api<Encrypted>("payment/encrypt", { xml, algorithm: algo }));
        setView("Envelope");
      } else if (op === "decrypt") {
        verify(false);
        const r = await api<{ xml: string }>("payment/decrypt", {
          envelope: sealed?.envelope,
        });
        if (r.xml !== xml)
          throw Error("Decrypted message differs from the source");
        verify(true);
        setView("XML");
      }
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setBusy("");
    }
  }
  useEffect(() => {
    void action("generate");
  }, []);
  const field = (k: keyof Payment, title: string, max = 35) => (
    <label>
      {title}
      <input
        required
        maxLength={max}
        value={form[k]}
        onChange={(e) => change(k, e.target.value)}
      />
    </label>
  );
  const precision = inventory?.precision[form.currency] ?? 2;
  const valid =
    /^\d{1,19}$/.test(form.minor) &&
    BigInt(form.minor) > 0n &&
    BigInt(form.minor) <= 9223372036854775807n;
  const mode =
    algo === dual
      ? "Hybrid dual"
      : kem
        ? "KEM envelope"
        : algo.startsWith("ML-")
          ? "Post-quantum"
          : "Classical";
  const total = signed?.signedBytes ?? sealed?.envelopeBytes;
  const sigSize =
    signed?.signatureBytes ??
    (sealed ? atob(sealed.envelope.signature).length : undefined);
  const tab = kem ? "Envelope" : "Signed";
  return (
    <>
      <Heading
        title="Payment lab"
        detail="Generate, sign and verify an ISO 20022 credit transfer. Use test identities and accounts."
      >
        <div className="steps">
          {[
            "Generate",
            kem ? "Encrypt" : "Sign",
            kem ? "Decrypt" : "Verify",
          ].map((v, i) => {
            const done = [!!xml, !!output, verified][i];
            return (
              <div
                key={v}
                className={
                  done
                    ? "done"
                    : i === (!xml ? 0 : !output ? 1 : 2)
                      ? "current"
                      : ""
                }
              >
                <i>{done ? <Check /> : i + 1}</i>
                {v}
                {i < 2 && <ChevronRight />}
              </div>
            );
          })}
        </div>
      </Heading>
      <Notice error={error} />
      <div className="lab">
        <form
          className="panel params"
          onSubmit={(e) => {
            e.preventDefault();
            void action("generate");
          }}
        >
          <div className="bar">
            <h2>
              <SlidersHorizontal />
              Payment details
            </h2>
            <button
              type="button"
              className="text-btn"
              disabled={active}
              onClick={() => {
                clear();
                setForm(initial);
                setXml("");
                setAlgo(dual);
              }}
            >
              <Undo2 />
              Reset
            </button>
          </div>
          <fieldset disabled={active}>
            <label>
              Message type
              <div className="switch">
                {["pacs.008.001.08", "pain.001.001.09"].map((f) => (
                  <button
                    key={f}
                    type="button"
                    aria-pressed={form.format === f}
                    onClick={() => change("format", f)}
                  >
                    {f}
                  </button>
                ))}
              </div>
            </label>
            <div className="formrow amounts">
              <label>
                Amount in minor units
                <input
                  inputMode="numeric"
                  pattern="[0-9]+"
                  required
                  value={form.minor}
                  onChange={(e) => change("minor", e.target.value)}
                  maxLength={19}
                />
              </label>
              <label>
                Currency
                <select
                  value={form.currency}
                  onChange={(e) => change("currency", e.target.value)}
                >
                  {Object.keys(inventory?.precision || { EUR: 2 }).map((k) => (
                    <option key={k}>{k}</option>
                  ))}
                </select>
              </label>
            </div>
            <div className={"converted " + (!valid ? "invalid" : "")}>
              {valid
                ? money(form.minor, precision) + " " + form.currency
                : "Enter a positive 64-bit integer"}
            </div>
            <div className="formrow">
              {field("debtor", "Debtor", 140)}
              {field("creditor", "Creditor", 140)}
            </div>
            {field("reference", "End-to-end reference")}
            <details>
              <summary>
                Agents, accounts and remittance <ChevronDown />
              </summary>
              <div className="formrow">
                {field("debtorAgent", "Debtor BIC", 11)}
                {field("creditorAgent", "Creditor BIC", 11)}
              </div>
              <div className="formrow">
                {field("debtorAccount", "Debtor account")}
                {field("creditorAccount", "Creditor account")}
              </div>
              {field("remittance", "Remittance", 140)}
            </details>
            <button className="btn generate" disabled={!valid || active}>
              {busy === "generate" ? <Spinner /> : <FileCode2 />}Generate XML
              <ArrowRight />
            </button>
          </fieldset>
          <div className="signing">
            <label>
              Cryptographic algorithm <small>{mode}</small>
              <select
                aria-label="Cryptographic algorithm"
                disabled={active || !inventory}
                value={algo}
                onChange={(e) => {
                  clear();
                  setAlgo(e.target.value);
                }}
              >
                {(inventory
                  ? [...inventory.signing, ...inventory.kem]
                  : [dual]
                ).map((a) => (
                  <option key={a} value={a}>
                    {a === dual ? "Ed25519 + ML-DSA-65" : a}
                  </option>
                ))}
              </select>
            </label>
            <div className="formrow">
              <button
                type="button"
                className="btn primary"
                disabled={!xml || active || !inventory}
                onClick={() => action(kem ? "encrypt" : "sign")}
              >
                {busy === "sign" || busy === "encrypt" ? (
                  <Spinner />
                ) : kem ? (
                  <LockKeyhole />
                ) : (
                  <PenLine />
                )}
                {kem ? "Encrypt" : "Sign message"}
              </button>
              <button
                type="button"
                className="btn"
                disabled={!output || active}
                onClick={() => action(kem ? "decrypt" : "verify")}
              >
                {busy === "verify" || busy === "decrypt" ? (
                  <Spinner />
                ) : (
                  <ShieldCheck />
                )}
                {kem ? "Decrypt" : "Verify"}
              </button>
            </div>
            {onBenchmark && (
              <button
                className="text-btn transfer"
                type="button"
                disabled={!xml || active}
                onClick={() => onBenchmark(xml)}
              >
                <ChartColumn />
                Benchmark this XML
                <ArrowRight />
              </button>
            )}
          </div>
        </form>
        <div className="workspace">
          <section className="panel source">
            <div className="bar">
              <h2>
                <CodeXml />
                Message inspector
              </h2>
              <div className="flex items-center gap-1">
                <button
                  className="text-btn"
                  disabled={!xml || active}
                  onClick={() => {
                    setView("XML");
                    toggleEdit(!edit);
                  }}
                >
                  {edit ? "Done" : "Edit XML"}
                </button>
                <CopyButton value={source} />
                <button
                  className="icon"
                  aria-label="Download message"
                  title="Download message"
                  disabled={!source}
                  onClick={() =>
                    save(
                      source,
                      "text/plain",
                      view + (source.startsWith("{") ? ".json" : ".xml"),
                    )
                  }
                >
                  <Download />
                </button>
              </div>
            </div>
            <div className="tabs">
              {["XML", tab, ...(kem ? [] : ["Proof"])].map((t) => (
                <button
                  key={t}
                  disabled={t !== "XML" && !output}
                  aria-pressed={view === t}
                  onClick={() => {
                    setView(t);
                    toggleEdit(false);
                  }}
                >
                  {t === "XML" ? "Raw XML" : t === "Signed" ? "Signed XML" : t}
                </button>
              ))}
              <span>{source ? number(bytes(source)) + " B" : "—"}</span>
            </div>
            {edit ? (
              <textarea
                aria-label="Raw XML"
                disabled={active}
                value={xml}
                onChange={(e) => {
                  setXml(e.target.value);
                  verify(false);
                  setError("");
                }}
              />
            ) : source ? (
              <XML
                value={
                  view === "Envelope"
                    ? JSON.stringify(sealed?.envelope, null, 2)
                    : source
                }
              />
            ) : (
              <div className="empty">
                {active ? (
                  <>
                    <Spinner />
                    Generating XML
                  </>
                ) : (
                  <>
                    <Braces />
                    Generate XML to inspect the message.
                  </>
                )}
              </div>
            )}
          </section>
          <section className="panel proof">
            <div className="bar">
              <h2>
                <Fingerprint />
                {kem ? "Envelope details" : "Signature details"}
              </h2>
              <div
                className={"badge " + (verified ? "good" : "")}
                aria-live="polite"
              >
                {verified ? <ShieldCheck /> : <Shield />}
                {verified
                  ? kem
                    ? "Decrypted"
                    : "Verified"
                  : output
                    ? "Unverified"
                    : kem
                      ? "Unencrypted"
                      : "Unsigned"}
              </div>
            </div>
            <div className="stats">
              <Stat title="Raw XML">
                {xml ? number(bytes(xml)) + " B" : "—"}
              </Stat>
              <Stat title={kem ? "Envelope" : "Signed XML"}>
                {total ? number(total) + " B" : "—"}
              </Stat>
              <Stat title="Signature">
                {sigSize ? number(sigSize) + " B" : "—"}
              </Stat>
              <Stat title="Overhead">
                {total
                  ? "+" +
                    number(total - (signed?.rawBytes ?? bytes(xml))) +
                    " B"
                  : "—"}
              </Stat>
            </div>
            <div className="digest">
              <span>{kem ? "KEM suite" : "SHA-256"}</span>
              <code>
                {kem
                  ? algo
                  : signed?.proof.header.sha256 ||
                    "Sign the message to calculate its digest"}
              </code>
              <CopyButton value={signed?.proof.header.sha256 || ""} />
            </div>
          </section>
        </div>
      </div>
    </>
  );
}
