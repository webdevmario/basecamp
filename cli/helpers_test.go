package main

import "testing"

func TestTitleWords(t *testing.T) {
	for in, want := range map[string]string{"jetbrains mono": "Jetbrains Mono", "eslint": "Eslint", "a  b": "A  B", "": ""} {
		if got := titleWords(in); got != want {
			t.Errorf("titleWords(%q) = %q, want %q", in, got, want)
		}
	}
}
