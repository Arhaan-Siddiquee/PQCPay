package storage

import (
	"errors"
	"github.com/Arhaan-Siddiquee/PQCPay/internal/api"
	"github.com/Arhaan-Siddiquee/PQCPay/internal/bench"
	"github.com/Arhaan-Siddiquee/PQCPay/internal/cbom"
	c "github.com/Arhaan-Siddiquee/PQCPay/internal/crypto"
	iso "github.com/Arhaan-Siddiquee/PQCPay/internal/iso20022"
	"os"
	"testing"
)

func TestPostgres(t *testing.T) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("set TEST_DATABASE_URL to an isolated test database")
	}
	ctx := t.Context()
	d, err := Open(ctx, url, false)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	for range 2 {
		if err = d.Migrate(ctx); err != nil {
			t.Fatal(err)
		}
	}
	id := c.ID()
	if err = d.Record(ctx, id, "sign", id, iso.Pacs, c.Dual, 512, true); err != nil {
		t.Fatal(err)
	}
	if err = d.Record(ctx, c.ID(), "sign", id, iso.Pacs, c.Dual, 512, true); !errors.Is(err, api.ErrDuplicate) {
		t.Fatal(err)
	}
	rails, err := d.Rails(ctx)
	if err != nil || len(rails) != 0 {
		t.Fatal(err)
	}
	cfg := bench.Default()
	cfg.Requests = 4
	raw, err := iso.Generate(iso.Default())
	if err != nil {
		t.Fatal(err)
	}
	work, err := bench.Prepare(cfg, raw, "xml", true)
	if err != nil {
		t.Fatal(err)
	}
	if err = d.Begin(ctx, id, id, work.Config()); err != nil {
		t.Fatal(err)
	}
	r, err := work.Run(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if err = d.Finish(ctx, r, cbom.Compare(rails, &r).Results); err != nil {
		t.Fatal(err)
	}
	saved, err := d.Latest(ctx)
	if err != nil || saved == nil || saved.ID != id || len(saved.Metrics) != 9 {
		t.Fatal(err)
	}
	byID, e := d.ByID(ctx, id)
	if e != nil || byID == nil || byID.ID != id {
		t.Fatal("lookup by ID", e)
	}
	if unknown, e := d.ByID(ctx, c.ID()); e != nil || unknown != nil {
		t.Fatal("unknown run leaked latest")
	}
	if err = d.Maintain(ctx); err != nil {
		t.Fatal(err)
	}
}
