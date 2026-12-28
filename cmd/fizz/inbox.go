package main

import (
	"bufio"
	"errors"
	"fmt"
	. "github.com/sweeneyngo/fizz/internal/domain"
	"io"
	"os/exec"
	"strings"
)

func openPost(id string) error {
	if id == "" || strings.Trim(id, "0123456789") != "" {
		return errors.New("invalid post")
	}
	return exec.Command("/usr/bin/open", "https://x.com/i/web/status/"+id).Run()
}

func inbox(in io.Reader, out io.Writer, c Command, run func(Command) (Response, error), open func(string) error) error {
	scan := bufio.NewScanner(in)
	for {
		result, err := run(c)
		if err != nil {
			return err
		}
		c.File = ""
		c.ID = ""
		h := result.History
		if h == nil {
			return errors.New("inbox unavailable")
		}
		if len(h.Rows) == 0 {
			fmt.Fprintln(out, "Queue empty.")
			return nil
		}
		row := h.Rows[0]
		fmt.Fprintf(out, "\n%d/%d  %s  %s  %s  %s  %s\n%s\n", h.Position, h.Matches, row.ID, row.Sources, row.State, row.Kind, row.Label, row.Reason)
		if row.Risk != nil {
			fmt.Fprintf(out, "Risk %.1f%%\n", *row.Risk*100)
		}
		fmt.Fprint(out, "o open post · n next · p previous · first · q quit\n")
		options := map[string]string{}
		switch row.State {
		case "indexed":
			options["inspect"] = "Read attachment metadata from X"
		case "pending", "ready":
			options["assess"] = "Download and classify only"
			options["import"] = "Download, classify and import eligible media into your Immich library"
		case "review":
			options["sfw"] = "Download and import as SFW"
			options["nsfw"] = "Download and import as NSFW"
		case "failed", "attention":
			options["retry"] = "Retry prior action, which may download, upload and tag"
		}
		if row.Destination == "" && row.State != "attention" {
			options["skip"] = "Skip locally"
		}
		for _, key := range []string{"inspect", "assess", "import", "sfw", "nsfw", "retry", "skip"} {
			if options[key] != "" {
				fmt.Fprint(out, key, "  ")
			}
		}
		fmt.Fprint(out, "> ")
		if !scan.Scan() {
			return scan.Err()
		}
		key := strings.ToLower(strings.TrimSpace(scan.Text()))
		switch key {
		case "q", "quit":
			return nil
		case "n", "next":
			c.File = "next"
			continue
		case "p", "prev":
			c.File = "prev"
			continue
		case "first":
			c.File = "first"
			continue
		case "o", "open":
			if err := open(row.Post); err != nil {
				fmt.Fprintln(out, err)
			}
			continue
		}
		if options[key] == "" {
			fmt.Fprintln(out, "Choose a listed action.")
			continue
		}
		action := Command{Op: "x", Value: key, ID: row.ID, Confirm: true}
		if key == "sfw" || key == "nsfw" {
			action.Value = "resolve"
			action.Label = Label(strings.ToUpper(key))
		}
		fmt.Fprintf(out, "%s for %s? ", options[key], row.ID)
		if key != "skip" {
			fmt.Fprint(out, "Uses X credits. ")
		}
		fmt.Fprint(out, "Type yes to proceed > ")
		if !scan.Scan() {
			return scan.Err()
		}
		if scan.Text() != "yes" {
			continue
		}
		fmt.Fprintln(out, "Working on", row.ID)
		res, err := run(action)
		if err != nil {
			fmt.Fprintln(out, err)
		} else {
			fmt.Fprintln(out, res.Message)
		}
	}
}
