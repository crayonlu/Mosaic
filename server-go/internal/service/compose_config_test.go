package service_test

import (
	"os"
	"strings"
	"testing"
)

// The production AI outage came from a stale container resolver. Keep the
// deployment template pinned so a host DNS change cannot silently break AI.
func TestComposePinsStableDNS(t *testing.T) {
	body, err := os.ReadFile("../../../server/docker-compose.yml")
	if err != nil {
		t.Fatalf("read compose template: %v", err)
	}
	text := string(body)
	for _, want := range []string{"dns:", "223.5.5.5", "1.1.1.1"} {
		if !strings.Contains(text, want) {
			t.Fatalf("server/docker-compose.yml missing %q", want)
		}
	}
}
