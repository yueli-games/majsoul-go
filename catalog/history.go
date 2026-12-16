package catalog

import (
	"cmp"
	"slices"
)

// Observation records a real RPC result for one package and resource pair.
// It contains no request data, response content or account identifiers.
type Observation struct {
	Name     string `json:"name"`
	Package  string `json:"package"`
	Resource string `json:"resource"`
	Date     string `json:"date"` // UTC, YYYY-MM-DD
	Status   Status `json:"status"`
	Code     uint32 `json:"code,omitempty"`
}

// Current reports whether this observation applies to this SDK build.
func (o Observation) Current() bool {
	return o.Package == PackageVersion && o.Resource == ResourceVersion
}

// History returns this RPC's recorded results, newest first, with at most
// one recorded result per build. Only the current build sets Method.Status.
func (m Method) History() []Observation {
	var out []Observation
	for version, results := range evidence {
		if r, ok := results[m.Name]; ok {
			status := StatusVerified
			if r.rejection != 0 {
				status = StatusRejected
			}
			out = append(out, Observation{
				Name: m.Name, Package: version.pkg, Resource: version.resource,
				Date: r.date, Status: status, Code: r.rejection,
			})
		}
	}
	slices.SortFunc(out, func(a, b Observation) int {
		return cmp.Or(cmp.Compare(b.Date, a.Date), cmp.Compare(b.Package, a.Package), cmp.Compare(b.Resource, a.Resource))
	})
	return out
}
