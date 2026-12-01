package projection

// Schema holds all Cedar declarations derived from one LKI spec.
type Schema struct {
	SpecName      string
	SpecVersion   string
	FormatVersion string
	// Entities in declaration order: Principal first, then by capability order.
	Entities []EntityDecl
	// Actions in capability declaration order.
	Actions []ActionDecl
}

// EntityDecl is one Cedar entity type declaration.
type EntityDecl struct {
	Name            string
	StructuralAttrs []AttrDecl
	ObservedAttrs   []AttrDecl
}

// AttrDecl is one attribute on an entity type.
type AttrDecl struct {
	Name string
	Type string // Cedar type string: "String" | "Bool" | "Long" | "Set<String>"
}

// ActionDecl is one Cedar action type declaration.
type ActionDecl struct {
	Name           string // e.g. "Network::Outbound"
	ResourceEntity string // entity type name for the resource field
	Context        []ContextAttrDecl
}

// ContextAttrDecl is one attribute in an action's context schema.
type ContextAttrDecl struct {
	Name    string
	Type    string
	Comment string // optional inline comment; empty if none
}

// PolicySet holds the three policy tiers for one LKI spec.
type PolicySet struct {
	Intent  string
	Version string
	// FormatVersion is the spec's lki_version.
	FormatVersion string
	Floor         []PolicyDecl
	Base          []PolicyDecl
	Tenant        []TenantExample
}

// PolicyDecl is one active Cedar forbid or permit policy.
type PolicyDecl struct {
	Comment  string // preceding comment block (may be empty)
	Kind     string // "forbid" | "permit"
	Action   string // full action expression, e.g. `Lki::Action::"Filesystem::Write"`
	WhenExpr string // Cedar when-clause body (without the "when {" wrapper)
}

// TenantExample is a commented-out policy block in the tenant template.
type TenantExample struct {
	Comment string // description comment preceding the block
	Body    string // the Cedar text, to be emitted as a comment block
}
