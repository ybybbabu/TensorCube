// Package branding defines the product identity shared by Go, Web and Desktop.
package branding

import (
	_ "embed"
	"encoding/json"
	"strings"
)

type identity struct {
	ID            string
	Name          string
	LocalizedName string
}

//go:embed product.json
var source []byte

var product = loadIdentity()

func loadIdentity() identity {
	var value identity
	if err := json.Unmarshal(source, &value); err != nil {
		panic(err)
	}
	if value.ID == "" || value.Name == "" || value.LocalizedName == "" {
		panic("product identity is incomplete")
	}
	return value
}

func ID() string               { return product.ID }
func Name() string             { return product.Name }
func HomeDirectory() string    { return "." + product.ID }
func Env(suffix string) string { return strings.ToUpper(product.ID) + "_" + suffix }
