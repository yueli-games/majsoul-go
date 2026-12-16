// Package catalog describes the RPCs known to this version of majsoul-go.
// It works offline. Only methods with a Go binding can be called by the SDK.
// Status describes the available evidence for this client version, not the
// server's availability or the caller's permissions.
package catalog

import (
	"slices"
	"strings"
)

// Status is the lifecycle label of an RPC in this SDK.
type Status string

const (
	// StatusListed denotes a protocol signature without a Go binding.
	StatusListed Status = "listed"
	// StatusPending denotes a binding awaiting a live verification.
	StatusPending Status = "pending"
	// StatusVerified denotes a successful live call against the pinned version.
	StatusVerified Status = "verified"
	// StatusRejected denotes a live RPC that returned a server error. It
	// does not establish whether the method works for other accounts.
	StatusRejected Status = "rejected"
	// StatusArchived denotes a historical signature absent from the target
	// snapshot. This does not imply the remote service was shut down.
	StatusArchived Status = "archived"
)

// Method is an immutable-by-copy description of one RPC.
type Method struct {
	Name              string `json:"name"`              // Service.method, without the .lq. wire prefix
	Module            string `json:"module,omitempty"`  // e.g. Records
	Summary           string `json:"summary,omitempty"` // Chinese description of the RPC
	Access            Access `json:"access,omitempty"`
	Request           string `json:"request"`
	Response          string `json:"response"`
	HasSchema         bool   `json:"has_schema"` // both message types exist in the target snapshot
	Status            Status `json:"status"`
	Reason            Reason `json:"reason,omitempty"`             // why this RPC is still listed
	GoName            string `json:"go_name,omitempty"`            // e.g. Client.DailyTasks
	ProtectedResponse bool   `json:"protected_response,omitempty"` // caller must explicitly reveal the response
	VerifiedOn        string `json:"verified_on,omitempty"`        // YYYY-MM-DD, UTC
	RejectedOn        string `json:"rejected_on,omitempty"`        // YYYY-MM-DD, UTC
	RejectionCode     uint32 `json:"rejection_code,omitempty"`     // raw server code
}

// Implemented reports whether the SDK exposes this operation.
func (m Method) Implemented() bool { return m.GoName != "" }

type signature struct {
	name, request, response string
	archived, hasSchema     bool
}

func (s signature) describe() Method {
	m := Method{Name: s.name, Request: s.request, Response: s.response, Status: StatusListed, HasSchema: s.hasSchema}
	if s.archived {
		m.Status = StatusArchived
	} else if b, ok := bindings[s.name]; ok {
		m.GoName, m.Module, m.Access, m.Summary = b.name, b.module, b.access, b.summary
		m.ProtectedResponse = b.protected
		m.Status = StatusPending
		if o, ok := evidence[build{PackageVersion, ResourceVersion}][s.name]; ok {
			if o.rejection != 0 {
				m.Status, m.RejectedOn, m.RejectionCode = StatusRejected, o.date, o.rejection
			} else {
				m.Status, m.VerifiedOn = StatusVerified, o.date
			}
		}
	} else {
		d := listed[s.name]
		m.Reason, m.Summary = d.reason, d.summary
	}
	return m
}

// Lookup returns the RPC with the given exact name, e.g. [FetchDailyTask].
func Lookup(name string) (Method, bool) {
	i, ok := slices.BinarySearchFunc(signatures[:], name, func(s signature, key string) int {
		return strings.Compare(s.name, key)
	})
	if !ok {
		return Method{}, false
	}
	return signatures[i].describe(), true
}

// List returns RPCs in name order matching any of the given statuses.
// With no arguments it returns the entire catalog. Callers may edit the copy.
func List(statuses ...Status) []Method {
	var out []Method
	for _, s := range signatures {
		m := s.describe()
		if len(statuses) == 0 || slices.Contains(statuses, m.Status) {
			out = append(out, m)
		}
	}
	return out
}
