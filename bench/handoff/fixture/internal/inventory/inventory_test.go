package inventory

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLevel(t *testing.T) {
	s, err := Parse([]byte(`{"NB-1": 12, "TEA-2": 0, "BK-7": 3}`))
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		sku   string
		level int
		known bool
	}{
		{"NB-1", 12, true},
		{"TEA-2", 0, true},
		{"BK-7", 3, true},
		{"XX-9", 0, false},
	}
	for _, tt := range tests {
		level, known := s.Level(tt.sku)
		if level != tt.level || known != tt.known {
			t.Errorf("Level(%s) = %d, %v; want %d, %v", tt.sku, level, known, tt.level, tt.known)
		}
	}
}

func TestParseErrors(t *testing.T) {
	for _, in := range []string{`{"NB-1": -1}`, `{"": 2}`, `["NB-1"]`, `{"NB-1": 1.5}`} {
		if _, err := Parse([]byte(in)); err == nil {
			t.Errorf("Parse(%s) accepted it", in)
		}
	}
}

func TestLoad(t *testing.T) {
	path := filepath.Join(t.TempDir(), "stock.json")
	if err := os.WriteFile(path, []byte(`{"NB-1": 5}`), 0o644); err != nil {
		t.Fatal(err)
	}
	s, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if n, ok := s.Level("NB-1"); !ok || n != 5 {
		t.Errorf("Level(NB-1) = %d, %v", n, ok)
	}
	if _, err := Load(filepath.Join(t.TempDir(), "none.json")); err == nil {
		t.Error("Load of a missing file succeeded")
	}
}
