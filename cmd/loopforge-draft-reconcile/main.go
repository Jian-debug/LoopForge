// Offline reconciliation for an interrupted DSH confirmation. See docs/deployment.md.
package main

import (
	"flag"
	"fmt"
	"io"
	"log"
	"os"

	"agentflow/internal/repo"
)

func main() {
	session := flag.String("session", "", "exact session ID")
	mi := flag.Int("message", -1, "zero-based assistant message index")
	di := flag.Int("draft", -1, "zero-based draft index")
	claim := flag.String("claim", "", "claim from inspection")
	outcome := flag.String("outcome", "", "verified not-executed or committed (receipt JSON on stdin)")
	offline := flag.Bool("offline", false, "all writers stopped and downstream execution settled")
	flag.Parse()
	if *session == "" || *mi < 0 || *di < 0 || (*outcome != "" && (!*offline || *claim == "")) {
		flag.Usage()
		os.Exit(2)
	}
	var receipt []byte
	if *outcome == "committed" {
		var err error
		receipt, err = io.ReadAll(os.Stdin)
		if err != nil {
			log.Fatal(err)
		}
	}
	s, err := repo.OpenExisting("")
	if err != nil {
		log.Fatal(err)
	}
	defer s.Close()
	status, err := s.ReconcileDraft(*session, *mi, *di, *claim, *outcome, receipt)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(status)
}
