package geography

import "testing"

func TestWorldwideRegistryAndRouting(t *testing.T) {
	rows := Countries()
	assigned, extension := 0, 0
	seen := map[string]bool{}
	for _, c := range rows {
		if seen[c.Code] {
			t.Fatal("duplicate country", c.Code)
		}
		seen[c.Code] = true
		if c.ISOAssigned {
			assigned++
		} else {
			extension++
			if c.Code != "XK" {
				t.Fatal("undocumented extension", c.Code)
			}
		}
		if owner, ok := SourceForCountry(c.Code); !ok || owner == "" {
			t.Fatal("country without storage owner", c)
		}
	}
	if assigned != ISOAssignedCount || extension != 1 || len(rows) != 250 {
		t.Fatalf("wrong coverage: %d assigned and %d provider extensions", assigned, extension)
	}
	for code, owner := range map[string]string{"ET": "africa", "SO": "africa", "XK": "eurasia", "BT": "eurasia", "CL": "americas", "FJ": "americas", "AQ": "americas"} {
		got, ok := SourceForCountry(code)
		if !ok || got != owner {
			t.Fatalf("%s owner %s, expected %s", code, got, owner)
		}
	}
	if _, ok := Lookup("ZZ"); ok {
		t.Fatal("invented code accepted")
	}
	if c, ok := Lookup(" et "); !ok || c.Name != "Ethiopia" {
		t.Fatal("country code normalization failed")
	}
	rows[0].Name = "changed by caller"
	if Countries()[0].Name == rows[0].Name {
		t.Fatal("caller mutated shared registry")
	}
}
