// Package lq contains generated protobuf messages used by the typed Lobby
// services. Responses can contain private data. Avoid logging entire messages.
package lq

//go:generate protoc --go_out=. --go_opt=paths=source_relative messages.proto
//go:generate go -C .. run ./internal/cmd/bindings -write
//go:generate go -C .. run ./internal/cmd/apidoc -write
