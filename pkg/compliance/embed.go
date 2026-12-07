package compliance

// This file embeds the default agent-standard/v2 profile and loads it at startup.

import _ "embed"

//go:embed profiles/agent-standard-v2.yaml
var defaultProfileYAML []byte

var defaultProfile Profile

// init parses the embedded profile into defaultProfile and panics if it is
// invalid. It runs in init rather than a var initializer so the checks rule
// table is already populated when the profile is validated against it.
func init() {
	profile, err := parseProfile(defaultProfileYAML)
	if err != nil {
		panic("agent-standard/v2: " + err.Error())
	}
	defaultProfile = profile
}
