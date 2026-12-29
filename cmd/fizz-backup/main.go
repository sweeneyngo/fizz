// fizz-backup never starts a listener or contacts a provider.
package main

import (
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/sweeneyngo/fizz/internal/service"
)

func main() {
	key := flag.String("key", "", "server key file")
	recovery := flag.String("recovery-key", "", "separate 32-byte archive key file")
	db := flag.String("db", "", "owner database")
	archive := flag.String("archive", "", "encrypted snapshot file or backup directory for daily")
	flag.Parse()
	var info service.BackupInfo
	var err error
	if flag.NArg() == 1 && flag.Arg(0) == "key" && *key != "" {
		err = service.CreateKey(*key)
		if err == nil {
			return
		}
	} else if flag.NArg() == 1 && *key != "" && *recovery != "" && *db != "" && *archive != "" && *key != *recovery {
		switch flag.Arg(0) {
		case "daily":
			info, err = service.DailyOwner(*db, *key, *recovery, *archive)
		case "export":
			info, err = service.BackupOwner(*db, *key, *recovery, *archive)
		case "restore":
			info, err = service.RestoreOwner(*archive, *recovery, *key, *db)
		default:
			flag.Usage()
			os.Exit(2)
		}
	} else {
		flag.Usage()
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "Operation failed. Check private keys, owner state, permissions and fresh output path.")
		os.Exit(1)
	}
	fmt.Printf("Snapshot %s · %d history records · %d tracked copies · %d saved posts · %d saved thumbnails · %d Immich thumbnails · %d cents reserved\n", info.Created.Format(time.RFC3339), info.Entries, info.Copies, info.Posts, info.Thumbnails, info.Recovered, info.ReservedCents)
}
