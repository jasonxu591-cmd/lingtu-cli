package lingtuai

import (
	_ "embed"
	"encoding/json"
)

type PublicOperation struct {
	PublishOperation
	Summary   string
	Fields    []string
	Multipart bool
}

//go:embed openapi_catalog.json
var publicCatalog []byte

var PublicOperations = func() map[string]PublicOperation {
	var catalog struct{ Operations map[string]PublicOperation }
	if err := json.Unmarshal(publicCatalog, &catalog); err != nil {
		panic(err)
	}
	return catalog.Operations
}()
