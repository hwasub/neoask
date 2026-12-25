package platform

import "strings"

// DetectLocale returns the user's locale: the POSIX variables first, then the
// display language of the operating system where those are usually unset.
func DetectLocale(env Env) string {
	return detectLocale(env, systemLocale)
}

func detectLocale(env Env, system func() string) string {
	if env != nil {
		for _, key := range []string{"LC_ALL", "LC_MESSAGES", "LANG"} {
			value, _ := env.Lookup(key)
			if value = strings.TrimSpace(value); value != "" {
				return value
			}
		}
	}
	return system()
}
