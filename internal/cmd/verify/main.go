// Command verify runs the offline SDK checks. It never runs the login tool,
// reads a credential file or opens a connection to the game.
package main

import (
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/yueli-games/majsoul-go/catalog"
)

func runGo(args ...string) error {
	fmt.Printf("+ go %s\n", strings.Join(args, " "))
	cmd := exec.Command("go", args...)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	cmd.Env = append(os.Environ(), "GOPROXY=off", "GOWORK=off")
	return cmd.Run()
}

func withProtoc(regen bool, refs string) (err error) {
	if err = os.MkdirAll(".task", 0700); err != nil {
		return err
	}
	tmp, err := os.MkdirTemp(".task", "verify-")
	if err != nil {
		return err
	}
	defer func() {
		// All files in this unique directory were created by this run. Remove
		// only those names, and report any unexpected leftovers.
		for _, name := range []string{"majsoul.pb.go", "messages.pb.go", "reference.pb", "reference-go.proto", "reference-python.proto"} {
			path := filepath.Join(tmp, name)
			if fi, e := os.Lstat(path); e == nil && fi.Mode().IsRegular() {
				_ = os.Remove(path)
			}
		}
		if e := os.Remove(tmp); e != nil && err == nil {
			err = e
		}
	}()
	dir, err := filepath.Abs(tmp)
	if err != nil {
		return err
	}
	if regen {
		if err := protobuf(dir); err != nil {
			return err
		}
	}
	if refs != "" {
		return compareReferences(refs, dir)
	}
	return nil
}

func run() error {
	race := flag.Bool("race", false, "enable Go data race detection")
	schema := flag.String("protocol-dir", "", "check local schema.json, services.json and liqi.json")
	refs := flag.String("references-dir", "", "compare reference-go.proto and reference-python.proto locally")
	pb := flag.Bool("protobuf", false, "rebuild protobuf files in an isolated directory and compare bytes")
	flag.Parse()
	if flag.NArg() != 0 {
		return fmt.Errorf("unexpected arguments")
	}
	if _, err := os.Stat("internal/spec/modules.txt"); err != nil {
		return fmt.Errorf("run from the SDK module root")
	}
	if *schema != "" {
		if err := runGo("run", "./internal/cmd/protocol", "-schema", filepath.Join(*schema, "schema.json"), "-services", filepath.Join(*schema, "services.json"), "-web", filepath.Join(*schema, "liqi.json")); err != nil {
			return err
		}
	}
	if *pb || *refs != "" {
		if err := withProtoc(*pb, *refs); err != nil {
			return err
		}
	}
	for _, args := range [][]string{
		{"mod", "verify"},
		{"run", "./internal/cmd/bindings"},
		{"run", "./internal/cmd/apidoc"},
		{"vet", "./..."},
	} {
		if err := runGo(args...); err != nil {
			return err
		}
	}
	args := []string{"test", "-count=1", "-shuffle=on", "-timeout=120s"}
	if *race {
		args = append(args, "-race")
	}
	if err := runGo(append(args, "./...")...); err != nil {
		return err
	}
	c := catalog.Summarize(catalog.List())
	if c.Implemented != c.Read+c.Write+c.Session || c.Implemented != c.Verified+c.Pending+c.Rejected || c.Total != c.Implemented+c.Archived+c.Listed {
		return fmt.Errorf("inconsistent API counts")
	}
	fmt.Printf("Offline checks passed for %d bindings. Live evidence: verified=%d rejected=%d pending=%d\n",
		c.Implemented, c.Verified, c.Rejected, c.Pending)
	return nil
}
func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "verify:", err)
		os.Exit(1)
	}
}
