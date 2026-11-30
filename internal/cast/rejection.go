package cast

import "fmt"

// RequestError is a request the cast refuses because of its inputs, before
// any policy decision: for example, a commit_changes path that is a
// directory. It is not a policy denial. The stoop is recorded with intent
// outcome "Error" (execution.error.type "constraint_violation"), the agent
// is told the reason so it can correct the call, and it does not count as
// a thwarted stoop.
type RequestError struct{ Reason string }

func (e *RequestError) Error() string { return e.Reason }

func rejectRequest(format string, args ...any) error {
	return &RequestError{Reason: fmt.Sprintf(format, args...)}
}
