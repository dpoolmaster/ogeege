package parent

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// TestRepositoryHasNoCrossSchemaSQL проверяет, что запросы модуля parent не
// обращаются к чужим схемам и не содержат межсхемных JOIN.
func TestRepositoryHasNoCrossSchemaSQL(t *testing.T) {
	content, err := os.ReadFile("repository.go")
	if err != nil {
		t.Fatalf("прочитать repository.go: %v", err)
	}
	foreign := regexp.MustCompile(`\b(learning|content|notify|auth|profile|ai|review|admin|public|maintenance|progress)\.[a-z_]+`)
	for _, match := range foreign.FindAllString(string(content), -1) {
		if strings.HasPrefix(match, "parent.") {
			continue
		}
		t.Errorf("repository.go обращается к чужой схеме: %q", match)
	}
}
