package pdf

import (
	"encoding/csv"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// StatementLine is one ledger row on an account statement.
type StatementLine struct {
	ID        string
	CreatedAt time.Time
	Type      string
	Status    string
	Amount    float64
	Method    string
	Reference string
	Mpesa     string
	Phone     string
	LoanID    string
	Desc      string
}

// GenerateStatementPDF writes a multi-page text PDF of all lines (chunks of ~45 lines/page).
// For very large histories prefer CSV export — PDFs with millions of pages are not practical.
func GenerateStatementPDF(dir, title string, lines []StatementLine) (string, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	safe := strings.Map(func(r rune) rune {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' {
			return r
		}
		return '_'
	}, title)
	path := filepath.Join(dir, fmt.Sprintf("zeni-statement-%s-%d.pdf", safe, time.Now().Unix()))

	// Build page content streams (A4, ~45 data lines per page)
	const perPage = 40
	header := []string{
		"ZENI LENDING — FULL TRANSACTION STATEMENT",
		title,
		fmt.Sprintf("Generated: %s | Rows: %d", time.Now().Format(time.RFC3339), len(lines)),
		"ID | Date | Type | Status | Amount | Method | Reference | M-Pesa | Loan",
		strings.Repeat("-", 90),
	}

	var pages []string
	if len(lines) == 0 {
		pages = append(pages, buildPageText(append(header, "(no transactions)")))
	} else {
		for i := 0; i < len(lines); i += perPage {
			end := i + perPage
			if end > len(lines) {
				end = len(lines)
			}
			chunk := append([]string{}, header...)
			chunk = append(chunk, fmt.Sprintf("Page rows %d–%d", i+1, end))
			for _, ln := range lines[i:end] {
				chunk = append(chunk, fmt.Sprintf("%s | %s | %s | %s | %.2f | %s | %s | %s | %s",
					short(ln.ID, 8),
					ln.CreatedAt.Format("2006-01-02 15:04"),
					ln.Type, ln.Status, ln.Amount, ln.Method,
					short(ln.Reference, 14), short(ln.Mpesa, 12), short(ln.LoanID, 8),
				))
			}
			pages = append(pages, buildPageText(chunk))
		}
	}
	return writeMultiPagePDF(path, pages)
}

func short(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}

func buildPageText(lines []string) string {
	var b strings.Builder
	b.WriteString("BT\n/F1 8 Tf\n")
	y := 800
	for _, line := range lines {
		esc := strings.ReplaceAll(line, "\\", "\\\\")
		esc = strings.ReplaceAll(esc, "(", "\\(")
		esc = strings.ReplaceAll(esc, ")", "\\)")
		b.WriteString(fmt.Sprintf("1 0 0 1 30 %d Tm\n(%s) Tj\n", y, esc))
		y -= 12
		if y < 40 {
			break
		}
	}
	b.WriteString("ET")
	return b.String()
}

func writeMultiPagePDF(path string, pageStreams []string) (string, error) {
	// Object layout: 1 catalog, 2 pages, 3..2+N pages, then content streams, then font
	n := len(pageStreams)
	// objs: 1=catalog, 2=pages, 3..2+n=page, then n content streams, then font
	// page i uses object (3+i-1) and content object (3+n+i-1)
	var body strings.Builder
	body.WriteString("%PDF-1.4\n")
	offsets := []int{0}

	writeObj := func(s string) {
		offsets = append(offsets, body.Len())
		body.WriteString(s)
	}

	// We'll renumber carefully:
	// 1 catalog, 2 pages tree, 3..2+n page objs, 3+n .. 2+2n content, 3+2n font
	fontObj := 3 + 2*n

	kids := make([]string, n)
	for i := 0; i < n; i++ {
		kids[i] = fmt.Sprintf("%d 0 R", 3+i)
	}
	writeObj("1 0 obj<< /Type /Catalog /Pages 2 0 R >>endobj\n")
	writeObj(fmt.Sprintf("2 0 obj<< /Type /Pages /Kids [%s] /Count %d >>endobj\n", strings.Join(kids, " "), n))
	for i := 0; i < n; i++ {
		contentObj := 3 + n + i
		writeObj(fmt.Sprintf(
			"%d 0 obj<< /Type /Page /Parent 2 0 R /MediaBox [0 0 595 842] /Contents %d 0 R /Resources << /Font << /F1 %d 0 R >> >> >>endobj\n",
			3+i, contentObj, fontObj,
		))
	}
	for i := 0; i < n; i++ {
		stream := pageStreams[i]
		writeObj(fmt.Sprintf("%d 0 obj<< /Length %d >>stream\n%s\nendstream\nendobj\n", 3+n+i, len(stream), stream))
	}
	writeObj(fmt.Sprintf("%d 0 obj<< /Type /Font /Subtype /Type1 /BaseFont /Courier >>endobj\n", fontObj))

	xrefStart := body.Len()
	body.WriteString(fmt.Sprintf("xref\n0 %d\n", len(offsets)))
	body.WriteString("0000000000 65535 f \n")
	for i := 1; i < len(offsets); i++ {
		body.WriteString(fmt.Sprintf("%010d 00000 n \n", offsets[i]))
	}
	body.WriteString(fmt.Sprintf("trailer<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(offsets), xrefStart))
	if err := os.WriteFile(path, []byte(body.String()), 0o644); err != nil {
		return "", err
	}
	return path, nil
}

// WriteTransactionsCSV writes the full ledger for audit (preferred for 100k+ rows).
func WriteTransactionsCSV(dir, name string, lines []StatementLine) (string, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	path := filepath.Join(dir, fmt.Sprintf("zeni-tx-export-%s-%d.csv", name, time.Now().Unix()))
	f, err := os.Create(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	w := csv.NewWriter(f)
	_ = w.Write([]string{"id", "created_at", "type", "status", "amount", "method", "reference", "mpesa_receipt", "phone", "loan_id", "description"})
	for _, ln := range lines {
		_ = w.Write([]string{
			ln.ID, ln.CreatedAt.Format(time.RFC3339), ln.Type, ln.Status,
			fmt.Sprintf("%.2f", ln.Amount), ln.Method, ln.Reference, ln.Mpesa, ln.Phone, ln.LoanID, ln.Desc,
		})
	}
	w.Flush()
	return path, w.Error()
}
