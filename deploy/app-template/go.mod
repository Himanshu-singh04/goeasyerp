module example.com/myapp

go 1.26.0

// The base the app builds on. The build points it at the base being built (go.work, written by
// the merge), so the version here is never downloaded.
require github.com/hansjlachmann/goeasyerp v0.0.0
