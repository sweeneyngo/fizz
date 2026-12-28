"""Build only Fizz's static assets. Never put secrets or state in Pages."""
import http.client
import sys
from pathlib import Path
from urllib.parse import urlsplit

ROOT = Path(__file__).resolve().parents[1]
WEB = ROOT / "internal/service/web"
FILES = ("index.html", "app.js", "app.css")
HOST = "www.ifuxyl.dev"
ACCESS = ".cloudflareaccess.com"
POLICY = ("default-src 'none'; script-src 'self'; style-src 'self' 'unsafe-inline'; "
          "font-src data:; img-src data: blob:; media-src blob:; connect-src 'self'; "
          "base-uri 'none'; form-action 'none'")


def build(out):
    out.mkdir(exist_ok=False)
    for name in FILES:
        source = WEB / name
        if source.is_symlink() or not source.is_file():
            raise ValueError("Expected a regular file: " + name)
        content = source.read_text(encoding="utf-8")
        if name == "app.css":
            fonts = WEB / "fonts.css"
            if fonts.is_symlink() or not fonts.is_file():
                raise ValueError("Expected a regular font stylesheet")
            content += fonts.read_text(encoding="utf-8")
        if name == "index.html":
            marker = '<meta charset="utf-8" />'
            if content.count(marker) != 1:
                raise ValueError("Cannot insert Pages security policy")
            content = content.replace("Fizz · Local library", "Fizz · Private library")
            content = content.replace(marker, marker +
                f'<meta http-equiv="Content-Security-Policy" content="{POLICY}">'
                '<meta name="robots" content="noindex,nofollow,noarchive">'
                '<meta name="referrer" content="same-origin">')
        (out / name).write_text(content, encoding="utf-8")


def probe(host, path, method):
    connection = http.client.HTTPSConnection(host, timeout=12)
    try:
        headers = {"Cache-Control": "no-cache", "Accept": "text/html"}
        body = None
        if method == "POST":
            headers.update({"Content-Type": "application/json", "Origin": "https://" + HOST})
            body = b'{"Op":"read"}'
        connection.request(method, path, body, headers)
        response = connection.getresponse()
        return response.status, response.getheader("Location", "")
    finally:
        connection.close()


def check(request=probe):
    # Never follow redirects or log query strings, which can contain login state.
    team = None
    paths = ["/fizz", "/fizz/"] + ["/fizz/" + name for name in FILES]
    for path in paths + ["/fizz/api"]:
        method = "POST" if path.endswith("/api") else "GET"
        status, location = request(HOST, path, method)
        target = urlsplit(location)
        if (status not in (302, 303, 307) or target.scheme != "https"
                or not (target.hostname or "").endswith(ACCESS)
                or target.username is not None or target.port is not None
                or not target.path.startswith("/cdn-cgi/access/login/")
                or team and team != target.hostname):
            raise SystemExit(f"Access gate missing or unexpected on {path} (HTTP {status})")
        team = target.hostname
    print("All canonical paths require Cloudflare Access. Verify the owner policy separately.")


if __name__ == "__main__":
    if sys.argv[1:] == ["build"]:
        build(ROOT / "_site")
    elif sys.argv[1:] == ["check"]:
        check()
    else:
        raise SystemExit("Use build or check")
