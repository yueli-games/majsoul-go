// Command livecheck lists a fixed review plan. Network access requires the
// explicit -confirm-one-login flag and a user-supplied private login file.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"runtime"
	"time"

	"github.com/yueli-games/majsoul-go"
	"github.com/yueli-games/majsoul-go/catalog"
)

type outcome struct {
	Name   string `json:"name"`
	Status string `json:"status"`
	Code   uint32 `json:"code,omitempty"`
}

type report struct {
	UTC      string    `json:"utc,omitempty"`
	Web      string    `json:"web,omitempty"`
	Package  string    `json:"package"`
	Resource string    `json:"resource"`
	Checks   []outcome `json:"checks"`
}

func preview(plan []step) (report, error) {
	r := report{Package: catalog.PackageVersion, Resource: catalog.ResourceVersion}
	for _, name := range []string{catalog.RequestConnection, catalog.Login} {
		r.Checks = append(r.Checks, outcome{Name: name, Status: "planned"})
	}
	if len(plan) == 0 || len(plan) > 18 {
		return r, errors.New("invalid read count")
	}
	seen := map[string]bool{}
	for _, op := range plan {
		m, ok := catalog.Lookup(op.name)
		if !ok || m.Access != catalog.AccessRead || m.ProtectedResponse || m.Request != "ReqCommon" || !m.Implemented() || seen[op.name] {
			return r, errors.New("plan contains a non-read, duplicate or unknown method")
		}
		seen[op.name] = true
		r.Checks = append(r.Checks, outcome{Name: op.name, Status: "planned"})
	}
	return r, nil
}

func credentials(path string) (majsoul.Credentials, error) {
	invalid := errors.New("expected a private regular file containing email and login digest on separate lines")
	fi, err := os.Lstat(path)
	if err != nil || !fi.Mode().IsRegular() || fi.Size() > 512 || runtime.GOOS != "windows" && fi.Mode().Perm()&0077 != 0 {
		return majsoul.Credentials{}, invalid
	}
	f, err := os.Open(path)
	if err != nil {
		return majsoul.Credentials{}, invalid
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !os.SameFile(fi, info) {
		return majsoul.Credentials{}, invalid
	}
	b, err := io.ReadAll(io.LimitReader(f, 513))
	defer clear(b)
	if err != nil || len(b) > 512 {
		return majsoul.Credentials{}, invalid
	}
	return majsoul.ParseLoginRecord(b)
}

func note(o *outcome, err error) {
	var rpc *majsoul.RPCError
	switch {
	case err == nil:
		o.Status = "ok"
	case errors.As(err, &rpc):
		o.Status = "rejected"
		o.Code = rpc.Code
	case errors.Is(err, errNoSections):
		o.Status = "no_valid_sections"
	case errors.Is(err, errActiveGame):
		o.Status = "active_game"
	case errors.Is(err, majsoul.ErrProtocol):
		o.Status = "invalid_response"
	case errors.Is(err, majsoul.ErrVersion):
		o.Status = "version_mismatch"
	case errors.Is(err, majsoul.ErrMaintenance):
		o.Status = "maintenance"
	case errors.Is(err, majsoul.ErrGateway):
		o.Status = "gateway_unavailable"
	case errors.Is(err, context.DeadlineExceeded):
		o.Status = "timeout"
	case errors.Is(err, context.Canceled):
		o.Status = "canceled"
	default:
		o.Status = "failed"
	}
}

// Do not emit raw payloads, private error strings, account data or credentials.
func execute(ctx context.Context, r *report, cred majsoul.Credentials, plan []step) bool {
	r.UTC = time.Now().UTC().Format(time.RFC3339)
	r.Web, r.Package, r.Resource = "", "", ""
	for i := range r.Checks {
		r.Checks[i].Status = "skipped"
	}
	client, err := majsoul.Login(ctx, cred)
	if err != nil {
		var rpc *majsoul.RPCError
		if errors.As(err, &rpc) && rpc.Method == catalog.RequestConnection {
			note(&r.Checks[0], err)
		} else if errors.As(err, &rpc) && rpc.Method == catalog.Login {
			r.Checks[0].Status = "ok"
			note(&r.Checks[1], err)
		} else {
			note(&r.Checks[0], err)
			r.Checks[0].Status = "setup_" + r.Checks[0].Status
		}
		return false
	}
	defer client.Close()
	v := client.Version()
	r.Web, r.Package, r.Resource = v.Web, v.Package, v.Resource
	r.Checks[0].Status = "ok"
	r.Checks[1].Status = "ok"
	if client.PlayingAtLogin() {
		return false
	}
	tick := time.NewTicker(500 * time.Millisecond)
	defer tick.Stop()
	pass := true
	for i, op := range plan {
		select {
		case <-client.Done():
			return false
		case <-ctx.Done():
			return false
		case <-tick.C:
		}
		err := op.check(ctx, client)
		note(&r.Checks[i+2], err)
		if err != nil {
			pass = false
			var rpc *majsoul.RPCError
			if !errors.As(err, &rpc) || rpc.Code == 104 || rpc.Code == 151 {
				return false
			}
		}
	}
	return pass
}

func run() int {
	name := flag.String("plan", "standard", "reviewed read-only plan: standard or overview")
	confirm := flag.Bool("confirm-one-login", false, "allow one real login, which may sign out other devices")
	file := flag.String("login-file", "", "path to a private file with email and 64 hex digest, never a password argument")
	flag.Parse()
	if flag.NArg() != 0 || *confirm != (*file != "") {
		flag.Usage()
		return 2
	}
	var plan []step
	switch *name {
	case "standard":
		plan = standard
	case "overview":
		plan = overview
	default:
		fmt.Fprintln(os.Stderr, "unknown plan")
		return 2
	}
	r, err := preview(plan)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	pass := true
	if *confirm {
		cred, err := credentials(*file)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		signals, stop := signal.NotifyContext(context.Background(), os.Interrupt)
		defer stop()
		ctx, cancel := context.WithTimeout(signals, 3*time.Minute)
		defer cancel()
		pass = execute(ctx, &r, cred, plan)
	}
	if json.NewEncoder(os.Stdout).Encode(r) != nil || !pass {
		return 1
	}
	return 0
}

func main() { os.Exit(run()) }
