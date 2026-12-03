package discount

import (
	"strings"
	"testing"

	"example.com/shop/internal/money"
)

func TestApply(t *testing.T) {
	spring := Coupon{Code: "SPRING10", Kind: Percent, Percent: 10}
	welcome := Coupon{Code: "WELCOME15", Kind: Percent, Percent: 15}
	fiveOff := Coupon{Code: "FIVEOFF", Kind: Fixed, Amount: 500}
	tests := []struct {
		name     string
		coupon   Coupon
		subtotal string
		want     string
	}{
		{"percent exact", spring, "20.00", "2.00"},
		{"percent rounds down", spring, "11.25", "1.12"},
		{"percent rounds down near a cent", spring, "11.29", "1.12"},
		{"fifteen percent rounds down", welcome, "9.99", "1.49"},
		{"fifteen percent exact", welcome, "40.00", "6.00"},
		{"fixed", fiveOff, "12.00", "5.00"},
		{"fixed capped at subtotal", fiveOff, "3.20", "3.20"},
		{"empty order", spring, "0.00", "0.00"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := tt.coupon.Apply(money.MustParse(tt.subtotal))
			if got.String() != tt.want {
				t.Errorf("Apply(%s) = %s, want %s", tt.subtotal, got, tt.want)
			}
		})
	}
}

func TestParse(t *testing.T) {
	set, err := Parse([]byte(`[
		{"code": "SPRING10", "kind": "percent", "percent": 10},
		{"code": "FIVEOFF", "kind": "fixed", "amount": "5.00"}
	]`))
	if err != nil {
		t.Fatal(err)
	}
	c, ok := set.Lookup("FIVEOFF")
	if !ok || c.Amount != 500 || c.Kind != Fixed {
		t.Errorf("Lookup(FIVEOFF) = %+v, %v", c, ok)
	}
	if _, ok := set.Lookup("NOPE"); ok {
		t.Error("Lookup(NOPE) found a coupon")
	}
}

func TestParseErrors(t *testing.T) {
	tests := []struct{ json, want string }{
		{`[{"code":"A","kind":"percent","percent":0}]`, "out of range"},
		{`[{"code":"A","kind":"percent","percent":101}]`, "out of range"},
		{`[{"code":"A","kind":"fixed","amount":"0"}]`, "positive"},
		{`[{"code":"A","kind":"fixed","amount":"x"}]`, "amount of A"},
		{`[{"code":"A","kind":"bogo"}]`, "unknown kind"},
		{`[{"kind":"percent","percent":5}]`, "without a code"},
		{`[{"code":"A","kind":"percent","percent":5},{"code":"A","kind":"percent","percent":6}]`, "twice"},
	}
	for _, tt := range tests {
		if _, err := Parse([]byte(tt.json)); err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("Parse(%s) error = %v, want %q", tt.json, err, tt.want)
		}
	}
}
