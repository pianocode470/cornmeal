package quantity

import (
	"math"
	"testing"
)

func TestParse(t *testing.T) {
	tests := []struct {
		in        string
		has       bool
		amount    float64
		max       float64
		unit      string
		name      string
		isDecimal bool
	}{
		{"2 cups flour, sifted", true, 2, 0, "cup", "flour", false},
		{"1 1/2 cups milk", true, 1.5, 0, "cup", "milk", false},
		{"1½ tsp salt", true, 1.5, 0, "tsp", "salt", false},
		{"1 ½ Tbsp. olive oil", true, 1.5, 0, "tbsp", "olive oil", false},
		{"3/4 cup diced tomatoes or peeled, seeded, diced fresh tomatoes", true, 0.75, 0, "cup", "diced tomatoes", false},
		{"2 cups roti or steamed rice, for serving", true, 2, 0, "cup", "roti or steamed rice", false},
		{"½ onion, chopped", true, 0.5, 0, "", "onion", false},
		{"2-3 cloves garlic", true, 2, 3, "clove", "garlic", false},
		{"2 to 3 large eggs", true, 2, 3, "", "large eggs", false},
		{"400g tinned tomatoes", true, 400, 0, "g", "tinned tomatoes", true},
		{"1.5 kg potatoes", true, 1.5, 0, "kg", "potatoes", true},
		{"1 T butter", true, 1, 0, "tbsp", "butter", false},
		{"1 t vanilla", true, 1, 0, "tsp", "vanilla", false},
		{"- 3 carrots", true, 3, 0, "", "carrots", false},
		{"1 (14 oz) can chickpeas", true, 1, 0, "can", "chickpeas", false},
		{"2 cups of water", true, 2, 0, "cup", "water", false},
		{"Salt to taste", false, 0, 0, "", "Salt to taste", false},
		{"a pinch of nutmeg", false, 0, 0, "", "a pinch of nutmeg", false},
		{"0 eggs", false, 0, 0, "", "0 eggs", false},
	}
	for _, tt := range tests {
		l := Parse(tt.in)
		if l.HasAmount != tt.has || math.Abs(l.Amount-tt.amount) > 1e-9 || l.Max != tt.max ||
			l.Unit != tt.unit || l.Name != tt.name || l.Decimal != tt.isDecimal {
			t.Errorf("Parse(%q) = %+v", tt.in, l)
		}
	}
}

func TestScale(t *testing.T) {
	tests := []struct {
		in     string
		factor float64
		want   string
	}{
		{"1 cup flour", 2, "2 cups flour"},
		{"2 cups flour", 0.5, "1 cup flour"},
		{"1½ tsp salt", 2, "3 tsp salt"},
		{"¾ cup sugar", 3, "2¼ cups sugar"},
		{"1/3 cup oil", 2, "⅔ cup oil"},
		{"1 1/2 Tablespoons honey", 3, "4½ Tablespoons honey"},
		{"2-3 cloves garlic", 2, "4–6 cloves garlic"},
		{"1 clove garlic", 3, "3 cloves garlic"},
		{"400g tinned tomatoes", 2, "800g tinned tomatoes"},
		{"1.5 kg potatoes", 3, "4.5 kg potatoes"},
		{"250 ml stock", 0.5, "125 ml stock"},
		{"3 eggs", 0.5, "1½ eggs"},
		{"2 eggs", 0.5, "1 egg"},
		{"1 onion, chopped", 2, "2 onions, chopped"},
		{"1 large tomato", 3, "3 large tomatoes"},
		{"1 bay leaf", 2, "2 bay leaves"},
		{"2 bay leaves", 0.5, "1 bay leaf"},
		{"1 cherry", 2, "2 cherries"},
		{"4 berries", 0.25, "1 berry"},
		{"1 egg yolk", 2, "2 egg yolks"},
		{"1 lemon (juiced)", 2, "2 lemons (juiced)"},
		{"- 2 carrots, diced", 2, "- 4 carrots, diced"},
		{"Salt to taste", 3, "Salt to taste"},
		{"1 cup flour", 1, "1 cup flour"},
		{"1 lb beef", 3, "3 lb beef"},
		{"1 pound beef", 3, "3 pounds beef"},
		{"2 tbsp. butter", 2, "4 tbsp. butter"},
		{"5 oz cheese", 0.5, "2½ oz cheese"},
		{"1 (14 oz) can chickpeas", 2, "2 (14 oz) cans chickpeas"},
	}
	for _, tt := range tests {
		if got := Scale(tt.in, tt.factor); got != tt.want {
			t.Errorf("Scale(%q, %v) = %q, want %q", tt.in, tt.factor, got, tt.want)
		}
	}
}

func TestFormat(t *testing.T) {
	tests := []struct {
		v       float64
		decimal bool
		want    string
	}{
		{0.5, false, "½"}, {1.0 / 3, false, "⅓"}, {2.0 / 3 * 2, false, "1⅓"}, {0.99, false, "1"},
		{2.01, false, "2"}, {0.2, false, "0.2"}, {1.25, true, "1.25"}, {12.345, true, "12.3"},
		{333.4, true, "333"}, {22.5, false, "22.5"},
	}
	for _, tt := range tests {
		if got := Format(tt.v, tt.decimal); got != tt.want {
			t.Errorf("Format(%v, %v) = %q, want %q", tt.v, tt.decimal, got, tt.want)
		}
	}
}

// FuzzScale checks that odd lines never crash the parser and that lines
// without an amount come back unchanged.
func FuzzScale(f *testing.F) {
	for _, s := range []string{"1 cup flour", "1 (14 oz) can", "½", "2-", "1/0 cup", "3 )(", "1 .5", "٣ eggs"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		got := Scale(s, 2)
		if !Parse(s).HasAmount && got != s {
			t.Fatalf("Scale(%q) changed a line without an amount: %q", s, got)
		}
	})
}

func TestBestUnit(t *testing.T) {
	tests := []struct {
		family string
		base   float64
		unit   string
		amount float64
	}{
		{"us-volume", 96, "cup", 2},
		{"us-volume", 27, "tbsp", 9}, // 9/16 cup doesn't read well
		{"us-volume", 6, "tbsp", 2},  // ⅛ cup is below the cup's minimum
		{"us-volume", 2, "tsp", 2},
		{"metric-weight", 1500, "kg", 1.5},
		{"metric-volume", 250, "ml", 250},
		{"us-weight", 24, "lb", 1.5},
		{"us-weight", 10, "oz", 10},
	}
	for _, tt := range tests {
		u, a := BestUnit(tt.family, tt.base)
		if u != tt.unit || math.Abs(a-tt.amount) > 1e-9 {
			t.Errorf("BestUnit(%s, %v) = %v %s, want %v %s", tt.family, tt.base, a, u, tt.amount, tt.unit)
		}
	}
}
