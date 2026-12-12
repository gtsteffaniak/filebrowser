package web

import "testing"

func TestSafeRelativeRedirectPath(t *testing.T) {
	tests := []struct {
		raw  string
		want string
		ok   bool
	}{
		{"/files/", "/files/", true},
		{"/files/?q=1", "/files/?q=1", true},
		{"", "", false},
		{"files/", "", false},
		{"//evil.example/", "", false},
		{"/\\evil.example/", "", false},
		{"https://evil.example/", "", false},
		{"/files/\n", "", false},
		{"/safe/", "/safe/", true},
		{"/x/../\\evil.example/", "", false},
		{"%2Fx%2F..%2F%5Cevil.example%2F", "", false},
		{"/a\\b", "", false},
		{"/\t/evil.example", "", false},
		{"/%09/evil.example", "", false},
		{"%2F%09%2Fevil.example", "", false},
		{"/\v/evil.example", "", false},
		{"/files/\x7f", "", false},
		{"/files/%0d%0a", "", false},
		{"/files/%00", "", false},
		{"%2Ffiles%2F", "/files/", true},
		{"/files/?q=a+b", "/files/?q=a+b", true},
	}
	for _, tt := range tests {
		got, ok := SafeRelativeRedirectPath(tt.raw)
		if ok != tt.ok || got != tt.want {
			t.Errorf("SafeRelativeRedirectPath(%q) = (%q, %v), want (%q, %v)", tt.raw, got, ok, tt.want, tt.ok)
		}
	}
}
