package access

import "testing"

func TestRealPathHasSourceRoot(t *testing.T) {
	if !realPathHasSourceRoot("/srv/data/file", "/srv/data") {
		t.Fatal("child of root")
	}
	if !realPathHasSourceRoot("/srv/data", "/srv/data") {
		t.Fatal("exact root")
	}
	if realPathHasSourceRoot("/srv/data2", "/srv/data") {
		t.Fatal("/srv/data2 must not match /srv/data")
	}
	if realPathHasSourceRoot("/srv/data-extra", "/srv/data") {
		t.Fatal("suffix sibling must not match")
	}
}
