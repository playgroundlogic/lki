// export_test.go exposes internal functions for testing.
package cast

import (
	"github.com/playgroundlogic/lki/internal/pdp"
	"github.com/playgroundlogic/lki/internal/spec"
)

// BuildPDPQueriesExported is the exported test wrapper for buildPDPQueries.
func BuildPDPQueriesExported(s *spec.Spec, input map[string]any,
	principalID string, labels []string, workingDir, sessionID string) ([]PDPQuery, error) {
	return buildPDPQueries(s, input, pdpPrincipal{
		principalID: principalID,
		labels:      labels,
		workingDir:  workingDir,
		sessionID:   sessionID,
	}, "testcast")
}

// FilePathAttributesExported is the exported test wrapper for filePathAttributes.
func FilePathAttributesExported(path, workingDir string) map[string]any {
	return filePathAttributes(path, workingDir)
}

// NewCastForTest creates a minimal Cast with schema and policies for test use.
func NewCastForTest(schema *pdp.Schema, policies *pdp.Policies) *Cast {
	return &Cast{
		schema:   schema,
		policies: policies,
	}
}

// CanonicalizeFilePathsExported wraps CanonicalizeFilePaths for test use.
func CanonicalizeFilePathsExported(s *spec.Spec, params map[string]any, workspace string) map[string]any {
	return CanonicalizeFilePaths(s, params, workspace)
}
