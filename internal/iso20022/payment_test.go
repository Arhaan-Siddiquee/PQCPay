package iso20022

import (
	"bytes"
	c "github.com/Arhaan-Siddiquee/PQCPay/internal/crypto"
	"strings"
	"testing"
)

func TestPayments(t *testing.T) {
	e, err := c.Local()
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{Pacs, Pain} {
		t.Run(f, func(t *testing.T) {
			p := Default()
			p.Format = f
			p.Debtor = "A & B"
			raw, err := Generate(p)
			if err != nil {
				t.Fatal(err)
			}
			d, err := Validate(raw)
			if err != nil || d.Amount != 250000 {
				t.Fatal(err)
			}
			d2, err := Validate(strings.Replace(raw, "&amp;", "&#38;", 1))
			if err != nil || !bytes.Equal(d.Canonical, d2.Canonical) {
				t.Fatal("canonicalization")
			}
			proof, _ := e.Sign(c.Dual, d.Canonical)
			d3, err := Validate(strings.Replace(raw, "2500.00", "2500.01", 1))
			if err != nil || e.Verify(c.Dual, d3.Canonical, proof) == nil {
				t.Fatal("tampering")
			}
			for _, bad := range []string{strings.Replace(raw, "SHAR", "FOOO", 1) + "<bad/>", strings.ReplaceAll(raw, "MsgId", "Invalid"), strings.Replace(raw, f, "untrusted", 1), strings.Replace(raw, "2500.00", "0.001", 1), strings.Replace(raw, "2500.00", "92233720368547758.08", 1), "<!DOCTYPE foo [<!ENTITY e SYSTEM 'file:///nonexistent'>]>" + raw, strings.Repeat(" ", MaxXML) + raw} {
				if _, err := Validate(bad); err == nil {
					t.Fatal("unsafe or schema-invalid XML accepted")
				}
			}
		})
	}
}
func TestAmounts(t *testing.T) {
	for _, s := range []string{"-1", "+1", ".01", "1.", "1e2", "0.00", "1.000", "92233720368547758.08"} {
		if _, e := ParseAmount(s, "EUR"); e == nil {
			t.Error(s)
		}
	}
	for _, ccy := range []string{"JPY", "KWD", "INR"} {
		v, e := decimal("101", ccy)
		n, e2 := ParseAmount(v, ccy)
		if n != 101 || e != nil || e2 != nil {
			t.Error(ccy)
		}
	}
}
