package themes

import "testing"

func TestValidateName(t *testing.T) {
	_, _, err := ValidateName("  Ocean  ")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := ValidateName(""); err == nil {
		t.Fatal("expected empty name error")
	}
	if _, _, err := ValidateName("default"); err == nil {
		t.Fatal("expected reserved name error")
	}
	if _, _, err := ValidateName("a\n b"); err == nil {
		t.Fatal("expected control character error")
	}
}

func TestNameKeyFold(t *testing.T) {
	if NameKey("Ocean") != NameKey("ocean") {
		t.Fatal("name keys should fold case")
	}
}
