package main

import (
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/caicancai/kubernetes-sql-engine/internal/client"
	"github.com/caicancai/kubernetes-sql-engine/internal/k8s"
	"github.com/caicancai/kubernetes-sql-engine/internal/output"
	"github.com/caicancai/kubernetes-sql-engine/internal/server"
)

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}

	switch os.Args[1] {
	case "server":
		runServer(os.Args[2:])
	case "query":
		runQuery(os.Args[2:])
	case "-h", "--help", "help":
		usage()
	default:
		fmt.Fprintf(os.Stderr, "unknown command: %s\n\n", os.Args[1])
		usage()
		os.Exit(2)
	}
}

func usage() {
	fmt.Fprint(os.Stderr, `kubesql — query Kubernetes pods with SQL

Usage:
  kubesql server [--addr :8080]
      Start the query server backed by the current kubeconfig.

  kubesql query "SELECT * FROM <namespace>" [--server http://localhost:8080]
      Send a query to a running server and print the result.

`)
}

func runServer(args []string) {
	fs := flag.NewFlagSet("server", flag.ExitOnError)
	addr := fs.String("addr", ":8080", "listen address")
	_ = fs.Parse(args)

	cs, err := k8s.NewClient()
	if err != nil {
		fmt.Fprintf(os.Stderr, "k8s client: %v\n", err)
		os.Exit(1)
	}

	if err := server.ListenAndServe(*addr, k8s.NewExecutor(cs)); err != nil {
		fmt.Fprintf(os.Stderr, "server: %v\n", err)
		os.Exit(1)
	}
}

// reorderFlags moves flag-style tokens (--name / --name=v / --name v) ahead of
// positional arguments so Go's stdlib flag package can parse them regardless of
// where the user placed them on the command line.
func reorderFlags(args []string) []string {
	var flags, positional []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if !strings.HasPrefix(a, "-") || a == "-" || a == "--" {
			positional = append(positional, a)
			continue
		}
		flags = append(flags, a)
		if !strings.Contains(a, "=") && i+1 < len(args) && !strings.HasPrefix(args[i+1], "-") {
			flags = append(flags, args[i+1])
			i++
		}
	}
	return append(flags, positional...)
}

func runQuery(args []string) {
	fs := flag.NewFlagSet("query", flag.ExitOnError)
	srv := fs.String("server", "http://localhost:8080", "kubesql server URL")
	_ = fs.Parse(reorderFlags(args))

	if fs.NArg() != 1 {
		fmt.Fprintln(os.Stderr, `usage: kubesql query [--server URL] "SELECT * FROM <namespace>"`)
		os.Exit(2)
	}

	resp, err := client.New(*srv).Query(fs.Arg(0))
	if err != nil {
		fmt.Fprintf(os.Stderr, "%v\n", err)
		os.Exit(1)
	}

	if err := output.WriteTable(os.Stdout, &k8s.ResultSet{Columns: resp.Columns, Rows: resp.Rows}); err != nil {
		fmt.Fprintf(os.Stderr, "write: %v\n", err)
		os.Exit(1)
	}
}
