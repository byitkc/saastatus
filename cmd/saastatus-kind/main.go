// Command saastatus-kind finds the kind of each status page URL given and prints a saastatus
// sources entry for it, ready to paste into config.yaml.
package main

import (
	"context"
	"flag"
	"fmt"
	"net/http"
	"os"
	"sync"
	"time"

	"github.com/byitkc/saastatus/internal/source"
)

func main() {
	timeout := flag.Duration("timeout", 15*time.Second, "how long each probe of a page may take")
	flag.Usage = func() {
		out := flag.CommandLine.Output()
		fmt.Fprintln(out, "usage: saastatus-kind [--timeout 15s] URL...")
		fmt.Fprintln(out, "\nPrints a saastatus sources entry (kind and url) for each status page URL.")
		fmt.Fprintln(out)
		flag.PrintDefaults()
	}
	flag.Parse()
	if flag.NArg() == 0 {
		flag.Usage()
		os.Exit(2)
	}

	args := flag.Args()
	urls := make([]string, len(args))
	kinds := make([]string, len(args))
	errs := make([]error, len(args))
	checker := source.NewChecker(&http.Client{}, *timeout)
	var wg sync.WaitGroup
	for i, arg := range args {
		wg.Go(func() {
			if urls[i], errs[i] = source.NormalizeURL(arg); errs[i] == nil {
				kinds[i], errs[i] = checker.Detect(context.Background(), urls[i])
			}
		})
	}
	wg.Wait()

	failed := false
	for i, err := range errs {
		if err != nil {
			fmt.Fprintf(os.Stderr, "saastatus-kind: %s: %v\n", args[i], err)
			failed = true
			continue
		}
		fmt.Printf("- kind: %s\n  url: %s\n", kinds[i], urls[i])
	}
	if failed {
		os.Exit(1)
	}
}
