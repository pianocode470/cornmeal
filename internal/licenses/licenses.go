// Package licenses embeds the third-party notices generated from
// DEPENDENCIES.md by tools/licensecheck. Do not edit notices.json by hand:
// run `go run ./tools/licensecheck -write` instead.
package licenses

import _ "embed"

//go:embed notices.json
var notices []byte

// JSON returns the generated notices document.
func JSON() []byte { return notices }
