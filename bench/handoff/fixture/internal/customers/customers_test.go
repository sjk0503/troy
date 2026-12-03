package customers

import (
	"strings"
	"testing"
)

func sample(t *testing.T) *Directory {
	t.Helper()
	d, err := New(
		Customer{ID: "C-1", Name: "Dana Park", Email: "dana@example.com", Country: "NZ"},
		Customer{ID: "C-2", Name: "Sam Lee", Email: "Sam.Lee@example.com", Country: "AU"},
	)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestLookup(t *testing.T) {
	d := sample(t)
	if c, ok := d.Lookup("C-2"); !ok || c.Name != "Sam Lee" {
		t.Errorf("Lookup(C-2) = %+v, %v", c, ok)
	}
	if _, ok := d.Lookup("C-9"); ok {
		t.Error("Lookup(C-9) found a customer")
	}
}

func TestByEmail(t *testing.T) {
	d := sample(t)
	for _, email := range []string{"sam.lee@example.com", " SAM.LEE@EXAMPLE.COM "} {
		if c, ok := d.ByEmail(email); !ok || c.ID != "C-2" {
			t.Errorf("ByEmail(%q) = %+v, %v", email, c, ok)
		}
	}
	if _, ok := d.ByEmail("nobody@example.com"); ok {
		t.Error("ByEmail found an unknown address")
	}
}

func TestNewErrors(t *testing.T) {
	tests := []struct {
		name string
		list []Customer
		want string
	}{
		{"no id", []Customer{{Name: "A"}}, "needs an id"},
		{"duplicate id", []Customer{{ID: "C", Name: "A"}, {ID: "C", Name: "B"}}, "twice"},
		{"shared email", []Customer{{ID: "A", Name: "A", Email: "x@example.com"}, {ID: "B", Name: "B", Email: "X@example.com"}}, "share"},
	}
	for _, tt := range tests {
		if _, err := New(tt.list...); err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%s: error = %v, want %q", tt.name, err, tt.want)
		}
	}
}
