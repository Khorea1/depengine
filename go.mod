module github.com/Khorea1/depengine

go 1.27.5

require (
	github.com/arnodel/golua v0.4.1
	github.com/klauspost/compress v1.20.5
	github.com/pelletier/go-toml/v2 v2.2.4
	github.com/spf13/cobra v1.8.1
	github.com/spf13/pflag v1.0.5
	golang.org/x/sys v0.50.0
	golang.org/x/term v0.48.0
	gopkg.in/yaml.v3 v3.0.1
	pgregory.net/rapid v1.3.0
)

require github.com/inconshreveable/mousetrap v1.1.0 // indirect

// Cobra and yaml also depend on gopkg.in/check.v1 for their tests.
// These replaces point at the same upstream source the gopkg.in vanity
// import paths redirect to, so `go mod tidy`/`go build` don't depend on the
// vanity-redirect service being reachable.
replace gopkg.in/yaml.v3 => github.com/go-yaml/yaml/v3 v3.0.1

replace gopkg.in/check.v1 => github.com/go-check/check v0.0.0-20201130134442-10cb98267c6c
