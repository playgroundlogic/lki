package validate

import (
	"fmt"
)

// checkExamples validates the examples section.
// LKI_FORMAT_v0.2.md Chapter 13
func (v *validator) checkExamples() Issues {
	var issues Issues
	params := v.declaredParamNames()
	examples := v.s.Spec.Examples

	// Chapter 13: minimum 3 examples recommended
	if len(examples) < 3 {
		issues = append(issues, v.warn("Chapter 13", fmt.Sprintf("spec has %d example(s); minimum recommended is 3 for documentation, few-shot, and policy testing coverage", len(examples))))
	}

	for i, ex := range examples {
		loc := fmt.Sprintf("spec.examples[%d]", i)

		if ex.Description == "" {
			issues = append(issues, v.warn("Chapter 13", fmt.Sprintf("%s: description is missing", loc)))
		}

		if len(ex.Intent) == 0 {
			issues = append(issues, v.err("Chapter 13", fmt.Sprintf("%s: intent map is empty", loc)))
		} else {
			// Verify each key in the intent map is a declared parameter
			for key := range ex.Intent {
				if !params[key] {
					issues = append(issues, v.err("Chapter 13", fmt.Sprintf("%s: intent references undeclared parameter %q", loc, key)))
				}
			}
		}

		if ex.ExpectedCommand == "" {
			issues = append(issues, v.warn("Chapter 13", fmt.Sprintf("%s: expected_command is missing", loc)))
		}
	}

	return issues
}

// checkAntiPatterns validates the anti_patterns section.
// LKI_FORMAT_v0.2.md Chapter 14
func (v *validator) checkAntiPatterns() Issues {
	var issues Issues
	patterns := v.s.Spec.AntiPatterns

	// Chapter 14: minimum 2 anti-patterns recommended
	if len(patterns) < 2 {
		issues = append(issues, v.warn("Chapter 14", fmt.Sprintf("spec has %d anti_pattern(s); minimum recommended is 2", len(patterns))))
	}

	for i, ap := range patterns {
		loc := fmt.Sprintf("spec.anti_patterns[%d]", i)

		if ap.Bad == "" {
			issues = append(issues, v.err("Chapter 14", fmt.Sprintf("%s: bad field is required", loc)))
		}
		if ap.Reason == "" {
			issues = append(issues, v.err("Chapter 14", fmt.Sprintf("%s: reason field is required", loc)))
		}
		if ap.Rejection == "" {
			issues = append(issues, v.err("Chapter 14", fmt.Sprintf("%s: rejection field is required", loc)))
		}
	}

	return issues
}
