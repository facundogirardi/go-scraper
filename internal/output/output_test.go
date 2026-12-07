package output

import (
	"bytes"
	"testing"

	"github.com/facundogirardi/go-scraper/internal/scraper"
)

func TestCSV(t *testing.T) {
	var buf bytes.Buffer
	w, err := New(&buf, "libros.csv", []string{"titulo", "precio"})
	if err != nil {
		t.Fatal(err)
	}
	_ = w.Write(scraper.Item{"titulo": "A, el libro", "precio": "10", "_url": "http://x/1"})
	_ = w.Write(scraper.Item{"titulo": "B"})
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	want := "titulo,precio,_url\n\"A, el libro\",10,http://x/1\nB,,\n"
	if buf.String() != want {
		t.Errorf("got:\n%q\nwant:\n%q", buf.String(), want)
	}
}

func TestJSONL(t *testing.T) {
	var buf bytes.Buffer
	w, _ := New(&buf, "out.jsonl", nil)
	_ = w.Write(scraper.Item{"a": "1"})
	_ = w.Write(scraper.Item{"a": "2"})
	if buf.String() != "{\"a\":\"1\"}\n{\"a\":\"2\"}\n" {
		t.Errorf("got %q", buf.String())
	}
}

func TestFormatoInvalido(t *testing.T) {
	if _, err := New(&bytes.Buffer{}, "x.xlsx", nil); err == nil {
		t.Fatal("se esperaba error")
	}
}
