package iso20022

import (
	"bytes"
	"encoding/base64"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	c "github.com/Arhaan-Siddiquee/PQCPay/internal/crypto"
)

const (
	Pacs   = "pacs.008.001.08"
	Pain   = "pain.001.001.09"
	ns     = "urn:iso:std:iso:20022:tech:xsd:"
	MaxXML = 65536
)

type Payment struct {
	Format          string `json:"format"`
	Minor           string `json:"minor"`
	Currency        string `json:"currency"`
	Debtor          string `json:"debtor"`
	Creditor        string `json:"creditor"`
	DebtorAccount   string `json:"debtorAccount"`
	CreditorAccount string `json:"creditorAccount"`
	DebtorAgent     string `json:"debtorAgent"`
	CreditorAgent   string `json:"creditorAgent"`
	Reference       string `json:"reference"`
	Remittance      string `json:"remittance"`
}
type Document struct {
	Format    string
	Canonical []byte
	Amount    int64
	Currency  string
}

var Precision = map[string]int{"USD": 2, "EUR": 2, "GBP": 2, "INR": 2, "SGD": 2, "JPY": 0, "KRW": 0, "KWD": 3, "BHD": 3, "CHF": 2, "CAD": 2, "AUD": 2}
var digits = regexp.MustCompile("^[0-9]+$")
var ErrAmount = errors.New("positive amount, supported currency and correct precision required")
var ErrXML = errors.New("invalid or unsafe single-transfer XML")

func minor(s string) (int64, error) {
	if len(s) > 19 || !digits.MatchString(s) {
		return 0, ErrAmount
	}
	n, e := strconv.ParseInt(s, 10, 64)
	if e != nil || n <= 0 {
		return 0, ErrAmount
	}
	return n, nil
}
func ParseAmount(s, ccy string) (int64, error) {
	p, ok := Precision[ccy]
	w, f, dot := strings.Cut(s, ".")
	if !ok || !digits.MatchString(w) || len(f) > p || (dot && !digits.MatchString(f)) {
		return 0, ErrAmount
	}
	return minor(w + f + strings.Repeat("0", p-len(f)))
}
func decimal(s, ccy string) (string, error) {
	n, e := minor(s)
	p, ok := Precision[ccy]
	if e != nil || !ok {
		return "", ErrAmount
	}
	v := fmt.Sprintf("%0*d", p+1, n)
	if p == 0 {
		return v, nil
	}
	i := len(v) - p
	return v[:i] + "." + v[i:], nil
}
func esc(v string) string { var buf bytes.Buffer; xml.EscapeText(&buf, []byte(v)); return buf.String() }
func Default() Payment {
	return Payment{Pacs, "250000", "EUR", "Northwind Labs", "Meridian Tools", "TEST-DE-001", "TEST-FR-002", "TESTDEFFXXX", "TESTFRPPXXX", "LAB-2026-001", "Equipment invoice 1042"}
}
func Generate(p Payment) (string, error) {
	amt, err := decimal(p.Minor, p.Currency)
	if err != nil {
		return "", err
	}
	if p.Format != Pacs && p.Format != Pain {
		return "", ErrXML
	}
	d := Default()
	for field, val := range map[*string]string{&p.DebtorAccount: d.DebtorAccount, &p.CreditorAccount: d.CreditorAccount, &p.DebtorAgent: d.DebtorAgent, &p.CreditorAgent: d.CreditorAgent, &p.Reference: "E2E-" + c.ID()[:20], &p.Remittance: d.Remittance} {
		if *field == "" {
			*field = val
		}
	}
	if strings.TrimSpace(p.Debtor) == "" || strings.TrimSpace(p.Creditor) == "" {
		return "", errors.New("both party names are required")
	}
	now := time.Now().UTC()
	id := "PQ-" + c.ID()
	date := now.Format(time.DateOnly)
	header := "<GrpHdr><MsgId>" + id + "</MsgId><CreDtTm>" + now.Format(time.RFC3339) + "</CreDtTm><NbOfTxs>1</NbOfTxs>"
	db := "<Dbtr><Nm>" + esc(p.Debtor) + "</Nm></Dbtr><DbtrAcct><Id><Othr><Id>" + esc(p.DebtorAccount) + "</Id></Othr></Id></DbtrAcct><DbtrAgt><FinInstnId><BICFI>" + esc(p.DebtorAgent) + "</BICFI></FinInstnId></DbtrAgt>"
	cr := "<CdtrAgt><FinInstnId><BICFI>" + esc(p.CreditorAgent) + "</BICFI></FinInstnId></CdtrAgt><Cdtr><Nm>" + esc(p.Creditor) + "</Nm></Cdtr><CdtrAcct><Id><Othr><Id>" + esc(p.CreditorAccount) + "</Id></Othr></Id></CdtrAcct>"
	tx := "<CdtTrfTxInf><PmtId><EndToEndId>" + esc(p.Reference) + "</EndToEndId></PmtId>"
	rem := "<RmtInf><Ustrd>" + esc(p.Remittance) + "</Ustrd></RmtInf></CdtTrfTxInf>"
	value := " Ccy=\"" + p.Currency + "\">" + amt
	body := "<FIToFICstmrCdtTrf>" + header + "<SttlmInf><SttlmMtd>CLRG</SttlmMtd></SttlmInf></GrpHdr>" + tx + "<IntrBkSttlmAmt" + value + "</IntrBkSttlmAmt><IntrBkSttlmDt>" + date + "</IntrBkSttlmDt><ChrgBr>SHAR</ChrgBr>" + db + cr + rem + "</FIToFICstmrCdtTrf>"
	if p.Format == Pain {
		body = "<CstmrCdtTrfInitn>" + header + "<InitgPty><Nm>" + esc(p.Debtor) + "</Nm></InitgPty></GrpHdr><PmtInf><PmtInfId>" + id + "</PmtInfId><PmtMtd>TRF</PmtMtd><ReqdExctnDt><Dt>" + date + "</Dt></ReqdExctnDt>" + db + tx + "<Amt><InstdAmt" + value + "</InstdAmt></Amt>" + cr + rem + "</PmtInf></CstmrCdtTrfInitn>"
	}
	raw := "<Document xmlns=\"" + ns + p.Format + "\">" + body + "</Document>"
	_, err = Validate(raw)
	if err != nil {
		return "", err
	}
	return raw, nil
}
func Validate(raw string) (Document, error) {
	var doc Document
	if len(raw) == 0 || len(raw) > MaxXML || !utf8.ValidString(raw) || strings.Contains(raw, "<!") {
		return doc, ErrXML
	}
	d := xml.NewDecoder(strings.NewReader(raw))
	depth, roots, tx, nodes, amounts := 0, 0, 0, 0, 0
	var capture, ccy string
	var value strings.Builder
	for {
		t, err := d.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return doc, ErrXML
		}
		switch v := t.(type) {
		case xml.StartElement:
			depth++
			nodes++
			if depth > 32 || nodes > 1800 || capture != "" {
				return doc, ErrXML
			}
			if depth == 1 {
				roots++
				doc.Format = strings.TrimPrefix(v.Name.Space, ns)
				if roots != 1 || v.Name.Local != "Document" || (doc.Format != Pacs && doc.Format != Pain) {
					return doc, ErrXML
				}
			}
			if v.Name.Space != ns+doc.Format {
				return doc, ErrXML
			}
			ccy = ""
			for _, a := range v.Attr {
				if a.Name.Space == "" && a.Name.Local == "Ccy" {
					ccy = a.Value
				} else if a.Name.Space != "xmlns" && (a.Name.Space != "" || a.Name.Local != "xmlns") {
					return doc, ErrXML
				}
			}
			switch v.Name.Local {
			case "SplmtryData", "CtrlSum", "TtlIntrBkSttlmAmt":
				return doc, ErrXML
			case "CdtTrfTxInf":
				tx++
			case "NbOfTxs", "IntrBkSttlmAmt", "InstdAmt":
				capture = v.Name.Local
				value.Reset()
			}
			if ccy != "" && capture != "IntrBkSttlmAmt" && capture != "InstdAmt" {
				return doc, ErrAmount
			}
		case xml.CharData:
			if capture != "" {
				value.Write(v)
			}
		case xml.EndElement:
			if capture == "NbOfTxs" && value.String() != "1" {
				return doc, ErrXML
			}
			if capture == "IntrBkSttlmAmt" || capture == "InstdAmt" {
				if (doc.Format == Pacs) != (capture == "IntrBkSttlmAmt") {
					return doc, ErrAmount
				}
				amounts++
				doc.Currency = ccy
				doc.Amount, err = ParseAmount(value.String(), ccy)
				if err != nil {
					return doc, err
				}
			}
			capture = ""
			depth--
		case xml.ProcInst:
			if v.Target != "xml" || roots != 0 {
				return doc, ErrXML
			}
		default:
			return doc, ErrXML
		}
	}
	if roots != 1 || tx != 1 || amounts != 1 {
		return doc, ErrXML
	}
	var err error
	doc.Canonical, err = validateXSD(doc.Format, raw)
	return doc, err
}
func SignedXML(canonical []byte, p c.Proof) string {
	h, _ := xml.Marshal(p.Header)
	var b strings.Builder
	b.WriteString("<SignedPayment version=\"1\">")
	b.Write(h)
	for _, s := range p.Signatures {
		b.WriteString("<Signature>" + base64.StdEncoding.EncodeToString(s) + "</Signature>")
	}
	b.Write(canonical)
	b.WriteString("</SignedPayment>")
	return b.String()
}
