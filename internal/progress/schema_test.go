package progress

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// TestRepositoryHasNoCrossSchemaSQL проверяет, что запросы модуля progress не
// обращаются к чужим схемам и не содержат межсхемных JOIN.
func TestRepositoryHasNoCrossSchemaSQL(t *testing.T) {
	assertNoForeignSchemas(t, "repository.go", "progress")
}

func assertNoForeignSchemas(t *testing.T, file, ownSchema string) {
	t.Helper()

	content, err := os.ReadFile(file)
	if err != nil {
		t.Fatalf("прочитать %s: %v", file, err)
	}
	foreign := regexp.MustCompile(`\b(learning|content|notify|auth|profile|ai|review|admin|public|maintenance)\.[a-z_]+`)
	for _, match := range foreign.FindAllString(string(content), -1) {
		if strings.HasPrefix(match, ownSchema+".") {
			continue
		}
		t.Errorf("%s обращается к чужой схеме: %q", file, match)
	}
}
