package export

import (
	"bytes"
	"encoding/csv"
)

// CSV renders rows as UTF-8 CSV with BOM so spreadsheet programs detect the encoding.
// sep is ';' for German spreadsheet defaults or ',' otherwise.
func CSV(header []string, rows [][]string, sep rune) ([]byte, error) {
	var buf bytes.Buffer
	buf.WriteString("\xef\xbb\xbf")
	w := csv.NewWriter(&buf)
	w.Comma = sep
	if err := w.Write(header); err != nil {
		return nil, err
	}
	for _, r := range rows {
		if err := w.Write(sanitizeRow(r)); err != nil {
			return nil, err
		}
	}
	w.Flush()
	return buf.Bytes(), w.Error()
}

// Separator returns ';' for German and ',' for English.
func Separator(locale string) rune {
	if locale == "en" {
		return ','
	}
	return ';'
}

// sanitizeRow prevents formula injection in spreadsheet programs.
func sanitizeRow(r []string) []string {
	out := make([]string, len(r))
	for i, v := range r {
		if v != "" && (v[0] == '=' || v[0] == '+' || v[0] == '-' || v[0] == '@' || v[0] == '\t' || v[0] == '\r' || v[0] == '\n') {
			v = "'" + v
		}
		out[i] = v
	}
	return out
}
