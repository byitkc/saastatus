// Command saastatus-kind finds the kind of each status page URL given and prints a saastatus
// sources entry for it, ready to paste into config.yaml.
package main

import (
	"context"
	"flag"
	"fmt"
	"net/http"
	"os"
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

	failed := false
	var args, urls []string
	for _, arg := range flag.Args() {
		url, err := source.NormalizeURL(arg)
		if err != nil {
			fmt.Fprintf(os.Stderr, "saastatus-kind: %s: %v\n", arg, err)
			failed = true
			continue
		}
		args, urls = append(args, arg), append(urls, url)
	}
	kinds, errs := source.NewChecker(&http.Client{}, *timeout, 0).DetectAll(context.Background(), urls)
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
