package version

// Version is the neoask release version. It is set at build time via -ldflags
// for release builds; the constant default is used in tests and dev builds.
var Version = "0.5.1"
