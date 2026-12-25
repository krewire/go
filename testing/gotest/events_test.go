package gotest

import "testing"

func TestParseEventsAndTallies(t *testing.T) {
	stream := []byte(`not json build warning
{"Action":"run","Package":"pkg/a","Test":"TestOne"}
{"Action":"pass","Package":"pkg/a","Test":"TestOne/sub"}
{"Action":"pass","Package":"pkg/a","Test":"TestOne"}
{"Action":"fail","Package":"pkg/a","Test":"TestOne"}
{"Action":"skip","Package":"pkg/b","Test":"TestTwo"}
`)
	evs := ParseEvents(stream)
	if len(evs) != 5 {
		t.Fatalf("ParseEvents len = %d, want 5", len(evs))
	}

	ts := make(Tallies)
	ts.Add(evs)
	sorted := ts.Sorted()
	if len(sorted) != 2 {
		t.Fatalf("Sorted len = %d, want 2", len(sorted))
	}
	one := sorted[0]
	if one.String() != "pkg/a.TestOne" {
		t.Fatalf("String() = %q", one.String())
	}
	if one.Pass != 1 || one.Fail != 1 || one.Runs() != 2 || !one.Flaky() {
		t.Fatalf("unexpected tally for TestOne: %+v", one)
	}
	two := sorted[1]
	if two.Skip != 1 || two.Runs() != 0 || two.Flaky() {
		t.Fatalf("unexpected tally for TestTwo: %+v", two)
	}
}
