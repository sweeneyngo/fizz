package main

import (
	"context"
	"flag"
	"fmt"
	"github.com/sweeneyngo/fizz/internal/classifier"
	"github.com/sweeneyngo/fizz/internal/localimmich"
	"github.com/sweeneyngo/fizz/internal/service"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"time"
)

func main() {
	path := flag.String("db", "fizz.db", "private database path")
	listen := flag.String("listen", "127.0.0.1:8787", "listen address")
	invite := flag.String("invite", "", "issue or rotate admin or member invite and revoke session")
	file := flag.String("out", "", "new private invite file")
	faults := flag.Bool("simulate", false, "enable fixture fault commands")
	dir := flag.String("local-immich", "", "encrypted local Immich config directory")
	key := flag.String("key", "", "server key file")
	modelDir := flag.String("model", "", "local classifier directory for review-only mode")
	flag.Parse()
	if *path == "" || *path == ":memory:" {
		log.Fatal("use a persistent database")
	}
	f, e := os.OpenFile(*path, os.O_RDWR|os.O_CREATE, 0600)
	if e != nil {
		log.Fatal("cannot open database")
	}
	info, e := f.Stat()
	f.Close()
	if e != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 {
		log.Fatal("database must be private")
	}
	s, e := service.Open(*path, *faults)
	if e != nil {
		log.Fatal("cannot initialize database")
	}
	defer s.Close()
	var cfg *localimmich.Config
	if *dir != "" || *key != "" {
		_, cfg, e = localimmich.Open(*dir, *key, false)
		if e != nil {
			log.Fatal("cannot load local Immich config")
		}
	}
	if e = s.Bind(cfg); e != nil {
		log.Fatal("check database destination and local configuration")
	}
	if *invite != "" {
		w, e := os.OpenFile(*file, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if e != nil {
			log.Fatal("provide a new --out file")
		}
		err := s.Invite(*invite, w)
		if w.Close() != nil || err != nil {
			log.Fatal("invite failed")
		}
		return
	}
	host, _, e := net.SplitHostPort(*listen)
	if e != nil || !net.ParseIP(host).IsLoopback() && os.Getenv("FIZZ_CONTAINER") != "1" {
		log.Fatal("use loopback or private container network")
	}
	if cfg != nil {
		if !net.ParseIP(host).IsLoopback() {
			log.Fatal("local Immich requires loopback")
		}
		if *listen == "127.0.0.1:18787" {
			secret, e := os.ReadFile(*key)
			if e != nil || s.EnableX(secret) != nil || s.EnablePersonal(secret) != nil {
				log.Fatal("cannot initialize encrypted connections")
			}
		}
		*modelDir = filepath.Join(*dir, "model")
		fmt.Println("Fizz local Immich test destination, separate read-only X queue")
	} else {
		fmt.Println("Fixture destination. Manual imports are review only.")
	}
	if *modelDir != "" {
		model, err := classifier.Open(*modelDir)
		if err != nil {
			log.Print("Model unavailable. Unconfirmed items require manual review.")
		}
		defer model.Close()
		s.UseClassifier(model)
		fmt.Println(model.Version())
	}
	go func() {
		ticker := time.NewTicker(time.Minute)
		defer ticker.Stop()
		for now := range ticker.C {
			for i := 0; i < 3; i++ {
				if notice, err := s.DailyTick(now); err != nil {
					log.Print("daily X check failed")
				} else if notice != "" && runtime.GOOS == "darwin" {
					ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
					if exec.CommandContext(ctx, "/usr/bin/osascript", "-e", "on run argv", "-e", `display notification (item 1 of argv) with title "Fizz"`, "-e", "end run", notice).Run() != nil {
						log.Print("check x schedule for attention items")
					}
					cancel()
				}
			}
			if s.Tick(now) != nil {
				log.Print("scheduled check failed")
			}
		}
	}()
	server := http.Server{Addr: *listen, Handler: s, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 2 * time.Minute, WriteTimeout: 8 * time.Minute, IdleTimeout: 30 * time.Second}
	log.Fatal(server.ListenAndServe())
}
