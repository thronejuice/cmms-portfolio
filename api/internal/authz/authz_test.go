package authz

import (
	"math/rand/v2"
	"testing"

	"github.com/google/uuid"
)

// What somebody may see is decided in Go and, for lists, in SQL. A small organization with random scopes shows that
// the rules agree: seeing a place means seeing everything in it, and two people overlap when they share a line.
func TestScopes(t *testing.T) {
	ids := make([]uuid.UUID, 14)
	for i := range ids {
		ids[i] = uuid.New()
	}
	type line struct{ plant, area, id uuid.UUID }
	var lines []line // 2 plants, 2 areas each, 2 lines each
	for i := range 8 {
		lines = append(lines, line{ids[i/4], ids[2+i/2], ids[6+i]})
	}
	r := rand.New(rand.NewPCG(1, 2))
	random := func() (s Scopes) {
		for range r.IntN(3) {
			l := lines[r.IntN(len(lines))]
			x := Scope{PlantID: l.plant}
			if n := r.IntN(3); n > 0 {
				if x.AreaID = &l.area; n > 1 {
					x.LineID = &l.id
				}
			}
			s = append(s, x)
		}
		return
	}
	for range 5000 {
		a, b := random(), random()
		shared := false
		for i, l := range lines {
			sees := a.Covers(l.plant, &l.area, &l.id)
			shared = shared || sees && b.Covers(l.plant, &l.area, &l.id)
			if (a.Covers(l.plant, &l.area, nil) || a.Covers(l.plant, nil, nil)) && !sees {
				t.Fatalf("%v covers the place but not its line %d", a, i)
			}
			// The same question the way SQL answers it, one condition for each argument of the filter.
			_, args := a.LineFilter()
			listed := false
			for _, id := range args {
				listed = listed || id == l.plant || id == l.area || id == l.id
			}
			if listed != sees {
				t.Fatalf("%v: SQL lists line %d: %v, Go allows it: %v", a, i, listed, sees)
			}
		}
		if a.Overlap(b) != shared || a.Overlap(b) != b.Overlap(a) {
			t.Fatalf("%v and %v overlap: %v, share a line: %v", a, b, a.Overlap(b), shared)
		}
	}
	if (Scopes{}).Covers(lines[0].plant, nil, nil) {
		t.Fatal("no scopes must allow nothing")
	}
}
