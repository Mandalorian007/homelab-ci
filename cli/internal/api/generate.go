package api

// The control plane publishes its contract as openapi/openapi.json (OpenAPI
// 3.1, generated from the Hono zod-openapi routes). `go generate ./...` from
// cli/ regenerates ./gen/client.gen.go from it with oapi-codegen; the output
// is committed. oapi-codegen v2.8 reads 3.1 directly (nullable type arrays
// become pointers), so no downconversion step is needed. contract_test.go
// fails if an operation hl uses disappears or moves.

//go:generate go tool oapi-codegen -config ../../oapi-codegen.yaml ../../../openapi/openapi.json
