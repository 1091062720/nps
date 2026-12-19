package version

// VERSION can be overridden at build time with:
//   -ldflags "-X ehang.io/nps/lib/version.VERSION=0.26.41.1"
var VERSION = "0.26.41.8"

// Compulsory minimum version, Minimum downward compatibility to this version
func GetVersion() string {
	return "0.26.0"
}
