// Command majsoul inspects the offline API catalog or probes a public route.
// It does not load credentials or sign into a game account.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"maps"
	"os"
	"os/signal"
	"slices"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/yueli-games/majsoul-go"
	"github.com/yueli-games/majsoul-go/catalog"
)

const usage = "usage: majsoul api [flags] [search] | majsoul probe"

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()
	if err := run(ctx, os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, out io.Writer) error {
	if len(args) == 0 {
		return fmt.Errorf("%s", usage)
	}
	switch args[0] {
	case "api":
		return list(args[1:], out)
	case "probe":
		if len(args) != 1 {
			return fmt.Errorf("%s", usage)
		}
		ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		defer cancel()
		v, err := majsoul.Probe(ctx)
		if err != nil {
			return err
		}
		_, err = fmt.Fprintf(out, "Route.requestConnection OK  web=%s  package=%s  resource=%s\n", v.Web, v.Package, v.Resource)
		return err
	case "-h", "--help", "help":
		_, err := fmt.Fprintln(out, usage)
		return err
	default:
		return fmt.Errorf("%s", usage)
	}
}

func list(args []string, out io.Writer) error {
	flags := flag.NewFlagSet("api", flag.ContinueOnError)
	flags.SetOutput(out)
	status := flags.String("status", "", "listed, pending, verified, rejected or archived")
	reason := flags.String("reason", "", "only listed RPCs with this reason (see -reasons)")
	service := flags.String("service", "", "Lobby, Route or FastTest")
	module := flags.String("module", "", "domain name, e.g. Activity or Records")
	access := flags.String("access", "", "read, write or session")
	implemented := flags.Bool("implemented", false, "only RPCs with Go bindings")
	asJSON := flags.Bool("json", false, "output JSON")
	summary := flags.Bool("summary", false, "count matching RPCs by status and access")
	modules := flags.Bool("modules", false, "summarize implemented RPCs by module")
	reasons := flags.Bool("reasons", false, "summarize listed RPCs by reason")
	history := flags.Bool("history", false, "show recorded live results by build")
	if err := flags.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return nil
		}
		return err
	}
	var formats int
	for _, enabled := range []bool{*modules, *summary, *reasons, *history} {
		if enabled {
			formats++
		}
	}
	if flags.NArg() > 1 || formats > 1 {
		return fmt.Errorf("%s", usage)
	}
	if *history && (*reason != "" || *status != "" && *status != "verified" && *status != "rejected") {
		return fmt.Errorf("history accepts verified or rejected results only")
	}
	if *reason != "" && catalog.Reason(*reason).Description() == "" {
		return fmt.Errorf("unknown reason, see api -reasons")
	}
	switch catalog.Status(*status) {
	case "", catalog.StatusListed, catalog.StatusPending, catalog.StatusVerified, catalog.StatusRejected, catalog.StatusArchived:
	default:
		return fmt.Errorf("invalid status")
	}
	switch *service {
	case "", "Route", "Lobby", "FastTest":
	default:
		return fmt.Errorf("invalid service")
	}
	switch catalog.Access(*access) {
	case "", catalog.AccessRead, catalog.AccessWrite, catalog.AccessSession:
	default:
		return fmt.Errorf("invalid access")
	}
	var knownModule bool
	query := strings.ToLower(flags.Arg(0))
	rows := []catalog.Method{}
	for _, m := range catalog.List() {
		if *module != "" && !strings.EqualFold(m.Module, *module) {
			continue
		}
		knownModule = true
		if *reason != "" && m.Reason != catalog.Reason(*reason) {
			continue
		}
		if *access != "" && m.Access != catalog.Access(*access) {
			continue
		}
		if !*history && *status != "" && m.Status != catalog.Status(*status) || *implemented && !m.Implemented() {
			continue
		}
		if *service != "" && !strings.HasPrefix(m.Name, *service+".") {
			continue
		}
		if !strings.Contains(strings.ToLower(m.Name+" "+m.GoName+" "+m.Request+" "+m.Response+" "+m.Summary+" "+m.Reason.Description()), query) {
			continue
		}
		rows = append(rows, m)
	}
	if !knownModule {
		return fmt.Errorf("unknown module")
	}
	if *history {
		return showHistory(out, rows, catalog.Status(*status), *asJSON)
	}
	if *reasons {
		return summarizeReasons(out, rows, *asJSON)
	}
	if *modules {
		return summarizeModules(out, rows, *asJSON)
	}
	if *summary {
		c := catalog.Summarize(rows)
		if *asJSON {
			return json.NewEncoder(out).Encode(c)
		}
		_, err := fmt.Fprintf(out, "total=%d  implemented=%d  read=%d  write=%d  session=%d\nverified=%d  pending=%d  rejected=%d  listed=%d  archived=%d\n",
			c.Total, c.Implemented, c.Read, c.Write, c.Session, c.Verified, c.Pending, c.Rejected, c.Listed, c.Archived)
		return err
	}
	if *asJSON {
		return json.NewEncoder(out).Encode(rows)
	}
	tw := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "RPC\tMODULE\tACCESS\tSTATUS\tGO\tCHECKED UTC\tCODE\tSCHEMA\tREQUEST\tRESPONSE\t用途\t未实现原因")
	for _, m := range rows {
		date, code := m.VerifiedOn, ""
		if m.Status == catalog.StatusRejected {
			date, code = m.RejectedOn, fmt.Sprint(m.RejectionCode)
		}
		summary := m.Summary
		if m.ProtectedResponse {
			summary += "（受保护回执）"
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\t%t\t%s\t%s\t%s\t%s\n", m.Name, m.Module, m.Access, m.Status, m.GoName, date, code, m.HasSchema, m.Request, m.Response, summary, m.Reason.Description())
	}
	return tw.Flush()
}

func showHistory(out io.Writer, rows []catalog.Method, status catalog.Status, asJSON bool) error {
	results := []catalog.Observation{}
	for _, m := range rows {
		for _, obs := range m.History() {
			if status == "" || obs.Status == status {
				results = append(results, obs)
			}
		}
	}
	if asJSON {
		return json.NewEncoder(out).Encode(results)
	}
	tw := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "RPC\tPACKAGE\tRESOURCE\tCHECKED UTC\tSTATUS\tCODE\tCURRENT")
	for _, obs := range results {
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%d\t%t\n", obs.Name, obs.Package, obs.Resource, obs.Date, obs.Status, obs.Code, obs.Current())
	}
	return tw.Flush()
}

func summarizeReasons(out io.Writer, rows []catalog.Method, asJSON bool) error {
	type group struct {
		Count       int    `json:"count"`
		Description string `json:"description"`
	}
	counts := map[catalog.Reason]group{}
	for _, m := range rows {
		if m.Status == catalog.StatusListed {
			counts[m.Reason] = group{Count: counts[m.Reason].Count + 1, Description: m.Reason.Description()}
		}
	}
	if asJSON {
		return json.NewEncoder(out).Encode(counts)
	}
	tw := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "REASON\tCOUNT\t未实现原因")
	for _, reason := range slices.Sorted(maps.Keys(counts)) {
		fmt.Fprintf(tw, "%s\t%d\t%s\n", reason, counts[reason].Count, counts[reason].Description)
	}
	return tw.Flush()
}

func summarizeModules(out io.Writer, rows []catalog.Method, asJSON bool) error {
	byModule := map[string][]catalog.Method{}
	for _, m := range rows {
		if m.Implemented() {
			byModule[m.Module] = append(byModule[m.Module], m)
		}
	}
	counts := map[string]catalog.Counts{}
	for name, group := range byModule {
		counts[name] = catalog.Summarize(group)
	}
	if asJSON {
		return json.NewEncoder(out).Encode(counts)
	}
	tw := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "MODULE\tMETHODS\tREAD\tWRITE\tSESSION\tVERIFIED\tPENDING\tREJECTED")
	for _, name := range slices.Sorted(maps.Keys(counts)) {
		c := counts[name]
		fmt.Fprintf(tw, "%s\t%d\t%d\t%d\t%d\t%d\t%d\t%d\n", name, c.Implemented, c.Read, c.Write, c.Session, c.Verified, c.Pending, c.Rejected)
	}
	return tw.Flush()
}
