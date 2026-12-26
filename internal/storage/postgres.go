package storage

import (
	"context"
	"errors"
	"github.com/Arhaan-Siddiquee/PQCPay/internal/api"
	"github.com/Arhaan-Siddiquee/PQCPay/internal/bench"
	"github.com/Arhaan-Siddiquee/PQCPay/internal/cbom"
	c "github.com/Arhaan-Siddiquee/PQCPay/internal/crypto"
	"github.com/Arhaan-Siddiquee/PQCPay/migrations"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"net/url"
	"time"
)

type DB struct{ pool *pgxpool.Pool }

func Open(ctx context.Context, dsn string, production bool) (*DB, error) {
	u, err := url.Parse(dsn)
	if err != nil || u.Host == "" {
		return nil, errors.New("invalid connection configuration")
	}
	if production {
		q := u.Query()
		q.Set("sslmode", "verify-full")
		q.Del("channel_binding")
		u.RawQuery = q.Encode()
	}
	cfg, err := pgxpool.ParseConfig(u.String())
	if err != nil {
		return nil, errors.New("invalid pool configuration")
	}
	if production && (cfg.ConnConfig.TLSConfig == nil || cfg.ConnConfig.TLSConfig.InsecureSkipVerify || len(cfg.ConnConfig.Fallbacks) != 0) {
		return nil, errors.New("verified TLS required")
	}
	cfg.MaxConns = 6
	cfg.MinConns = 0
	cfg.MaxConnIdleTime = 2 * time.Minute
	cfg.MaxConnLifetime = 30 * time.Minute
	cfg.ConnConfig.ConnectTimeout = 8 * time.Second
	cfg.ConnConfig.DefaultQueryExecMode = pgx.QueryExecModeCacheDescribe
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, err
	}
	if err = pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, err
	}
	return &DB{pool}, nil
}
func (d *DB) Close() { d.pool.Close() }
func (d *DB) Ping(ctx context.Context) error {
	var version int
	return d.pool.QueryRow(ctx, "SELECT version FROM schema_migrations WHERE version=1").Scan(&version)
}
func (d *DB) Migrate(ctx context.Context) error {
	return pgx.BeginFunc(ctx, d.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(961436)"); err != nil {
			return err
		}
		var exists bool
		if err := tx.QueryRow(ctx, "SELECT to_regclass('public.schema_migrations') IS NOT NULL").Scan(&exists); err != nil {
			return err
		}
		if exists {
			var version int
			return tx.QueryRow(ctx, "SELECT version FROM schema_migrations WHERE version=1").Scan(&version)
		}
		_, err := tx.Exec(ctx, migrations.Initial, pgx.QueryExecModeSimpleProtocol)
		return err
	})
}
func (d *DB) write(ctx context.Context, id, op, key, result string, f func(pgx.Tx) error) error {
	return pgx.BeginFunc(ctx, d.pool, func(tx pgx.Tx) error {
		if key != "" {
			tag, err := tx.Exec(ctx, "INSERT INTO idempotency_records(key_hash,request_id) VALUES ($1,$2) ON CONFLICT (key_hash) DO UPDATE SET request_id=EXCLUDED.request_id,created_at=now(),expires_at=EXCLUDED.expires_at WHERE idempotency_records.expires_at<=now()", c.Digest([]byte(op+"\x00"+key)), id)
			if err != nil {
				return err
			}
			if tag.RowsAffected() != 1 {
				return api.ErrDuplicate
			}
		}
		if err := f(tx); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, "INSERT INTO application_audit_logs(request_id,operation,outcome) VALUES ($1,$2,$3)", id, op, result)
		return err
	})
}
func (d *DB) Record(ctx context.Context, id, op, key, format, algorithm string, size int, valid bool) error {
	outcome := "accepted"
	if !valid {
		outcome = "rejected"
		algorithm = ""
	}
	return d.write(ctx, id, op, key, outcome, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, "INSERT INTO payment_test_records(request_id,operation,format,algorithm,size_bytes,valid) VALUES ($1,$2,$3,NULLIF($4,''),$5,$6)", id, op, format, algorithm, size, valid)
		return err
	})
}
func (d *DB) Begin(ctx context.Context, id, key string, cfg bench.Config) error {
	return d.write(ctx, id, "benchmark", key, "running", func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, "INSERT INTO benchmark_runs(id,config,status) VALUES ($1,$2::jsonb,'running')", id, cfg)
		return err
	})
}
func (d *DB) Fail(ctx context.Context, id string) error {
	return d.write(ctx, id, "benchmark", "", "failed", func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, "UPDATE benchmark_runs SET status='failed',finished_at=now() WHERE id=$1 AND status='running'", id)
		return err
	})
}
func (d *DB) Finish(ctx context.Context, r bench.Report, results []cbom.Result) error {
	return d.write(ctx, r.ID, "benchmark", "", "complete", func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, "UPDATE benchmark_runs SET report=$2::jsonb,status='complete',finished_at=now() WHERE id=$1 AND status='running'", r.ID, r)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return errors.New("run no longer active")
		}
		var batch pgx.Batch
		for _, m := range r.Metrics {
			batch.Queue("INSERT INTO benchmark_metrics(run_id,algorithm,metrics) VALUES ($1,$2,$3::jsonb)", r.ID, m.Algorithm, m)
		}
		for _, x := range results {
			batch.Queue("INSERT INTO cbom_audit_results(run_id,rail,algorithm,status,result) VALUES ($1,$2,$3,$4,$5::jsonb)", r.ID, x.Rail, x.Algorithm, x.Status, x)
		}
		return tx.SendBatch(ctx, &batch).Close()
	})
}
func (d *DB) Latest(ctx context.Context) (*bench.Report, error) {
	var r bench.Report
	err := d.pool.QueryRow(ctx, "SELECT report FROM benchmark_runs WHERE status='complete' AND report->>'source' IN ('file','xml','lab') ORDER BY finished_at DESC LIMIT 1").Scan(&r)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return &r, err
}
func (d *DB) ByID(ctx context.Context, id string) (*bench.Report, error) {
	var r bench.Report
	err := d.pool.QueryRow(ctx, "SELECT report FROM benchmark_runs WHERE status='complete' AND id=$1", id).Scan(&r)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return &r, err
}
func (d *DB) Rails(ctx context.Context) ([]cbom.Rail, error) {
	rows, err := d.pool.Query(ctx, "SELECT name,current_algorithm,target_tps,max_bytes,sla_ms,profile,illustrative FROM cbom_rails WHERE illustrative=false ORDER BY name")
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[cbom.Rail])
}
func (d *DB) Maintain(ctx context.Context) error {
	_, err := d.pool.Exec(ctx, "DELETE FROM idempotency_records WHERE expires_at<=now()")
	if err != nil {
		return err
	}
	_, err = d.pool.Exec(ctx, "UPDATE benchmark_runs SET status='failed',finished_at=now() WHERE status='running' AND started_at<now()-interval '10 minutes'")
	return err
}
