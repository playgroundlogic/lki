package validate

import (
	"strings"

	"github.com/playgroundlogic/lki/internal/semantics"
)

// checkGrammarV03 compiles a format 0.3 spec's capability expressions and
// templates with internal/grammar against the registry. Every problem is
// an error: v0.3 has no lenient path (design/v0.3-grammar.md).
func (v *validator) checkGrammarV03() Issues {
	reg := v.cfg.Registries[v.s.LKIVersion]
	if reg == nil {
		return nil
	}
	if _, err := semantics.Compile(v.s, reg); err != nil {
		var issues Issues
		msg := err.Error()
		if i := strings.Index(msg, ": "); i >= 0 {
			msg = msg[i+2:] // drop the intent@version prefix
		}
		for _, part := range strings.Split(msg, "; ") {
			issues = append(issues, v.err("Chapter 6", part))
		}
		return issues
	}
	return nil
}
