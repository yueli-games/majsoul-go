// Package spec reads the reviewed set of SDK bindings used by both generators.
package spec

import (
	_ "embed"
	"fmt"
	"go/token"
	"slices"
	"strings"
)

//go:embed modules.txt
var modules string

//go:embed listed.txt
var listed string

type Method struct {
	Module, Access, Name, Handwritten, Summary string
}

// Deferral records a reviewed RPC that does not have a callable binding.
type Deferral struct {
	Reason, Name, Summary string
}

func Listed() ([]Deferral, error) {
	var rows []Deferral
	for i, line := range strings.Split(listed, "\n") {
		key, summary, _ := strings.Cut(line, "|")
		fields := strings.Fields(key)
		if len(fields) == 0 || strings.HasPrefix(fields[0], "#") {
			continue
		}
		summary = strings.TrimSpace(summary)
		if len(fields) != 2 || summary == "" || strings.Contains(summary, "|") {
			return nil, fmt.Errorf("listed.txt:%d: invalid declaration", i+1)
		}
		rows = append(rows, Deferral{Reason: fields[0], Name: fields[1], Summary: summary})
	}
	slices.SortFunc(rows, func(a, b Deferral) int { return strings.Compare(a.Name, b.Name) })
	return rows, nil
}

// Symbol converts the exact RPC spelling to a Go identifier. Only the Go
// surface normalizes acronyms and historical spelling mistakes.
func (m Method) Symbol() string {
	switch m.Name {
	case "Lobby.heatbeat":
		return "LobbyHeartbeat"
	case "Route.heartbeat":
		return "RouteHeartbeat"
	}
	_, raw, _ := strings.Cut(m.Name, ".")
	name := strings.ToUpper(raw[:1]) + raw[1:]
	return strings.NewReplacer(
		"Vip", "VIP", "ByContestId", "ByContestID", "ByEid", "ByEID", "ById", "ByID",
		"Mmo", "MMO", "MutiChallenge", "MultiChallenge", "RichmanAcitivity", "RichmanActivity",
		"Oauth2", "OAuth2",
	).Replace(name)
}

func (m Method) Receiver() string {
	if m.Access == "write" {
		return "Actions"
	}
	return "Queries"
}

func (m Method) GoName() string {
	if m.Handwritten != "" {
		return m.Handwritten
	}
	return m.Receiver() + "." + m.Module + "." + m.Symbol()
}

// Methods returns the exact allowlist. Adding an upstream signature alone
// never makes it callable or grants it write access.
func Methods() ([]Method, error) {
	var out []Method
	seen, symbols := map[string]bool{}, map[string]bool{}
	for i, line := range strings.Split(modules, "\n") {
		declaration, description, _ := strings.Cut(line, "|")
		fields := strings.Fields(declaration)
		if len(fields) == 0 || strings.HasPrefix(fields[0], "#") {
			continue
		}
		description = strings.TrimSpace(description)
		if description == "" || strings.Contains(description, "|") {
			return nil, fmt.Errorf("modules.txt:%d: missing or invalid summary", i+1)
		}
		if len(fields) < 3 || len(fields) > 4 {
			return nil, fmt.Errorf("modules.txt:%d: wrong column count", i+1)
		}
		m := Method{Module: fields[0], Access: fields[1], Name: fields[2], Summary: description}
		if len(fields) == 4 {
			m.Handwritten = fields[3]
		}
		service, name, ok := strings.Cut(m.Name, ".")
		if !ok || !token.IsIdentifier(name) || !token.IsIdentifier(m.Module) || !token.IsExported(m.Module) || seen[m.Name] || symbols[m.Symbol()] {
			return nil, fmt.Errorf("modules.txt:%d: invalid or duplicate method %s", i+1, m.Name)
		}
		switch m.Access {
		case "session":
			if m.Handwritten == "" || m.Module != "Session" || (service != "Lobby" && service != "Route") {
				return nil, fmt.Errorf("invalid session binding %s", m.Name)
			}
		case "read", "write":
			if service != "Lobby" || m.Module == "Session" || m.Access == "write" && m.Handwritten != "" {
				return nil, fmt.Errorf("invalid lobby binding %s", m.Name)
			}
		default:
			return nil, fmt.Errorf("invalid access for %s", m.Name)
		}
		seen[m.Name] = true
		symbols[m.Symbol()] = true
		out = append(out, m)
	}
	slices.SortFunc(out, func(a, b Method) int { return strings.Compare(a.Name, b.Name) })
	return out, nil
}
