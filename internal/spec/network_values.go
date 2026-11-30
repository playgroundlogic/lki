package spec

import (
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// ParseHTTPURL validates the absolute HTTP(S) URL shared by Cedar and execution.
func ParseHTTPURL(value string) (*url.URL, error) {
	u, err := url.Parse(value)
	if err != nil || u.Hostname() == "" || u.User != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return nil, fmt.Errorf("expected an absolute HTTP or HTTPS URL without user information")
	}
	if port := u.Port(); port != "" {
		number, err := strconv.ParseUint(port, 10, 16)
		if err != nil || number == 0 {
			return nil, fmt.Errorf("invalid URL port")
		}
	}
	u.Host = strings.ToLower(u.Host)
	return u, nil
}

// URLAttribute extracts a policy or template attribute from a validated URL.
func URLAttribute(value, attr string) string {
	u, err := ParseHTTPURL(value)
	if err != nil {
		return ""
	}
	switch attr {
	case "host":
		return u.Hostname()
	case "port":
		if port := u.Port(); port != "" {
			return port
		}
		if u.Scheme == "https" {
			return "443"
		}
		return "80"
	case "scheme":
		return u.Scheme
	default:
		return u.String()
	}
}

// NormalizeNetworkValues validates URL and duration inputs and applies their
// defaults so policy and execution operate on the same values.
func NormalizeNetworkValues(s *Spec, params map[string]any) error {
	for _, p := range s.Spec.Signature.Inputs {
		isURL := strings.HasPrefix(p.Type, "URL@")
		isDuration := strings.HasPrefix(p.Type, "Duration@")
		if !isURL && !isDuration {
			continue
		}
		value := params[p.Name]
		if value == nil {
			value = p.Default
		}
		if value == nil && p.Optional {
			continue
		}
		text, ok := value.(string)
		if !ok {
			return fmt.Errorf("%s must be a string", p.Name)
		}
		if isURL {
			u, err := ParseHTTPURL(text)
			if err != nil {
				return fmt.Errorf("%s: %w", p.Name, err)
			}
			params[p.Name] = u.String()
			continue
		}
		duration, err := time.ParseDuration(text)
		if err != nil || duration <= 0 {
			return fmt.Errorf("%s must be a positive duration", p.Name)
		}
		params[p.Name] = text
	}
	return nil
}
