# PQCPay

[Payment lab](https://pqcpay.vercel.app/) · [Benchmarks](https://pqcpay.vercel.app/#benchmarks) · [Readiness audit](https://pqcpay.vercel.app/#audit) · [Gateway health](https://pqcpay-api.onrender.com/api/v1/health)

A payment lab for a practical migration question. What happens to a credit transfer's size and processing time when both Ed25519 and ML-DSA-65 have to verify?

Upload or paste de-identified payment XML, or generate a test transfer in Payment lab. The Go gateway validates the document against its ISO 20022 schema and compares nine cryptographic configurations on that message. The readiness audit checks the selected run against your latency, throughput and output size requirements.

**Use test data only.** Anyone can sign with the lab keys and decrypt lab envelopes through this public API. No money moves. A successful verification demonstrates integrity under a lab key, with no assertion of user identity, payment authorization, regulatory approval, FIPS validation or rail compatibility.

## Try a change of one cent

1. In **Payment lab**, generate a transfer and choose **Ed25519 + ML-DSA-65**.
2. Sign, verify, then open **Edit XML**. Change the final digit of the amount and verify again. A valid but changed document returns HTTP 422. Invalid schema or money fields return HTTP 400.
3. Inspect **Proof** for component key IDs, OIDs, the SHA-256 digest and both signatures. The inspector indents the XML for reading. Copy and download preserve the wire text.
4. Choose ML-KEM-768 or X25519MLKEM768 to encrypt and decrypt a transfer. Switch between pacs and pain to exercise both profiles.
5. Choose **Benchmark this XML** to carry the current document into the benchmark form.

## Benchmark a message

1. In [Benchmarks](https://pqcpay.vercel.app/#benchmarks), paste or upload one de-identified UTF-8 `pacs.008.001.08` or `pain.001.001.09` document up to 64 KiB. You can also use a message from Payment lab. The form shows the input source and byte count.
2. Set the offered rate, p99 budget and optional maximum output bytes. Choose **Run benchmark**. Missing or invalid XML stops the run before any measurements are recorded. The service uses the exact submitted document and reports both original and canonical bytes.
3. Select **Audit this run**. The gateway loads the completed report by ID and evaluates all nine measured configurations. An unset size limit skips the size check. Zero target TPS means unpaced. The key inventory shows the gateway’s public keys separately from the isolated keys used in measurements.
4. Use **Add rail** or **Import JSON / YAML** to compare the selected baseline with hybrid signing and ML-DSA-65. Export the findings as CSV or JSON. **Save profiles** downloads your rail definitions for reuse.

The console remembers up to 20 run IDs with their source, format and timestamp in this tab’s session storage. XML and custom rail definitions stay in memory in the browser and are sent to the gateway for processing. Reloading clears these inputs. Run metadata and results are public through the API. The run picker keeps your own history separate from other tabs and users. It provides no access control.

## Rail inventory

Import a single list of 1–50 profiles in JSON or YAML, up to 64 KiB. Choose `Ed25519`, `ECDSA-P256` or `RSA-2048/PSS` as the current algorithm. Give each profile a unique name and positive integer limits for throughput in operations per second, output bytes and p99 latency in milliseconds. The following example uses illustrative values.

```yaml
- name: Internal transfer
  profile: Single credit transfer
  current: Ed25519
  targetTps: 100
  maxBytes: 4096
  sla: 25
  illustrative: true
```

Imports replace the list only after validation. The five historical examples in [configs](configs) are available for explicit import. The live console excludes those examples by default. A passing result applies only to the measured window and supplied thresholds. PQCPay has no connection to external payment networks.

## Historical Render measurement with a generated fixture

On 26 December 2026 the Singapore free instance completed 160 operations per configuration at a target of 100 TPS with a 2,048-byte fixture. The hybrid signature was 3,373 bytes. With base64 encoding and the XML wrapper the message reached 7,122 bytes. A 4,096-byte legacy limit would reject that transfer even though the hybrid p99 was only 2.073 ms.

Across all nine configurations the run recorded 1,440 successes, zero errors and zero queue drops. RSA-PSS p99 reached 97.296 ms. The sample audit returned 11 warnings, two latency breaches and two overflows. The offered rate was below most rail targets. A warning at that rate does not establish a capacity limit.

[Benchmark JSON](reports/2026-12-26/benchmark.json) · [Benchmark CSV](reports/2026-12-26/benchmark.csv) · [Audit JSON](reports/2026-12-26/cbom.json) · [Audit CSV](reports/2026-12-26/cbom.csv)

These exports capture run `b12eb56d275cab5c75bfb7c3ef814475` on [53ea442](https://github.com/Arhaan-Siddiquee/PQCPay/commit/53ea442aad161ba98bd19413c2d92105da9b2e1f). These historical exports use the earlier sample rail profiles. They are separate from the live console.

## What is measured

The CLI works without a database or cloud account. Build with Go 1.26.12, a C compiler, pkg-config and libxml2 development headers.

```sh
make build
bin/pqcpay bench -workers 2 -concurrency 4 -requests 500 -duration-ms 3000 \
  -xml payment.xml -max-bytes 4096 -tps 200 -sla 25 -queue 32 -csv bench.csv > bench.json
bin/pqcpay cbom -rails rails.yaml -report bench.json -csv audit.csv > audit.json
```

Each configuration gets a separate submission window. The first limit reached ends submissions. Zero TPS selects unpaced operation. A semaphore caps in-flight requests. Workers drain a bounded queue and a full queue counts as a drop. Supply your own payment.xml and rails.yaml files. Omit `-rails` for checks against the benchmark settings alone. The CLI also accepts an explicit `-payload 2048` in place of `-xml payment.xml` for a generated, whitespace-padded fixture. Reports label this source as `generated`. The web benchmark requires XML. Schema validation and C14N happen before the clock starts. The benchmark measures local cryptographic work, excluding networks and PostgreSQL.

- **Key generation** measures up to three fresh generations, including key import. Sign and verify use reusable, isolated test keys. The KEM columns measure seal and open, including ML-DSA-65.
- **Round trip** covers queue wait, sign or seal, serialization and verify or open. Percentiles use nearest ranks among successful requests. Samples are in milliseconds. Signature and wire sizes are maxima for the window, which matters for variable-length ECDSA DER signatures.
- **TPS** divides successes by elapsed time through queue drain. Sustainable TPS is reported only for a window of at least one second with at least 30 successes, p99 within the configured SLA and at most 0.1% failures plus drops among attempts. This short-window estimate says nothing about long-term capacity. Allocations are process-wide Go runtime deltas. Concurrent gateway traffic can affect them.
- **CBOM** evaluates the current classical algorithm, dual signing and ML-DSA-65. Missing results, size overflows and latency breaches are evaluated first. Unqualified throughput, inadequate capacity or errors trigger a warning. All rail names and thresholds in the sample files are illustrative.

## Wire format and trust boundary

The gateway supports Ed25519, ECDSA P-256 with SHA-256, RSA-2048/PSS with SHA-256 and hash-length salt, ML-DSA-44/65/87, and Ed25519 + ML-DSA-65. Classical operations use Go's standard library. [CIRCL v1.6.5](https://github.com/cloudflare/circl/tree/v1.6.5) supplies [ML-DSA](https://csrc.nist.gov/pubs/fips/204/final), [ML-KEM](https://csrc.nist.gov/pubs/fips/203/final) and the X25519MLKEM768 construction.

The custom SignedPayment XML wrapper carries a header, base64 signatures and canonical XML. This is a PQCPay format outside W3C XMLDSig. The signed input is the domain prefix `PQCPay/v1/payment`, a zero byte, then Go JSON encoding of the typed header. It binds the digest of C14N 1.1 XML without comments, timestamp, random nonce, algorithm, OIDs and key IDs. Verification takes the original XML, proof and **independently selected** expected algorithm. Both hybrid signatures must verify. A client must pin its policy. A timestamp and nonce alone do not prevent replay.

The KEM uses fresh encapsulation randomness, HKDF-SHA256 with suite separation, and AES-256-GCM with a random 96-bit nonce. Authenticated metadata binds both parties' key IDs, encapsulation, nonce and suite. ML-DSA-65 covers the entire sealed body before decapsulation. The hybrid KEM is an experimental application of CIRCL's TLS-oriented combiner outside TLS. X25519 alone is classical.

### ISO sources

The two unmodified, standalone XSD files are from the [ISO 20022 archive](https://www.iso20022.org/catalogue-messages/iso-20022-messages-archive), retrieved via the mirrors below. SHA-256 values match the [independent inventory](https://github.com/deniskarlinsky/iso20022-mcp/blob/master/src/pactus/schemas/SCHEMAS.md).

| Definition | Retrieval mirror | SHA-256 |
| --- | --- | --- |
| [pacs.008.001.08](https://www.iso20022.org/message/14231/download) | [moov-io](https://github.com/moov-io/fedwire20022/blob/master/xsd/iso/pacs.008.001.08.xsd) | `cf048155f70cacd03f1f1dfadf66cba8752be93c249c267351782fd6adb023f7` |
| [pain.001.001.09](https://www.iso20022.org/message/14346/download) | [fortesp](https://github.com/fortesp/xsd2xml/blob/master/tests/resources/pain.001.001.09.xsd) | `de038b373e47b0077b1832ddd81f4b2f1eb25d35721f62da1e38b7f5a09fda24` |

The lab profile supports one transfer and one principal amount. It excludes supplementary data, control sums, secondary currency amounts, DTDs, comments and entity declarations. Maximum XML size is 64 KiB. Entity substitution is disabled and libxml2 runs with network access disabled. The API accepts positive integer minor units as a decimal **string**, parses int64 and checks currency precision and XSD limits. The supported currency set is in the algorithm inventory.

## HTTP and gRPC

All REST paths use `/api/v1`. POST bodies use JSON. For payments and benchmark submissions a client can send a unique `Idempotency-Key` of 8–128 characters. Reuse on the same operation within 24 hours returns 409. Only a hash is persisted. The server records one operation per key and does not cache payment bodies.

| Method | Path | Input or response |
| --- | --- | --- |
| POST | `payment/generate` | `{"format":"pacs.008.001.08","minor":"250000","currency":"EUR","debtor":"Northwind Labs","creditor":"Meridian Tools"}` |
| POST | `payment/sign` | XML and algorithm → proof, signed XML and byte counts |
| POST | `payment/verify` | XML, expected algorithm and proof |
| POST | `payment/encrypt` | XML and KEM algorithm → envelope |
| POST | `payment/decrypt` | Envelope → authenticated XML |
| POST | `benchmark/run` | Required `xml` string, optional `source` (xml, file, lab) and flat numeric settings such as `{"requests":150,"workers":2,"concurrency":4,"queue":32,"durationMs":2000,"targetTps":100,"sla":25,"maxBytes":4096}`. The server computes `payload` from the document. |
| GET | `benchmark/results?run=ID`, `cbom?run=ID` | Report or checks for one completed run. Omitting the query returns the latest public XML submission if available. |
| POST | `cbom` | Provide `run` and either a `rails` array or an `inventory` string containing JSON or YAML. The server retrieves measurements from PostgreSQL. Custom profiles are evaluated in memory. |
| GET | `algorithms`, `metrics`, `health` | Public keys and currency precision, process counters, database health |

Use `format=csv` as a query parameter on benchmark results and audit requests for CSV.

[Payment protobuf](proto/payment.proto) defines Sign and Verify. Public gRPC-Web and Connect clients use the HTTPS origin and the generated service paths. The optional native gRPC listener uses `GRPC_ADDR` on a trusted local network. Compose publishes it on loopback. Native gRPC is disabled on free Render because inbound private networking is unavailable. Never expose the plaintext listener directly to the internet.

## Operations

- Local development uses Node 24 and PostgreSQL 17. With Docker available, set a disposable, URL-safe `POSTGRES_PASSWORD` in the shell and run `docker compose up --build`. In another terminal run `make web`. The development proxy forwards API calls to port 8080. Without Docker, set `DATABASE_URL`, run `make migrate`, then `make serve`.
- `make test` runs Go tests, the race detector, vet, frontend tests and a production build. Set `TEST_DATABASE_URL` to a dedicated empty PostgreSQL database for the integration test. It creates tables and writes test rows.
- For an opt-in test of the deployed HTTPS endpoints, set `PQCPAY_TEST_API` and `PQCPAY_TEST_WEB` to the two origins, then run `go test -count=1 ./integration`. This issues synthetic requests, including two expected invalid signature checks, and leaves the current benchmark intact.
- Render builds the root Dockerfile and runs `pqcpay serve` as a non-root user. Production requires `DATABASE_URL` with verified TLS, `KEY_BUNDLE` and an exact HTTPS `WEB_ORIGIN`. Apply migrations as the owner before starting the gateway. The application uses a separate runtime role and a six-connection pgx pool. Neon stores reports, audit results for operator-configured rails, request metadata and idempotency hashes. The public rail editor sends profiles for an in-memory comparison only. Payment XML, account values and signing secrets are excluded.
- The Vercel build uses the repository root, installs under `web` and serves `web/dist`. Only the public Render origin goes in `VITE_API_BASE_URL`. Hash navigation preserves a single entry point.
- Local keys are ephemeral. `bin/pqcpay keys -out /secure/path/lab.secret` creates a new mode-0600 file. Supply its contents through a protected Render environment variable. Running the command with the current bundle injected generates a new version and retains retired keys for verification and decryption. Add `-revoke` to invalidate all old versions. Protect the entire file as private key material. The Provider interface allows a hardware-backed implementation in the future.
- The diagnostics button shows live counters, worker pressure, benchmark activity and public key IDs. A single public benchmark runs at a time. Errors include request IDs. Infrastructure logs omit payment bodies and credentials. The free service can sleep, so the first request may take longer.
