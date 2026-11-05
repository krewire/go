package cloud

import "github.com/krewire/krewire/pkg/version"

// Version is the semantic version of the Krewire Cloud PaaS platform.
var Version = version.MustParseVersion("0.1.0")

// EcosystemRequires declares the minimum version of each ecosystem module this one
// was built against.
var EcosystemRequires = map[string]version.Version{
	"krewire": version.MustParseVersion("0.1.0"),
	"auth":    version.MustParseVersion("0.1.0"),
}

// VersionString returns the formatted version identifier.
func VersionString() string {
	return Version.String()
}
