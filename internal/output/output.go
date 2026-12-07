// Package output escribe los ítems extraídos en JSON Lines o CSV.
package output

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"github.com/facundogirardi/go-scraper/internal/scraper"
)

// Writer escribe ítems de a uno.
type Writer interface {
	Write(scraper.Item) error
	Close() error
}

// New elige el formato según la extensión del archivo (.csv o .jsonl/.json).
func New(w io.Writer, path string, columns []string) (Writer, error) {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".csv":
		return newCSV(w, columns), nil
	case ".jsonl", ".ndjson", ".json", "":
		return &jsonl{enc: json.NewEncoder(w)}, nil
	default:
		return nil, fmt.Errorf("formato de salida no soportado: %s (usá .jsonl o .csv)", filepath.Ext(path))
	}
}

type jsonl struct{ enc *json.Encoder }

func (j *jsonl) Write(it scraper.Item) error { return j.enc.Encode(it) }
func (j *jsonl) Close() error                { return nil }

type csvWriter struct {
	w       *csv.Writer
	columns []string
	header  bool
}

func newCSV(w io.Writer, columns []string) *csvWriter {
	cols := append(append([]string{}, columns...), "_url")
	return &csvWriter{w: csv.NewWriter(w), columns: cols}
}

func (c *csvWriter) Write(it scraper.Item) error {
	if !c.header {
		if err := c.w.Write(c.columns); err != nil {
			return err
		}
		c.header = true
	}
	row := make([]string, len(c.columns))
	for i, col := range c.columns {
		row[i] = it[col]
	}
	return c.w.Write(row)
}

func (c *csvWriter) Close() error {
	c.w.Flush()
	return c.w.Error()
}
