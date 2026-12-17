// Package goeasyerp holds the files every copy of GoEasyERP ships with, built into the program
// so the app shows exactly what the repository holds (About: the licence) and the app audit
// knows the Go modules the base is built from.
package goeasyerp

import _ "embed"

// License is the text of the LICENSE file
//
//go:embed LICENSE
var License string

// GoMod and GoSum are the base's go.mod and go.sum: the Go modules it is built from
//
//go:embed go.mod
var GoMod string

//go:embed go.sum
var GoSum string
