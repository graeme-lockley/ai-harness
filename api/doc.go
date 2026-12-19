// Package api holds the wire types and HTTP client generated from docs/api/openapi.yaml.
// Do not edit api.gen.go; change the spec and run `go generate ./api`.
package api

//go:generate go tool oapi-codegen -config oapi-codegen.yaml ../docs/api/openapi.yaml
