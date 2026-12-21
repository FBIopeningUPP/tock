package tui

import (
	"os"
	"strings"
	"testing"

	"github.com/muesli/termenv"
)

func termenvTrueColor() termenv.Profile { return termenv.TrueColor }

func TestEnvProfile(t *testing.T) {
	os.Unsetenv("NO_COLOR")
	os.Setenv("TERM", "xterm-256color")
	os.Setenv("COLORTERM", "truecolor")
	if got := envProfile(); got != termenv.TrueColor {
		t.Fatalf("profile = %v", got)
	}
	os.Setenv("NO_COLOR", "1")
	defer os.Unsetenv("NO_COLOR")
	if got := envProfile(); got != termenv.Ascii {
		t.Fatalf("NO_COLOR ignored: %v", got)
	}
}

func TestPaintEmitsEscapes(t *testing.T) {
	colorProfile = termenvTrueColor()
	defer func() { colorProfile = envProfile() }()
	out := paint("x", "#FF0000")
	if !strings.Contains(out, "\x1b[38;2;255;0;0m") {
		t.Fatalf("no colour escape: %q", out)
	}
	if got := paintBG("x", "#FFFFFF", "#000000"); !strings.Contains(got, "\x1b[48;2;0;0;0m") {
		t.Fatalf("no background escape: %q", got)
	}
}
