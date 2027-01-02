module github.com/sineferro/updraft

go 1.27

toolchain go1.27.5

require (
	github.com/danielgtaylor/huma/v2 v2.41.0
	github.com/sineferro/libhootl v0.5.0
	github.com/sineferro/roost v0.12.0
	github.com/spf13/cobra v1.10.2
	github.com/spf13/pflag v1.1.0
	go.yaml.in/yaml/v3 v3.0.6
)

require (
	github.com/getsentry/sentry-go v0.50.1 // indirect
	github.com/graph-gophers/graphql-go v1.11.3 // indirect
	github.com/inconshreveable/mousetrap v1.1.0 // indirect
	github.com/yuin/goldmark v1.8.8 // indirect
	golang.org/x/crypto v0.62.0 // indirect
	golang.org/x/net v0.65.0 // indirect
	golang.org/x/sys v0.51.0 // indirect
	golang.org/x/text v0.45.0 // indirect
)

tool (
	github.com/sineferro/libhootl/cmd/release
	github.com/sineferro/libhootl/cmd/timings
)
