package cast

// Guard mode (#56). A guard plan (flightplan-compile --guard) carries a
// scope's policies but no quarry, runtime limits or recall. A session on
// one checks and quills every stoop and never recalls: no stoop limit,
// timeout, budget, thwart or explicit recall applies, whatever the plan's
// runtime and recall sections say. Guard sessions run only through Surface
// A; Run refuses them.
//
// Quill identity: a guard session isn't a cast, so its entries leave
// cast_id empty and are identified by principal.session_id (Chapter 10.1)
// plus the label "mode:guard". The log is still <session-id>.jsonl.
// Segmentation is the framework's call: end the session (which writes its
// summary and closes the log) and start a new one, for example daily.

// RecallSessionEnded is the reason recorded when a guard session ends.
const RecallSessionEnded RecallReason = "session_ended"

func (c *Cast) guard() bool { return c.plan.IsGuard() }

// IsGuard reports whether the cast runs a guard plan.
func (c *Cast) IsGuard() bool { return c.guard() }

// quillCastID is the cast_id recorded in quill entries: empty for a guard
// session.
func (c *Cast) quillCastID() string {
	if c.guard() {
		return ""
	}
	return c.id
}
