package main

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// diff is an inspection command. It may read unreviewed metadata and has no
// path to code generation, the game network or verification observations.
type sourceHashes struct {
	Schema   string `json:"schema_sha256"`
	Services string `json:"services_sha256"`
}

type revision struct {
	hashes   sourceHashes
	methods  map[string]method
	messages map[string]map[int]field
}

func inspect(dir string) revision {
	var schema schemaData
	var services servicesData
	readJSON := func(file string, out any) string {
		data, sum := fileData(filepath.Join(dir, file))
		if err := json.Unmarshal(data, out); err != nil {
			fail("%s: %v", file, err)
		}
		return sum
	}
	hashes := sourceHashes{readJSON("schema.json", &schema), readJSON("services.json", &services)}
	return revision{hashes, services.methods(), schema.messages()}
}

type change struct {
	Name   string `json:"name"`
	Before string `json:"before,omitempty"`
	After  string `json:"after,omitempty"`
}

type changes struct {
	Before   sourceHashes `json:"before"`
	After    sourceHashes `json:"after"`
	RPCs     []change     `json:"rpc_changes"`
	Added    []string     `json:"added_messages"`
	Removed  []string     `json:"removed_messages"`
	Fields   []change     `json:"field_changes"`
	Impacted []string     `json:"affected_existing_rpcs"`
}

func (m method) signature() string {
	if m.Request == "" {
		return ""
	}
	return m.Request + " -> " + m.Response
}

func (f field) signature() string {
	if f.Name == "" {
		return ""
	}
	return f.Label + " " + f.Type + " " + f.Name
}

// Follow reverse type references, including nested and repeated messages.
// A dependency that disappeared is still visible in the old revision.
func propagate(changed map[string]bool, old, next revision) {
	parents := map[string][]string{}
	for _, r := range []revision{old, next} {
		for name, fields := range r.messages {
			for _, f := range fields {
				if len(f.Type) > 0 && f.Type[0] == '.' {
					parents[f.Type] = append(parents[f.Type], name)
				}
			}
		}
	}
	queue := slices.Collect(maps.Keys(changed))
	for len(queue) > 0 {
		child := queue[0]
		queue = queue[1:]
		for _, parent := range parents[child] {
			if !changed[parent] {
				changed[parent] = true
				queue = append(queue, parent)
			}
		}
	}
}

func diff(args []string) {
	if len(args) != 2 {
		fail("usage: protocol diff <previous-directory> <candidate-directory>")
	}
	old, next := inspect(args[0]), inspect(args[1])
	out := changes{Before: old.hashes, After: next.hashes, RPCs: []change{}, Added: []string{}, Removed: []string{}, Fields: []change{}, Impacted: []string{}}
	changed := map[string]bool{}
	for name, to := range next.messages {
		from, exists := old.messages[name]
		if !exists {
			out.Added = append(out.Added, name)
			changed[name] = true
			continue
		}
		tags := maps.Clone(from)
		maps.Copy(tags, to)
		for _, n := range slices.Sorted(maps.Keys(tags)) {
			if from[n] != to[n] {
				changed[name] = true
				out.Fields = append(out.Fields, change{fmt.Sprintf("%s#%d", name, n), from[n].signature(), to[n].signature()})
			}
		}
	}
	for name := range old.messages {
		if _, ok := next.messages[name]; !ok {
			out.Removed = append(out.Removed, name)
			changed[name] = true
		}
	}
	slices.Sort(out.Added)
	slices.Sort(out.Removed)
	slices.SortFunc(out.Fields, func(a, b change) int { return strings.Compare(a.Name, b.Name) })
	propagate(changed, old, next)
	all := maps.Clone(old.methods)
	maps.Copy(all, next.methods)
	for _, name := range slices.Sorted(maps.Keys(all)) {
		a, existed := old.methods[name]
		b, present := next.methods[name]
		if a != b {
			out.RPCs = append(out.RPCs, change{name, a.signature(), b.signature()})
		}
		if existed && present && (a != b || changed[".lq."+b.Request] || changed[".lq."+b.Response]) {
			out.Impacted = append(out.Impacted, name)
		}
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	if err := enc.Encode(out); err != nil {
		fail("write comparison: %v", err)
	}
}
