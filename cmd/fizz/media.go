package main

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/sweeneyngo/fizz/internal/contracts"
	. "github.com/sweeneyngo/fizz/internal/domain"
	"golang.org/x/term"
)

func batch(paths []string) error {
	json := false
	if len(paths) > 0 && paths[len(paths)-1] == "--json" {
		json = true
		paths = paths[:len(paths)-1]
	}
	if len(paths) == 0 {
		return errors.New("import FILE... [--json]")
	}
	failed := 0
	for n, path := range paths {
		if !json {
			fmt.Fprintf(os.Stderr, "[%d/%d] %q\n", n+1, len(paths), path)
		}
		if e := sendFile(path, json); e != nil {
			fmt.Fprintf(os.Stderr, "File %d: %v\n", n+1, e)
			failed++
		}
	}
	if failed > 0 {
		return fmt.Errorf("%d of %d imports failed", failed, len(paths))
	}
	return nil
}
func sendFile(path string, j bool) error {
	if path == "-" {
		data, e := io.ReadAll(io.LimitReader(os.Stdin, MaxImport+1))
		if e != nil || len(data) == 0 || len(data) > MaxImport {
			return errors.New("expected 1 byte to 16 MiB on stdin")
		}
		return request(Command{Op: "import"}, j, data, nil)
	}
	info, e := os.Lstat(path)
	if e != nil || !info.Mode().IsRegular() || info.Size() < 1 || info.Size() > MaxImport {
		return errors.New("choose a regular file up to 16 MiB")
	}
	f, e := os.Open(path)
	if e != nil {
		return errors.New("cannot open file")
	}
	defer f.Close()
	data, e := io.ReadAll(io.LimitReader(f, MaxImport+1))
	if e != nil || len(data) != int(info.Size()) {
		return errors.New("file changed or unreadable")
	}
	return request(Command{Op: "import"}, j, data, nil)
}
func report(items []*Item) {
	done, queued, failed := 0, 0, 0
	for _, i := range items {
		if i.Import == nil {
			continue
		}
		if i.State == Complete {
			done++
		}
		if i.State == Failed {
			failed++
		}
		fmt.Printf("%s  %-10s attempts=%d", i.ID, i.State, i.Attempts)
		if i.Import.Queued {
			queued++
			fmt.Printf("  queued %s", i.Import.Next.Local().Format(time.DateTime))
		}
		if i.Error != "" {
			fmt.Print("  ", i.Error)
		}
		fmt.Println()
	}
	fmt.Printf("%d imports, %d complete, %d queued, %d failed\n", len(items), done, queued, failed)
}
func watch() error {
	last := map[string]string{}
	for {
		active, failed := false, false
		e := request(Command{Op: "jobs"}, false, nil, func(items []*Item) {
			for _, i := range items {
				if i.Import == nil {
					continue
				}
				active = active || i.Import.Queued
				failed = failed || !i.Import.Queued && (i.State == Failed || i.Error != "")
				key := fmt.Sprint(i.State, i.Attempts, i.Import.Queued, i.Error)
				if last[i.ID] != key {
					if last[i.ID] != "" {
						fmt.Print("\a")
					}
					fmt.Printf("%s  %s  %s  queued=%t attempts=%d %s\n", time.Now().Format(time.TimeOnly), i.ID, i.State, i.Import.Queued, i.Attempts, i.Error)
					last[i.ID] = key
				}
			}
		})
		if e != nil {
			return e
		}
		if !active {
			if failed {
				return errors.New("check failed jobs")
			}
			return nil
		}
		time.Sleep(5 * time.Second)
	}
}

// This probe has no access to upload code, session storage, or redirects.
func probe(args []string) error {
	if len(args) != 1 {
		return errors.New("probe https://HOST")
	}
	u, e := url.Parse(args[0])
	if e != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || strings.Trim(u.Path, "/") != "" || u.RawQuery != "" || u.Fragment != "" || u.ForceQuery {
		return errors.New("use an HTTPS origin without credentials")
	}
	if !term.IsTerminal(0) {
		return errors.New("use an interactive terminal")
	}
	fmt.Fprintf(os.Stderr, "Read-only Immich API key for https://%s (hidden): ", u.Host)
	key, e := term.ReadPassword(0)
	fmt.Fprintln(os.Stderr)
	if e != nil || len(key) == 0 {
		return errors.New("key required")
	}
	defer clear(key)
	version, e := contracts.Probe(&http.Transport{DisableKeepAlives: true}, "https://"+u.Host, string(key))
	if e != nil {
		return e
	}
	fmt.Printf("Immich %s identity verified. No changes made.\n", version)
	return nil
}
