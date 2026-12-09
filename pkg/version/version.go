package version

// Version is the semantic version of MoFRP (e.g. "v0.1.0").
// Can be overridden at build time via:
//   -ldflags "-X mofrp/pkg/version.Version=v0.1.0"
var Version = "v0.1.0"
