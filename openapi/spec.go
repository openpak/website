// Package openapi embeds the published contracts in the website.
package openapi

import _ "embed"

//go:embed openapi.yaml
var V1 []byte

//go:embed registry.yaml
var V2 []byte

//go:embed sites.yaml
var Sites []byte
