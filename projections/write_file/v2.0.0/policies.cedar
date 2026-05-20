// Cedar policy templates for write_file@2.0.0
// LKI format version: 0.2
// Three-tier structure per Chapter 9.8.

// ===========================================================================
// TIER 1: SAFETY FLOOR
// Always applied, never permissive. Derived from anti_patterns whose
// rejection field references structural/observed attributes.
// ===========================================================================

// Safety: no spawning of system-critical tools by default
forbid (
  principal,
  action == Lki::Action::"Process::Spawn",
  resource
)
when {
  resource.is_system_critical
};

// ===========================================================================
// TIER 2: BASELINE
// Reasonable defaults. Operators relax or tighten via tenant template.
// ===========================================================================

// Baseline: agents may write write_file output to their working directory
permit (
  principal,
  action == Lki::Action::"Filesystem::Write",
  resource
)
when {
  context.intent_name == "write_file" &&
  context.purpose == "user_facing" &&
  resource.is_within_working_dir &&
  !resource.is_system_path
};

// Baseline: agents may write to .git internals when committing
permit (
  principal,
  action == Lki::Action::"Filesystem::Write",
  resource
)
when {
  context.intent_name == "write_file" &&
  context.purpose == "implementation_detail" &&
  resource.is_within_working_dir &&
  !resource.is_system_path
};

// Baseline: agents may spawn mv as part of write_file
permit (
  principal,
  action == Lki::Action::"Process::Spawn",
  resource
)
when {
  resource == Lki::Tool::"mv" &&
  context.intent_name == "write_file" &&
  context.uid_required == "current"
};

// Baseline: agents may spawn mktemp as part of write_file
permit (
  principal,
  action == Lki::Action::"Process::Spawn",
  resource
)
when {
  resource == Lki::Tool::"mktemp" &&
  context.intent_name == "write_file" &&
  context.uid_required == "current"
};

// Baseline: agents may spawn mkdir as part of write_file
permit (
  principal,
  action == Lki::Action::"Process::Spawn",
  resource
)
when {
  resource == Lki::Tool::"mkdir" &&
  context.intent_name == "write_file" &&
  context.uid_required == "current"
};

// Baseline: agents may spawn chmod as part of write_file
permit (
  principal,
  action == Lki::Action::"Process::Spawn",
  resource
)
when {
  resource == Lki::Tool::"chmod" &&
  context.intent_name == "write_file" &&
  context.uid_required == "current"
};

// Baseline: agents may spawn sync as part of write_file
permit (
  principal,
  action == Lki::Action::"Process::Spawn",
  resource
)
when {
  resource == Lki::Tool::"sync" &&
  context.intent_name == "write_file" &&
  context.uid_required == "current"
};

// ===========================================================================
// TIER 3: TENANT TEMPLATE
// Site-specific customization. Operators add rules below.
// ===========================================================================

