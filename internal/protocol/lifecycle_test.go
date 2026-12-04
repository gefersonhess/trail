package protocol_test

import (
	"testing"

	"github.com/gefersonhess/trail-server/internal/protocol"
)

func TestParseVersionReadsMajorDotMinor(t *testing.T) {
	version, err := protocol.ParseVersion("1.7")
	if err != nil {
		t.Fatal(err)
	}
	if version != (protocol.Version{Major: 1, Minor: 7}) || version.String() != "1.7" {
		t.Fatalf("got %v", version)
	}
}

func TestParseVersionRejectsAnythingButTwoNumbers(t *testing.T) {
	for _, text := range []string{"1", "1.", ".1", "1.x", "v1.0", "1.0.0", "-1.0", "+1.0", ""} {
		if _, err := protocol.ParseVersion(text); err == nil {
			t.Errorf("%q parsed", text)
		}
	}
}

func FuzzParseVersionRoundTrips(f *testing.F) {
	f.Add("1.0")
	f.Add("4294967295.0")
	f.Fuzz(func(t *testing.T, text string) {
		version, err := protocol.ParseVersion(text)
		if err != nil {
			return
		}
		again, err := protocol.ParseVersion(version.String())
		if err != nil || again != version {
			t.Fatalf("%q read as %v, which reads back as %v, %v", text, version, again, err)
		}
	})
}
