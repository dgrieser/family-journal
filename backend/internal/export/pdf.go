// Package export builds PDF and CSV documents for all exports (journal, campaigns,
// finances, incidents, discussions, ...).
//
// PDF usage:
//
//	doc := export.NewPDF(export.Options{Title: "Kontaktprotokoll", Subtitle: "ADHS-Diagnostik", Landscape: true, Locale: "de", Location: loc})
//	doc.Meta([][2]string{{"Kind", "Lena"}, {"Zeitraum", "01.10.2026 – 30.11.2026"}})
//	doc.Table([]export.Column{{Header: "Datum", Width: 28}, {Header: "Notiz", Width: 0}}, rows) // Width 0 = take remaining space
//	doc.Signature()
//	data, err := doc.Bytes()
package export

import (
	"bytes"
	_ "embed"
	"fmt"
	"strings"
	"time"

	"github.com/go-pdf/fpdf"
)

//go:embed fonts/Inter-Regular.ttf
var interRegular []byte

//go:embed fonts/Inter-Bold.ttf
var interBold []byte

const (
	fontFamily = "Inter"
	margin     = 14.0
	lineHeight = 4.6
)

// Options configures a PDF document.
type Options struct {
	Title     string
	Subtitle  string
	Landscape bool
	Locale    string // "de" (default) or "en"
	Location  *time.Location
	Author    string
}

// Column describes one table column. Width is in millimetres; 0 shares the remaining width.
type Column struct {
	Header string
	Width  float64
	Align  string // "L" (default), "R", "C"
}

// PDF wraps fpdf with the house style.
type PDF struct {
	pdf  *fpdf.Fpdf
	opts Options
}

// NewPDF starts an A4 document with header and footer.
func NewPDF(opts Options) *PDF {
	if opts.Location == nil {
		opts.Location = time.UTC
	}
	if opts.Locale == "" {
		opts.Locale = "de"
	}
	orientation := "P"
	if opts.Landscape {
		orientation = "L"
	}
	p := fpdf.New(orientation, "mm", "A4", "")
	p.AddUTF8FontFromBytes(fontFamily, "", interRegular)
	p.AddUTF8FontFromBytes(fontFamily, "B", interBold)
	p.SetMargins(margin, margin, margin)
	p.SetAutoPageBreak(true, margin+6)
	p.SetTitle(opts.Title, true)
	if opts.Author != "" {
		p.SetAuthor(opts.Author, true)
	}
	p.SetCreator("Family Journal", true)
	p.AliasNbPages("{nb}")
	generated := time.Now().In(opts.Location)
	p.SetFooterFunc(func() {
		p.SetY(-margin)
		p.SetFont(fontFamily, "", 7.5)
		p.SetTextColor(110, 110, 110)
		left := T(opts.Locale, "generated") + " " + FormatDateTime(generated, opts.Locale)
		p.CellFormat(0, 4, left, "", 0, "L", false, 0, "")
		p.SetX(margin)
		p.CellFormat(0, 4, fmt.Sprintf("%s %d / {nb}", T(opts.Locale, "page"), p.PageNo()), "", 0, "R", false, 0, "")
		p.SetTextColor(0, 0, 0)
	})
	p.AddPage()
	doc := &PDF{pdf: p, opts: opts}
	doc.title()
	return doc
}

// Fpdf exposes the underlying document for special layouts.
func (d *PDF) Fpdf() *fpdf.Fpdf { return d.pdf }

func (d *PDF) contentWidth() float64 {
	w, _ := d.pdf.GetPageSize()
	return w - 2*margin
}

func (d *PDF) title() {
	d.pdf.SetFont(fontFamily, "B", 16)
	d.pdf.MultiCell(0, 7, clean(d.opts.Title), "", "L", false)
	if d.opts.Subtitle != "" {
		d.pdf.SetFont(fontFamily, "", 11)
		d.pdf.SetTextColor(70, 70, 70)
		d.pdf.MultiCell(0, 5.5, clean(d.opts.Subtitle), "", "L", false)
		d.pdf.SetTextColor(0, 0, 0)
	}
	d.pdf.Ln(3)
}

// Heading writes a section heading.
func (d *PDF) Heading(text string) {
	d.pdf.Ln(2)
	d.pdf.SetFont(fontFamily, "B", 11.5)
	d.pdf.MultiCell(0, 6, clean(text), "", "L", false)
	d.pdf.Ln(1)
}

// Paragraph writes wrapped body text.
func (d *PDF) Paragraph(text string) {
	d.pdf.SetFont(fontFamily, "", 9.5)
	d.pdf.MultiCell(0, lineHeight+0.4, clean(text), "", "L", false)
	d.pdf.Ln(1.5)
}

// Small writes grey, small text (notes, hints).
func (d *PDF) Small(text string) {
	d.pdf.SetFont(fontFamily, "", 8)
	d.pdf.SetTextColor(100, 100, 100)
	d.pdf.MultiCell(0, 4, clean(text), "", "L", false)
	d.pdf.SetTextColor(0, 0, 0)
	d.pdf.Ln(1)
}

// Meta writes a two-column key/value block (labels bold).
func (d *PDF) Meta(pairs [][2]string) {
	labelW := 38.0
	for _, kv := range pairs {
		if strings.TrimSpace(kv[1]) == "" {
			continue
		}
		// Label and value are written line by line side by side, so a page
		// break moves both columns together.
		const height = lineHeight + 0.6
		d.pdf.SetFont(fontFamily, "B", 9.5)
		labels := d.splitText(kv[0], labelW-2)
		d.pdf.SetFont(fontFamily, "", 9.5)
		valueW := d.contentWidth() - labelW
		values := d.splitText(kv[1], valueW-2)
		_, pageH := d.pdf.GetPageSize()
		for i := 0; i < max(len(labels), len(values)); i++ {
			if d.pdf.GetY()+height > pageH-margin-6 {
				d.pdf.AddPage()
			}
			y := d.pdf.GetY()
			if i < len(labels) {
				d.pdf.SetXY(margin, y)
				d.pdf.SetFont(fontFamily, "B", 9.5)
				d.pdf.CellFormat(labelW, height, labels[i], "", 0, "L", false, 0, "")
			}
			if i < len(values) {
				d.pdf.SetXY(margin+labelW, y)
				d.pdf.SetFont(fontFamily, "", 9.5)
				d.pdf.CellFormat(valueW, height, values[i], "", 0, "L", false, 0, "")
			}
			d.pdf.SetY(y + height)
		}
	}
	d.pdf.Ln(3)
}

// Table writes a table with a repeated header row, wrapped cells and zebra rows.
func (d *PDF) Table(cols []Column, rows [][]string) {
	widths := d.resolveWidths(cols)
	d.tableHeader(cols, widths)
	d.pdf.SetFont(fontFamily, "", 8.5)
	_, pageH := d.pdf.GetPageSize()
	for i, row := range rows {
		lines := 1
		split := make([][]string, len(cols))
		for c := range cols {
			text := ""
			if c < len(row) {
				text = row[c]
			}
			split[c] = d.splitText(text, widths[c]-2)
			if len(split[c]) > lines {
				lines = len(split[c])
			}
		}
		// Rows taller than the space left are split into page-sized segments.
		for offset := 0; offset < lines; {
			avail := pageH - margin - 6 - d.pdf.GetY()
			fit := int((avail - 1.6) / lineHeight)
			if fit < 1 || (offset == 0 && fit < lines && fit < 3) {
				d.pdf.AddPage()
				d.tableHeader(cols, widths)
				d.pdf.SetFont(fontFamily, "", 8.5)
				continue
			}
			n := lines - offset
			if n > fit {
				n = fit
			}
			d.tableRowSegment(cols, widths, split, offset, n, i%2 == 1)
			offset += n
		}
	}
	d.pdf.Ln(3)
}

// tableRowSegment draws lines [offset, offset+n) of every cell of one row.
func (d *PDF) tableRowSegment(cols []Column, widths []float64, split [][]string, offset, n int, zebra bool) {
	h := float64(n)*lineHeight + 1.6
	x, y := margin, d.pdf.GetY()
	if zebra {
		d.pdf.SetFillColor(246, 246, 246)
		d.pdf.Rect(margin, y, sum(widths), h, "F")
	}
	for c := range cols {
		align := cols[c].Align
		if align == "" {
			align = "L"
		}
		for li := offset; li < offset+n && li < len(split[c]); li++ {
			d.pdf.SetXY(x+1, y+0.8+float64(li-offset)*lineHeight)
			d.pdf.CellFormat(widths[c]-2, lineHeight, split[c][li], "", 0, align, false, 0, "")
		}
		x += widths[c]
	}
	d.pdf.SetDrawColor(225, 225, 225)
	d.pdf.Line(margin, y+h, margin+sum(widths), y+h)
	d.pdf.SetDrawColor(0, 0, 0)
	d.pdf.SetXY(margin, y+h)
}

func (d *PDF) tableHeader(cols []Column, widths []float64) {
	d.pdf.SetFont(fontFamily, "B", 8.5)
	d.pdf.SetFillColor(232, 236, 241)
	maxLines := 1
	split := make([][]string, len(cols))
	for c := range cols {
		split[c] = d.splitText(cols[c].Header, widths[c]-2)
		if len(split[c]) > maxLines {
			maxLines = len(split[c])
		}
	}
	h := float64(maxLines)*lineHeight + 1.6
	y := d.pdf.GetY()
	d.pdf.Rect(margin, y, sum(widths), h, "F")
	x := margin
	for c := range cols {
		for li, line := range split[c] {
			d.pdf.SetXY(x+1, y+0.8+float64(li)*lineHeight)
			d.pdf.CellFormat(widths[c]-2, lineHeight, line, "", 0, "L", false, 0, "")
		}
		x += widths[c]
	}
	d.pdf.SetXY(margin, y+h)
}

func (d *PDF) resolveWidths(cols []Column) []float64 {
	total := d.contentWidth()
	fixed, flex := 0.0, 0
	for _, c := range cols {
		if c.Width > 0 {
			fixed += c.Width
		} else {
			flex++
		}
	}
	widths := make([]float64, len(cols))
	rest := total - fixed
	for i, c := range cols {
		switch {
		case c.Width > 0:
			widths[i] = c.Width
		case flex > 0 && rest > 10:
			widths[i] = rest / float64(flex)
		default:
			widths[i] = 20
		}
	}
	return widths
}

// splitText wraps text to the width and keeps explicit line breaks.
func (d *PDF) splitText(text string, width float64) []string {
	text = clean(text)
	var out []string
	for _, para := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		if para == "" {
			out = append(out, "")
			continue
		}
		for _, line := range d.pdf.SplitText(para, width) {
			out = append(out, line)
		}
	}
	if len(out) == 0 {
		out = []string{""}
	}
	return out
}

// Signature writes "place, date" and signature lines.
func (d *PDF) Signature() {
	_, pageH := d.pdf.GetPageSize()
	if d.pdf.GetY()+30 > pageH-margin-6 {
		d.pdf.AddPage()
	}
	d.pdf.Ln(14)
	y := d.pdf.GetY()
	w := (d.contentWidth() - 20) / 2
	d.pdf.SetDrawColor(80, 80, 80)
	d.pdf.Line(margin, y, margin+w, y)
	d.pdf.Line(margin+w+20, y, margin+2*w+20, y)
	d.pdf.SetFont(fontFamily, "", 8)
	d.pdf.SetXY(margin, y+1)
	d.pdf.CellFormat(w, 4, T(d.opts.Locale, "place_date"), "", 0, "L", false, 0, "")
	d.pdf.SetXY(margin+w+20, y+1)
	d.pdf.CellFormat(w, 4, T(d.opts.Locale, "signature"), "", 0, "L", false, 0, "")
	d.pdf.SetDrawColor(0, 0, 0)
	d.pdf.Ln(8)
}

// Image places a JPEG/PNG image scaled to the content width (or a max height).
func (d *PDF) Image(name string, data []byte, imageType string, maxHeight float64) {
	opt := fpdf.ImageOptions{ImageType: imageType, ReadDpi: true}
	info := d.pdf.RegisterImageOptionsReader(name, opt, bytes.NewReader(data))
	if info == nil || d.pdf.Err() {
		return
	}
	w := d.contentWidth()
	h := info.Height() * w / info.Width()
	if maxHeight > 0 && h > maxHeight {
		h = maxHeight
		w = info.Width() * h / info.Height()
	}
	_, pageH := d.pdf.GetPageSize()
	if d.pdf.GetY()+h > pageH-margin-6 {
		d.pdf.AddPage()
	}
	d.pdf.ImageOptions(name, margin, d.pdf.GetY(), w, h, false, opt, 0, "")
	d.pdf.SetY(d.pdf.GetY() + h + 2)
}

// Bytes renders the document.
func (d *PDF) Bytes() ([]byte, error) {
	var buf bytes.Buffer
	if err := d.pdf.Output(&buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func sum(v []float64) float64 {
	t := 0.0
	for _, x := range v {
		t += x
	}
	return t
}

// clean replaces characters the embedded UTF-8 font handling cannot render (fpdf only
// supports the Basic Multilingual Plane, e.g. no emoji) and control characters, so
// user text never breaks an export.
func clean(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r == '\n' || r == '\t':
			return r
		case r < 0x20 || r == 0x7f:
			return -1
		case r > 0xFFFF || (r >= 0xD800 && r <= 0xDFFF):
			return '?'
		}
		return r
	}, s)
}
