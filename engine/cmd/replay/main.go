// Command replay evaluates Overhead against offline chronological observations.
package main

import (
	"flag"
	"fmt"
	"os"

	"overhead/internal/replay"
)

func main() {
	outage := flag.Bool("outage", false, "drop requests between minutes 30 and 40 (production network backoff)")
	study := flag.String("study", "", "focused study: sammamish-misses, opening, quiet-cap, klahanie, cerritos, overhead, budget or traffic")
	policy := flag.String("traffic-policy", "", "run only the named policy in the traffic study")
	flag.Parse()
	if *policy != "" && *study != "traffic" {
		fmt.Fprintln(os.Stderr, "-traffic-policy requires -study traffic")
		os.Exit(2)
	}
	if flag.NArg() == 0 {
		fmt.Fprintln(os.Stderr, "supply at least one regional evaluation JSONL file")
		os.Exit(2)
	}
	if err := replay.Run(flag.Args(), *study, *policy, *outage); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
