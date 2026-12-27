package auth

import "testing"

func TestSameOriginPath(t *testing.T) {
	for in, want := range map[string]string{
		"/library?page=2":      "/library?page=2",
		"":                     "/",
		"library":              "/",
		"//evil.example":       "/",
		"/\\evil.example":      "/",
		"https://evil.example": "/",
	} {
		if got := sameOriginPath(in); got != want {
			t.Errorf("sameOriginPath(%q) = %q, want %q", in, got, want)
		}
	}
}
