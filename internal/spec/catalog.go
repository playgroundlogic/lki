package spec

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// Catalog holds every loadable spec in a directory, across format
// versions. Several versions of an intent coexist on disk (v2.0.0 at
// format 0.2, v3.0.0 at format 0.3), so consumers select specs by format
// version or by the exact versions a plan pins, never by intent name alone.
type Catalog struct {
	specs   []*Spec
	skipped []Skipped
}

// LoadCatalog loads every spec under dir whose lki_version is supported.
func LoadCatalog(dir string) (*Catalog, error) {
	specs, skipped, err := LoadDirReport(dir)
	if err != nil {
		return nil, err
	}
	c := &Catalog{specs: specs, skipped: skipped}
	seen := map[string]string{}
	for _, s := range specs {
		key := s.Spec.Intent + "@" + s.Spec.IntentVersion
		if prev, dup := seen[key]; dup {
			return nil, fmt.Errorf("duplicate spec %s: %s and %s", key, prev, s.Path)
		}
		seen[key] = s.Path
	}
	return c, nil
}

// All returns every loaded spec in path order.
func (c *Catalog) All() []*Spec { return c.specs }

// Skipped returns the files left out for their lki_version.
func (c *Catalog) Skipped() []Skipped { return c.skipped }

// Formats returns the format versions present, sorted.
func (c *Catalog) Formats() []string {
	set := map[string]bool{}
	for _, s := range c.specs {
		set[s.LKIVersion] = true
	}
	out := make([]string, 0, len(set))
	for f := range set {
		out = append(out, f)
	}
	sort.Strings(out)
	return out
}

// Get returns the spec for intent at exactly intentVersion.
func (c *Catalog) Get(intent, intentVersion string) (*Spec, bool) {
	for _, s := range c.specs {
		if s.Spec.Intent == intent && s.Spec.IntentVersion == intentVersion {
			return s, true
		}
	}
	return nil, false
}

// Latest returns, per intent, the highest intent version declared at
// format, keyed by intent name.
func (c *Catalog) Latest(format string) map[string]*Spec {
	out := map[string]*Spec{}
	for _, s := range c.specs {
		if s.LKIVersion != format {
			continue
		}
		if cur, ok := out[s.Spec.Intent]; !ok || compareIntentVersions(s.Spec.IntentVersion, cur.Spec.IntentVersion) > 0 {
			out[s.Spec.Intent] = s
		}
	}
	return out
}

// LatestList is Latest as a slice sorted by intent name.
func (c *Catalog) LatestList(format string) []*Spec {
	m := c.Latest(format)
	out := make([]*Spec, 0, len(m))
	for _, s := range m {
		out = append(out, s)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Spec.Intent < out[j].Spec.Intent })
	return out
}

// Pin names one intent at one version, as a cast plan records it.
type Pin struct {
	Intent        string
	IntentVersion string
}

// Pinned resolves pins to specs keyed by intent and returns the single
// format version they share. A pin whose version is empty resolves to the
// latest spec at fallbackFormat. It is an error for a pinned version to be
// missing, or for the pins to span more than one format version.
func (c *Catalog) Pinned(pins []Pin, fallbackFormat string) (map[string]*Spec, string, error) {
	out := make(map[string]*Spec, len(pins))
	latest := c.Latest(fallbackFormat)
	format := ""
	for _, p := range pins {
		var s *Spec
		if p.IntentVersion == "" {
			s = latest[p.Intent]
			if s == nil {
				return nil, "", fmt.Errorf("no spec for %s at format %s", p.Intent, fallbackFormat)
			}
		} else {
			var ok bool
			if s, ok = c.Get(p.Intent, p.IntentVersion); !ok {
				return nil, "", fmt.Errorf("pinned spec %s@%s not found", p.Intent, p.IntentVersion)
			}
		}
		if format == "" {
			format = s.LKIVersion
		} else if s.LKIVersion != format {
			return nil, "", fmt.Errorf("pinned specs span format versions %s and %s (%s@%s)", format, s.LKIVersion, p.Intent, s.Spec.IntentVersion)
		}
		out[p.Intent] = s
	}
	if format == "" {
		format = fallbackFormat
	}
	return out, format, nil
}

// compareIntentVersions compares dotted numeric versions ("2.0.0" <
// "3.0.0" < "10.0.0"). Non-numeric parts compare as strings.
func compareIntentVersions(a, b string) int {
	pa, pb := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < len(pa) || i < len(pb); i++ {
		var x, y string
		if i < len(pa) {
			x = pa[i]
		}
		if i < len(pb) {
			y = pb[i]
		}
		xi, xerr := strconv.Atoi(x)
		yi, yerr := strconv.Atoi(y)
		switch {
		case xerr == nil && yerr == nil:
			if xi != yi {
				if xi < yi {
					return -1
				}
				return 1
			}
		case x != y:
			if x < y {
				return -1
			}
			return 1
		}
	}
	return 0
}

// SessionSpecs selects the specs a session uses, keyed by intent. pinned
// versions are required (a cast plan's allowed intents). lenient pins (its
// omitted intents) are used when present at the session's format. Every
// other intent resolves to the latest spec at that format, so a call to
// an intent the plan never mentions still reaches policy and is denied
// there. With no pins at all the session's format is fallbackFormat.
func (c *Catalog) SessionSpecs(pinned, lenient []Pin, fallbackFormat string) (map[string]*Spec, string, error) {
	out, format, err := c.Pinned(pinned, fallbackFormat)
	if err != nil {
		return nil, "", err
	}
	for _, p := range lenient {
		if _, done := out[p.Intent]; done || p.IntentVersion == "" {
			continue
		}
		if s, ok := c.Get(p.Intent, p.IntentVersion); ok && s.LKIVersion == format {
			out[p.Intent] = s
		}
	}
	for intent, s := range c.Latest(format) {
		if _, done := out[intent]; !done {
			out[intent] = s
		}
	}
	return out, format, nil
}
