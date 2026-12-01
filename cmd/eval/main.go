// Command eval scores the classifier against the fixture corpus in
// eval/corpus and prints the accuracy. It exits non-zero below 90% —
// the stage-2 quality bar.
package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/TanSayHuan1999/buildscope/eval"
	"github.com/TanSayHuan1999/buildscope/internal/classify"
)

func main() {
	dir := flag.String("corpus", "", "corpus directory (default: auto-detect)")
	flag.Parse()
	corpusDir := *dir
	if corpusDir == "" {
		corpusDir = eval.DefaultCorpusDir()
	}
	cases, err := eval.LoadCorpus(corpusDir)
	if err != nil {
		fmt.Fprintln(os.Stderr, "loading corpus:", err)
		os.Exit(2)
	}
	passed := 0
	for _, c := range cases {
		got := classify.Classify(c.Job, c.Steps, c.Log)
		gotCat := "none"
		rule := ""
		if got != nil {
			gotCat = got.Category
			rule = got.RuleID
		}
		ok := gotCat == c.Expected
		if ok {
			passed++
		}
		mark := "PASS"
		if !ok {
			mark = "MISS"
		}
		fmt.Printf("%s  %-22s want=%-20s got=%-20s rule=%s\n", mark, c.Name, c.Expected, gotCat, rule)
	}
	score := float64(passed) / float64(len(cases))
	fmt.Printf("\nscore: %d/%d = %.1f%% (bar: 90%%)\n", passed, len(cases), score*100)
	if score < 0.90 {
		os.Exit(1)
	}
}
