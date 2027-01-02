// fizz-host exposes the owner UI only. Pairing authority stays inside the container.
package main

import (
	"bufio"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/sweeneyngo/fizz/internal/classifier"
	"github.com/sweeneyngo/fizz/internal/service"
)

const socket = "/tmp/fizz-owner/pair.sock"

var approval = regexp.MustCompile("^[a-f0-9]{10}( --thumbnails)?$")

func pair(args []string) {
	line := strings.Join(args, " ")
	if !approval.MatchString(line) {
		log.Fatal("use fizz-host pair CODE [--thumbnails]")
	}
	c, e := net.DialTimeout("unix", socket, 3*time.Second)
	if e != nil {
		log.Fatal("owner service unavailable")
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(10 * time.Second))
	fmt.Fprintln(c, line)
	reply, _ := io.ReadAll(io.LimitReader(c, 32))
	if string(reply) != "paired" {
		log.Fatal("pairing request expired or unknown")
	}
	fmt.Println("Paired for up to 12 hours. Select Check pairing.")
}

func control(l net.Listener, h *service.OwnerHost) {
	for {
		c, e := l.Accept()
		if e != nil {
			return
		}
		c.SetDeadline(time.Now().Add(5 * time.Second))
		line, e := bufio.NewReader(io.LimitReader(c, 64)).ReadString('\n')
		line = strings.TrimSuffix(line, "\n")
		if e == nil && approval.MatchString(line) && h.Pair(line[:10], len(line) > 10) {
			io.WriteString(c, "paired")
		}
		c.Close()
	}
}

func main() {
	if len(os.Args) > 1 && os.Args[1] == "pair" {
		pair(os.Args[2:])
		return
	}
	db := flag.String("db", "/data/owner.db", "restored owner database")
	key := flag.String("key", "/run/secrets/server.key", "runtime key")
	model := flag.String("model", "/model", "classifier directory")
	flag.Parse()
	h, e := service.OpenOwner(*db, *key, os.Getenv("FIZZ_PUBLIC_URL"))
	if e != nil {
		log.Fatal("check restored owner database, key and public HTTPS origin")
	}
	defer h.Close()
	if flag.NArg() == 1 && flag.Arg(0) == "reconnect-x" {
		if e := h.ReconnectX(os.Stdin, os.Stdout); e != nil {
			h.Close()
			log.Fatal(e)
		}
		return
	}
	if flag.NArg() != 0 {
		if flag.NArg() != 1 || flag.Arg(0) != "backfill-immich" {
			log.Fatal("unknown command")
		}
		counts, err := h.BackfillImmich()
		if err != nil {
			log.Fatal("Immich backfill stopped. Check the owner, library and key permissions.")
		}
		fmt.Printf("Stored %d, already saved %d, skipped %d, creator IDs %d, named creators %d.\n", counts.Stored, counts.Existing, counts.Skipped, counts.Authors, counts.Named)
		return
	}
	team, aud, email := os.Getenv("FIZZ_ACCESS_TEAM"), os.Getenv("FIZZ_ACCESS_AUD"), os.Getenv("FIZZ_ACCESS_EMAIL")
	access := team != "" || aud != "" || email != ""
	if access && h.RequireAccess(team, aud, email) != nil {
		log.Fatal("incomplete or invalid Access settings")
	}
	worker, e := classifier.Open(*model)
	if e != nil {
		log.Fatal("classifier unavailable")
	}
	defer worker.Close()
	h.UseClassifier(worker)
	if !access {
		if os.Mkdir("/tmp/fizz-owner", 0700) != nil {
			log.Fatal("private pairing directory unavailable")
		}
		l, e := net.Listen("unix", socket)
		if e != nil || os.Chmod(socket, 0600) != nil {
			log.Fatal("cannot create private pairing socket")
		}
		defer l.Close()
		go control(l, h)
	}
	addr := "127.0.0.1:8787"
	if os.Getenv("FIZZ_CONTAINER") == "1" {
		addr = "0.0.0.0:8787"
	}
	server := http.Server{Addr: addr, Handler: h, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 8 * time.Minute, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 16384}
	log.Fatal(server.ListenAndServe())
}
