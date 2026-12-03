package money

import (
	"errors"
	"testing"
)

func TestParseDollars(t *testing.T) {
	tests := []struct {
		in   string
		want Cents
	}{
		{"12.30", 1230},
		{"12.3", 1230},
		{"12", 1200},
		{"0.05", 5},
		{"0", 0},
		{"-1.12", -112},
	}
	for _, tt := range tests {
		got, err := ParseDollars(tt.in)
		if err != nil {
			t.Errorf("ParseDollars(%q): %v", tt.in, err)
			continue
		}
		if got != tt.want {
			t.Errorf("ParseDollars(%q) = %d, want %d", tt.in, got, tt.want)
		}
	}
}

func TestParseDollarsRejects(t *testing.T) {
	for _, in := range []string{"", "-", ".50", "1.", "1.005", "1,50", "abc", "1.5x", "--1", "99999999999999999999"} {
		if _, err := ParseDollars(in); !errors.Is(err, ErrSyntax) {
			t.Errorf("ParseDollars(%q) error = %v, want ErrSyntax", in, err)
		}
	}
}

func TestString(t *testing.T) {
	tests := []struct {
		in   Cents
		want string
	}{
		{1230, "12.30"},
		{5, "0.05"},
		{0, "0.00"},
		{-112, "-1.12"},
		{-5, "-0.05"},
	}
	for _, tt := range tests {
		if got := tt.in.String(); got != tt.want {
			t.Errorf("Cents(%d).String() = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestHelpers(t *testing.T) {
	if got := Cents(350).Times(3); got != 1050 {
		t.Errorf("Times = %d, want 1050", got)
	}
	if got := Min(500, 300); got != 300 {
		t.Errorf("Min = %d, want 300", got)
	}
	if got := Sum(100, 250, -50); got != 300 {
		t.Errorf("Sum = %d, want 300", got)
	}
	if got := MustParse("4.25"); got != 425 {
		t.Errorf("MustParse = %d, want 425", got)
	}
}
