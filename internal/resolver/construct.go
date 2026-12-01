package resolver

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"github.com/playgroundlogic/lki/internal/gitsecurity"
	"github.com/playgroundlogic/lki/internal/spec"
)

// DefaultEnv is the minimal environment passed to subprocesses.
// Security: we don't inherit the full parent environment — only these.
var DefaultEnv = []string{
	"PATH=/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin",
	"HOME=" + os.Getenv("HOME"),
	"USER=" + os.Getenv("USER"),
	"LANG=en_US.UTF-8",
	"LC_ALL=en_US.UTF-8",
}

// BuildCommand assembles a ResolvedCommand from the resolved implementation,
// interpolated command string, and working directory.
// Per Chapter 11.2.9-11.2.10.
func BuildCommand(s *spec.Spec, impl *spec.Implementation, params map[string]any,
	workspaceDir string, toolPath string) (*ResolvedCommand, error) {

	args, isShell, err := commandArguments(s, impl, params)
	if err != nil {
		return nil, fmt.Errorf("interpolate: %w", err)
	}

	// Determine working directory
	workDir := workspaceDir
	if impl.WorkingDirectory != "" {
		wd, err := interpolateString(impl.WorkingDirectory, params)
		if err != nil {
			return nil, fmt.Errorf("working_directory interpolation: %w", err)
		}
		if strings.IndexFunc(wd, unicode.IsControl) >= 0 {
			return nil, fmt.Errorf("control character in working_directory")
		}
		workDir = wd
	}

	if len(args) == 0 {
		return nil, fmt.Errorf("empty command after interpolation (template produced empty output)")
	}

	// Build environment: minimal allowlist (no parent env inheritance)
	env := buildEnv(workDir)
	if s != nil && s.Spec.Intent == "commit_changes" {
		env = append(env, "GIT_LITERAL_PATHSPECS=1")
		configArgs := gitsecurity.ConfigArgs()
		if isShell {
			// This function applies to both git add and git commit in the
			// shipped template. Config arguments come from trusted constants.
			for i, arg := range configArgs {
				configArgs[i] = shellQuote(arg)
			}
			args[2] = "git() { command git " + strings.Join(configArgs, " ") + " \"$@\"; }; " + args[2]
		} else {
			args = append(append([]string{args[0]}, configArgs...), args[1:]...)
		}
	}

	return &ResolvedCommand{
		Args:         args,
		IsShell:      isShell,
		WorkingDir:   workDir,
		Env:          env,
		SelectedImpl: impl,
		ToolName:     impl.Tool,
		ExecPath:     toolPath,
	}, nil
}

var commandReference = regexp.MustCompile(`\{([^{}]+)\}`)
var argumentMarker = regexp.MustCompile("\x00([0-9]+)\x00")

// commandArguments marks data references before parsing command syntax. Mapping
// fragments come from the spec and may contain both syntax and data references.
func commandArguments(s *spec.Spec, impl *spec.Implementation, params map[string]any) ([]string, bool, error) {
	params = commandParameters(s, params)
	types := make(map[string]string)
	if s != nil {
		for _, param := range s.Spec.Signature.Inputs {
			types[param.Name] = param.Type
		}
	}
	template, err := selectTemplate(impl.Template, params)
	if err != nil {
		return nil, false, err
	}
	mappings := make(map[string]string, len(impl.ParameterMapping))
	headerMappings := make(map[string][]string)
	for key, node := range impl.ParameterMapping {
		headers, expanded, err := mappedHeaders(node, params)
		if err != nil {
			return nil, false, fmt.Errorf("parameter_mapping.%s: %w", key, err)
		}
		if expanded {
			headerMappings[key] = headers
			continue
		}
		value, err := evaluateMappingNode(node, params)
		if err != nil {
			return nil, false, fmt.Errorf("parameter_mapping.%s: %w", key, err)
		}
		mappings[key] = value
	}
	if strings.ContainsRune(template, 0) {
		return nil, false, fmt.Errorf("NUL in command template")
	}
	var values []string
	marker := func(value string) string {
		values = append(values, value)
		return "\x00" + strconv.Itoa(len(values)) + "\x00"
	}
	bind := func(fragment string) string {
		if strings.ContainsRune(fragment, 0) {
			err = fmt.Errorf("NUL in command template")
			return ""
		}
		return commandReference.ReplaceAllStringFunc(fragment, func(match string) string {
			ref, modifiers := splitModifier(match[1 : len(match)-1])
			name, separator := splitListSep(ref)
			param, _ := splitAttr(name)
			value, present := params[param]
			if !present {
				return match
			}
			mark := func(value string) string {
				if strings.ContainsRune(value, 0) {
					err = fmt.Errorf("NUL in parameter %q", param)
				}
				if typ := types[param]; strings.Contains(typ, "FilePath@") || strings.Contains(typ, "URL@") {
					if strings.IndexFunc(value, unicode.IsControl) >= 0 {
						err = fmt.Errorf("control character in parameter %q", param)
					}
				}
				for _, modifier := range strings.Split(modifiers, "|") {
					modifier = strings.TrimSpace(modifier)
					if modifier != "shell_quoted" && modifier != "shell_quoted_double" {
						value = applyModifier(value, modifier)
					}
				}
				return marker(value)
			}
			if separator == " " {
				var words []string
				switch list := value.(type) {
				case []string:
					for _, item := range list {
						words = append(words, mark(item))
					}
				case []any:
					for _, item := range list {
						words = append(words, mark(toString(item)))
					}
				default:
					return mark(toString(value))
				}
				return strings.Join(words, " ")
			}
			if separator != "" {
				return mark(joinList(value, separator))
			}
			if _, attr := splitAttr(name); attr != "" {
				if typ := types[param]; (strings.Contains(typ, "FilePath@") || strings.Contains(typ, "URL@")) &&
					strings.IndexFunc(toString(value), unicode.IsControl) >= 0 {
					err = fmt.Errorf("control character in parameter %q", param)
				}
				return mark(accessAttr(value, attr))
			}
			return mark(toString(value))
		})
	}
	var skeleton strings.Builder
	start := 0
	for _, indices := range commandReference.FindAllStringIndex(template, -1) {
		skeleton.WriteString(template[start:indices[0]])
		match := template[indices[0]:indices[1]]
		key := match[1 : len(match)-1]
		if headers, ok := headerMappings[key]; ok {
			for _, header := range headers {
				skeleton.WriteString(" --header " + marker(header) + " ")
			}
		} else if mapped, ok := mappings[key]; ok {
			skeleton.WriteString(bind(normalizeCommand(mapped)))
		} else {
			skeleton.WriteString(bind(match))
		}
		start = indices[1]
	}
	skeleton.WriteString(template[start:])
	if err != nil {
		return nil, false, err
	}
	command := normalizeCommand(skeleton.String())
	if NeedsShell(command) {
		return append([]string{"sh", "-c", bindShellArguments(command), "lki"}, values...), true, nil
	}
	args := BuildArgv(command)
	if len(args) > 0 && argumentMarker.MatchString(args[0]) {
		return nil, false, fmt.Errorf("parameter reference in executable name")
	}
	optionsEnded := false
	for i, arg := range args {
		if arg == "--" {
			optionsEnded = true
		}
		args[i] = argumentMarker.ReplaceAllStringFunc(arg, func(marker string) string {
			index, _ := strconv.Atoi(marker[1 : len(marker)-1])
			return values[index-1]
		})
		if !optionsEnded && strings.HasPrefix(arg, "\x00") && strings.HasPrefix(args[i], "-") {
			return nil, false, fmt.Errorf("parameter value starts with a hyphen before the option terminator")
		}
		if i == 1 && filepath.Base(args[0]) == "find" && argumentMarker.MatchString(arg) && (args[i] == "!" || args[i] == "(") {
			return nil, false, fmt.Errorf("find starting path must not be an expression token")
		}
	}
	return args, false, nil
}

// bindShellArguments references the data passed after sh -c's argument zero.
func bindShellArguments(command string) string {
	var script strings.Builder
	var quote byte
	escaped := false
	start := 0
	for _, indices := range argumentMarker.FindAllStringIndex(command, -1) {
		literal := command[start:indices[0]]
		for i := 0; i < len(literal); i++ {
			ch := literal[i]
			switch {
			case escaped:
				escaped = false
			case ch == '\\' && quote != '\'':
				escaped = true
			case quote == ch:
				quote = 0
			case quote == 0 && (ch == '\'' || ch == '"'):
				quote = ch
			}
		}
		script.WriteString(literal)
		ref := "${" + command[indices[0]+1:indices[1]-1] + "}"
		switch quote {
		case '"':
			script.WriteString(ref)
		case '\'':
			script.WriteString("'\"" + ref + "\"'")
		default:
			script.WriteString("\"" + ref + "\"")
		}
		start = indices[1]
	}
	script.WriteString(command[start:])
	return script.String()
}

// buildEnv constructs the minimal environment for subprocess execution.
// Includes only the essential variables needed for tool execution.
func buildEnv(workDir string) []string {
	env := make([]string, len(DefaultEnv))
	copy(env, DefaultEnv)
	if workDir != "" {
		env = append(env, "PWD="+workDir)
	}
	// Carry over GIT_AUTHOR/COMMITTER env if present (needed for git commit)
	for _, key := range []string{
		"GIT_AUTHOR_NAME", "GIT_AUTHOR_EMAIL",
		"GIT_COMMITTER_NAME", "GIT_COMMITTER_EMAIL",
		"GIT_CONFIG_GLOBAL", "GIT_CONFIG_SYSTEM",
		"TMPDIR", "TMP", "TEMP", // needed by mktemp
	} {
		if val := os.Getenv(key); val != "" {
			env = append(env, key+"="+val)
		}
	}
	return env
}

// normalizeCommand trims whitespace and collapses newlines + leading spaces
// within template text. Templates sometimes span multiple lines for
// readability; the resolver needs them on one line for shell execution.
// Preserves shell metacharacters (&&, |, etc.) which must stay intact.
//
// It must only be applied to template text before interpolation: applied
// to an interpolated command it would rewrite parameter values (newlines
// and runs of spaces inside quoted content), which corrupted write_file
// content and commit messages (#43).
func normalizeCommand(cmd string) string {
	// Split by newlines, trim each line, and rejoin with space
	// This handles templates like:
	//   git commit {flags}
	//              --message {msg}
	// → "git commit {flags} --message {msg}"
	var parts []string
	for _, line := range strings.Split(cmd, "\n") {
		line = strings.TrimSpace(line)
		if line != "" {
			parts = append(parts, line)
		}
	}
	// Rejoin, but be careful with && and || — keep them on the same line
	result := strings.Join(parts, " ")
	// Collapse multiple consecutive spaces
	for strings.Contains(result, "  ") {
		result = strings.ReplaceAll(result, "  ", " ")
	}
	return strings.TrimSpace(result)
}
