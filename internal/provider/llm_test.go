package provider

import "testing"

func TestNormalizeSSHAccess(t *testing.T) {
	for _, test := range []struct {
		input string
		want  string
	}{
		{input: "", want: "none"},
		{input: "none", want: "none"},
		{input: "agent", want: "agent"},
		{input: "AGENT", want: "agent"},
		{input: "host", want: "host"},
		{input: " HOST ", want: "host"},
		{input: "private-key", want: "none"},
	} {
		if got := NormalizeSSHAccess(test.input); got != test.want {
			t.Errorf("NormalizeSSHAccess(%q) = %q, want %q", test.input, got, test.want)
		}
	}
}
