package mks

import "testing"

func TestParseTaints(t *testing.T) {
	got, err := parseTaints([]string{"dedicated=gpu:NoSchedule", "spot:PreferNoSchedule"})
	if err != nil {
		t.Fatal(err)
	}
	if got[0].Key != "dedicated" || got[0].Value != "gpu" || got[0].Effect != "NoSchedule" {
		t.Errorf("unexpected taint %+v", got[0])
	}
	if got[1].Key != "spot" || got[1].Value != "" {
		t.Errorf("unexpected taint %+v", got[1])
	}
	for _, bad := range []string{"novalue", "k=v:Bogus", "=v:NoSchedule"} {
		if _, err := parseTaints([]string{bad}); err == nil {
			t.Errorf("%q: want error", bad)
		}
	}
}
