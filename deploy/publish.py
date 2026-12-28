"""Owner-run release from a network where the Access login is reachable."""
import subprocess
import time

import pages

REPO = "sweeneyngo/fizz"
FLAG = "FIZZ_PAGES_READY"


def gh(*args):
    return subprocess.check_output(["gh", *args], text=True).strip()


def publish():
    head = gh("api", f"repos/{REPO}/commits/main", "--jq", ".sha")
    if (gh("api", "user", "--jq", ".login") != REPO.split("/")[0]
            or subprocess.check_output(["git", "rev-parse", "HEAD"], cwd=pages.ROOT,
                                       text=True).strip() != head
            or subprocess.check_output(["git", "status", "--porcelain"], cwd=pages.ROOT)):
        raise SystemExit("Sign in as owner and use a clean checkout at current main.")
    pages.check()
    ticket = f"{head}-{int(time.time())}"
    gh("variable", "set", FLAG, "-R", REPO, "--body", ticket)
    try:
        gh("workflow", "run", "pages.yml", "-R", REPO, "--ref", "main",
           "-f", f"verified={ticket}")
        for _ in range(25):
            run = gh("run", "list", "-R", REPO, "--workflow", "pages.yml",
                     "--json", "databaseId,displayTitle", "--jq",
                     f'.[] | select(.displayTitle=="Publish {ticket}") | .databaseId')
            if run:
                print(f"https://github.com/{REPO}/actions/runs/{run}", flush=True)
                subprocess.run(["gh", "run", "watch", run, "-R", REPO,
                                "--exit-status", "--interval", "15"], check=True)
                if gh("run", "view", run, "-R", REPO, "--json", "jobs",
                      "--jq", '.jobs[] | select(.name=="deploy") | .conclusion') != "success":
                    raise SystemExit("Deployment did not complete.")
                pages.check()
                return
            time.sleep(3)
        raise SystemExit("No matching run found. Inspect GitHub Actions before retrying.")
    finally:
        gh("variable", "delete", FLAG, "-R", REPO)


if __name__ == "__main__":
    publish()
