// Command subledger-sub-contractor-work-order is a ledger of what petty and
// sub-contractors on a building site are owed.
//
// Steel, shuttering, plastering and plumbing on a small site are given out on
// rates agreed out loud, cash is advanced against work nobody has measured
// yet, five per cent is held back from every bill, and six months later
// nobody can say what is owed to whom. The people at the thin end of that are
// the ones least able to absorb an error.
//
// This tool makes the work order the written record: the rate and the unit
// fixed when the order is issued, snapshotted onto every measurement taken
// under it, so a rate changed in July cannot rewrite what was earned in May.
// Advances are kept in their own account and never counted as payment for
// work. Retention is modelled as three separate things — withheld, released
// on a stated event, and forfeited — because conflating them is how retention
// accounts go wrong. Every balance is derived by replaying the entries; there
// is no stored total anywhere in the data file.
//
// It is one binary with no dependencies outside the Go standard library. It
// serves a small web interface on the loopback address and stores everything
// in a plain JSON file on the same machine. It makes no outbound network
// connection of any kind: no telemetry, no update check, no portal.
package main

import (
	"embed"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"time"
)

//go:embed web
var webFiles embed.FS

func main() {
	addr := flag.String("addr", "127.0.0.1:8080", "address to listen on; loopback only unless you deliberately change it")
	data := flag.String("data", "./subledger-sub-contractor-work-order-data.json", "path to the local data file")
	flag.Parse()

	if err := run(*addr, *data); err != nil {
		log.Fatalf("subledger: %v", err)
	}
}

func run(addr, data string) error {
	store, err := OpenStore(data)
	if err != nil {
		return err
	}

	ui, err := fs.Sub(webFiles, "web")
	if err != nil {
		return fmt.Errorf("could not open the embedded interface: %w", err)
	}

	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("could not listen on %s: %w", addr, err)
	}

	server := &http.Server{
		Handler:           NewServer(store, ui),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}

	out := log.New(os.Stdout, "", 0)
	out.Printf("SubLedger — sub-contractor work orders, advances, retention and settlement")
	out.Printf("  open      http://%s", listener.Addr().String())
	out.Printf("  data file %s", store.Path())
	out.Printf("  offline   nothing is sent anywhere; stop with Ctrl-C")

	if err := server.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
