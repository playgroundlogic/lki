// Cedar policy templates for remove_files@2.0.0
// LKI format version: 0.2
// Three-tier structure per Chapter 9.8.

// ===========================================================================
// TIER 1: SAFETY FLOOR
// Always applied, never permissive. Derived from anti_patterns whose
// rejection field references structural/observed attributes.
// ===========================================================================

// ===========================================================================
// TIER 2: BASELINE
// Reasonable defaults. Operators relax or tighten via tenant template.
// ===========================================================================

// Baseline: agents may delete files for remove_files
permit (
  principal,
  action == Lki::Action::"Filesystem::Delete",
  resource
)
when {
  context.intent_name == "remove_files" &&
  context.purpose == "user_facing" &&
  resource.is_within_working_dir &&
  !resource.is_system_path
};

// ===========================================================================
// TIER 3: TENANT TEMPLATE
// Site-specific customization. Operators add rules below.
// ===========================================================================

