CREATE TABLE schema_migrations (
 version integer PRIMARY KEY, applied_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE algorithm_registry (
 name text PRIMARY KEY, family text NOT NULL CHECK (family IN ('classical','pqc','hybrid','kem')),
 created_at timestamptz NOT NULL DEFAULT now()
);
INSERT INTO algorithm_registry(name,family) VALUES
 ('Ed25519','classical'),('RSA-2048/PSS','classical'),('ECDSA-P256','classical'),
 ('ML-DSA-44','pqc'),('ML-DSA-65','pqc'),('ML-DSA-87','pqc'),('Ed25519+ML-DSA-65','hybrid'),
 ('ML-KEM-768','kem'),('X25519MLKEM768','kem');
CREATE TABLE benchmark_runs (
 id text PRIMARY KEY, config jsonb NOT NULL, report jsonb,
 status text NOT NULL CHECK (status IN ('running','failed','complete')),
 started_at timestamptz NOT NULL DEFAULT now(), finished_at timestamptz,
 CHECK ((status='complete')=(report IS NOT NULL))
);
CREATE INDEX latest_runs ON benchmark_runs(status,finished_at DESC);
CREATE TABLE benchmark_metrics (
 run_id text REFERENCES benchmark_runs(id) ON DELETE CASCADE,
 algorithm text REFERENCES algorithm_registry(name), metrics jsonb NOT NULL,
 created_at timestamptz NOT NULL DEFAULT now(), PRIMARY KEY(run_id,algorithm)
);
CREATE INDEX metric_algorithms ON benchmark_metrics(algorithm,created_at DESC);
CREATE TABLE payment_test_records (
 request_id text PRIMARY KEY, operation text NOT NULL CHECK (operation IN ('generate','sign','verify','encrypt','decrypt')),
 format text NOT NULL CHECK (format IN ('pacs.008.001.08','pain.001.001.09')), algorithm text REFERENCES algorithm_registry(name),
 size_bytes integer NOT NULL CHECK (size_bytes BETWEEN 1 AND 65536), valid boolean NOT NULL,
 created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX payment_time ON payment_test_records(created_at DESC);
CREATE TABLE cbom_rails (
 name text PRIMARY KEY, current_algorithm text NOT NULL REFERENCES algorithm_registry(name),
 target_tps integer NOT NULL CHECK (target_tps>0),max_bytes integer NOT NULL CHECK(max_bytes>0),
 sla_ms integer NOT NULL CHECK(sla_ms>0),profile text NOT NULL,illustrative boolean NOT NULL DEFAULT true,
 created_at timestamptz NOT NULL DEFAULT now()
);
INSERT INTO cbom_rails(name,current_algorithm,target_tps,max_bytes,sla_ms,profile,illustrative) VALUES
 ('TARGET2-RTGS','RSA-2048/PSS',300,16384,50,'High-value settlement',true),
 ('SWIFT-CBPR+','RSA-2048/PSS',500,10000,200,'Cross-border credit transfer',true),
 ('FedNow-Instant','ECDSA-P256',1500,8192,25,'Instant retail payments',true),
 ('SEPA-SCT-Inst','Ed25519',2000,12288,10,'Instant credit transfer',true),
 ('Legacy-HSM-Auth','RSA-2048/PSS',100,4096,25,'Size-constrained signing appliance',true);
CREATE TABLE cbom_audit_results (
 run_id text REFERENCES benchmark_runs(id) ON DELETE CASCADE,rail text REFERENCES cbom_rails(name),
 algorithm text REFERENCES algorithm_registry(name),status text NOT NULL CHECK(status IN ('PASS','WARN','SLA_BREACH','PAYLOAD_OVERFLOW','NO_BENCHMARK_DATA')),
 result jsonb NOT NULL,created_at timestamptz NOT NULL DEFAULT now(),PRIMARY KEY(run_id,rail,algorithm)
);
CREATE INDEX audit_rail ON cbom_audit_results(rail,created_at DESC);
CREATE TABLE application_audit_logs (
 id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,request_id text NOT NULL,operation text NOT NULL,
 outcome text NOT NULL,created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX audit_ids ON application_audit_logs(request_id);
CREATE INDEX audit_time ON application_audit_logs(created_at DESC);
CREATE TABLE idempotency_records (
 key_hash text PRIMARY KEY CHECK(length(key_hash)=64),request_id text NOT NULL,
 created_at timestamptz NOT NULL DEFAULT now(), expires_at timestamptz NOT NULL DEFAULT now()+interval '24 hours'
);
CREATE INDEX expired_keys ON idempotency_records(expires_at);
INSERT INTO schema_migrations(version) VALUES(1);
