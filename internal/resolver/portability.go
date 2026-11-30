package resolver

import (
	"context"
	"os/exec"
	"strings"
	"sync"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/playgroundlogic/lki/internal/spec"
)

// featureProbe checks that a tool supports a non-portable feature an
// implementation template relies on. Implementation selection skips an
// implementation whose probe fails, so the next one by priority is used.
type featureProbe struct {
	tool  string   // implementation tool name
	token string   // template text that signals the feature
	args  []string // arguments that succeed only when the feature works
	why   string   // rejection reason
}

// featureProbes lists the known portability hazards in the v2.0.0 specs.
// list_directory's find template uses -printf, which GNU findutils has and
// BSD find (macOS /usr/bin/find) does not, although the spec lists BSD find
// as tested; the ls implementation is the portable fallback.
var featureProbes = []featureProbe{
	{
		tool:  "find",
		token: "-printf",
		args:  []string{"/", "-maxdepth", "0", "-printf", ""},
		why:   "find has no -printf (BSD find); the template needs GNU findutils",
	},
}

var featureProbeCache sync.Map // toolPath + "\x00" + token → bool

// unsupportedFeature returns a rejection reason when impl's template needs
// a feature that the tool at toolPath lacks, and "" otherwise.
func unsupportedFeature(impl *spec.Implementation, toolPath string) string {
	text := templateText(impl)
	for _, p := range featureProbes {
		if impl.Tool != p.tool || !strings.Contains(text, p.token) {
			continue
		}
		key := toolPath + "\x00" + p.token
		v, cached := featureProbeCache.Load(key)
		if !cached {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			cmd := exec.CommandContext(ctx, toolPath, p.args...)
			cmd.Env = DefaultEnv
			v = cmd.Run() == nil
			cancel()
			featureProbeCache.Store(key, v)
		}
		if !v.(bool) {
			return p.why
		}
	}
	return ""
}

// templateText is the implementation's template as text, cases included.
func templateText(impl *spec.Implementation) string {
	b, err := yaml.Marshal(&impl.Template)
	if err != nil {
		return impl.Template.Value
	}
	return string(b)
}
