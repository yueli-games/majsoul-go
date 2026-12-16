package main

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"

	"github.com/yueli-games/majsoul-go/catalog"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/descriptorpb"
)

// Compare the exact generated files without changing the checkout.
func protobuf(tmp string) error {
	for _, p := range []struct{ dir, base string }{{"lq", "messages"}, {"internal/wire", "majsoul"}} {
		cmd := exec.Command("protoc", "--go_out="+tmp, "--go_opt=paths=source_relative", p.base+".proto")
		cmd.Dir = p.dir
		if out, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("generate %s: %w %s", p.base, err, out)
		}
		name := p.base + ".pb.go"
		actual, err := os.ReadFile(filepath.Join(tmp, name))
		if err != nil {
			return err
		}
		want, err := os.ReadFile(filepath.Join(p.dir, name))
		if err != nil {
			return err
		}
		if !bytes.Equal(actual, want) {
			return fmt.Errorf("generated %s differs, check the pinned protoc and protoc-gen-go versions", name)
		}
		fmt.Printf("protobuf %s/%s OK\n", p.dir, name)
	}
	return nil
}

// References are independent historical snapshots. Missing entries signal a
// coverage difference; known signature changes are reported, never called.
var references = []struct {
	name, digest string
	changes      []string
}{
	{"reference-go.proto", "1184c4b69f6717c433566ae6d350c5dd943968ce59c5c1f0319b1fbd7a87c7a6", []string{
		"Lobby.fetchRollingNotice: .lq.ReqCommon/.lq.ReqRollingNotice -> ReqFetchRollingNotice/ResFetchRollingNotice",
		"Lobby.payMonthTicket: .lq.ReqPayMonthTicket/.lq.ResPayMonthTicket -> ReqCommon/ResPayMonthTicket",
		"Lobby.stopCustomizedContest: .lq.ReqCommon/.lq.ResCommon -> ReqStopCustomizedContest/ResCommon",
	}},
	{"reference-python.proto", "20c53246d54b1ded72b280792cf8048636a5cb2e621912300593c50a6f36a924", []string{
		"Lobby.selectChestChooseUpActivity: .lq.ReqSelectChestChooseUp/.lq.ReqCommon -> ReqSelectChestChooseUp/ResCommon",
	}},
}

func compareReferences(src, tmp string) error {
	for _, ref := range references {
		raw, err := os.ReadFile(filepath.Join(src, ref.name))
		if err != nil {
			return err
		}
		if fmt.Sprintf("%x", sha256.Sum256(raw)) != ref.digest {
			return fmt.Errorf("unexpected SHA-256 for %s", ref.name)
		}
		// Only compile the exact bytes that passed the digest check.
		if err = os.WriteFile(filepath.Join(tmp, ref.name), raw, 0600); err != nil {
			return err
		}
		cmd := exec.Command("protoc", "-I.", "--descriptor_set_out=reference.pb", ref.name)
		cmd.Dir = tmp
		if out, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("read %s: %w %s", ref.name, err, out)
		}
		b, err := os.ReadFile(filepath.Join(tmp, "reference.pb"))
		if err != nil {
			return err
		}
		var files descriptorpb.FileDescriptorSet
		if err = proto.Unmarshal(b, &files); err != nil {
			return err
		}
		available := map[string]*descriptorpb.MethodDescriptorProto{}
		for _, file := range files.File {
			for _, service := range file.Service {
				for _, m := range service.Method {
					available[service.GetName()+"."+m.GetName()] = m
				}
			}
		}
		var match, missing int
		var changes []string
		for _, m := range catalog.List() {
			if !m.Implemented() {
				continue
			}
			old, ok := available[m.Name]
			switch {
			case !ok:
				missing++
			case old.GetInputType() != ".lq."+m.Request || old.GetOutputType() != ".lq."+m.Response:
				changes = append(changes, fmt.Sprintf("%s: %s/%s -> %s/%s", m.Name,
					old.GetInputType(), old.GetOutputType(), m.Request, m.Response))
			default:
				match++
			}
		}
		fmt.Printf("%s matching=%d missing=%d changed=%v\n", ref.name, match, missing, changes)
		if !slices.Equal(changes, ref.changes) {
			return fmt.Errorf("review changes against %s", ref.name)
		}
	}
	return nil
}
