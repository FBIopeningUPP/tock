package config

import "testing"

func TestNormalizeBase(t *testing.T) {
	cases := map[string]string{
		"":                                      DefaultBaseURL,
		"https://hackatime.hackclub.com":        "https://hackatime.hackclub.com",
		"https://hackatime.hackclub.com/":       "https://hackatime.hackclub.com",
		"https://hackatime.hackclub.com/api/v1": "https://hackatime.hackclub.com",
		"https://hackatime.hackclub.com/api/hackatime/v1": "https://hackatime.hackclub.com",
		"https://waka.example.dev/hackatime":              "https://waka.example.dev",
		"waka.example.dev":                                "https://waka.example.dev",
		"https://":                                        DefaultBaseURL,
		"https://hackatime.hackclub.com/api/v1?x=1":       "https://hackatime.hackclub.com",
	}
	for in, want := range cases {
		if got := NormalizeBase(in); got != want {
			t.Fatalf("NormalizeBase(%q) = %q, want %q", in, got, want)
		}
	}
}
